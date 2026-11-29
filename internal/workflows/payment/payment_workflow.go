package paymentwf

import (
	"time"

	"go.temporal.io/sdk/workflow"

	"payments/internal/workflows/shared"
)

type PaymentInput struct {
	PaymentIntentID string
	AmountMinor     int64
	Currency        string
	PSPName         string
}

func PaymentWorkflow(ctx workflow.Context, in PaymentInput) error {
	ao := workflow.ActivityOptions{
		ScheduleToCloseTimeout: 30 * time.Second,
		StartToCloseTimeout:    10 * time.Second,
		RetryPolicy:            shared.DefaultRetry,
	}
	ctx = workflow.WithActivityOptions(ctx, ao)

	var pspID string
	if err := workflow.ExecuteActivity(ctx, "psp.CreatePayment", in).Get(ctx, &pspID); err != nil {
		return err
	}

	// (Deleted 'var sig' here)

	sigCh := workflow.GetSignalChannel(ctx, "psp_event")
	pollTimer := workflow.NewTimer(ctx, 10*time.Second)
	for i := 0; i < 30; i++ {
		var status string
		sel := workflow.NewSelector(ctx)
		sel.AddReceive(sigCh, func(c workflow.ReceiveChannel, _ bool) {
			var s struct{ Status string }
			c.Receive(ctx, &s)
			status = s.Status
		})
		sel.AddFuture(pollTimer, func(f workflow.Future) {
			_ = workflow.ExecuteActivity(ctx, "psp.PollStatus", pspID).Get(ctx, &status)
		})
		sel.Select(ctx)

		switch status {
		case "captured", "authorized":
			return workflow.ExecuteActivity(ctx, "psp.FinalizeSuccess", in.PaymentIntentID).Get(ctx, nil)
		case "failed":
			return workflow.ExecuteActivity(ctx, "psp.FinalizeFailure", in.PaymentIntentID).Get(ctx, nil)
		}
		pollTimer = workflow.NewTimer(ctx, 10*time.Second)
	}
	return nil
}
