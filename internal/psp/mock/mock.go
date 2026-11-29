package mock

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"

	"payments/internal/psp"
)

type Adapter struct {
	mu       sync.Mutex
	payments map[string]*paymentState
	refunds  map[string]*refundState
	secret   []byte

	FailNextCreate bool
	FailNextRefund bool
	// TimeoutN causes the next N CreateRefund calls to return a timeout-like error.
	TimeoutN int
}

type paymentState struct {
	ID       string
	Amount   int64
	Status   string
	Refunded int64
}
type refundState struct {
	ID     string
	Amount int64
	Status string
}

func New(secret string) *Adapter {
	return &Adapter{
		payments: map[string]*paymentState{},
		refunds:  map[string]*refundState{},
		secret:   []byte(secret),
	}
}

func (a *Adapter) Name() string { return "mock" }

func (a *Adapter) CreatePayment(ctx context.Context, req psp.CreatePaymentRequest) (psp.CreatePaymentResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.FailNextCreate {
		a.FailNextCreate = false
		return psp.CreatePaymentResponse{}, errors.New("mock: forced failure")
	}
	id := "pay_" + uuid.NewString()
	a.payments[id] = &paymentState{ID: id, Amount: req.AmountMinor, Status: "created"}
	return psp.CreatePaymentResponse{PSPPaymentID: id, Status: "created"}, nil
}

func (a *Adapter) VerifyWebhook(ctx context.Context, headers http.Header, body []byte) (psp.WebhookEvent, error) {
	sig := headers.Get("X-Mock-Signature")
	mac := hmac.New(sha256.New, a.secret)
	mac.Write(body)
	if !hmac.Equal([]byte(sig), []byte(hex.EncodeToString(mac.Sum(nil)))) {
		return psp.WebhookEvent{}, errors.New("mock: invalid signature")
	}
	var evt psp.WebhookEvent
	if err := json.Unmarshal(body, &evt); err != nil {
		return psp.WebhookEvent{}, err
	}
	evt.Raw = body
	if evt.OccurredAt.IsZero() {
		evt.OccurredAt = time.Now().UTC()
	}
	return evt, nil
}

func (a *Adapter) FetchPaymentStatus(ctx context.Context, id string) (psp.PaymentStatus, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	p, ok := a.payments[id]
	if !ok {
		return psp.PaymentStatus{}, errors.New("mock: not found")
	}
	return psp.PaymentStatus{PSPPaymentID: id, Status: p.Status, AmountMinor: p.Amount}, nil
}

func (a *Adapter) CreateRefund(ctx context.Context, req psp.RefundRequest) (psp.RefundResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.TimeoutN > 0 {
		a.TimeoutN--
		return psp.RefundResponse{}, errors.New("mock: timeout (unknown state)")
	}
	if a.FailNextRefund {
		a.FailNextRefund = false
		return psp.RefundResponse{}, errors.New("mock: forced refund failure")
	}
	p, ok := a.payments[req.PSPPaymentID]
	if !ok {
		return psp.RefundResponse{}, errors.New("mock: payment not found")
	}
	if p.Refunded+req.AmountMinor > p.Amount {
		return psp.RefundResponse{}, errors.New("mock: over-refund")
	}
	id := "rfnd_" + uuid.NewString()
	a.refunds[id] = &refundState{ID: id, Amount: req.AmountMinor, Status: "processed"}
	p.Refunded += req.AmountMinor
	return psp.RefundResponse{PSPRefundID: id, Status: "processed"}, nil
}

func (a *Adapter) FetchRefundStatus(ctx context.Context, id string) (psp.RefundStatus, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	r, ok := a.refunds[id]
	if !ok {
		return psp.RefundStatus{}, errors.New("mock: refund not found")
	}
	return psp.RefundStatus{PSPRefundID: id, Status: r.Status, AmountMinor: r.Amount}, nil
}

func (a *Adapter) SimulateCapture(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if p, ok := a.payments[id]; ok {
		p.Status = "captured"
	}
}
