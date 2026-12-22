package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tomatolive/internal/application/payments"
	"tomatolive/internal/domain/money"
	"tomatolive/internal/domain/order"
	"tomatolive/internal/domain/payment"
	"tomatolive/internal/infrastructure/jobs"
)

// PaymentStore implements payments.Store and payments.RefundStore.
type PaymentStore struct{ Pool *pgxpool.Pool }

var errRetryRecord = errors.New("concurrent event insert; retry")

// Record processes one validated event. Lock order: order row first (the only
// business row locked), then event/receipt/refund inserts.
func (s *PaymentStore) Record(ctx context.Context, ev payments.Event, hash string, autoCancelUnaccepted time.Duration) (payments.RecordResult, error) {
	for attempt := 0; attempt < 3; attempt++ {
		res, err := s.recordOnce(ctx, ev, hash, autoCancelUnaccepted)
		if errors.Is(err, errRetryRecord) {
			continue
		}
		return res, err
	}
	return payments.RecordResult{}, errors.New("payment record: too many concurrent retries")
}

func existingEvent(ctx context.Context, q querier, id, hash string) (payments.RecordResult, bool, error) {
	var h, outcome string
	err := q.QueryRow(ctx, `SELECT payload_hash, outcome FROM payment_events WHERE provider_event_id=$1`, id).Scan(&h, &outcome)
	if errors.Is(err, pgx.ErrNoRows) {
		return payments.RecordResult{}, false, nil
	}
	if err != nil {
		return payments.RecordResult{}, false, err
	}
	if h != hash {
		return payments.RecordResult{Kind: payments.IDConflict}, true, nil
	}
	return payments.RecordResult{Kind: payments.Duplicate, Outcome: payment.Outcome(outcome)}, true, nil
}

func (s *PaymentStore) recordOnce(ctx context.Context, ev payments.Event, hash string, autoCancelUnaccepted time.Duration) (payments.RecordResult, error) {
	var res payments.RecordResult
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var status, ps, total string
		err := tx.QueryRow(ctx, `SELECT status, payment_status, total::text FROM orders WHERE id=$1 FOR UPDATE`, ev.OrderID).Scan(&status, &ps, &total)
		if errors.Is(err, pgx.ErrNoRows) {
			// An id already processed for another order is still a duplicate/conflict.
			r, found, err := existingEvent(ctx, tx, ev.ID, hash)
			if err != nil {
				return err
			}
			if found {
				res = r
				return nil
			}
			res = payments.RecordResult{Kind: payments.UnknownOrder}
			return nil
		}
		if err != nil {
			return err
		}
		// Dedup under the order lock: a concurrent duplicate for this order
		// has either committed (seen here) or is waiting behind us.
		if r, found, err := existingEvent(ctx, tx, ev.ID, hash); err != nil || found {
			res = r
			return err
		}
		orderTotal, err := money.Parse(total)
		if err != nil {
			return fmt.Errorf("stored total: %w", err)
		}
		if orderTotal != ev.Amount {
			res = payments.RecordResult{Kind: payments.AmountMismatch}
			return nil
		}
		outcome := payment.Classify(order.Status(status), order.PaymentStatus(ps))
		if _, err := tx.Exec(ctx, `
			INSERT INTO payment_events (provider_event_id, order_id, event_type, amount, payload_hash, outcome)
			VALUES ($1,$2,$3,$4::numeric,$5,$6)`, ev.ID, ev.OrderID, ev.Type, ev.Amount.String(), hash, string(outcome)); err != nil {
			if IsUniqueViolation(err, "payment_events_pkey") {
				// Same id raced in for a different order (different lock).
				return errRetryRecord
			}
			return fmt.Errorf("insert payment event: %w", err)
		}
		receiptID := uuid.New()
		if _, err := tx.Exec(ctx, `
			INSERT INTO payment_receipts (id, provider_event_id, order_id, amount, applied_to_order)
			VALUES ($1,$2,$3,$4::numeric,$5)`, receiptID, ev.ID, ev.OrderID, ev.Amount.String(), outcome == payment.Applied); err != nil {
			return fmt.Errorf("insert receipt: %w", err)
		}
		payload := map[string]any{"event_id": ev.ID, "receipt_id": receiptID.String(), "amount": ev.Amount.String(), "outcome": string(outcome)}
		if outcome == payment.Applied {
			if _, err := tx.Exec(ctx, `UPDATE orders SET payment_status='PAID', paid_at=clock_timestamp() WHERE id=$1`, ev.OrderID); err != nil {
				return err
			}
			payload["payment_status"] = "PAID"
			if err := appendEvent(ctx, tx, ev.OrderID, true, "payment_succeeded", payload); err != nil {
				return err
			}
			if autoCancelUnaccepted > 0 {
				id := ev.OrderID
				if _, err := jobs.Enqueue(ctx, tx, jobs.NewJob{DedupKey: "auto_cancel_unaccepted:" + id.String(),
					Type: jobs.TypeAutoCancelUnaccepted, OrderID: &id, RunAfter: autoCancelUnaccepted}); err != nil {
					return err
				}
			}
		} else {
			// Audit-only: the customer-visible order state does not change.
			if err := appendEvent(ctx, tx, ev.OrderID, false, "payment_"+lower(string(outcome)), payload); err != nil {
				return err
			}
			if err := enqueueRefund(ctx, tx, ev.OrderID, receiptID, outcome.RefundReason()); err != nil {
				return err
			}
		}
		res = payments.RecordResult{Kind: payments.Recorded, Outcome: outcome, ReceiptID: receiptID}
		return nil
	})
	return res, err
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

// Reject records an audit row in its own transaction.
func (s *PaymentStore) Reject(ctx context.Context, r payments.Rejection) error {
	reqID, err := uuid.Parse(r.RequestID)
	if err != nil {
		reqID = uuid.New()
	}
	var evID *string
	if r.EventID != "" {
		e := r.EventID
		if len(e) > 255 {
			e = e[:255]
		}
		evID = &e
	}
	_, err = s.Pool.Exec(ctx, `
		INSERT INTO payment_rejections (id, request_id, provider_event_id, order_id, reason, body_sha256)
		VALUES ($1,$2,$3,$4,$5,$6)`, uuid.New(), reqID, evID, r.OrderID, r.Reason, r.BodySHA)
	return err
}

// LoadRefund reads the refund for a receipt (no lock).
func (s *PaymentStore) LoadRefund(ctx context.Context, receiptID uuid.UUID) (payments.RefundRecord, error) {
	var rec payments.RefundRecord
	var amount, state string
	err := s.Pool.QueryRow(ctx, `SELECT id, receipt_id, idempotency_key, amount::text, state FROM refunds WHERE receipt_id=$1`, receiptID).
		Scan(&rec.ID, &rec.ReceiptID, &rec.Key, &amount, &state)
	if errors.Is(err, pgx.ErrNoRows) {
		return rec, payments.ErrRefundNotFound
	}
	if err != nil {
		return rec, err
	}
	rec.Completed = state == "COMPLETED"
	rec.Amount, err = money.Parse(amount)
	return rec, err
}

// CompleteRefund locks order then refund and records completion once.
func (s *PaymentStore) CompleteRefund(ctx context.Context, receiptID uuid.UUID) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var orderID uuid.UUID
		var applied bool
		if err := tx.QueryRow(ctx, `SELECT order_id, applied_to_order FROM payment_receipts WHERE id=$1`, receiptID).Scan(&orderID, &applied); err != nil {
			return fmt.Errorf("load receipt: %w", err)
		}
		var ps string
		if err := tx.QueryRow(ctx, `SELECT payment_status FROM orders WHERE id=$1 FOR UPDATE`, orderID).Scan(&ps); err != nil {
			return err
		}
		var refundID uuid.UUID
		var state, amount string
		if err := tx.QueryRow(ctx, `SELECT id, state, amount::text FROM refunds WHERE receipt_id=$1 FOR UPDATE`, receiptID).Scan(&refundID, &state, &amount); err != nil {
			return err
		}
		if state == "COMPLETED" {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE refunds SET state='COMPLETED', completed_at=clock_timestamp(), attempts=attempts+1 WHERE id=$1`, refundID); err != nil {
			return err
		}
		payload := map[string]any{"receipt_id": receiptID.String(), "refund_id": refundID.String(), "amount": amount}
		public := false
		if applied && ps == "REFUND_PENDING" {
			if _, err := tx.Exec(ctx, `UPDATE orders SET payment_status='REFUNDED' WHERE id=$1`, orderID); err != nil {
				return err
			}
			payload["payment_status"] = "REFUNDED"
			public = true
		}
		return appendEvent(ctx, tx, orderID, public, "refund_completed", payload)
	})
}

// MarkRefundFailed records a failed provider attempt (state FAILED_RETRY).
func (s *PaymentStore) MarkRefundFailed(ctx context.Context, receiptID uuid.UUID) error {
	_, err := s.Pool.Exec(ctx, `UPDATE refunds SET state='FAILED_RETRY', attempts=attempts+1 WHERE receipt_id=$1 AND state<>'COMPLETED'`, receiptID)
	return err
}

// MockProvider is the in-database mock refund provider: an idempotent ledger
// keyed by the refund idempotency key. No real money moves.
type MockProvider struct{ Pool *pgxpool.Pool }

// Refund records the mock refund once; a repeat with the same key is a no-op,
// a repeat with a different amount is an error.
func (m *MockProvider) Refund(ctx context.Context, key string, amount money.Amount) error {
	if _, err := m.Pool.Exec(ctx, `INSERT INTO mock_payment_provider_refunds (idempotency_key, amount) VALUES ($1,$2::numeric)
		ON CONFLICT (idempotency_key) DO NOTHING`, key, amount.String()); err != nil {
		return err
	}
	var got string
	if err := m.Pool.QueryRow(ctx, `SELECT amount::text FROM mock_payment_provider_refunds WHERE idempotency_key=$1`, key).Scan(&got); err != nil {
		return err
	}
	if got != amount.String() {
		return fmt.Errorf("mock provider: key %s already refunded a different amount", key)
	}
	return nil
}
