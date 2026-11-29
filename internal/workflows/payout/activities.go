package payoutwf

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"payments/internal/domain/ledger"
	lgr "payments/internal/ledger"
	"payments/internal/psp"
)

// PayoutStore is an interface to avoid import cycles
type PayoutStore interface {
	UpdateStatus(ctx context.Context, id uuid.UUID, status string) error
}

type Activities struct {
	store     PayoutStore
	psp       psp.PSP
	ledgerSvc *lgr.Service
}

func NewActivities(s PayoutStore, p psp.PSP, l *lgr.Service) *Activities {
	return &Activities{store: s, psp: p, ledgerSvc: l}
}

func (a *Activities) Approve(ctx context.Context, payoutID string) error {
	fmt.Printf("🟢 Payout Approve: %s\n", payoutID)
	id, _ := uuid.Parse(payoutID)
	return a.store.UpdateStatus(ctx, id, "approved")
}

func (a *Activities) Submit(ctx context.Context, in PayoutInput) (string, error) {
	fmt.Printf("🟢 Payout Submit: %s\n", in.PayoutID)

	// Simulate calling the PSP's Payout API (e.g., Razorpay X)
	// In a real scenario, you would add a CreatePayout method to the psp.PSP interface
	fmt.Printf("⚠️ Mock Payout: Sending %d paise to %s via Bank Transfer\n", in.AmountMinor, in.PayeeID)
	time.Sleep(1 * time.Second) // Simulate network delay

	// We return "paid" to simulate a successful bank transfer
	return "paid", nil
}

func (a *Activities) Finalize(ctx context.Context, in PayoutInput) error {
	fmt.Printf("🟢 Payout Finalize: %s\n", in.PayoutID)
	id, _ := uuid.Parse(in.PayoutID)

	// 1. Mark DB as paid
	if err := a.store.UpdateStatus(ctx, id, "paid"); err != nil {
		return err
	}

	// 2. Move ledger from PAYOUT_CLEARING -> PSP_PAYABLE
	// (Meaning: The money has left our clearing account and is now a liability with the bank/PSP)
	_, err := a.ledgerSvc.Post(ctx, ledger.PostRequest{
		IdempotencyKey: "payout-finalize-" + in.PayoutID,
		ReferenceType:  "payout",
		ReferenceID:    in.PayoutID,
		Currency:       in.Currency,
		Description:    "Payout sent to bank",
		Lines: []ledger.PostLine{
			{AccountCode: ledger.AcctPayoutClearing, AccountRef: "", Direction: ledger.Debit, AmountMinor: in.AmountMinor},
			{AccountCode: ledger.AcctPSPPayable, AccountRef: "", Direction: ledger.Credit, AmountMinor: in.AmountMinor},
		},
	})
	if err != nil {
		fmt.Printf("❌ Finalize Ledger failed: %v\n", err)
	}
	return err
}

func (a *Activities) Hold(ctx context.Context, payoutID string) error {
	fmt.Printf("⚠️ Payout On Hold: %s\n", payoutID)
	id, _ := uuid.Parse(payoutID)
	return a.store.UpdateStatus(ctx, id, "on_hold")
}
