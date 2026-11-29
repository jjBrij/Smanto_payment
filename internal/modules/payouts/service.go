package payouts

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/sdk/client"

	payoutwf "payments/internal/workflows/payout"

	"payments/internal/domain/ledger"
	lgr "payments/internal/ledger"
	"payments/internal/outbox"
)

type Payout struct {
	ID          uuid.UUID `json:"id"`
	BatchID     uuid.UUID `json:"batch_id"`
	SellerID    string    `json:"seller_id"`
	RiderID     string    `json:"rider_id"`
	AmountMinor int64     `json:"amount_minor"`
	Currency    string    `json:"currency"`
	Status      string    `json:"status"`
	Attempts    int       `json:"attempts"`
	UTR         string    `json:"utr"`
	CreatedAt   time.Time `json:"created_at"`
}

type Service struct {
	pool     *pgxpool.Pool
	ledger   *lgr.Service
	outbox   *outbox.Writer
	temporal client.Client
}

func New(pool *pgxpool.Pool, l *lgr.Service, ob *outbox.Writer, tc client.Client) *Service {
	return &Service{pool, l, ob, tc}
}

// CreateBatch is idempotent on batchKey. `payout_items.earning_id` unique constraint is the final defense against double-pay.
func (s *Service) CreateBatch(ctx context.Context, batchKey string, cutoff time.Time) (uuid.UUID, error) {
	fmt.Printf("🟢 CreateBatch start: key=%s\n", batchKey)

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		fmt.Printf("❌ begin tx: %v\n", err)
		return uuid.Nil, fmt.Errorf("payouts: begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	var existing uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT id FROM payout_batches WHERE batch_key=$1`, batchKey).Scan(&existing); err == nil {
		fmt.Printf("♻️ existing batch found: %s\n", existing)
		return existing, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		fmt.Printf("❌ check batch key: %v\n", err)
		return uuid.Nil, fmt.Errorf("payouts: check batch key: %w", err)
	}

	batchID := uuid.New()
	if _, err := tx.Exec(ctx,
		`INSERT INTO payout_batches (id, batch_key, cutoff_at, created_at) VALUES ($1,$2,$3, now())`,
		batchID, batchKey, cutoff); err != nil {
		fmt.Printf("❌ insert batch: %v\n", err)
		return uuid.Nil, fmt.Errorf("payouts: insert batch: %w", err)
	}
	fmt.Printf("✅ batch inserted: %s\n", batchID)

	rows, err := tx.Query(ctx, `
		SELECT e.id, e.payee_type, e.payee_id, e.amount_minor, e.currency
		FROM earnings e
		WHERE e.created_at <= $1
		  AND NOT EXISTS (SELECT 1 FROM payout_items pi WHERE pi.earning_id = e.id)
		ORDER BY e.created_at
		FOR UPDATE SKIP LOCKED`, cutoff)
	if err != nil {
		fmt.Printf("❌ select earnings: %v\n", err)
		return uuid.Nil, fmt.Errorf("payouts: select earnings: %w", err)
	}
	type earning struct {
		ID       uuid.UUID
		PayeeTyp string
		PayeeID  string
		Amount   int64
		Currency string
	}
	var earnings []earning
	for rows.Next() {
		var e earning
		if err := rows.Scan(&e.ID, &e.PayeeTyp, &e.PayeeID, &e.Amount, &e.Currency); err != nil {
			rows.Close()
			fmt.Printf("❌ scan earning: %v\n", err)
			return uuid.Nil, fmt.Errorf("payouts: scan earning: %w", err)
		}
		earnings = append(earnings, e)
	}

	if err := rows.Err(); err != nil {
		rows.Close()
		fmt.Printf("❌ rows err: %v\n", err)
		return uuid.Nil, fmt.Errorf("payouts: rows err: %w", err)
	}
	rows.Close()
	fmt.Printf("✅ found %d unpaid earnings\n", len(earnings))

	type group struct {
		payeeType  string
		payeeID    string
		total      int64
		currency   string
		earningIDs []uuid.UUID
	}
	groups := map[string]*group{}
	for _, e := range earnings {
		k := e.PayeeTyp + ":" + e.PayeeID
		g, ok := groups[k]
		if !ok {
			g = &group{payeeType: e.PayeeTyp, payeeID: e.PayeeID, currency: e.Currency}
			groups[k] = g
		}
		g.total += e.Amount
		g.earningIDs = append(g.earningIDs, e.ID)
	}

	for _, g := range groups {
		payoutID := uuid.New()

		var sellerArg, riderArg any
		if g.payeeType == "seller" {
			sellerArg = g.payeeID
		} else {
			riderArg = g.payeeID
		}

		fmt.Printf("🟢 inserting payout: id=%s seller=%v rider=%v amount=%d\n", payoutID, sellerArg, riderArg, g.total)
		if _, err := tx.Exec(ctx,
			`INSERT INTO payouts (id, batch_id, seller_id, rider_id, amount_minor, currency, status, created_at)
			 VALUES ($1,$2,$3,$4,$5,$6,'created', now())`,
			payoutID, batchID, sellerArg, riderArg, g.total, g.currency,
		); err != nil {
			fmt.Printf("❌ insert payout: %v\n", err)
			return uuid.Nil, fmt.Errorf("payouts: insert payout: %w", err)
		}

		for _, eid := range g.earningIDs {
			if _, err := tx.Exec(ctx,
				`INSERT INTO payout_items (id, payout_id, earning_id) VALUES ($1,$2,$3)`,
				uuid.New(), payoutID, eid,
			); err != nil {
				fmt.Printf("❌ insert payout item: %v\n", err)
				return uuid.Nil, fmt.Errorf("payouts: insert payout item: %w", err)
			}
		}

		fmt.Printf("🟢 posting ledger for payout %s\n", payoutID)
		if _, err := s.ledger.PostTx(ctx, tx, ledger.PostRequest{
			IdempotencyKey: "payout-clearing:" + payoutID.String(),
			ReferenceType:  "payout",
			ReferenceID:    payoutID.String(),
			Currency:       g.currency,
			Description:    "payout_clearing",
			Lines: []ledger.PostLine{
				{AccountCode: sellerOrRider(g.payeeType), AccountRef: g.payeeID, Direction: ledger.Debit, AmountMinor: g.total},
				{AccountCode: ledger.AcctPayoutClearing, AccountRef: "", Direction: ledger.Credit, AmountMinor: g.total},
			},
		}); err != nil {
			fmt.Printf("❌ ledger post: %v\n", err)
			return uuid.Nil, fmt.Errorf("payouts: ledger post: %w", err)
		}

		// Trigger Temporal workflow for this payout
		if s.temporal != nil {
			_, err = s.temporal.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
				ID:        "payout-" + payoutID.String(),
				TaskQueue: "payments",
			}, "PayoutWorkflow", payoutwf.PayoutInput{
				PayoutID:    payoutID.String(),
				AmountMinor: g.total,
				Currency:    g.currency,
				PayeeID:     g.payeeID,
				PayeeType:   g.payeeType,
			})
			if err != nil {
				fmt.Printf("⚠️ Failed to start payout workflow: %v\n", err)
			}
		}
	}

	if err := s.outbox.Emit(ctx, tx, "payout.batch_created", map[string]any{"batch_id": batchID}); err != nil {
		fmt.Printf("❌ outbox emit: %v\n", err)
		return uuid.Nil, fmt.Errorf("payouts: outbox emit: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		fmt.Printf("❌ commit: %v\n", err)
		return uuid.Nil, fmt.Errorf("payouts: commit: %w", err)
	}
	fmt.Printf("✅ batch committed: %s\n", batchID)
	return batchID, nil
}

func sellerOrRider(t string) ledger.AccountCode {
	if t == "seller" {
		return ledger.AcctSellerPayable
	}
	return ledger.AcctRiderPayable
}

// UpdateStatus is called by the Temporal activities to update the DB
func (s *Service) UpdateStatus(ctx context.Context, id uuid.UUID, status string) error {
	_, err := s.pool.Exec(ctx, `UPDATE payouts SET status=$1 WHERE id=$2`, status, id)
	return err
}
