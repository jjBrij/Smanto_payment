package money

import "errors"

type Money struct {
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
}

var (
	ErrCurrencyMismatch = errors.New("currency mismatch")
	ErrNonPositive      = errors.New("amount must be positive")
)

func New(amount int64, currency string) (Money, error) {
	if amount <= 0 {
		return Money{}, ErrNonPositive
	}
	return Money{AmountMinor: amount, Currency: currency}, nil
}

func (m Money) Add(o Money) (Money, error) {
	if m.Currency != o.Currency {
		return Money{}, ErrCurrencyMismatch
	}
	return Money{AmountMinor: m.AmountMinor + o.AmountMinor, Currency: m.Currency}, nil
}

func (m Money) Sub(o Money) (Money, error) {
	if m.Currency != o.Currency {
		return Money{}, ErrCurrencyMismatch
	}
	if o.AmountMinor > m.AmountMinor {
		return Money{}, errors.New("insufficient amount")
	}
	return Money{AmountMinor: m.AmountMinor - o.AmountMinor, Currency: m.Currency}, nil
}

func (m Money) IsZero() bool { return m.AmountMinor == 0 }
