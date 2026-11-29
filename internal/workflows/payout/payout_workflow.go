package payoutwf

import (
	"time"

	"go.temporal.io/sdk/workflow"

	"payments/internal/workflows/shared"
)

type PayoutInput struct {
	PayoutID    string
	AmountMinor int64
	Currency    string
	PayeeID     string
	PayeeType   string
}

func PayoutWorkflow(ctx workflow.Context, in PayoutInput) error {
	ao := workflow.ActivityOptions{
		ScheduleToCloseTimeout: 60 * time.Second,
		StartToCloseTimeout:    20 * time.Second,
		RetryPolicy:            shared.DefaultRetry,
	}
	ctx = workflow.WithActivityOptions(ctx, ao)

	// 1. Approve
	if err := workflow.ExecuteActivity(ctx, "payout.Approve", in.PayoutID).Get(ctx, nil); err != nil {
		return err
	}

	// 2. Submit
	var status string
	if err := workflow.ExecuteActivity(ctx, "payout.Submit", in).Get(ctx, &status); err != nil {
		return err
	}

	// 3. Finalize or Hold
	if status == "paid" {
		return workflow.ExecuteActivity(ctx, "payout.Finalize", in).Get(ctx, nil)
	}

	return workflow.ExecuteActivity(ctx, "payout.Hold", in.PayoutID).Get(ctx, nil)
}
