package payments

import (
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"payments/internal/domain/ledger" // <-- Add this
	"payments/internal/httpx"
	lgr "payments/internal/ledger" // <-- Add this
	"payments/internal/psp"
)

type WebhookHandler struct {
	router *psp.Router
	svc    *Service
	ledger *lgr.Service // <-- Add this
}

func NewWebhookHandler(r *psp.Router, svc *Service, l *lgr.Service) *WebhookHandler { // <-- Add l *lgr.Service
	return &WebhookHandler{router: r, svc: svc, ledger: l}
}

func (h *WebhookHandler) Handle(c *gin.Context) {
	name := c.Param("psp_name")
	adapter, err := h.router.Get(name)
	if err != nil {
		httpx.Fail(c, http.StatusNotFound, "psp_not_found", err.Error())
		return
	}
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		httpx.Fail(c, http.StatusBadRequest, "bad_body", err.Error())
		return
	}
	evt, err := adapter.VerifyWebhook(c.Request.Context(), c.Request.Header, body)
	if err != nil {
		httpx.Fail(c, http.StatusUnauthorized, "signature_invalid", err.Error())
		return
	}

	intentID := c.Query("intent_id")

	// 1. Update database status and emit outbox event
	if err := h.svc.ApplyPSPEvent(c.Request.Context(), name, evt.PSPPaymentID, intentID, evt.Status, evt.AmountMinor); err != nil {
		httpx.Fail(c, http.StatusInternalServerError, "apply_failed", err.Error())
		return
	}

	// 2. Post the double-entry ledger transaction if captured
	if evt.Status == "captured" {
		req := ledger.PostRequest{
			IdempotencyKey: "webhook-cap-" + evt.PSPPaymentID,
			ReferenceType:  "payment_capture",
			ReferenceID:    intentID,
			Currency:       "INR",
			Description:    "Auto-capture from PSP webhook",
			Lines: []ledger.PostLine{
				{AccountCode: ledger.AcctPSPReceivable, AccountRef: "", Direction: ledger.Debit, AmountMinor: evt.AmountMinor},
				{AccountCode: ledger.AcctPlatformCash, AccountRef: "", Direction: ledger.Credit, AmountMinor: evt.AmountMinor},
			},
		}
		if _, err := h.ledger.Post(c.Request.Context(), req); err != nil {
			// In production, don't fail the whole webhook if ledger fails;
			// queue it for retry. For now, we log the error.
			httpx.Fail(c, http.StatusInternalServerError, "ledger_post_failed", err.Error())
			return
		}
	}

	c.Status(http.StatusOK)
}
