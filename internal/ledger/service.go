package ledger

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	dom "payments/internal/domain/ledger"
	"payments/internal/outbox"
)

type Service struct {
	pool   *pgxpool.Pool
	outbox *outbox.Writer
}

func New(pool *pgxpool.Pool, ob *outbox.Writer) *Service {
	return &Service{pool: pool, outbox: ob}
}

// Post opens its own transaction. Use for standalone flows.
func (s *Service) Post(ctx context.Context, req dom.PostRequest) (*dom.Transaction, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	t, err := s.PostTx(ctx, tx, req)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return t, nil
}

// PostTx runs inside the caller's transaction.
func (s *Service) PostTx(ctx context.Context, tx pgx.Tx, req dom.PostRequest) (*dom.Transaction, error) {
	if err := req.Validate(); err != nil {
		return nil, fmt.Errorf("ledger: validate: %w", err)
	}

	var existingID uuid.UUID
	err := tx.QueryRow(ctx,
		`SELECT id FROM ledger_transactions WHERE idempotency_key=$1`,
		req.IdempotencyKey).Scan(&existingID)
	if err == nil {
		return s.loadTx(ctx, tx, existingID)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	txID := uuid.New()
	if _, err := tx.Exec(ctx, `
		INSERT INTO ledger_transactions
		  (id, idempotency_key, reference_type, reference_id, currency, description, created_at)
		VALUES ($1,$2,$3,$4,$5,$6, now())`,
		txID, req.IdempotencyKey, req.ReferenceType, req.ReferenceID,
		req.Currency, req.Description); err != nil {
		return nil, fmt.Errorf("ledger: insert tx: %w", err)
	}

	for _, l := range req.Lines {
		if _, err := tx.Exec(ctx, `
			INSERT INTO ledger_entries
			  (transaction_id, account_code, account_ref, direction, amount_minor, currency, created_at)
			VALUES ($1,$2,$3,$4,$5,$6, now())`,
			txID, l.AccountCode, l.AccountRef, l.Direction, l.AmountMinor, req.Currency,
		); err != nil {
			return nil, fmt.Errorf("ledger: insert entry: %w", err)
		}
	}

	if err := s.outbox.Emit(ctx, tx, "ledger.transaction_posted", map[string]any{
		"transaction_id": txID.String(),
		"reference_type": req.ReferenceType,
		"reference_id":   req.ReferenceID,
		"currency":       req.Currency,
	}); err != nil {
		return nil, err
	}

	return &dom.Transaction{
		ID: txID, IdempotencyKey: req.IdempotencyKey,
		ReferenceType: req.ReferenceType, ReferenceID: req.ReferenceID,
		Currency: req.Currency, Description: req.Description,
	}, nil
}

func (s *Service) loadTx(ctx context.Context, q pgx.Tx, id uuid.UUID) (*dom.Transaction, error) {
	var t dom.Transaction
	if err := q.QueryRow(ctx, `
		SELECT id, idempotency_key, reference_type, reference_id, currency, description, created_at
		FROM ledger_transactions WHERE id=$1`, id).
		Scan(&t.ID, &t.IdempotencyKey, &t.ReferenceType, &t.ReferenceID,
			&t.Currency, &t.Description, &t.CreatedAt); err != nil {
		return nil, err
	}
	return &t, nil
}
