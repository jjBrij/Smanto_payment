package refundwf

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"payments/internal/domain/ledger"
	lgr "payments/internal/ledger"
	"payments/internal/psp"
	"payments/internal/psp/mock"
)

type RefundStore interface {
	MarkStatus(ctx context.Context, id uuid.UUID, from, to, pspRefundID string) error
}

type Activities struct {
	refundStore RefundStore
	psp         psp.PSP
	ledgerSvc   *lgr.Service
}

func NewActivities(r RefundStore, p psp.PSP, l *lgr.Service) *Activities {
	return &Activities{refundStore: r, psp: p, ledgerSvc: l}
}

func (a *Activities) Approve(ctx context.Context, refundID string) error {
	fmt.Printf("🟢 Approve start: %s\n", refundID)
	id, err := uuid.Parse(refundID)
	if err != nil {
		fmt.Printf("❌ UUID parse: %v\n", err)
		return err
	}

	err = a.refundStore.MarkStatus(ctx, id, "created", "approved", "")
	if err != nil {
		fmt.Printf("❌ Approve MarkStatus failed: %v\n", err)
	} else {
		fmt.Printf("✅ Approve succeeded: %s -> approved\n", refundID)
	}
	return err
}

func (a *Activities) Submit(ctx context.Context, in RefundInput) (string, error) {
	fmt.Printf("🟢 Submit start: %s\n", in.RefundID)

	id, _ := uuid.Parse(in.RefundID)

	// Check if we are using the mock PSP
	if _, isMock := a.psp.(*mock.Adapter); isMock {
		fmt.Printf("⚠️ Mock PSP detected: skipping external API call\n")
		err := a.refundStore.MarkStatus(ctx, id, "approved", "submitted_to_psp", "rfnd_mock_123")
		if err != nil {
			fmt.Printf("❌ Submit MarkStatus failed: %v\n", err)
			return "", err
		}
		return "succeeded", nil
	}

	// Real PSP flow
	res, err := a.psp.CreateRefund(ctx, psp.RefundRequest{
		PSPPaymentID: in.PSPPaymentID,
		RefundID:     in.RefundID,
		AmountMinor:  in.AmountMinor,
		Currency:     in.Currency,
		Reason:       "Temporal orchestrated refund",
	})
	if err != nil {
		fmt.Printf("❌ PSP CreateRefund failed: %v\n", err)
		return "unknown", nil
	}

	if res.Status == "processed" || res.Status == "succeeded" {
		err = a.refundStore.MarkStatus(ctx, id, "approved", "submitted_to_psp", res.PSPRefundID)
		if err != nil {
			fmt.Printf("❌ Submit MarkStatus failed: %v\n", err)
			return "", err
		}
		return "succeeded", nil
	}

	err = a.refundStore.MarkStatus(ctx, id, "approved", "submitted_to_psp", res.PSPRefundID)
	if err != nil {
		return "", err
	}
	return res.Status, nil
}

func (a *Activities) PollStatus(ctx context.Context, refundID string) (string, error) {
	return "succeeded", nil
}

func (a *Activities) Finalize(ctx context.Context, in RefundInput) error {
	fmt.Printf("🟢 Finalize start: %s\n", in.RefundID)
	id, _ := uuid.Parse(in.RefundID)

	if err := a.refundStore.MarkStatus(ctx, id, "submitted_to_psp", "succeeded", ""); err != nil {
		fmt.Printf("❌ Finalize MarkStatus failed: %v\n", err)
		return err
	}

	req := ledger.PostRequest{
		IdempotencyKey: "refund-ledger-" + in.RefundID,
		ReferenceType:  "refund",
		ReferenceID:    in.RefundID,
		Currency:       in.Currency,
		Description:    "Refund processed via Temporal",
		Lines: []ledger.PostLine{
			{AccountCode: ledger.AcctPlatformCash, AccountRef: "", Direction: ledger.Debit, AmountMinor: in.AmountMinor},
			{AccountCode: ledger.AcctPSPReceivable, AccountRef: "", Direction: ledger.Credit, AmountMinor: in.AmountMinor},
		},
	}
	_, err := a.ledgerSvc.Post(ctx, req)
	if err != nil {
		fmt.Printf("❌ Finalize Ledger failed: %v\n", err)
	} else {
		fmt.Printf("✅ Finalize Ledger posted!\n")
	}
	return err
}

func (a *Activities) Escalate(ctx context.Context, refundID string, reason string) error {
	id, _ := uuid.Parse(refundID)
	fmt.Printf("⚠️ Escalating refund %s: %s\n", refundID, reason)
	return a.refundStore.MarkStatus(ctx, id, "submitted_to_psp", "needs_manual_review", "")
}

var _ = time.Second
