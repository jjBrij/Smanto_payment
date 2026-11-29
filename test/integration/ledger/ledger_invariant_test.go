//go:build integration

package ledger_test

import (
	"context"
	"fmt"
	"math/rand"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"payments/internal/domain/ledger"
	"payments/test/testhelpers"
)

func TestLedgerAlwaysBalances(t *testing.T) {
	ctx := context.Background()
	pool := testhelpers.NewPool(t)
	svc := testhelpers.NewLedgerService(pool)

	rng := rand.New(rand.NewSource(42))
	for i := 0; i < 200; i++ {
		amt := int64(rng.Intn(100000) + 1)
		_, err := svc.Post(ctx, ledger.PostRequest{
			IdempotencyKey: fmt.Sprintf("prop:%d", i),
			ReferenceType:  "test", ReferenceID: "x", Currency: "INR",
			Lines: []ledger.PostLine{
				{AccountCode: ledger.AcctCustomerWalletCash, AccountRef: "u1", Direction: ledger.Debit, AmountMinor: amt},
				{AccountCode: ledger.AcctPlatformCash, AccountRef: "", Direction: ledger.Credit, AmountMinor: amt},
			},
		})
		require.NoError(t, err)
	}

	rows, err := pool.Query(ctx, `
		SELECT transaction_id,
		       SUM(CASE direction WHEN 'debit' THEN amount_minor ELSE -amount_minor END) AS delta
		FROM ledger_entries GROUP BY transaction_id`)
	require.NoError(t, err)
	defer rows.Close()

	seen := 0
	for rows.Next() {
		var tid uuid.UUID
		var delta int64
		require.NoError(t, rows.Scan(&tid, &delta))
		require.Zero(t, delta, "tx %s unbalanced", tid)
		seen++
	}
	require.NoError(t, rows.Err())
	require.Equal(t, 200, seen)
}
