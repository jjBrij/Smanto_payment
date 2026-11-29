//go:build integration

package chaos_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"

	refundwf "payments/internal/workflows/refund"
)

func TestRefundWorkflowPSPTimeoutNeverMarksFailed(t *testing.T) {
	ts := &testsuite.WorkflowTestSuite{}
	env := ts.NewTestWorkflowEnvironment()

	env.RegisterWorkflow(refundwf.RefundWorkflow)

	env.OnActivity("refund.Approve", mock.Anything, mock.Anything).Return(nil).Once()
	env.OnActivity("refund.Submit", mock.Anything, mock.Anything).Return(nil).Once()
	// Simulate 30 polls all returning "unknown" (PSP never confirms)
	env.OnActivity("refund.PollStatus", mock.Anything, mock.Anything).Return("unknown", nil)
	// Escalate MUST be called; never MarkStatus with "failed".
	var escalated bool
	env.OnActivity("refund.Escalate", mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { escalated = true }).
		Return(nil).Once()

	env.ExecuteWorkflow(refundwf.RefundWorkflow, refundwf.RefundInput{
		RefundID: "r1", PSPPaymentID: "p1", PSPName: "mock",
		AmountMinor: 5000, Currency: "INR",
	})

	require.True(t, env.IsWorkflowCompleted())
	require.NoError(t, env.GetWorkflowError())
	require.True(t, escalated, "Escalate should be called")

	_ = time.Second
}
