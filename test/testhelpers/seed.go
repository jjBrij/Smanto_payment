package testhelpers

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func SeedPayment(t *testing.T, pool *pgxpool.Pool, amount int64) uuid.UUID {
	t.Helper()
	ctx := context.Background()

	userID := uuid.New()
	merchantID := uuid.New()
	orderID := uuid.New()
	paymentID := uuid.New()

	_, err := pool.Exec(ctx, `INSERT INTO users (id, phone) VALUES ($1,$2)`, userID, "+9199999"+userID.String()[:6])
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO merchants (id, name) VALUES ($1,$2)`, merchantID, "m")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO orders (id, user_id, merchant_id, amount_minor, currency, status) VALUES ($1,$2,$3,$4,'INR','paid')`,
		orderID, userID, merchantID, amount)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO payment_intents (id, order_id, amount_minor, currency, status, psp_name, psp_ref, expires_at)
		VALUES ($1,$2,$3,'INR','captured','mock','psp_test', now()+interval '15 min')`,
		paymentID, orderID, amount)
	require.NoError(t, err)
	return paymentID
}
