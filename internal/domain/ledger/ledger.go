package ledger

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

type EntryDirection string

const (
	Debit  EntryDirection = "debit"
	Credit EntryDirection = "credit"
)

type AccountCode string

const (
	AcctCustomerWalletCash       AccountCode = "CUSTOMER_WALLET_CASH"
	AcctCustomerWalletPromo      AccountCode = "CUSTOMER_WALLET_PROMO"
	AcctCustomerWalletLocked     AccountCode = "CUSTOMER_WALLET_LOCKED"
	AcctCustomerWalletRefundPend AccountCode = "CUSTOMER_WALLET_REFUND_PENDING"
	AcctPlatformCash             AccountCode = "PLATFORM_CASH"
	AcctPlatformCommission       AccountCode = "PLATFORM_COMMISSION"
	AcctPlatformTaxPayable       AccountCode = "PLATFORM_TAX_PAYABLE"
	AcctSellerPayable            AccountCode = "SELLER_PAYABLE"
	AcctRiderPayable             AccountCode = "RIDER_PAYABLE"
	AcctPSPReceivable            AccountCode = "PSP_RECEIVABLE"
	AcctPSPPayable               AccountCode = "PSP_PAYABLE"
	AcctRefundClearing           AccountCode = "REFUND_CLEARING"
	AcctPayoutClearing           AccountCode = "PAYOUT_CLEARING"
	AcctSuspense                 AccountCode = "SUSPENSE"
)

type Transaction struct {
	ID             uuid.UUID `json:"id"`
	IdempotencyKey string    `json:"idempotency_key"`
	ReferenceType  string    `json:"reference_type"`
	ReferenceID    string    `json:"reference_id"`
	Currency       string    `json:"currency"`
	Description    string    `json:"description"`
	CreatedAt      time.Time `json:"created_at"`
}

type PostRequest struct {
	IdempotencyKey string
	ReferenceType  string
	ReferenceID    string
	Currency       string
	Description    string
	Lines          []PostLine
}

type PostLine struct {
	AccountCode AccountCode
	AccountRef  string
	Direction   EntryDirection
	AmountMinor int64
}

var (
	ErrNonPositiveAmount     = errors.New("ledger: non-positive amount")
	ErrInvalidDirection      = errors.New("ledger: invalid direction")
	ErrUnbalanced            = errors.New("ledger: unbalanced transaction")
	ErrMissingIdempotencyKey = errors.New("ledger: missing idempotency key")
)

func (r PostRequest) Validate() error {
	var d, c int64
	for _, l := range r.Lines {
		if l.AmountMinor <= 0 {
			return ErrNonPositiveAmount
		}
		switch l.Direction {
		case Debit:
			d += l.AmountMinor
		case Credit:
			c += l.AmountMinor
		default:
			return ErrInvalidDirection
		}
	}
	if d == 0 || d != c {
		return ErrUnbalanced
	}
	if r.IdempotencyKey == "" {
		return ErrMissingIdempotencyKey
	}
	return nil
}
