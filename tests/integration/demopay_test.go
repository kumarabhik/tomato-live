//go:build integration

package integration

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestDemoPayment covers the public-demo mock payment route (F3-07, ADR D43)
// against real PostgreSQL: owner-only, amount from the stored total, one
// receipt per order, the same webhook code path (late payments refunded), and
// absent unless both EVAL_MODE and DEMO_PAYMENTS are on.
func TestDemoPayment(t *testing.T) {
	t.Run("absent unless enabled", func(t *testing.T) {
		for _, o := range []stackOpts{{}, {evalMode: true}, {demoPayments: true}} {
			s := newStack(t, o)
			w := newWorld(t, s)
			id := s.mustOrder(t, w)
			r := s.call(t, "POST", "/api/demo/orders/"+id.String()+"/pay", w.Customer.Token, nil)
			if r.status != 404 {
				t.Fatalf("opts %+v: got %d %s, want 404", o, r.status, r.body)
			}
			noPaymentEffects(t, s)
		}
	})

	t.Run("owner pays the stored total once", func(t *testing.T) {
		s := newStack(t, stackOpts{evalMode: true, demoPayments: true})
		w := newWorld(t, s)
		id := s.mustOrder(t, w)
		path := "/api/demo/orders/" + id.String() + "/pay"

		// Nobody but the owning customer can trigger it, and refusals have no effect.
		expect(t, s.call(t, "POST", path, "", nil), 401, "")
		expect(t, s.call(t, "POST", path, w.Customer2.Token, nil), 404, "NOT_FOUND")
		for _, tok := range []string{w.Restaurant.Token, w.Rider.Token, w.Admin.Token} {
			expect(t, s.call(t, "POST", path, tok, nil), 403, "")
		}
		expect(t, s.call(t, "POST", "/api/demo/orders/"+uuid.NewString()+"/pay", w.Customer.Token, nil), 404, "NOT_FOUND")
		expect(t, s.call(t, "POST", "/api/demo/orders/not-a-uuid/pay", w.Customer.Token, nil), 400, "")
		noPaymentEffects(t, s)

		// A browser-supplied amount is ignored: the body is not read.
		r := s.call(t, "POST", path, w.Customer.Token, map[string]any{"amount": 1})
		expect(t, r, 200, "")
		ack := decodeWebhook(t, r)
		if ack.Outcome != "APPLIED" || ack.Duplicate || ack.EventID != "evt_demo_"+id.String() {
			t.Fatalf("ack %+v", ack)
		}
		if !strings.Contains(string(r.body), `"mock":true`) {
			t.Fatalf("response must be labelled mock: %s", r.body)
		}
		if _, ps, _, _ := orderState(t, s, id); ps != "PAID" {
			t.Fatalf("payment_status %s", ps)
		}
		eq(t, "receipt amount equals the stored total",
			count(t, s, `SELECT count(*) FROM payment_receipts r JOIN orders o ON o.id=r.order_id WHERE r.order_id=$1 AND r.amount=o.total`, id), 1)

		// Replay: fresh duplicate, no second receipt.
		r = s.call(t, "POST", path, w.Customer.Token, nil)
		expect(t, r, 200, "")
		if ack := decodeWebhook(t, r); !ack.Duplicate {
			t.Fatalf("replay ack %+v", ack)
		}
		eq(t, "receipts", count(t, s, `SELECT count(*) FROM payment_receipts WHERE order_id=$1`, id), 1)
		eq(t, "events", count(t, s, `SELECT count(*) FROM payment_events WHERE order_id=$1`, id), 1)
	})

	t.Run("late payment on a cancelled order is refunded", func(t *testing.T) {
		s := newStack(t, stackOpts{evalMode: true, demoPayments: true})
		w := newWorld(t, s)
		id := s.mustOrder(t, w)
		expect(t, s.call(t, "POST", "/api/orders/"+id.String()+"/status", w.Customer.Token, map[string]any{"status": "CANCELLED"}), 200, "")
		r := s.call(t, "POST", "/api/demo/orders/"+id.String()+"/pay", w.Customer.Token, nil)
		expect(t, r, 200, "")
		if ack := decodeWebhook(t, r); ack.Outcome != "LATE_PAYMENT_CANCELLED" {
			t.Fatalf("ack %+v", ack)
		}
		deadline := time.Now().Add(10 * time.Second)
		for count(t, s, `SELECT count(*) FROM refunds WHERE state='COMPLETED'`) == 0 {
			if time.Now().After(deadline) {
				t.Fatal("refund not completed")
			}
			s.drainDueOnce(t)
		}
		if got := netPaid(t, s, id); got != "0.00" {
			t.Fatalf("net paid %s", got)
		}
	})
}
