package psp

import (
	"context"
	"errors"
	"net/http"
	"time"
)

type Method string

const (
	MethodUPI     Method = "upi"
	MethodCard    Method = "card"
	MethodNetbank Method = "netbanking"
)

type CreatePaymentRequest struct {
	PaymentIntentID string
	AmountMinor     int64
	Currency        string
	Method          Method
	CustomerRef     string
	ReturnURL       string
	Metadata        map[string]string
}

type CreatePaymentResponse struct {
	PSPPaymentID string
	Status       string
	RedirectURL  string
	Raw          []byte
}

type WebhookEvent struct {
	PSPPaymentID string
	PSPRefundID  string
	EventType    string
	Status       string
	AmountMinor  int64
	UTR          string
	OccurredAt   time.Time
	Raw          []byte
}

type RefundRequest struct {
	PSPPaymentID string
	RefundID     string
	AmountMinor  int64
	Currency     string
	Reason       string
}

type RefundResponse struct {
	PSPRefundID string
	Status      string
}

type PaymentStatus struct {
	PSPPaymentID string
	Status       string
	AmountMinor  int64
}

type RefundStatus struct {
	PSPRefundID string
	Status      string
	AmountMinor int64
}

type PSP interface {
	Name() string
	CreatePayment(ctx context.Context, req CreatePaymentRequest) (CreatePaymentResponse, error)
	VerifyWebhook(ctx context.Context, headers http.Header, body []byte) (WebhookEvent, error)
	FetchPaymentStatus(ctx context.Context, pspPaymentID string) (PaymentStatus, error)
	CreateRefund(ctx context.Context, req RefundRequest) (RefundResponse, error)
	FetchRefundStatus(ctx context.Context, pspRefundID string) (RefundStatus, error)
}

var ErrNotConfigured = errors.New("psp: not configured")
