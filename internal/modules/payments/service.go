package payments

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"payments/internal/domain/ledger"
	lgr "payments/internal/ledger"
	"payments/internal/outbox"
	"payments/internal/psp"
)

type Intent struct {
	ID        uuid.UUID `json:"id"`
	OrderID   uuid.UUID `json:"order_id"`
	Amount    int64     `json:"amount_minor"`
	Currency  string    `json:"currency"`
	Status    string    `json:"status"`
	PSPName   string    `json:"psp_name"`
	PSPRef    string    `json:"psp_ref"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

type Service struct {
	pool   *pgxpool.Pool
	outbox *outbox.Writer
	router *psp.Router
	ledger *lgr.Service
}

// FIX 1: Added 'l *lgr.Service' to the parameters
func New(pool *pgxpool.Pool, ob *outbox.Writer, router *psp.Router, l *lgr.Service) *Service {
	return &Service{pool: pool, outbox: ob, router: router, ledger: l}
}

func (s *Service) CreateIntent(ctx context.Context, orderID uuid.UUID, amount int64, currency string) (*Intent, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	var existing Intent
	err = tx.QueryRow(ctx, `
		SELECT id, order_id, amount_minor, currency, status, COALESCE(psp_name,''), COALESCE(psp_ref,''), created_at, expires_at
		FROM payment_intents WHERE order_id=$1`, orderID).
		Scan(&existing.ID, &existing.OrderID, &existing.Amount, &existing.Currency,
			&existing.Status, &existing.PSPName, &existing.PSPRef,
			&existing.CreatedAt, &existing.ExpiresAt)
	if err == nil {
		return &existing, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	it := Intent{
		ID: uuid.New(), OrderID: orderID, Amount: amount, Currency: currency,
		Status: "created", CreatedAt: time.Now().UTC(), ExpiresAt: time.Now().Add(15 * time.Minute),
	}

	// 1. Call Razorpay to create the order (order_xxx)
	adapter, err := s.router.Route(ctx, psp.MethodCard)
	if err == nil {
		res, err := adapter.CreatePayment(ctx, psp.CreatePaymentRequest{
			PaymentIntentID: it.ID.String(),
			AmountMinor:     amount,
			Currency:        currency,
			CustomerRef:     "user_123",
			Method:          psp.MethodCard,
		})
		if err == nil {
			it.PSPName = adapter.Name()
			it.PSPRef = res.PSPPaymentID // This is the "order_xxx"
		} else {
			fmt.Printf("⚠️ PSP create failed: %v\n", err)
		}
	}

	// 2. Save to DB with the PSP reference
	if _, err := tx.Exec(ctx, `
		INSERT INTO payment_intents (id, order_id, amount_minor, currency, status, psp_name, psp_ref, created_at, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7, now(), $8)`,
		it.ID, it.OrderID, it.Amount, it.Currency, it.Status, it.PSPName, it.PSPRef, it.ExpiresAt); err != nil {
		return nil, err
	}
	if err := s.outbox.Emit(ctx, tx, "payment.intent_created", map[string]any{
		"payment_intent_id": it.ID, "order_id": it.OrderID, "amount_minor": it.Amount,
	}); err != nil {
		return nil, err
	}
	return &it, tx.Commit(ctx)
}

func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Intent, error) {
	var it Intent
	err := s.pool.QueryRow(ctx, `
		SELECT id, order_id, amount_minor, currency, status, COALESCE(psp_name,''), COALESCE(psp_ref,''), created_at, expires_at
		FROM payment_intents WHERE id=$1`, id).
		Scan(&it.ID, &it.OrderID, &it.Amount, &it.Currency, &it.Status,
			&it.PSPName, &it.PSPRef, &it.CreatedAt, &it.ExpiresAt)
	if err != nil {
		return nil, fmt.Errorf("payments.Get: %w", err)
	}
	return &it, nil
}

func (s *Service) ApplyPSPEvent(ctx context.Context, pspName, pspTxnID, intentID, newStatus string, amount int64) error {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	res, err := tx.Exec(ctx, `
		INSERT INTO psp_transactions (id, psp_name, psp_transaction_id, payment_intent_id, status, amount_minor, created_at)
		VALUES ($1,$2,$3,$4,$5,$6, now())
		ON CONFLICT (psp_transaction_id) DO NOTHING`,
		uuid.New(), pspName, pspTxnID, intentID, newStatus, amount)
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 {
		return tx.Commit(ctx)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE payment_intents SET status=$1 WHERE id=$2 AND status <> $1`,
		newStatus, intentID); err != nil {
		return err
	}

	if err := s.outbox.Emit(ctx, tx, "payment."+newStatus, map[string]any{
		"payment_intent_id": intentID, "psp_transaction_id": pspTxnID, "status": newStatus,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// PostLedgerCapture posts the double-entry to the ledger for a captured payment.
func (s *Service) PostLedgerCapture(ctx context.Context, intentID, pspTxnID string, amount int64) error {
	// FIX 2: Ignore the Transaction return value, only return the error
	_, err := s.ledger.Post(ctx, ledger.PostRequest{
		IdempotencyKey: "capture-" + pspTxnID,
		ReferenceType:  "payment_capture",
		ReferenceID:    intentID,
		Currency:       "INR",
		Description:    "Payment captured from Razorpay",
		Lines: []ledger.PostLine{
			{AccountCode: ledger.AcctPSPReceivable, AccountRef: "", Direction: ledger.Debit, AmountMinor: amount},
			{AccountCode: ledger.AcctPlatformCash, AccountRef: "", Direction: ledger.Credit, AmountMinor: amount},
		},
	})
	return err
}
