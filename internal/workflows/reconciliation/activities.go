package reconwf

import (
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Activities struct {
	pool *pgxpool.Pool
}

func NewActivities(p *pgxpool.Pool) *Activities {
	return &Activities{pool: p}
}

func (a *Activities) IngestSettlement(ctx context.Context, filePath string) error {
	fmt.Printf("🟢 Ingesting settlement file: %s\n", filePath)

	f, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("open csv: %w", err)
	}
	defer f.Close()

	reader := csv.NewReader(f)
	records, err := reader.ReadAll()
	if err != nil {
		return fmt.Errorf("read csv: %w", err)
	}

	// Skip header row
	for i, row := range records {
		if i == 0 {
			continue
		}

		pspTxnID := row[0]
		amount, _ := strconv.ParseInt(row[2], 10, 64)

		// 1. Check if this transaction exists in our DB
		var intentID uuid.UUID
		err := a.pool.QueryRow(ctx, `
			SELECT payment_intent_id FROM psp_transactions WHERE psp_transaction_id=$1
		`, pspTxnID).Scan(&intentID)

		if err != nil {
			// 2. MISSING PAYMENT! The PSP says it captured money, but our DB doesn't have it.
			fmt.Printf("⚠️ Reconciliation Exception: Missing payment %s\n", pspTxnID)
			a.raiseException(ctx, "missing_payment", "psp_transaction", pspTxnID, amount)
		} else {
			// 3. (Optional) Check for amount mismatch
			var dbAmount int64
			a.pool.QueryRow(ctx, `SELECT amount_minor FROM psp_transactions WHERE psp_transaction_id=$1`, pspTxnID).Scan(&dbAmount)
			if dbAmount != amount {
				fmt.Printf("⚠️ Reconciliation Exception: Amount mismatch for %s (DB: %d, PSP: %d)\n", pspTxnID, dbAmount, amount)
				a.raiseException(ctx, "amount_mismatch", "psp_transaction", pspTxnID, amount-dbAmount)
			}
		}
	}

	fmt.Printf("✅ Ingest complete. Processed %d records.\n", len(records)-1)
	return nil
}

func (a *Activities) raiseException(ctx context.Context, category, refType, refID string, amount int64) error {
	_, err := a.pool.Exec(ctx, `
		INSERT INTO reconciliation_exceptions (id, category, reference_type, reference_id, details, status, created_at)
		VALUES ($1, $2, $3, $4, $5, 'open', now())
	`, uuid.New(), category, refType, refID, fmt.Sprintf(`{"amount":%d}`, amount))
	return err
}
