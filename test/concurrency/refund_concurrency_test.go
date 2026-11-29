//go:build integration

package concurrency_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"payments/internal/modules/refunds"
	"payments/internal/outbox"
	"payments/test/testhelpers"
)

func TestConcurrentDuplicateRefund(t *testing.T) {
	ctx := context.Background()
	pool := testhelpers.NewPool(t)
	svc := refunds.New(pool, outbox.NewWriter())
	paymentID := testhelpers.SeedPayment(t, pool, 10000)

	const N = 50
	var wg sync.WaitGroup
	errs := make(chan error, N)
	var succeeded int64

	for i := 0; i < N; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := svc.Create(ctx, refunds.CreateRequest{
				PaymentID: paymentID, AmountMinor: 5000,
				RequestKey: "same-key-for-all", Reason: "test",
			})
			if err != nil {
				errs <- err
				return
			}
			atomic.AddInt64(&succeeded, 1)
		}()
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Logf("caller error: %v", err)
	}
	var count int
	require.NoError(t, pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM refunds WHERE payment_id=$1`, paymentID).Scan(&count))
	require.Equal(t, 1, count, "exactly one refund row")
	require.EqualValues(t, N, atomic.LoadInt64(&succeeded))
}
