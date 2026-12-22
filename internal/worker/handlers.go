// Package worker maps durable job types to their idempotent use-case handlers.
// It is shared by the `tomato worker` process and the integration tests so
// both exercise the same wiring.
package worker

import (
	"context"
	"errors"

	"tomatolive/internal/application/orders"
	"tomatolive/internal/application/payments"
	"tomatolive/internal/infrastructure/jobs"
)

var errMissingRef = errors.New("job is missing its order/receipt reference")

// Handlers returns the P0 job handlers. P1 adds DISPATCH_ORDER, EXPIRE_OFFER
// and OFFLINE_REVOKE to the same queue.
func Handlers(o *orders.Service, r *payments.Refunder) map[string]jobs.Handler {
	return map[string]jobs.Handler{
		jobs.TypeRefund: func(ctx context.Context, j jobs.Job) error {
			if j.ReceiptID == nil {
				return &jobs.PermanentError{Err: errMissingRef}
			}
			err := r.Process(ctx, *j.ReceiptID)
			if errors.Is(err, payments.ErrRefundNotFound) {
				return &jobs.PermanentError{Err: err}
			}
			return err
		},
		jobs.TypeAutoCancelUnpaid: func(ctx context.Context, j jobs.Job) error {
			if j.OrderID == nil {
				return &jobs.PermanentError{Err: errMissingRef}
			}
			return o.AutoCancel(ctx, *j.OrderID, orders.AutoCancelUnpaid)
		},
		jobs.TypeAutoCancelUnaccepted: func(ctx context.Context, j jobs.Job) error {
			if j.OrderID == nil {
				return &jobs.PermanentError{Err: errMissingRef}
			}
			return o.AutoCancel(ctx, *j.OrderID, orders.AutoCancelUnaccepted)
		},
	}
}
