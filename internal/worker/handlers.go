// Package worker maps durable job types to their idempotent use-case handlers.
// It is shared by the `tomato worker` process and the integration tests so
// both exercise the same wiring.
package worker

import (
	"context"
	"errors"

	"tomatolive/internal/application/dispatch"
	"tomatolive/internal/application/orders"
	"tomatolive/internal/application/payments"
	"tomatolive/internal/infrastructure/jobs"
)

var errMissingRef = errors.New("job is missing its order/receipt reference")

// Handlers returns the job handlers for the shared durable queue. d may be nil
// only in tools that never run dispatch work. OFFLINE_REVOKE lands in P1-15.
func Handlers(o *orders.Service, r *payments.Refunder, d *dispatch.Service) map[string]jobs.Handler {
	h := map[string]jobs.Handler{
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
	if d != nil {
		h[jobs.TypeDispatchOrder] = func(ctx context.Context, j jobs.Job) error {
			if j.OrderID == nil || j.Generation == nil {
				return &jobs.PermanentError{Err: errMissingRef}
			}
			return d.Dispatch(ctx, *j.OrderID, *j.Generation)
		}
		h[jobs.TypeExpireOffer] = func(ctx context.Context, j jobs.Job) error {
			if j.OfferID == nil {
				return &jobs.PermanentError{Err: errMissingRef}
			}
			return d.Expire(ctx, *j.OfferID)
		}
	}
	return h
}
