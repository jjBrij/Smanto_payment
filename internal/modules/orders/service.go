package orders

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"payments/internal/outbox"
)

type Order struct {
	ID          uuid.UUID `json:"id"`
	UserID      uuid.UUID `json:"user_id"`
	MerchantID  uuid.UUID `json:"merchant_id"`
	AmountMinor int64     `json:"amount_minor"`
	Currency    string    `json:"currency"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
}

type Service struct {
	pool   *pgxpool.Pool
	outbox *outbox.Writer
}

func New(pool *pgxpool.Pool, ob *outbox.Writer) *Service { return &Service{pool, ob} }

func (s *Service) Create(ctx context.Context, userID, merchantID uuid.UUID, amount int64, currency string) (*Order, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	o := Order{
		ID: uuid.New(), UserID: userID, MerchantID: merchantID,
		AmountMinor: amount, Currency: currency, Status: "created", CreatedAt: time.Now().UTC(),
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO orders (id, user_id, merchant_id, amount_minor, currency, status, created_at)
		VALUES ($1,$2,$3,$4,$5,$6, now())`,
		o.ID, o.UserID, o.MerchantID, o.AmountMinor, o.Currency, o.Status); err != nil {
		return nil, err
	}
	if err := s.outbox.Emit(ctx, tx, "order.created", map[string]any{
		"order_id": o.ID, "user_id": o.UserID, "amount_minor": o.AmountMinor,
	}); err != nil {
		return nil, err
	}
	return &o, tx.Commit(ctx)
}
