package reconwf

import (
	"time"

	"go.temporal.io/sdk/workflow"

	"payments/internal/workflows/shared"
)

type ReconInput struct {
	SettlementFile string
}

func ReconciliationWorkflow(ctx workflow.Context, in ReconInput) error {
	ao := workflow.ActivityOptions{
		ScheduleToCloseTimeout: 5 * time.Minute,
		StartToCloseTimeout:    2 * time.Minute,
		RetryPolicy:            shared.DefaultRetry,
	}
	ctx = workflow.WithActivityOptions(ctx, ao)

	// 1. Ingest the file
	if err := workflow.ExecuteActivity(ctx, "recon.IngestSettlement", in.SettlementFile).Get(ctx, nil); err != nil {
		return err
	}

	return nil
}
