//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestCancellationRules(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)

	t.Run("unpaid cancel by owner, repeat is a no-op", func(t *testing.T) {
		id := s.mustOrder(t, w)
		r := s.setStatus(t, w.Customer, id, "CANCELLED")
		expect(t, r, 200, "")
		o := decodeOrder(t, r)
		if o.Status != "CANCELLED" || o.PaymentStatus != "PENDING" || o.CancelReason == nil || *o.CancelReason != "cancelled_by_customer" {
			t.Fatalf("%+v", o)
		}
		_, _, v, seq := orderState(t, s, id)
		for i := 0; i < 3; i++ {
			expect(t, s.setStatus(t, w.Customer, id, "CANCELLED"), 200, "")
		}
		if _, _, v2, seq2 := orderState(t, s, id); v2 != v || seq2 != seq {
			t.Fatal("repeated cancel produced effects")
		}
		eq(t, "no refund for unpaid", count(t, s, `SELECT count(*) FROM refunds f JOIN payment_receipts r ON r.id=f.receipt_id WHERE r.order_id=$1`, id), 0)
	})
	t.Run("restaurant and admin may cancel; others may not", func(t *testing.T) {
		for _, a := range []actor{w.Restaurant, w.Admin} {
			id := s.mustOrder(t, w)
			expect(t, s.setStatus(t, a, id, "CANCELLED"), 200, "")
		}
		id := s.mustOrder(t, w)
		expect(t, s.setStatus(t, w.Customer2, id, "CANCELLED"), 404, "NOT_FOUND")
		expect(t, s.setStatus(t, w.Restaurant2, id, "CANCELLED"), 404, "NOT_FOUND")
		expect(t, s.setStatus(t, w.Rider, id, "CANCELLED"), 404, "NOT_FOUND")
		if st, _, _, _ := orderState(t, s, id); st != "PLACED" {
			t.Fatal("unauthorized cancel changed state")
		}
	})
	t.Run("cancel after pickup and after delivery is rejected", func(t *testing.T) {
		id := s.mustOrder(t, w)
		s.pay(t, "evt_pk_"+id.String(), id, "499.00")
		expect(t, s.setStatus(t, w.Restaurant, id, "ACCEPTED"), 200, "")
		// P1 owns READY/PICKED_UP; simulate the state it would produce.
		if _, err := s.pool.Exec(context.Background(), `UPDATE orders SET status='PICKED_UP', ready_at=clock_timestamp(), picked_up_at=clock_timestamp() WHERE id=$1`, id); err != nil {
			t.Fatal(err)
		}
		expect(t, s.setStatus(t, w.Customer, id, "CANCELLED"), 409, "CANCEL_AFTER_PICKUP")
		expect(t, s.setStatus(t, w.Admin, id, "CANCELLED"), 409, "CANCEL_AFTER_PICKUP")
		if _, err := s.pool.Exec(context.Background(), `UPDATE orders SET status='DELIVERED', delivered_at=clock_timestamp() WHERE id=$1`, id); err != nil {
			t.Fatal(err)
		}
		expect(t, s.setStatus(t, w.Customer, id, "CANCELLED"), 409, "ORDER_TERMINAL")
		eq(t, "no refund", count(t, s, `SELECT count(*) FROM refunds f JOIN payment_receipts r ON r.id=f.receipt_id WHERE r.order_id=$1`, id), 0)
	})
	t.Run("paid cancel refunds the applied receipt exactly once", func(t *testing.T) {
		id := s.mustOrder(t, w)
		s.pay(t, "evt_pc_"+id.String(), id, "499.00")
		expect(t, s.setStatus(t, w.Restaurant, id, "ACCEPTED"), 200, "")
		for i := 0; i < 3; i++ {
			expect(t, s.setStatus(t, w.Customer, id, "CANCELLED"), 200, "")
		}
		eq(t, "one refund", count(t, s, `SELECT count(*) FROM refunds f JOIN payment_receipts r ON r.id=f.receipt_id WHERE r.order_id=$1 AND f.reason='ORDER_CANCELLED'`, id), 1)
		s.drainJobs(t)
		if _, ps, _, _ := orderState(t, s, id); ps != "REFUNDED" {
			t.Fatalf("payment_status %s", ps)
		}
		if n := netPaid(t, s, id); n != "0.00" {
			t.Fatalf("net %s", n)
		}
	})
	t.Run("late payment does not resurrect a cancelled order", func(t *testing.T) {
		id := s.mustOrder(t, w)
		expect(t, s.setStatus(t, w.Customer, id, "CANCELLED"), 200, "")
		_, _, v, _ := orderState(t, s, id)
		r := s.pay(t, "evt_late_"+id.String(), id, "499.00")
		expect(t, r, 200, "")
		if decodeWebhook(t, r).Outcome != "LATE_PAYMENT_CANCELLED" {
			t.Fatalf("%s", r.body)
		}
		st, ps, v2, _ := orderState(t, s, id)
		if st != "CANCELLED" || ps != "PENDING" || v2 != v {
			t.Fatalf("late payment changed the public order: %s %s v%d->v%d", st, ps, v, v2)
		}
		expect(t, s.setStatus(t, w.Restaurant, id, "ACCEPTED"), 409, "ORDER_TERMINAL")
		eq(t, "not applied", count(t, s, `SELECT count(*) FROM payment_receipts WHERE order_id=$1 AND applied_to_order`, id), 0)
		s.drainJobs(t)
		eq(t, "late refund completed", count(t, s, `SELECT count(*) FROM refunds f JOIN payment_receipts r ON r.id=f.receipt_id
			WHERE r.order_id=$1 AND f.reason='LATE_PAYMENT_CANCELLED' AND f.state='COMPLETED'`, id), 1)
		if n := netPaid(t, s, id); n != "0.00" {
			t.Fatalf("net %s", n)
		}
	})
}

// Guarded auto-cancel timers. A tiny test-only delay is used so the durable
// job is due immediately; deployed defaults remain 900s/600s (config tests).
func TestAutoCancelTimers(t *testing.T) {
	s := newStack(t, stackOpts{autoCancelUnpaid: time.Millisecond, autoCancelUnaccepted: time.Millisecond})
	w := newWorld(t, s)

	unpaid := s.mustOrder(t, w)
	paid := s.mustOrder(t, w)
	s.pay(t, "evt_ac_paid", paid, "499.00")
	accepted := s.mustOrder(t, w)
	s.pay(t, "evt_ac_acc", accepted, "499.00")
	expect(t, s.setStatus(t, w.Restaurant, accepted, "ACCEPTED"), 200, "")
	time.Sleep(5 * time.Millisecond) // let the 1ms run_at pass on the DB clock

	s.drainJobs(t)
	check := func(id uuid.UUID, wantStatus, wantPay string) {
		t.Helper()
		st, ps, _, _ := orderState(t, s, id)
		if st != wantStatus || ps != wantPay {
			t.Fatalf("order %s: %s/%s want %s/%s", id, st, ps, wantStatus, wantPay)
		}
	}
	check(unpaid, "CANCELLED", "PENDING")
	check(paid, "CANCELLED", "REFUNDED") // paid but never accepted
	check(accepted, "ACCEPTED", "PAID")  // both guards fail: untouched
	eq(t, "reasons", count(t, s, `SELECT count(*) FROM orders WHERE cancel_reason IN ('auto_cancel_unpaid','auto_cancel_unaccepted')`), 2)
	eq(t, "no dead jobs", count(t, s, `SELECT count(*) FROM dispatch_jobs WHERE state='DEAD'`), 0)
}

func TestAutoCancelDisabledInEval(t *testing.T) {
	s := newStack(t, stackOpts{evalMode: true}) // eval default: policies off
	w := newWorld(t, s)
	id := s.mustOrder(t, w)
	s.pay(t, "evt_eval_ac", id, "499.00")
	eq(t, "no timer jobs", count(t, s, `SELECT count(*) FROM dispatch_jobs WHERE type LIKE 'AUTO_CANCEL%'`), 0)
}
