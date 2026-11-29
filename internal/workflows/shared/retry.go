package shared

import (
	"time"

	"go.temporal.io/sdk/temporal"
)

var DefaultRetry = &temporal.RetryPolicy{
	InitialInterval:    500 * time.Millisecond,
	BackoffCoefficient: 2.0,
	MaximumInterval:    30 * time.Second,
	MaximumAttempts:    5,
}
