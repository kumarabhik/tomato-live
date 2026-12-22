//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

type result struct {
	status int
	body   []byte
	err    error
}

// race runs n requests that all block on one barrier and are released
// together, maximising overlap. It returns results in index order.
func race(n int, do func(i int) (int, []byte, error)) []result {
	out := make([]result, n)
	var ready, done sync.WaitGroup
	start := make(chan struct{})
	ready.Add(n)
	done.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer done.Done()
			ready.Done()
			<-start
			st, b, err := do(i)
			out[i] = result{st, b, err}
		}(i)
	}
	ready.Wait() // every goroutine is parked on the barrier
	close(start)
	done.Wait()
	return out
}

func orderID(t *testing.T, b []byte) uuid.UUID {
	t.Helper()
	var o struct {
		ID uuid.UUID `json:"id"`
	}
	if err := json.Unmarshal(b, &o); err != nil || o.ID == uuid.Nil {
		t.Fatalf("not an order: %s", b)
	}
	return o.ID
}

// P0-14: 100 concurrent creates with the same customer + key + payload.
func TestConcurrentSameKeyCreates(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	body := []byte(orderJSON(w.Restaurant.ID, "499.00"))
	const n = 100
	res := race(n, func(int) (int, []byte, error) {
		return s.raw("POST", "/api/orders", w.Customer.Token, body, map[string]string{"Idempotency-Key": "same-key-100"})
	})
	ids := map[uuid.UUID]int{}
	replayed := 0
	var first []byte
	for i, r := range res {
		if r.err != nil || r.status != 201 {
			t.Fatalf("req %d: %d %v %s", i, r.status, r.err, r.body)
		}
		ids[orderID(t, r.body)]++
		if first == nil {
			first = r.body
		} else if string(r.body) != string(first) {
			replayed++ // must never happen: replays are byte-identical
		}
	}
	if len(ids) != 1 || replayed != 0 {
		t.Fatalf("distinct ids %d, non-identical bodies %d", len(ids), replayed)
	}
	var id uuid.UUID
	for k := range ids {
		id = k
	}
	eq(t, "orders", count(t, s, `SELECT count(*) FROM orders`), 1)
	eq(t, "idempotency rows", count(t, s, `SELECT count(*) FROM order_idempotency`), 1)
	eq(t, "order events", count(t, s, `SELECT count(*) FROM order_events`), 1)
	eq(t, "outbox rows", count(t, s, `SELECT count(*) FROM outbox_events`), 1)
	eq(t, "idempotency points at the order", count(t, s, `SELECT count(*) FROM order_idempotency WHERE order_id=$1`, id), 1)
	t.Logf("same-key creates: requests=%d all_201=%d distinct_orders=%d orders=1 idempotency=1 events=1 outbox=1", n, n, len(ids))
}

// Same key, two different payloads racing: one wins; the other payload gets
// 409; every 201 references the single order.
func TestConcurrentSameKeyDifferentPayloads(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	a := []byte(orderJSON(w.Restaurant.ID, "499.00"))
	b := []byte(orderJSON(w.Restaurant.ID, "450.00"))
	res := race(60, func(i int) (int, []byte, error) {
		body := a
		if i%2 == 1 {
			body = b
		}
		return s.raw("POST", "/api/orders", w.Customer.Token, body, map[string]string{"Idempotency-Key": "mixed-key"})
	})
	ok := map[int]int{} // parity -> 201 count
	conflicts := map[int]int{}
	ids := map[uuid.UUID]bool{}
	for i, r := range res {
		switch r.status {
		case 201:
			ok[i%2]++
			ids[orderID(t, r.body)] = true
		case 409:
			conflicts[i%2]++
		default:
			t.Fatalf("req %d: %d %s", i, r.status, r.body)
		}
	}
	// Exactly one payload class won entirely; the other got only 409s.
	if len(ids) != 1 || !((ok[0] == 30 && conflicts[1] == 30) || (ok[1] == 30 && conflicts[0] == 30)) {
		t.Fatalf("ok=%v conflicts=%v ids=%d", ok, conflicts, len(ids))
	}
	eq(t, "orders", count(t, s, `SELECT count(*) FROM orders`), 1)
	eq(t, "idempotency rows", count(t, s, `SELECT count(*) FROM order_idempotency`), 1)
	t.Logf("mixed payloads: winner_201=30 loser_409=30 orders=1")
}

// Equivalent normalized spellings racing on one key are one request.
func TestConcurrentEquivalentPayloads(t *testing.T) {
	s := newStack(t, stackOpts{evalMode: true})
	w := newWorld(t, s)
	variants := [][]byte{
		[]byte(orderJSON(w.Restaurant.ID, "499.00")),
		[]byte(orderJSON(w.Restaurant.ID, "499")),
		[]byte(fmt.Sprintf(`{"restaurantId":"%s","total":499.0,"delivery_location":{"lng":77.6012,"lat":12.9761},"items":[{"price":499,"quantity":1,"name":"Meal"}]}`, w.Restaurant.ID)),
	}
	res := race(45, func(i int) (int, []byte, error) {
		return s.raw("POST", "/api/orders", w.Customer.Token, variants[i%3], map[string]string{"Idempotency-Key": "equiv-key"})
	})
	ids := map[uuid.UUID]bool{}
	for i, r := range res {
		if r.status != 201 {
			t.Fatalf("req %d: %d %s", i, r.status, r.body)
		}
		ids[orderID(t, r.body)] = true
	}
	if len(ids) != 1 {
		t.Fatalf("distinct ids %d", len(ids))
	}
	eq(t, "orders", count(t, s, `SELECT count(*) FROM orders`), 1)
}

func TestConcurrentDistinctCreates(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	body := []byte(orderJSON(w.Restaurant.ID, "499.00"))
	const n = 100
	res := race(n, func(i int) (int, []byte, error) {
		return s.raw("POST", "/api/orders", w.Customer.Token, body, map[string]string{"Idempotency-Key": fmt.Sprintf("distinct-%03d", i)})
	})
	ids := map[uuid.UUID]bool{}
	for i, r := range res {
		if r.status != 201 {
			t.Fatalf("req %d: %d %s", i, r.status, r.body)
		}
		ids[orderID(t, r.body)] = true
	}
	eq(t, "distinct ids", len(ids), n)
	eq(t, "orders", count(t, s, `SELECT count(*) FROM orders`), n)
	eq(t, "idempotency rows", count(t, s, `SELECT count(*) FROM order_idempotency`), n)
	eq(t, "events", count(t, s, `SELECT count(*) FROM order_events`), n)
}

func TestConcurrentDuplicateWebhooks(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	id := s.mustOrder(t, w)
	body := paymentBody("evt_dup_race", id, "499.00")
	hdr := s.signedHeader(body)
	const n = 50
	res := race(n, func(int) (int, []byte, error) { return s.raw("POST", "/api/payments/webhook", "", body, hdr) })
	fresh, dups := 0, 0
	for i, r := range res {
		if r.status != 200 {
			t.Fatalf("req %d: %d %s", i, r.status, r.body)
		}
		var ack webhookResp
		_ = json.Unmarshal(r.body, &ack)
		if ack.Outcome != "APPLIED" {
			t.Fatalf("outcome %s", ack.Outcome)
		}
		if ack.Duplicate {
			dups++
		} else {
			fresh++
		}
	}
	eq(t, "fresh acks", fresh, 1)
	eq(t, "duplicate acks", dups, n-1)
	eq(t, "payment events", count(t, s, `SELECT count(*) FROM payment_events`), 1)
	eq(t, "receipts", count(t, s, `SELECT count(*) FROM payment_receipts`), 1)
	eq(t, "refunds", count(t, s, `SELECT count(*) FROM refunds`), 0)
	if _, ps, v, seq := orderState(t, s, id); ps != "PAID" || v != 2 || seq != 2 {
		t.Fatalf("order: %s v%d seq%d", ps, v, seq)
	}
	t.Logf("duplicate webhooks: requests=%d fresh=1 duplicate=%d events=1 receipts=1", n, n-1)
}

func TestConcurrentDistinctPaymentEvents(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	id := s.mustOrder(t, w)
	const n = 20
	res := race(n, func(i int) (int, []byte, error) {
		body := paymentBody(fmt.Sprintf("evt_distinct_%02d", i), id, "499.00")
		return s.raw("POST", "/api/payments/webhook", "", body, s.signedHeader(body))
	})
	outcomes := map[string]int{}
	for i, r := range res {
		if r.status != 200 {
			t.Fatalf("req %d: %d %s", i, r.status, r.body)
		}
		var ack webhookResp
		_ = json.Unmarshal(r.body, &ack)
		outcomes[ack.Outcome]++
	}
	if outcomes["APPLIED"] != 1 || outcomes["EXTRA_PAYMENT"] != n-1 {
		t.Fatalf("outcomes %v", outcomes)
	}
	eq(t, "applied", count(t, s, `SELECT count(*) FROM payment_receipts WHERE applied_to_order`), 1)
	eq(t, "receipts", count(t, s, `SELECT count(*) FROM payment_receipts`), n)
	eq(t, "refunds", count(t, s, `SELECT count(*) FROM refunds WHERE reason='EXTRA_PAYMENT'`), n-1)
	s.drainJobs(t)
	eq(t, "completed", count(t, s, `SELECT count(*) FROM refunds WHERE state='COMPLETED'`), n-1)
	eq(t, "ledger", count(t, s, `SELECT count(*) FROM mock_payment_provider_refunds`), n-1)
	if v := netPaid(t, s, id); v != "499.00" {
		t.Fatalf("net %s", v)
	}
	t.Logf("distinct events: requests=%d applied=1 extra=%d refunds_completed=%d net=499.00", n, n-1, n-1)
}

// Payment vs cancel on the same order, repeated on fresh orders. Either order
// of serialization is legal; invariants must hold in both.
func TestConcurrentPaymentVersusCancel(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	const rounds = 25
	payFirst, cancelFirst := 0, 0
	for k := 0; k < rounds; k++ {
		id := s.mustOrder(t, w)
		body := paymentBody(fmt.Sprintf("evt_pvc_%02d", k), id, "499.00")
		hdr := s.signedHeader(body)
		res := race(2, func(i int) (int, []byte, error) {
			if i == 0 {
				return s.raw("POST", "/api/payments/webhook", "", body, hdr)
			}
			return s.raw("POST", "/api/orders/"+id.String()+"/status", w.Customer.Token, []byte(`{"status":"CANCELLED"}`), nil)
		})
		if res[0].status != 200 || res[1].status != 200 {
			t.Fatalf("round %d: pay %d %s cancel %d %s", k, res[0].status, res[0].body, res[1].status, res[1].body)
		}
		var ack webhookResp
		_ = json.Unmarshal(res[0].body, &ack)
		switch ack.Outcome {
		case "APPLIED":
			payFirst++
		case "LATE_PAYMENT_CANCELLED":
			cancelFirst++
		default:
			t.Fatalf("round %d outcome %s", k, ack.Outcome)
		}
		if st, _, _, _ := orderState(t, s, id); st != "CANCELLED" {
			t.Fatalf("round %d: status %s", k, st)
		}
		eq(t, "receipts", count(t, s, `SELECT count(*) FROM payment_receipts WHERE order_id=$1`, id), 1)
		eq(t, "refunds", count(t, s, `SELECT count(*) FROM refunds f JOIN payment_receipts r ON r.id=f.receipt_id WHERE r.order_id=$1`, id), 1)
	}
	s.drainJobs(t)
	eq(t, "all refunds completed", count(t, s, `SELECT count(*) FROM refunds WHERE state<>'COMPLETED'`), 0)
	eq(t, "nonzero net orders", count(t, s, `
		SELECT count(*) FROM orders o WHERE
		  COALESCE((SELECT sum(amount) FROM payment_receipts r WHERE r.order_id=o.id),0)
		- COALESCE((SELECT sum(f.amount) FROM refunds f JOIN payment_receipts r ON r.id=f.receipt_id WHERE r.order_id=o.id AND f.state='COMPLETED'),0) <> 0`), 0)
	t.Logf("payment vs cancel: rounds=%d pay_first=%d cancel_first=%d net_nonzero=0", rounds, payFirst, cancelFirst)
}

// Accept vs payment: accept succeeds only if the payment committed first.
func TestConcurrentAcceptVersusPayment(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	const rounds = 25
	accepted, required := 0, 0
	for k := 0; k < rounds; k++ {
		id := s.mustOrder(t, w)
		body := paymentBody(fmt.Sprintf("evt_avp_%02d", k), id, "499.00")
		hdr := s.signedHeader(body)
		res := race(2, func(i int) (int, []byte, error) {
			if i == 0 {
				return s.raw("POST", "/api/payments/webhook", "", body, hdr)
			}
			return s.raw("POST", "/api/orders/"+id.String()+"/status", w.Restaurant.Token, []byte(`{"status":"ACCEPTED"}`), nil)
		})
		if res[0].status != 200 {
			t.Fatalf("round %d pay: %d %s", k, res[0].status, res[0].body)
		}
		st, ps, _, _ := orderState(t, s, id)
		switch res[1].status {
		case 200:
			accepted++
			if st != "ACCEPTED" || ps != "PAID" {
				t.Fatalf("round %d accepted but %s/%s", k, st, ps)
			}
		case 409:
			required++
			if st != "PLACED" || ps != "PAID" {
				t.Fatalf("round %d rejected but %s/%s", k, st, ps)
			}
		default:
			t.Fatalf("round %d accept: %d %s", k, res[1].status, res[1].body)
		}
	}
	eq(t, "accepted without payment", count(t, s, `SELECT count(*) FROM orders WHERE status='ACCEPTED' AND payment_status<>'PAID'`), 0)
	t.Logf("accept vs payment: rounds=%d accepted=%d payment_required=%d unpaid_accepted=0", rounds, accepted, required)
}

func TestConcurrentCancelsRefundOnce(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	id := s.mustOrder(t, w)
	s.pay(t, "evt_cc", id, "499.00")
	actors := []actor{w.Customer, w.Restaurant, w.Admin}
	res := race(30, func(i int) (int, []byte, error) {
		return s.raw("POST", "/api/orders/"+id.String()+"/status", actors[i%3].Token, []byte(`{"status":"CANCELLED"}`), nil)
	})
	for i, r := range res {
		if r.status != 200 {
			t.Fatalf("req %d: %d %s", i, r.status, r.body)
		}
	}
	eq(t, "cancel events", count(t, s, `SELECT count(*) FROM order_events WHERE order_id=$1 AND type='status_cancelled'`, id), 1)
	eq(t, "refunds", count(t, s, `SELECT count(*) FROM refunds`), 1)
	eq(t, "refund jobs", count(t, s, `SELECT count(*) FROM dispatch_jobs WHERE type='REFUND'`), 1)
	s.drainJobs(t)
	if v := netPaid(t, s, id); v != "0.00" {
		t.Fatalf("net %s", v)
	}
}

// holdOrderLock takes the order row lock in a separate transaction so test
// requests queue behind it in a known order; release commits.
func (s *stack) holdOrderLock(t *testing.T, id uuid.UUID) (release func()) {
	t.Helper()
	ctx := context.Background()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM orders WHERE id=$1 FOR UPDATE`, id); err != nil {
		t.Fatal(err)
	}
	return func() { _ = tx.Commit(ctx) }
}

// waitLockWaiters blocks until n backends in this database wait on a lock
// (a synchronization barrier, not a timing assumption).
func (s *stack) waitLockWaiters(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if count(t, s, `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'`) >= n {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d lock waiters", n)
}

// Both serializations of each race, forced deterministically: PostgreSQL
// grants the row lock to queued waiters in arrival order.
func TestDeterministicPaymentRaceOrderings(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	type req func() result
	payReq := func(id uuid.UUID, ev string) req {
		return func() result {
			body := paymentBody(ev, id, "499.00")
			st, b, err := s.raw("POST", "/api/payments/webhook", "", body, s.signedHeader(body))
			return result{st, b, err}
		}
	}
	statusReq := func(id uuid.UUID, a actor, status string) req {
		return func() result {
			st, b, err := s.raw("POST", "/api/orders/"+id.String()+"/status", a.Token, []byte(`{"status":"`+status+`"}`), nil)
			return result{st, b, err}
		}
	}
	ordered := func(id uuid.UUID, first, second req) (result, result) {
		release := s.holdOrderLock(t, id)
		var r1, r2 result
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); r1 = first() }()
		s.waitLockWaiters(t, 1)
		go func() { defer wg.Done(); r2 = second() }()
		s.waitLockWaiters(t, 2)
		release()
		wg.Wait()
		return r1, r2
	}
	outcome := func(r result) string {
		var ack webhookResp
		_ = json.Unmarshal(r.body, &ack)
		return ack.Outcome
	}

	t.Run("accept then payment: accept rejected, payment applies", func(t *testing.T) {
		id := s.mustOrder(t, w)
		acc, pay := ordered(id, statusReq(id, w.Restaurant, "ACCEPTED"), payReq(id, "evt_ord_1"))
		if acc.status != 409 || !strings.Contains(string(acc.body), "PAYMENT_REQUIRED") || outcome(pay) != "APPLIED" {
			t.Fatalf("accept %d %s / pay %d %s", acc.status, acc.body, pay.status, pay.body)
		}
		if st, ps, _, _ := orderState(t, s, id); st != "PLACED" || ps != "PAID" {
			t.Fatalf("%s/%s", st, ps)
		}
	})
	t.Run("payment then accept: both succeed", func(t *testing.T) {
		id := s.mustOrder(t, w)
		pay, acc := ordered(id, payReq(id, "evt_ord_2"), statusReq(id, w.Restaurant, "ACCEPTED"))
		if outcome(pay) != "APPLIED" || acc.status != 200 {
			t.Fatalf("pay %s / accept %d %s", pay.body, acc.status, acc.body)
		}
	})
	t.Run("cancel then payment: late payment refunded, no resurrection", func(t *testing.T) {
		id := s.mustOrder(t, w)
		can, pay := ordered(id, statusReq(id, w.Customer, "CANCELLED"), payReq(id, "evt_ord_3"))
		if can.status != 200 || outcome(pay) != "LATE_PAYMENT_CANCELLED" {
			t.Fatalf("cancel %d / pay %s", can.status, pay.body)
		}
		if st, ps, _, _ := orderState(t, s, id); st != "CANCELLED" || ps != "PENDING" {
			t.Fatalf("%s/%s", st, ps)
		}
	})
	t.Run("payment then cancel: applied receipt refunded", func(t *testing.T) {
		id := s.mustOrder(t, w)
		pay, can := ordered(id, payReq(id, "evt_ord_4"), statusReq(id, w.Customer, "CANCELLED"))
		if outcome(pay) != "APPLIED" || can.status != 200 {
			t.Fatalf("pay %s / cancel %d", pay.body, can.status)
		}
		if st, ps, _, _ := orderState(t, s, id); st != "CANCELLED" || ps != "REFUND_PENDING" {
			t.Fatalf("%s/%s", st, ps)
		}
	})
	s.drainJobs(t)
	eq(t, "refunds completed", count(t, s, `SELECT count(*) FROM refunds WHERE state='COMPLETED'`), 2)
	eq(t, "refunds total", count(t, s, `SELECT count(*) FROM refunds`), 2)
}
