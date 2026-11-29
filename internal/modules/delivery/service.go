package delivery

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	earnMod "payments/internal/modules/earnings"
)

type Service struct {
	earningsSvc *earnMod.Service
}

func New(e *earnMod.Service) *Service {
	return &Service{earningsSvc: e}
}

// CompleteDelivery simulates the marketplace calculating and recording payouts for a delivered order.
func (s *Service) CompleteDelivery(ctx context.Context, orderID string, sellerID string, riderID string, grossAmount int64) error {
	// 1. Calculate Seller Payable (e.g., 90% of gross)
	commission := (grossAmount * 10) / 100
	sellerPayable := grossAmount - commission

	// 2. Calculate Rider Payable (flat 50 rupees = 5000 paise)
	riderPayable := int64(5000)

	// 3. Record Seller Earning
	err := s.earningsSvc.Record(ctx, earnMod.RecordRequest{
		OrderID:     uuid.MustParse(orderID),
		PayeeType:   "seller",
		PayeeID:     sellerID,
		AmountMinor: sellerPayable,
		Currency:    "INR",
	})
	if err != nil {
		return err
	}

	// 4. Record Rider Earning
	err = s.earningsSvc.Record(ctx, earnMod.RecordRequest{
		OrderID:     uuid.MustParse(orderID),
		PayeeType:   "rider",
		PayeeID:     riderID,
		AmountMinor: riderPayable,
		Currency:    "INR",
	})
	if err != nil {
		return err
	}

	fmt.Printf("✅ Delivery Completed. Seller owed %d, Rider owed %d\n", sellerPayable, riderPayable)
	return nil
}
