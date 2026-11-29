package earnings

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"payments/internal/domain/ledger"
	lgr "payments/internal/ledger"
	"payments/internal/outbox"
)

type Service struct {
	pool   *pgxpool.Pool
	ledger *lgr.Service
	outbox *outbox.Writer
}

func New(pool *pgxpool.Pool, l *lgr.Service, ob *outbox.Writer) *Service {
	return &Service{pool: pool, ledger: l, outbox: ob}
}

type RecordRequest struct {
	OrderID     uuid.UUID
	PayeeType   string // "seller" or "rider"
	PayeeID     string
	AmountMinor int64
	Currency    string
}

func (s *Service) Record(ctx context.Context, req RecordRequest) error {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	earningID := uuid.New()
	// 1. Insert the earning row
	_, err = tx.Exec(ctx, `
		INSERT INTO earnings (id, payee_type, payee_id, order_id, amount_minor, currency, created_at)
		VALUES ($1,$2,$3,$4,$5,$6, now())
		ON CONFLICT (payee_type, payee_id, order_id) DO NOTHING`,
		earningID, req.PayeeType, req.PayeeID, req.OrderID, req.AmountMinor, req.Currency)
	if err != nil {
		return fmt.Errorf("insert earning: %w", err)
	}

	// 2. Post to Ledger (Move from Platform Cash to Payable Account)
	payableAcct := ledger.AcctSellerPayable
	if req.PayeeType == "rider" {
		payableAcct = ledger.AcctRiderPayable
	}

	_, err = s.ledger.Post(ctx, ledger.PostRequest{
		IdempotencyKey: "earning-" + earningID.String(),
		ReferenceType:  "earning",
		ReferenceID:    earningID.String(),
		Currency:       req.Currency,
		Description:    fmt.Sprintf("%s earning for order %s", req.PayeeType, req.OrderID),
		Lines: []ledger.PostLine{
			{AccountCode: ledger.AcctPlatformCash, AccountRef: "", Direction: ledger.Debit, AmountMinor: req.AmountMinor},
			{AccountCode: payableAcct, AccountRef: req.PayeeID, Direction: ledger.Credit, AmountMinor: req.AmountMinor},
		},
	})
	if err != nil {
		return fmt.Errorf("post ledger: %w", err)
	}

	// 3. Emit Event
	if err := s.outbox.Emit(ctx, tx, req.PayeeType+"_earning.created", map[string]any{
		"earning_id": earningID, "order_id": req.OrderID, "amount_minor": req.AmountMinor,
	}); err != nil {
		return err
	}

	return tx.Commit(ctx)
}
