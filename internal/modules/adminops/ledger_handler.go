package adminops

import (
	"payments/internal/httpx"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

type LedgerHandler struct{ pool *pgxpool.Pool }

func NewLedgerHandler(pool *pgxpool.Pool) *LedgerHandler { return &LedgerHandler{pool} }

func (h *LedgerHandler) ListTransactions(c *gin.Context) {
	rows, err := h.pool.Query(c.Request.Context(), `
		SELECT id, idempotency_key, reference_type, reference_id, currency, created_at 
		FROM ledger_transactions ORDER BY created_at DESC LIMIT 50`)
	if err != nil {
		httpx.FailFrom(c, err)
		return
	}
	defer rows.Close()

	var txs []map[string]any
	for rows.Next() {
		var id, idem, refType, refID, cur string
		var createdAt any
		if err := rows.Scan(&id, &idem, &refType, &refID, &cur, &createdAt); err != nil {
			continue
		}
		txs = append(txs, map[string]any{
			"id": id, "idempotency_key": idem, "reference_type": refType,
			"reference_id": refID, "currency": cur, "created_at": createdAt,
		})
	}
	httpx.OK(c, gin.H{"items": txs})
}

func (h *LedgerHandler) GetEntries(c *gin.Context) {
	txID := c.Param("tx_id")
	rows, err := h.pool.Query(c.Request.Context(), `
		SELECT account_code, account_ref, direction, amount_minor 
		FROM ledger_entries WHERE transaction_id=$1`, txID)
	if err != nil {
		httpx.FailFrom(c, err)
		return
	}
	defer rows.Close()

	var entries []map[string]any
	for rows.Next() {
		var accCode, accRef, dir string
		var amount int64
		if err := rows.Scan(&accCode, &accRef, &dir, &amount); err != nil {
			continue
		}
		entries = append(entries, map[string]any{
			"account_code": accCode, "account_ref": accRef,
			"direction": dir, "amount_minor": amount,
		})
	}
	httpx.OK(c, gin.H{"transaction_id": txID, "entries": entries})
}
