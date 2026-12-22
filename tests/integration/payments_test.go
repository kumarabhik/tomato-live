//go:build integration

package integration

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/payments"
	"tomatolive/internal/domain/money"
	"tomatolive/internal/infrastructure/jobs"
	"tomatolive/internal/infrastructure/postgres"
)

func noPaymentEffects(t *testing.T, s *stack) {
	t.Helper()
	eq(t, "payment_events", count(t, s, `SELECT count(*) FROM payment_events`), 0)
	eq(t, "receipts", count(t, s, `SELECT count(*) FROM payment_receipts`), 0)
	eq(t, "paid orders", count(t, s, `SELECT count(*) FROM orders WHERE payment_status<>'PENDING'`), 0)
}

func TestWebhookSignatureAndFreshness(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	id := s.mustOrder(t, w)
	body := paymentBody("evt_sig", id, "499.00")
	now := time.Now().Unix()
	hook := func(sig string, b []byte) resp {
		return s.callH(t, "POST", "/api/payments/webhook", "", b, map[string]string{"X-Signature": sig})
	}
	// forged: wrong secret
	expect(t, hook(payments.Sign([]byte("not-the-secret-at-all"), now, body), body), 401, "INVALID_SIGNATURE")
	// body modified after signing (amount changed, one byte)
	mod := bytes.Replace(body, []byte("499.00"), []byte("499.01"), 1)
	expect(t, hook(payments.Sign(webhookSecret, now, body), mod), 401, "INVALID_SIGNATURE")
	// whitespace-only change still breaks the raw-byte HMAC
	expect(t, hook(payments.Sign(webhookSecret, now, body), append(append([]byte{}, body...), ' ')), 401, "INVALID_SIGNATURE")
	// stale / future beyond the window
	expect(t, hook(payments.Sign(webhookSecret, now-301, body), body), 401, "STALE_SIGNATURE")
	// fresh clock read: a slow host must not shrink the +31 s skew to +30 s
	expect(t, hook(payments.Sign(webhookSecret, time.Now().Unix()+31, body), body), 401, "STALE_SIGNATURE")
	// malformed headers
	for _, h := range []string{"", "t=1", "v1=abc", "t=abc,v1=" + strings.Repeat("0", 64), "t=1,v1=XYZ",
		strings.Replace(payments.Sign(webhookSecret, now, body), "v1=", "v1=0", 1)} {
		expect(t, hook(h, body), 401, "INVALID_SIGNATURE")
	}
	expect(t, s.call(t, "POST", "/api/payments/webhook", w.Admin.Token, body), 401, "INVALID_SIGNATURE") // JWT is not a substitute
	noPaymentEffects(t, s)
	eq(t, "unauthenticated requests are not audited as rejections", count(t, s, `SELECT count(*) FROM payment_rejections`), 0)

	// inside the window (299s old) succeeds
	r := hook(payments.Sign(webhookSecret, time.Now().Unix()-299, body), body)
	expect(t, r, 200, "")
	if ack := decodeWebhook(t, r); ack.Outcome != "APPLIED" || ack.Duplicate {
		t.Fatalf("ack: %+v", ack)
	}
	// a processed event replayed with a stale signature is still 401
	expect(t, hook(payments.Sign(webhookSecret, now-400, body), body), 401, "STALE_SIGNATURE")
}

func TestWebhookDedupConflictAndAmountCorrection(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	id := s.mustOrder(t, w)

	r := s.pay(t, "evt_1", id, "499.00")
	expect(t, r, 200, "")
	if ack := decodeWebhook(t, r); ack.Outcome != "APPLIED" {
		t.Fatalf("%+v", ack)
	}
	st, ps, v, seq := orderState(t, s, id)
	if st != "PLACED" || ps != "PAID" || v != 2 {
		t.Fatalf("after payment: %s %s v%d", st, ps, v)
	}
	// fresh duplicate (re-signed, semantically identical: 499 == 499.00): 200, no effect
	for _, amt := range []string{"499.00", "499"} {
		r = s.pay(t, "evt_1", id, amt)
		expect(t, r, 200, "")
		if ack := decodeWebhook(t, r); !ack.Duplicate || ack.Outcome != "APPLIED" {
			t.Fatalf("duplicate ack: %+v", ack)
		}
	}
	if _, _, v2, seq2 := orderState(t, s, id); v2 != v || seq2 != seq {
		t.Fatal("duplicate produced events")
	}
	// same id, different semantic content: 409
	expect(t, s.pay(t, "evt_1", id, "500.00"), 409, "EVENT_ID_CONFLICT")
	other := s.mustOrder(t, w)
	expect(t, s.pay(t, "evt_1", other, "499.00"), 409, "EVENT_ID_CONFLICT")
	eq(t, "events", count(t, s, `SELECT count(*) FROM payment_events`), 1)
	eq(t, "receipts", count(t, s, `SELECT count(*) FROM payment_receipts`), 1)

	// wrong amount is rejected and audited without consuming the id ...
	o2 := s.mustOrder(t, w)
	expect(t, s.pay(t, "evt_fix", o2, "400.00"), 422, "AMOUNT_MISMATCH")
	eq(t, "rejection audited", count(t, s, `SELECT count(*) FROM payment_rejections WHERE provider_event_id='evt_fix' AND reason='AMOUNT_MISMATCH'`), 1)
	eq(t, "id not consumed", count(t, s, `SELECT count(*) FROM payment_events WHERE provider_event_id='evt_fix'`), 0)
	// ... so the corrected event with the same id succeeds exactly once
	r = s.pay(t, "evt_fix", o2, "499.00")
	expect(t, r, 200, "")
	if decodeWebhook(t, r).Outcome != "APPLIED" {
		t.Fatal("corrected event must apply")
	}
	r = s.pay(t, "evt_fix", o2, "499.00")
	if !decodeWebhook(t, r).Duplicate {
		t.Fatal("second corrected delivery must be a duplicate")
	}
	eq(t, "one receipt for o2", count(t, s, `SELECT count(*) FROM payment_receipts WHERE order_id=$1`, o2), 1)

	// other authenticated rejections
	expect(t, s.pay(t, "evt_unknown", uuid.New(), "499.00"), 404, "ORDER_NOT_FOUND")
	b := []byte(`{"id":"evt_type","type":"payment.failed","data":{"order_id":"` + o2.String() + `","amount":499.00}}`)
	expect(t, s.webhook(t, b, time.Now().Unix()), 422, "UNSUPPORTED_EVENT_TYPE")
	expect(t, s.webhook(t, []byte(`{"id":"evt_bad","type":"payment.succeeded","data":{"order_id":"x","amount":1}}`), time.Now().Unix()), 400, "")
	expect(t, s.webhook(t, []byte(`{"id":"evt_q","type":"payment.succeeded","data":{"order_id":"`+o2.String()+`","amount":"499.00"}}`), time.Now().Unix()), 422, "INVALID_AMOUNT")
	expect(t, s.webhook(t, []byte(`not json`), time.Now().Unix()), 400, "")
	big := append([]byte(`{"id":"evt_big","pad":"`), bytes.Repeat([]byte("a"), payments.MaxBodyBytes)...)
	expect(t, s.webhook(t, append(big, []byte(`"}`)...), time.Now().Unix()), 413, "PAYLOAD_TOO_LARGE")
	eq(t, "rejections never create receipts", count(t, s, `SELECT count(*) FROM payment_receipts`), 2)
}

// Three distinct valid events: one applied receipt, two refunded extras; net
// equals the order total. Cancelling refunds the original too: net zero.
func TestDistinctPaymentsAndRefunds(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	id := s.mustOrder(t, w)
	outcomes := map[string]int{}
	for _, e := range []string{"evt_a", "evt_b", "evt_c"} {
		r := s.pay(t, e, id, "499.00")
		expect(t, r, 200, "")
		outcomes[decodeWebhook(t, r).Outcome]++
	}
	if outcomes["APPLIED"] != 1 || outcomes["EXTRA_PAYMENT"] != 2 {
		t.Fatalf("outcomes: %v", outcomes)
	}
	eq(t, "applied receipts", count(t, s, `SELECT count(*) FROM payment_receipts WHERE order_id=$1 AND applied_to_order`, id), 1)
	eq(t, "pending refunds", count(t, s, `SELECT count(*) FROM refunds WHERE state='PENDING' AND reason='EXTRA_PAYMENT'`), 2)
	eq(t, "refund jobs", count(t, s, `SELECT count(*) FROM dispatch_jobs WHERE type='REFUND' AND state='QUEUED'`), 2)
	if _, ps, v, _ := orderState(t, s, id); ps != "PAID" || v != 2 {
		t.Fatalf("extras must not change the public order: %s v%d", ps, v)
	}
	// Records alone are not completion: nothing has been refunded yet.
	if n := netPaid(t, s, id); n != "1497.00" {
		t.Fatalf("net before refunds run: %s", n)
	}
	eq(t, "provider untouched before worker", count(t, s, `SELECT count(*) FROM mock_payment_provider_refunds`), 0)

	if n := s.drainJobs(t); n != 2 {
		t.Fatalf("ran %d jobs", n)
	}
	eq(t, "completed refunds", count(t, s, `SELECT count(*) FROM refunds WHERE state='COMPLETED' AND completed_at IS NOT NULL`), 2)
	eq(t, "provider ledger", count(t, s, `SELECT count(*) FROM mock_payment_provider_refunds`), 2)
	eq(t, "jobs done", count(t, s, `SELECT count(*) FROM dispatch_jobs WHERE state='DONE'`), 2)
	if n := netPaid(t, s, id); n != "499.00" {
		t.Fatalf("net after extra refunds: %s", n)
	}
	// duplicates of processed events never add receipts/refunds
	for _, e := range []string{"evt_a", "evt_b", "evt_c"} {
		if !decodeWebhook(t, s.pay(t, e, id, "499.00")).Duplicate {
			t.Fatal("expected duplicate")
		}
	}
	eq(t, "refunds", count(t, s, `SELECT count(*) FROM refunds`), 2)

	expect(t, s.setStatus(t, w.Customer, id, "CANCELLED"), 200, "")
	s.drainJobs(t)
	if _, ps, _, _ := orderState(t, s, id); ps != "REFUNDED" {
		t.Fatalf("payment_status after cancel refund: %s", ps)
	}
	eq(t, "refunds", count(t, s, `SELECT count(*) FROM refunds WHERE state='COMPLETED'`), 3)
	if n := netPaid(t, s, id); n != "0.00" {
		t.Fatalf("net after cancellation: %s", n)
	}
}

// flakyProvider fails the first n calls, then delegates.
type flakyProvider struct {
	inner payments.Provider
	fails atomic.Int32
	calls atomic.Int32
}

func (f *flakyProvider) Refund(ctx context.Context, key string, amount money.Amount) error {
	f.calls.Add(1)
	if f.fails.Add(-1) >= 0 {
		return errors.New("injected provider outage")
	}
	return f.inner.Refund(ctx, key, amount)
}

func TestRefundRetriesAfterProviderFailure(t *testing.T) {
	prov := &flakyProvider{}
	prov.fails.Store(2)
	s := newStack(t, stackOpts{provider: prov})
	prov.inner = &postgres.MockProvider{Pool: s.pool}
	w := newWorld(t, s)
	id := s.mustOrder(t, w)
	s.pay(t, "evt_p1", id, "499.00")
	s.pay(t, "evt_p2", id, "499.00") // extra -> refund

	n, err := s.worker.RunOnce(context.Background())
	if err != nil || n != 1 {
		t.Fatalf("run: %d %v", n, err)
	}
	eq(t, "failed attempt recorded", count(t, s, `SELECT count(*) FROM refunds WHERE state='FAILED_RETRY' AND attempts=1`), 1)
	eq(t, "job requeued", count(t, s, `SELECT count(*) FROM dispatch_jobs WHERE state='QUEUED' AND attempts=1 AND last_error LIKE '%outage%'`), 1)
	s.drainJobs(t)
	eq(t, "completed after retries", count(t, s, `SELECT count(*) FROM refunds WHERE state='COMPLETED' AND attempts=3`), 1)
	eq(t, "one mock money movement", count(t, s, `SELECT count(*) FROM mock_payment_provider_refunds`), 1)
	if prov.calls.Load() != 3 {
		t.Fatalf("provider calls %d", prov.calls.Load())
	}
}

// Crash after the provider call but before completion, then lease expiry:
// the next worker finishes the refund without a second money movement.
func TestRefundRecoversFromWorkerInterruption(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	id := s.mustOrder(t, w)
	s.pay(t, "evt_i1", id, "499.00")
	s.pay(t, "evt_i2", id, "499.00")
	ctx := context.Background()

	leased, err := s.queue.Lease(ctx, []string{jobs.TypeRefund}, 10, 30*time.Second)
	if err != nil || len(leased) != 1 {
		t.Fatalf("lease: %v %d", err, len(leased))
	}
	crashed := leased[0]
	rec, err := (&postgres.PaymentStore{Pool: s.pool}).LoadRefund(ctx, *crashed.ReceiptID)
	if err != nil {
		t.Fatal(err)
	}
	if err := (&postgres.MockProvider{Pool: s.pool}).Refund(ctx, rec.Key, rec.Amount); err != nil {
		t.Fatal(err)
	}
	// ... worker dies here: no completion, no ack. While the lease is live no
	// other worker may take the job.
	if n, _ := s.worker.RunOnce(ctx); n != 0 {
		t.Fatal("a live lease must not be re-leased")
	}
	// Expire the lease deterministically (instead of sleeping 30s).
	if _, err := s.pool.Exec(ctx, `UPDATE dispatch_jobs SET lease_until = clock_timestamp() - interval '1 second' WHERE id=$1`, crashed.ID); err != nil {
		t.Fatal(err)
	}
	if n := s.drainJobs(t); n != 1 {
		t.Fatalf("recovered %d jobs", n)
	}
	eq(t, "refund completed once", count(t, s, `SELECT count(*) FROM refunds WHERE state='COMPLETED'`), 1)
	eq(t, "one mock money movement", count(t, s, `SELECT count(*) FROM mock_payment_provider_refunds`), 1)
	eq(t, "one completion event", count(t, s, `SELECT count(*) FROM order_events WHERE order_id=$1 AND type='refund_completed'`, id), 1)
	eq(t, "job attempts", count(t, s, `SELECT count(*) FROM dispatch_jobs WHERE id=$1 AND state='DONE' AND attempts=2`, crashed.ID), 1)
	// The crashed worker's stale lease cannot settle the job.
	if err := s.queue.Ack(ctx, crashed); !errors.Is(err, jobs.ErrLeaseLost) {
		t.Fatalf("stale ack: %v", err)
	}
	if err := s.queue.Retry(ctx, crashed, 0, errors.New("late"), false); !errors.Is(err, jobs.ErrLeaseLost) {
		t.Fatalf("stale retry: %v", err)
	}
}

// Duplicate jobs and concurrent processors for one receipt refund it once.
func TestRefundDuplicateJobsAreIdempotent(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	id := s.mustOrder(t, w)
	s.pay(t, "evt_d1", id, "499.00")
	s.pay(t, "evt_d2", id, "499.00")
	ctx := context.Background()
	var receipt uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT receipt_id FROM refunds`).Scan(&receipt); err != nil {
		t.Fatal(err)
	}
	// Extra job rows for the same receipt (e.g. a reconciler re-enqueue).
	for i := 0; i < 5; i++ {
		if _, err := s.pool.Exec(ctx, `INSERT INTO dispatch_jobs (id, dedup_key, type, order_id, receipt_id) VALUES ($1,$2,'REFUND',$3,$4)`,
			uuid.New(), "refund-dup-"+uuid.NewString(), id, receipt); err != nil {
			t.Fatal(err)
		}
	}
	// Plus direct concurrent processors racing the worker.
	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make(chan error, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- s.refunder.Process(ctx, receipt)
		}()
	}
	close(start)
	s.drainJobs(t)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("processor: %v", err)
		}
	}
	eq(t, "jobs all done", count(t, s, `SELECT count(*) FROM dispatch_jobs WHERE state<>'DONE'`), 0)
	eq(t, "one refund", count(t, s, `SELECT count(*) FROM refunds WHERE state='COMPLETED'`), 1)
	eq(t, "one mock money movement", count(t, s, `SELECT count(*) FROM mock_payment_provider_refunds`), 1)
	eq(t, "one completion event", count(t, s, `SELECT count(*) FROM order_events WHERE type='refund_completed'`), 1)
	if n := netPaid(t, s, id); n != "499.00" {
		t.Fatalf("net: %s", n)
	}
}
