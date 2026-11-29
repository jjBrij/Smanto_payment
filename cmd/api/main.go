package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"go.temporal.io/sdk/client"

	"payments/internal/config"
	"payments/internal/httpx"
	"payments/internal/ledger"
	"payments/internal/middleware"
	"payments/internal/modules/adminops"
	"payments/internal/modules/auth"
	"payments/internal/modules/delivery"
	"payments/internal/modules/earnings"
	"payments/internal/modules/orders"
	"payments/internal/modules/payments"
	"payments/internal/modules/payouts"
	"payments/internal/modules/reconciliation"
	"payments/internal/modules/refunds"
	"payments/internal/modules/wallet"
	"payments/internal/outbox"
	"payments/internal/platform/db"
	"payments/internal/platform/logging"
	"payments/internal/platform/telemetry"
	"payments/internal/psp"
	"payments/internal/psp/cashfree"
	"payments/internal/psp/mock"
	"payments/internal/psp/payu"
	"payments/internal/psp/razorpay"
	reconwf "payments/internal/workflows/reconciliation"
)

func main() {
	cfg := config.Load()
	log := logging.New(cfg.LogLevel)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	shutdownTelemetry, _ := telemetry.Init(ctx, "payments-api", cfg.OTLPEndpoint)
	defer shutdownTelemetry(context.Background())

	pool, err := db.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("db init", "err", err)
		os.Exit(1)
	}
	defer pool.Close()

	rdb := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr})
	defer rdb.Close()

	temporalClient, err := client.Dial(client.Options{HostPort: cfg.TemporalHostPort})
	if err != nil {
		log.Error("temporal dial failed", "err", err)
		os.Exit(1)
	}
	defer temporalClient.Close()

	// Build PSP Router FIRST
	adapters := []psp.PSP{mock.New(cfg.MockPSPSecret)}
	priority := []string{"mock"}
	if cfg.RazorpayKeyID != "" {
		adapters = append(adapters, razorpay.New(razorpay.Config{
			KeyID: cfg.RazorpayKeyID, KeySecret: cfg.RazorpayKeySecret, WebhookSecret: cfg.RazorpayWebhookSecret,
		}))
		priority = append([]string{"razorpay"}, priority...)
	}
	if cfg.CashfreeAppID != "" {
		adapters = append(adapters, cashfree.New(cashfree.Config{AppID: cfg.CashfreeAppID, Secret: cfg.CashfreeSecret}))
		priority = append([]string{"cashfree"}, priority...)
	}
	if cfg.PayUKey != "" {
		adapters = append(adapters, payu.New(payu.Config{Key: cfg.PayUKey, Salt: cfg.PayUSalt}))
	}
	pspRouter := psp.NewRouter(priority, adapters...)

	ob := outbox.NewWriter()
	ledgerSvc := ledger.New(pool, ob)
	walletSvc := wallet.New(pool, ledgerSvc)
	orderSvc := orders.New(pool, ob)
	paySvc := payments.New(pool, ob, pspRouter, ledgerSvc)
	refundSvc := refunds.New(pool, ob, temporalClient)
	payoutSvc := payouts.New(pool, ledgerSvc, ob, temporalClient)
	earningSvc := earnings.New(pool, ledgerSvc, ob)
	deliverySvc := delivery.New(earningSvc)
	reconSvc := reconciliation.New(pool)
	authSvc := auth.New(cfg.JWTSecret)

	r := gin.New()
	r.Use(middleware.RequestID(), middleware.Recovery(log))
	r.Use(cors.New(cors.Config{
		AllowOrigins:     []string{"*"},
		AllowMethods:     []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Accept", "Authorization", "Idempotency-Key", "X-Mock-Signature"},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: false,
	}))

	r.GET("/healthz", func(c *gin.Context) { c.JSON(200, gin.H{"ok": true}) })
	r.GET("/readyz", func(c *gin.Context) {
		if err := pool.Ping(c.Request.Context()); err != nil {
			c.JSON(503, gin.H{"ok": false})
			return
		}
		c.JSON(200, gin.H{"ok": true})
	})

	idem := middleware.NewIdemStore(rdb)
	v1 := r.Group("/v1")

	adminLedgerHandler := adminops.NewLedgerHandler(pool)
	v1.GET("/admin/ledger/transactions", middleware.RequireAuth(authSvc), adminLedgerHandler.ListTransactions)
	v1.GET("/admin/ledger/transactions/:tx_id", middleware.RequireAuth(authSvc), adminLedgerHandler.GetEntries)

	// Reconciliation Trigger Route
	v1.POST("/admin/reconciliation/run", middleware.RequireAuth(authSvc), func(c *gin.Context) {
		var req struct {
			File string `json:"file"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			httpx.Fail(c, 400, "invalid_request", err.Error())
			return
		}

		_, err := temporalClient.ExecuteWorkflow(c.Request.Context(), client.StartWorkflowOptions{
			ID:        "recon-" + time.Now().Format("20060102-150405"),
			TaskQueue: "payments",
		}, "ReconciliationWorkflow", reconwf.ReconInput{
			SettlementFile: req.File,
		})
		if err != nil {
			httpx.FailFrom(c, err)
			return
		}
		c.JSON(200, gin.H{"status": "reconciliation started"})
	})

	v1.POST("/payments/simulate-capture", middleware.RequireAuth(authSvc), payments.NewHandler(paySvc).SimulateCapture)
	v1.POST("/orders", middleware.RequireAuth(authSvc), orders.NewHandler(orderSvc).Create)
	v1.POST("/payments", middleware.RequireAuth(authSvc), idem.Handler("payments.create"), payments.NewHandler(paySvc).CreateIntent)
	v1.GET("/payments/:payment_id", middleware.RequireAuth(authSvc), payments.NewHandler(paySvc).Get)
	v1.POST("/payments/verify", payments.NewHandler(paySvc).VerifyPayment)

	v1.POST("/refunds", middleware.RequireAuth(authSvc), idem.Handler("refunds.create"), refunds.NewHandler(refundSvc).Create)
	v1.POST("/payouts/batches", middleware.RequireAuth(authSvc), idem.Handler("payouts.batch"), payouts.NewHandler(payoutSvc).CreateBatch)
	v1.GET("/admin/reconciliation/exceptions", middleware.RequireAuth(authSvc), reconciliation.NewHandler(reconSvc).ListExceptions)
	v1.POST("/webhooks/psp/:psp_name", payments.NewWebhookHandler(pspRouter, paySvc, ledgerSvc).Handle)
	v1.GET("/wallet", middleware.RequireAuth(authSvc), wallet.NewHandler(walletSvc).Get)

	v1.POST("/delivery/complete", middleware.RequireAuth(authSvc), func(c *gin.Context) {
		var req struct {
			OrderID     string `json:"order_id"`
			SellerID    string `json:"seller_id"`
			RiderID     string `json:"rider_id"`
			GrossAmount int64  `json:"gross_amount"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			httpx.Fail(c, 400, "invalid_request", err.Error())
			return
		}
		if err := deliverySvc.CompleteDelivery(c.Request.Context(), req.OrderID, req.SellerID, req.RiderID, req.GrossAmount); err != nil {
			httpx.FailFrom(c, err)
			return
		}
		c.JSON(200, gin.H{"status": "ok"})
	})

	r.NoRoute(func(c *gin.Context) { httpx.Fail(c, 404, "not_found", "route not found") })

	relay := outbox.NewRelay(pool, cfg.KafkaBrokers)
	go relay.Run(ctx)

	srv := &http.Server{Addr: cfg.HTTPAddr, Handler: r, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		log.Info("listening", "addr", cfg.HTTPAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("listen", "err", err)
		}
	}()

	<-ctx.Done()
	sCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = srv.Shutdown(sCtx)
	slog.Info("bye")
}
