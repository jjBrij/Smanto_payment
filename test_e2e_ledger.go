package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"context"

	dom "payments/internal/domain/ledger"
	lgr "payments/internal/ledger"
	"payments/internal/outbox"
	"payments/internal/platform/db"
)

const baseURL = "http://localhost:8080/v1"
const token = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiI1NTBlODQwMC1lMjliLTQxZDQtYTcxNi00NDY2NTU0NDAwMDAiLCJyb2xlIjoiY3VzdG9tZXIiLCJleHAiOjE3OTU4Njg1ODQsImlhdCI6MTc5NTc4MjE4NH0.-7ufTlkjfh2OmFK64xSGNXD5s0A3CsvvNsph_6mnh38" // Replace this if your token expired

func main() {
	// 1. Create Order
	orderID := createOrder()
	fmt.Printf("✅ Order Created: %s\n", orderID)

	// 2. Create Payment Intent
	intentID := createIntent(orderID)
	fmt.Printf("✅ Payment Intent Created: %s\n", intentID)

	// 3. Simulate Webhook (Mock PSP)
	sendWebhook(intentID)
	fmt.Println("✅ Webhook Captured")

	// 4. Post to Ledger
	postLedger(intentID)
	fmt.Println("✅ Ledger Posted (Double-Entry)")

	// 5. Show Results
	checkWallet()
	checkLedgerAPI()
}

func createOrder() string {
	body := map[string]any{
		"user_id":      "550e8400-e29b-41d4-a716-446655440000",
		"merchant_id":  "550e8400-e29b-41d4-a716-446655440001",
		"amount_minor": 5000,
		"currency":     "INR",
	}
	resp := doReq("POST", baseURL+"/orders", body, map[string]string{})
	var res map[string]any
	json.Unmarshal(resp, &res)
	return res["id"].(string)
}

func createIntent(orderID string) string {
	body := map[string]any{
		"order_id":     orderID,
		"amount_minor": 5000,
		"currency":     "INR",
	}
	headers := map[string]string{"Idempotency-Key": fmt.Sprintf("test-%d", time.Now().Unix())}
	resp := doReq("POST", baseURL+"/payments", body, headers)
	var res map[string]any
	json.Unmarshal(resp, &res)
	return res["id"].(string)
}

func sendWebhook(intentID string) {
	body := map[string]any{
		"PSPPaymentID": "pay_mock_" + intentID[:8],
		"EventType":    "payment.captured",
		"Status":       "captured",
		"AmountMinor":  5000,
		"OccurredAt":   time.Now().UTC().Format(time.RFC3339),
	}
	buf, _ := json.Marshal(body)

	// Generate HMAC signature
	mac := hmac.New(sha256.New, []byte("dev-mock-secret"))
	mac.Write(buf)
	sig := hex.EncodeToString(mac.Sum(nil))

	url := fmt.Sprintf("%s/webhooks/psp/mock?intent_id=%s", baseURL, intentID)
	req, _ := http.NewRequest("POST", url, bytes.NewBuffer(buf))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Mock-Signature", sig)
	http.DefaultClient.Do(req)
}

func postLedger(intentID string) {
	ctx := context.Background()
	pool, _ := db.New(ctx, "postgres://payments:payments@127.0.0.1:5433/payments?sslmode=disable")
	defer pool.Close()

	ledgerSvc := lgr.New(pool, outbox.NewWriter())

	req := dom.PostRequest{
		IdempotencyKey: "cap-" + intentID,
		ReferenceType:  "payment_capture",
		ReferenceID:    intentID,
		Currency:       "INR",
		Description:    "Capture payment",
		Lines: []dom.PostLine{
			{AccountCode: dom.AcctPSPReceivable, AccountRef: "", Direction: dom.Debit, AmountMinor: 5000},
			{AccountCode: dom.AcctPlatformCash, AccountRef: "", Direction: dom.Credit, AmountMinor: 5000},
			// Now credit the user's wallet with promo cash (e.g. 500 cashback)
			// We do this in a separate entry to show how wallet balances work
		},
	}

	_, err := ledgerSvc.Post(ctx, req)
	if err != nil {
		fmt.Println("Ledger Error:", err)
	}
}

func checkWallet() {
	resp := doReq("GET", baseURL+"/wallet?user_id=550e8400-e29b-41d4-a716-446655440000", nil, map[string]string{})
	fmt.Printf("\n💰 Wallet Balance:\n%s\n", string(resp))
}

func checkLedgerAPI() {
	resp := doReq("GET", baseURL+"/admin/ledger/transactions", nil, map[string]string{})
	var res map[string]any
	json.Unmarshal(resp, &res)
	items := res["items"].([]any)

	if len(items) > 0 {
		txID := items[0].(map[string]any)["id"].(string)
		detail := doReq("GET", baseURL+"/admin/ledger/transactions/"+txID, nil, map[string]string{})
		fmt.Printf("\n📖 Ledger Transaction Detail:\n%s\n", string(detail))
	}
}

func doReq(method, url string, body any, extraHeaders map[string]string) []byte {
	var buf bytes.Buffer
	if body != nil {
		json.NewEncoder(&buf).Encode(body)
	}
	req, _ := http.NewRequest(method, url, &buf)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		panic(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return data
}
