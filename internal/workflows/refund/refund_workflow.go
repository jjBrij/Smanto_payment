package refundwf

import (
	"time"

	"go.temporal.io/sdk/workflow"

	"payments/internal/workflows/shared"
)

type RefundInput struct {
	RefundID     string
	PSPPaymentID string
	PSPName      string
	AmountMinor  int64
	Currency     string
}

func RefundWorkflow(ctx workflow.Context, in RefundInput) error {
	ao := workflow.ActivityOptions{
		ScheduleToCloseTimeout: 30 * time.Second,
		StartToCloseTimeout:    10 * time.Second,
		RetryPolicy:            shared.DefaultRetry,
	}
	ctx = workflow.WithActivityOptions(ctx, ao)

	// 1. Approve
	if err := workflow.ExecuteActivity(ctx, "refund.Approve", in.RefundID).Get(ctx, nil); err != nil {
		return err
	}

	// 2. Submit to PSP
	var pspStatus string
	if err := workflow.ExecuteActivity(ctx, "refund.Submit", in).Get(ctx, &pspStatus); err != nil {
		return err
	}

	// 3. Poll if not already done
	if pspStatus != "succeeded" {
		for i := 0; i < 5; i++ {
			workflow.Sleep(ctx, 2*time.Second)
			if err := workflow.ExecuteActivity(ctx, "refund.PollStatus", in.RefundID).Get(ctx, &pspStatus); err != nil {
				return err
			}
			if pspStatus == "succeeded" || pspStatus == "failed" {
				break
			}
		}
	}

	// 4. Finalize (post ledger)
	if pspStatus == "succeeded" {
		return workflow.ExecuteActivity(ctx, "refund.Finalize", in).Get(ctx, nil)
	}

	// 5. Escalate if unknown or failed
	return workflow.ExecuteActivity(ctx, "refund.Escalate", in.RefundID, "PSP failed or timed out").Get(ctx, nil)
}
