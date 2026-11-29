package wallet

import (
	"context"

	dom "payments/internal/domain/ledger" // <--- ALIASED HERE
	"payments/internal/ledger"            // <--- Engine

	"github.com/jackc/pgx/v5/pgxpool"
)

type Service struct {
	pool   *pgxpool.Pool
	ledger *ledger.Service
}

func New(pool *pgxpool.Pool, l *ledger.Service) *Service {
	return &Service{pool: pool, ledger: l}
}

type Balance struct {
	UserID      string `json:"user_id"`
	CashMinor   int64  `json:"cash_minor"`
	PromoMinor  int64  `json:"promo_minor"`
	LockedMinor int64  `json:"locked_minor"`
	Currency    string `json:"currency"`
}

func (s *Service) Balance(ctx context.Context, userID string) (Balance, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT account_code, currency,
		       COALESCE(SUM(CASE WHEN direction='credit' THEN amount_minor ELSE -amount_minor END),0)
		FROM ledger_entries
		WHERE account_ref=$1 AND account_code LIKE 'CUSTOMER_WALLET_%'
		GROUP BY account_code, currency`, userID)
	if err != nil {
		return Balance{}, err
	}
	defer rows.Close()

	b := Balance{UserID: userID, Currency: "INR"}
	for rows.Next() {
		var code, cur string
		var bal int64
		if err := rows.Scan(&code, &cur, &bal); err != nil {
			return Balance{}, err
		}
		switch dom.AccountCode(code) { // <--- USING ALIASED DOMAIN
		case dom.AcctCustomerWalletCash:
			b.CashMinor = bal
		case dom.AcctCustomerWalletPromo:
			b.PromoMinor = bal
		case dom.AcctCustomerWalletLocked:
			b.LockedMinor = bal
		}
	}
	return b, rows.Err()
}
