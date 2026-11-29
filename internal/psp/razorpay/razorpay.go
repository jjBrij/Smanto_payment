package razorpay

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"payments/internal/psp"
)

type Config struct {
	KeyID         string
	KeySecret     string
	WebhookSecret string
	BaseURL       string
}

type Adapter struct {
	cfg  Config
	http *http.Client
}

func New(cfg Config) *Adapter {
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://api.razorpay.com/v1"
	}
	return &Adapter{cfg: cfg, http: &http.Client{Timeout: 10 * time.Second}}
}

func (a *Adapter) Name() string { return "razorpay" }

func (a *Adapter) CreatePayment(ctx context.Context, req psp.CreatePaymentRequest) (psp.CreatePaymentResponse, error) {
	body := map[string]any{
		"amount":          req.AmountMinor,
		"currency":        req.Currency,
		"receipt":         req.PaymentIntentID,
		"payment_capture": 1,
		"notes":           req.Metadata,
	}
	buf, _ := json.Marshal(body)
	hr, _ := http.NewRequestWithContext(ctx, "POST", a.cfg.BaseURL+"/orders", strings.NewReader(string(buf)))
	hr.SetBasicAuth(a.cfg.KeyID, a.cfg.KeySecret)
	hr.Header.Set("Content-Type", "application/json")
	resp, err := a.http.Do(hr)
	if err != nil {
		return psp.CreatePaymentResponse{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return psp.CreatePaymentResponse{}, fmt.Errorf("razorpay create: %d: %s", resp.StatusCode, raw)
	}
	var out struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return psp.CreatePaymentResponse{}, err
	}
	return psp.CreatePaymentResponse{PSPPaymentID: out.ID, Status: normalize(out.Status), Raw: raw}, nil
}

func (a *Adapter) VerifyWebhook(ctx context.Context, headers http.Header, body []byte) (psp.WebhookEvent, error) {
	sig := headers.Get("X-Razorpay-Signature")
	if sig == "" {
		return psp.WebhookEvent{}, errors.New("razorpay: missing signature")
	}
	mac := hmac.New(sha256.New, []byte(a.cfg.WebhookSecret))
	mac.Write(body)
	expected := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(sig), []byte(expected)) {
		return psp.WebhookEvent{}, errors.New("razorpay: invalid signature")
	}
	var raw struct {
		Event   string `json:"event"`
		Payload struct {
			Payment struct {
				Entity struct {
					ID     string `json:"id"`
					Status string `json:"status"`
					Amount int64  `json:"amount"`
				} `json:"entity"`
			} `json:"payment"`
			Refund struct {
				Entity struct {
					ID        string `json:"id"`
					PaymentID string `json:"payment_id"`
					Amount    int64  `json:"amount"`
					Status    string `json:"status"`
				} `json:"entity"`
			} `json:"refund"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return psp.WebhookEvent{}, err
	}
	evt := psp.WebhookEvent{EventType: raw.Event, OccurredAt: time.Now().UTC(), Raw: body}
	if raw.Payload.Payment.Entity.ID != "" {
		evt.PSPPaymentID = raw.Payload.Payment.Entity.ID
		evt.Status = normalize(raw.Payload.Payment.Entity.Status)
		evt.AmountMinor = raw.Payload.Payment.Entity.Amount
	}
	if raw.Payload.Refund.Entity.ID != "" {
		evt.PSPRefundID = raw.Payload.Refund.Entity.ID
		evt.Status = normalize(raw.Payload.Refund.Entity.Status)
		evt.AmountMinor = raw.Payload.Refund.Entity.Amount
	}
	return evt, nil
}

func (a *Adapter) FetchPaymentStatus(ctx context.Context, id string) (psp.PaymentStatus, error) {
	hr, _ := http.NewRequestWithContext(ctx, "GET", a.cfg.BaseURL+"/payments/"+id, nil)
	hr.SetBasicAuth(a.cfg.KeyID, a.cfg.KeySecret)
	resp, err := a.http.Do(hr)
	if err != nil {
		return psp.PaymentStatus{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return psp.PaymentStatus{}, fmt.Errorf("razorpay fetch: %d %s", resp.StatusCode, raw)
	}
	var out struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Amount int64  `json:"amount"`
	}
	_ = json.Unmarshal(raw, &out)
	return psp.PaymentStatus{PSPPaymentID: out.ID, Status: normalize(out.Status), AmountMinor: out.Amount}, nil
}

func (a *Adapter) CreateRefund(ctx context.Context, req psp.RefundRequest) (psp.RefundResponse, error) {
	body := map[string]any{
		"amount": req.AmountMinor,
		"notes":  map[string]string{"refund_id": req.RefundID, "reason": req.Reason},
	}
	buf, _ := json.Marshal(body)
	hr, _ := http.NewRequestWithContext(ctx, "POST",
		a.cfg.BaseURL+"/payments/"+req.PSPPaymentID+"/refund", strings.NewReader(string(buf)))
	hr.SetBasicAuth(a.cfg.KeyID, a.cfg.KeySecret)
	hr.Header.Set("Content-Type", "application/json")
	resp, err := a.http.Do(hr)
	if err != nil {
		return psp.RefundResponse{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return psp.RefundResponse{}, fmt.Errorf("razorpay refund: %d %s", resp.StatusCode, raw)
	}
	var out struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	_ = json.Unmarshal(raw, &out)
	return psp.RefundResponse{PSPRefundID: out.ID, Status: normalize(out.Status)}, nil
}

func (a *Adapter) FetchRefundStatus(ctx context.Context, id string) (psp.RefundStatus, error) {
	hr, _ := http.NewRequestWithContext(ctx, "GET", a.cfg.BaseURL+"/refunds/"+id, nil)
	hr.SetBasicAuth(a.cfg.KeyID, a.cfg.KeySecret)
	resp, err := a.http.Do(hr)
	if err != nil {
		return psp.RefundStatus{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return psp.RefundStatus{}, fmt.Errorf("razorpay refund fetch: %d %s", resp.StatusCode, raw)
	}
	var out struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Amount int64  `json:"amount"`
	}
	_ = json.Unmarshal(raw, &out)
	return psp.RefundStatus{PSPRefundID: out.ID, Status: normalize(out.Status), AmountMinor: out.Amount}, nil
}

func normalize(s string) string {
	switch strings.ToLower(s) {
	case "created", "authorized", "captured", "failed", "pending", "processed", "refunded":
		return strings.ToLower(s)
	case "succeeded", "success":
		return "captured"
	}
	return strings.ToLower(s)
}
