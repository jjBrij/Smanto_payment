package cashfree

import (
	"context"
	"net/http"

	"payments/internal/psp"
)

type Config struct {
	AppID   string
	Secret  string
	BaseURL string
	APIVer  string
}

type Adapter struct {
	cfg Config
}

func New(cfg Config) *Adapter {
	return &Adapter{cfg: cfg}
}

func (a *Adapter) Name() string { return "cashfree" }

func (a *Adapter) CreatePayment(ctx context.Context, req psp.CreatePaymentRequest) (psp.CreatePaymentResponse, error) {
	return psp.CreatePaymentResponse{}, nil
}

func (a *Adapter) VerifyWebhook(ctx context.Context, headers http.Header, body []byte) (psp.WebhookEvent, error) {
	return psp.WebhookEvent{}, nil
}

func (a *Adapter) FetchPaymentStatus(ctx context.Context, pspPaymentID string) (psp.PaymentStatus, error) {
	return psp.PaymentStatus{}, nil
}

func (a *Adapter) CreateRefund(ctx context.Context, req psp.RefundRequest) (psp.RefundResponse, error) {
	return psp.RefundResponse{}, nil
}

func (a *Adapter) FetchRefundStatus(ctx context.Context, pspRefundID string) (psp.RefundStatus, error) {
	return psp.RefundStatus{}, nil
}
