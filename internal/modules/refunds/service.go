package refunds

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/sdk/client"

	"payments/internal/outbox"
	refundwf "payments/internal/workflows/refund"
)

type Refund struct {
	ID          uuid.UUID `json:"id"`
	PaymentID   uuid.UUID `json:"payment_id"`
	AmountMinor int64     `json:"amount_minor"`
	Currency    string    `json:"currency"`
	Status      string    `json:"status"`
	PSPName     string    `json:"psp_name"`
	PSPRefundID string    `json:"psp_refund_id"`
	RequestKey  string    `json:"request_key"`
	Reason      string    `json:"reason"`
	CreatedAt   time.Time `json:"created_at"`
}

type Service struct {
	pool     *pgxpool.Pool
	outbox   *outbox.Writer
	temporal client.Client
}

func New(pool *pgxpool.Pool, ob *outbox.Writer, tc client.Client) *Service {
	return &Service{pool: pool, outbox: ob, temporal: tc}
}

type CreateRequest struct {
	PaymentID   uuid.UUID
	AmountMinor int64
	RequestKey  string
	Reason      string
}

func (s *Service) Create(ctx context.Context, req CreateRequest) (*Refund, error) {
	if req.AmountMinor <= 0 || req.RequestKey == "" {
		return nil, errors.New("refunds: invalid request")
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	var r Refund
	err = tx.QueryRow(ctx, `
		SELECT id, payment_id, amount_minor, currency, status, COALESCE(psp_name,''), COALESCE(psp_refund_id,''), request_key, COALESCE(reason,''), created_at
		FROM refunds WHERE request_key=$1 FOR UPDATE`, req.RequestKey).
		Scan(&r.ID, &r.PaymentID, &r.AmountMinor, &r.Currency, &r.Status,
			&r.PSPName, &r.PSPRefundID, &r.RequestKey, &r.Reason, &r.CreatedAt)
	if err == nil {
		return &r, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	var paid, already int64
	var currency, pspName, pspTxnID string
	err = tx.QueryRow(ctx, `
		SELECT pi.amount_minor, pi.currency, COALESCE(pi.psp_name,''), COALESCE(pi.psp_ref,''),
		       COALESCE((SELECT SUM(r2.amount_minor) FROM refunds r2
		                 WHERE r2.payment_id=pi.id
		                   AND r2.status IN ('created','approved','submitted_to_psp','processing','succeeded')),0)
		FROM payment_intents pi WHERE pi.id=$1 FOR UPDATE`, req.PaymentID).
		Scan(&paid, &currency, &pspName, &pspTxnID, &already)
	if err != nil {
		return nil, fmt.Errorf("refunds: load payment: %w", err)
	}
	if already+req.AmountMinor > paid {
		return nil, errors.New("refunds: exceeds payment amount")
	}

	r = Refund{
		ID: uuid.New(), PaymentID: req.PaymentID, AmountMinor: req.AmountMinor,
		Currency: currency, Status: "created", PSPName: pspName, RequestKey: req.RequestKey,
		Reason: req.Reason, CreatedAt: time.Now().UTC(),
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO refunds (id, payment_id, amount_minor, currency, status, psp_name, request_key, reason, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8, now())`,
		r.ID, r.PaymentID, r.AmountMinor, r.Currency, r.Status, r.PSPName, r.RequestKey, r.Reason); err != nil {
		return nil, err
	}
	if err := s.outbox.Emit(ctx, tx, "refund.created", map[string]any{
		"refund_id": r.ID, "payment_id": r.PaymentID, "amount_minor": r.AmountMinor,
	}); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	if s.temporal != nil {
		run, err := s.temporal.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
			ID:        "refund-" + r.ID.String(),
			TaskQueue: "payments",
		}, "RefundWorkflow", refundwf.RefundInput{
			RefundID:     r.ID.String(),
			PSPPaymentID: pspTxnID,
			PSPName:      pspName,
			AmountMinor:  r.AmountMinor,
			Currency:     r.Currency,
		})
		if err != nil {
			fmt.Printf("⚠️ Failed to start Temporal workflow: %v\n", err)
		} else {
			fmt.Printf("✅ Temporal workflow started: %s\n", run.GetRunID())
		}
	}

	return &r, nil
}

var validRefundTransitions = map[string][]string{
	"created":          {"approved", "needs_manual_review"},
	"approved":         {"submitted_to_psp"},
	"submitted_to_psp": {"processing", "retrying", "failed", "succeeded", "needs_manual_review"},
	"processing":       {"succeeded", "failed", "retrying"},
	"retrying":         {"submitted_to_psp", "succeeded", "failed"},
	"failed":           {"retrying", "needs_manual_review"},
}

func (s *Service) MarkStatus(ctx context.Context, id uuid.UUID, from, to, pspRefundID string) error {
	fmt.Printf("🔍 MarkStatus id=%s from=%s to=%s\n", id, from, to)

	allowed := false
	for _, t := range validRefundTransitions[from] {
		if t == to {
			allowed = true
			break
		}
	}
	if !allowed {
		fmt.Printf("❌ invalid transition %s -> %s\n", from, to)
		return fmt.Errorf("refunds: invalid transition %s -> %s", from, to)
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		fmt.Printf("❌ begin tx: %v\n", err)
		return err
	}
	defer tx.Rollback(ctx)

	res, err := tx.Exec(ctx,
		`UPDATE refunds SET status=$1, psp_refund_id=COALESCE(NULLIF($2,''), psp_refund_id)
		 WHERE id=$3 AND status=$4`,
		to, pspRefundID, id, from)
	if err != nil {
		fmt.Printf("❌ update exec: %v\n", err)
		return err
	}
	fmt.Printf("✅ update: rows affected=%d\n", res.RowsAffected())
	if res.RowsAffected() == 0 {
		fmt.Printf("❌ no rows matched: id=%s status=%s (concurrent change?)\n", id, from)
		return errors.New("refunds: concurrent state change")
	}

	if err := s.outbox.Emit(ctx, tx, "refund."+to, map[string]any{"refund_id": id}); err != nil {
		fmt.Printf("❌ outbox emit: %v\n", err)
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		fmt.Printf("❌ commit: %v\n", err)
		return err
	}
	fmt.Printf("✅ MarkStatus committed: %s -> %s\n", from, to)
	return nil
}
