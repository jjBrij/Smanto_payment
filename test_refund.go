package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

func main() {
	paymentID := "f5a72c4a-b36a-42fd-be4e-5dec9182051f"                                                                                                                                                                             // <-- Replace this
	token := "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiI1NTBlODQwMC1lMjliLTQxZDQtYTcxNi00NDY2NTU0NDAwMDAiLCJyb2xlIjoiY3VzdG9tZXIiLCJleHAiOjE3OTU5MzM1NjEsImlhdCI6MTc5NTg0NzE2MX0.xqQQ5SbvnLC2T6l9HxHWS6JGVjevXfpyqCv00Kk-7GQ" // <-- Replace this

	reqBody := map[string]any{
		"payment_id":   paymentID,
		"amount_minor": 5000,
		"request_key":  fmt.Sprintf("refund-%d", time.Now().Unix()),
		"reason":       "Customer changed mind",
	}
	buf, _ := json.Marshal(reqBody)
	req, _ := http.NewRequest("POST", "http://localhost:8080/v1/refunds", bytes.NewBuffer(buf))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Idempotency-Key", fmt.Sprintf("refund-%d", time.Now().Unix()))

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		panic(err)
	}
	defer resp.Body.Close()

	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	fmt.Printf("Response: %v\n", out)
}
