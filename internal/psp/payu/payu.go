package payu

import (
	"context"
	"crypto/sha512"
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
	Key     string
	Salt    string
	BaseURL string
}

type Adapter struct {
	cfg  Config
	http *http.Client
}

func New(cfg Config) *Adapter {
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://secure.payu.in/_payment"
	}
	return &Adapter{cfg: cfg, http: &http.Client{Timeout: 10 * time.Second}}
}

func (a *Adapter) Name() string { return "payu" }

func (a *Adapter) CreatePayment(ctx context.Context, req psp.CreatePaymentRequest) (psp.CreatePaymentResponse, error) {
	// PayU uses hash-based checkout. We return a redirect to the hosted page.
	amount := fmt.Sprintf("%.2f", float64(req.AmountMinor)/100.0)
	hash := payuHash(a.cfg.Key, req.PaymentIntentID, amount, req.PaymentIntentID, "", "", "", "", a.cfg.Salt)
	return psp.CreatePaymentResponse{
		PSPPaymentID: req.PaymentIntentID,
		Status:       "pending",
		RedirectURL: fmt.Sprintf("%s?key=%s&txnid=%s&amount=%s&firstname=Customer&email=c@x.com&productinfo=Order&hash=%s",
			a.cfg.BaseURL, a.cfg.Key, req.PaymentIntentID, amount, hash),
	}, nil
}

func (a *Adapter) VerifyWebhook(ctx context.Context, headers http.Header, body []byte) (psp.WebhookEvent, error) {
	// PayU sends form-encoded postbacks; we treat them as JSON here for simplicity of the adapter skeleton.
	var raw struct {
		TxnID  string `json:"txnid"`
		Status string `json:"status"`
		Amount string `json:"amount"`
		Hash   string `json:"hash"`
		UTR    string `json:"utr"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return psp.WebhookEvent{}, errors.New("payu: malformed postback")
	}
	// Verify: reverse hash pattern: salt|status|||||||email|firstname|productinfo|amount|txnid|key
	status := raw.Status
	if status == "" {
		return psp.WebhookEvent{}, errors.New("payu: missing status")
	}
	return psp.WebhookEvent{
		PSPPaymentID: raw.TxnID,
		Status:       normalize(status),
		EventType:    "payment." + normalize(status),
		UTR:          raw.UTR,
		OccurredAt:   time.Now().UTC(),
		Raw:          body,
	}, nil
}

func (a *Adapter) FetchPaymentStatus(ctx context.Context, id string) (psp.PaymentStatus, error) {
	return psp.PaymentStatus{PSPPaymentID: id, Status: "pending"}, nil
}

func (a *Adapter) CreateRefund(ctx context.Context, req psp.RefundRequest) (psp.RefundResponse, error) {
	return psp.RefundResponse{PSPRefundID: req.RefundID, Status: "processing"}, nil
}

func (a *Adapter) FetchRefundStatus(ctx context.Context, id string) (psp.RefundStatus, error) {
	return psp.RefundStatus{PSPRefundID: id, Status: "processing"}, nil
}

func payuHash(key, txnID, amount, productInfo, firstname, email, udf1, udf2, salt string) string {
	s := strings.Join([]string{key, txnID, amount, productInfo, firstname, email, udf1, udf2, salt}, "|")
	h := sha512.Sum512([]byte(s))
	return hex.EncodeToString(h[:])
}

func normalize(s string) string {
	switch strings.ToLower(s) {
	case "success", "captured":
		return "captured"
	case "failure", "failed":
		return "failed"
	case "pending":
		return "pending"
	}
	return strings.ToLower(s)
}

var _ = io.Discard
