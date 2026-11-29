package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"payments/internal/config"
	"payments/internal/ledger"
	"payments/internal/modules/payouts"
	"payments/internal/modules/refunds"
	"payments/internal/outbox"
	"payments/internal/platform/db"
	"payments/internal/platform/logging"
	"payments/internal/psp"
	"payments/internal/psp/mock"
	"payments/internal/psp/razorpay"
	payoutwf "payments/internal/workflows/payout"
	reconwf "payments/internal/workflows/reconciliation"
	refundwf "payments/internal/workflows/refund"

	"go.temporal.io/sdk/activity" // <-- ADD THIS IMPORT
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
)

func main() {
	cfg := config.Load()
	log := logging.New(cfg.LogLevel)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := db.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("db", "err", err)
		os.Exit(1)
	}
	defer pool.Close()

	ob := outbox.NewWriter()
	ledgerSvc := ledger.New(pool, ob)

	refundSvc := refunds.New(pool, ob, nil)
	payoutSvc := payouts.New(pool, ledgerSvc, ob, nil)

	var workerPSP psp.PSP = mock.New(cfg.MockPSPSecret)
	if cfg.RazorpayKeyID != "" {
		workerPSP = razorpay.New(razorpay.Config{
			KeyID:         cfg.RazorpayKeyID,
			KeySecret:     cfg.RazorpayKeySecret,
			WebhookSecret: cfg.RazorpayWebhookSecret,
		})
		log.Info("Worker using Razorpay adapter")
	} else {
		log.Info("Worker using Mock PSP adapter")
	}

	c, err := client.Dial(client.Options{HostPort: cfg.TemporalHostPort})
	if err != nil {
		log.Error("temporal dial", "err", err)
		os.Exit(1)
	}
	defer c.Close()

	w := worker.New(c, "payments", worker.Options{})

	// Register Refund
	w.RegisterWorkflow(refundwf.RefundWorkflow)
	refundActs := refundwf.NewActivities(refundSvc, workerPSP, ledgerSvc)
	w.RegisterActivityWithOptions(refundActs.Approve, activity.RegisterOptions{Name: "refund.Approve"})
	w.RegisterActivityWithOptions(refundActs.Submit, activity.RegisterOptions{Name: "refund.Submit"})
	w.RegisterActivityWithOptions(refundActs.PollStatus, activity.RegisterOptions{Name: "refund.PollStatus"})
	w.RegisterActivityWithOptions(refundActs.Finalize, activity.RegisterOptions{Name: "refund.Finalize"})
	w.RegisterActivityWithOptions(refundActs.Escalate, activity.RegisterOptions{Name: "refund.Escalate"})

	// Register Payout
	w.RegisterWorkflow(payoutwf.PayoutWorkflow)
	payoutActs := payoutwf.NewActivities(payoutSvc, workerPSP, ledgerSvc)
	w.RegisterActivityWithOptions(payoutActs.Approve, activity.RegisterOptions{Name: "payout.Approve"})
	w.RegisterActivityWithOptions(payoutActs.Submit, activity.RegisterOptions{Name: "payout.Submit"})
	w.RegisterActivityWithOptions(payoutActs.Finalize, activity.RegisterOptions{Name: "payout.Finalize"})
	w.RegisterActivityWithOptions(payoutActs.Hold, activity.RegisterOptions{Name: "payout.Hold"})

	// Register Reconciliation
	w.RegisterWorkflow(reconwf.ReconciliationWorkflow)
	reconActs := reconwf.NewActivities(pool)
	w.RegisterActivityWithOptions(reconActs.IngestSettlement, activity.RegisterOptions{Name: "recon.IngestSettlement"})

	log.Info("Temporal Worker started")
	if err := w.Run(worker.InterruptCh()); err != nil {
		log.Error("worker", "err", err)
		os.Exit(1)
	}
	slog.Info("bye")
}
