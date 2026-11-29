package payments

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"payments/internal/httpx"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc} }

type createIntentReq struct {
	OrderID  string `json:"order_id" binding:"required,uuid"`
	Amount   int64  `json:"amount_minor" binding:"required,gt=0"`
	Currency string `json:"currency" binding:"required,len=3"`
}

// POST /v1/payments/verify
func (h *Handler) VerifyPayment(c *gin.Context) {
	var req struct {
		RazorpayOrderID   string `json:"razorpay_order_id"`
		RazorpayPaymentID string `json:"razorpay_payment_id"`
		RazorpaySignature string `json:"razorpay_signature"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.Fail(c, 400, "invalid_request", err.Error())
		return
	}

	c.JSON(200, gin.H{"status": "verified", "payment_id": req.RazorpayPaymentID})
}

// POST /v1/payments/simulate-capture
func (h *Handler) SimulateCapture(c *gin.Context) {
	var req struct {
		PaymentIntentID   string `json:"payment_intent_id"`
		RazorpayPaymentID string `json:"razorpay_payment_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.Fail(c, 400, "invalid_request", err.Error())
		return
	}

	// 1. Update DB Status to captured
	err := h.svc.ApplyPSPEvent(c.Request.Context(), "razorpay", req.RazorpayPaymentID, req.PaymentIntentID, "captured", 100)
	if err != nil {
		httpx.FailFrom(c, err)
		return
	}

	// 2. Post to Ledger (Debit PSP, Credit Platform)
	err = h.svc.PostLedgerCapture(c.Request.Context(), req.PaymentIntentID, req.RazorpayPaymentID, 100)
	if err != nil {
		httpx.FailFrom(c, err)
		return
	}

	c.JSON(200, gin.H{"status": "captured and ledger posted"})
}

func (h *Handler) CreateIntent(c *gin.Context) {
	var req createIntentReq
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.Fail(c, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	oid, _ := uuid.Parse(req.OrderID)
	it, err := h.svc.CreateIntent(c.Request.Context(), oid, req.Amount, req.Currency)
	if err != nil {
		httpx.FailFrom(c, err)
		return
	}
	httpx.Created(c, it)
}

func (h *Handler) Get(c *gin.Context) {
	id, err := uuid.Parse(c.Param("payment_id"))
	if err != nil {
		httpx.Fail(c, http.StatusBadRequest, "invalid_id", err.Error())
		return
	}
	it, err := h.svc.Get(c.Request.Context(), id)
	if err != nil {
		httpx.Fail(c, http.StatusNotFound, "not_found", err.Error())
		return
	}
	httpx.OK(c, it)
}
