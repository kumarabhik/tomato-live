//go:build integration

package integration

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/domain/eta"
	"tomatolive/internal/domain/geo"
)

// P0-11: create persists the order, first public event, outbox row and the
// idempotency record atomically, with the stable prep estimate and promise.
func TestCreateOrderPersistsCanonicalOrder(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	r := s.createOrder(t, w.Customer, "k-create-1", orderJSON(w.Restaurant.ID, "499.00"))
	expect(t, r, 201, "")
	if !bytes.Contains(r.body, []byte(`"total":499.00`)) {
		t.Fatalf("total must serialize as the exact JSON number 499.00: %s", r.body)
	}
	o := decodeOrder(t, r)
	if o.Status != "PLACED" || o.PaymentStatus != "PENDING" || string(o.Assignment) != "null" || o.Version != 1 {
		t.Fatalf("unexpected canonical fields: %+v", o)
	}
	if r.header.Get("Idempotent-Replayed") != "" {
		t.Fatal("first create must not be marked replayed")
	}

	var prep int
	var created, promised time.Time
	var total, source string
	if err := s.pool.QueryRow(context.Background(), `SELECT prep_estimate_seconds, created_at, promised_at, total::text, dropoff_source
		FROM orders WHERE id=$1`, o.ID).Scan(&prep, &created, &promised, &total, &source); err != nil {
		t.Fatal(err)
	}
	travel := eta.TravelSeconds(geo.Point{Lat: restLat, Lng: restLng}, geo.Point{Lat: 12.9761, Lng: 77.6012}, 1.3, 5)
	wantPromise := created.Add(time.Duration(900+120+60+travel+300) * time.Second)
	if prep != 900 || !promised.Equal(wantPromise) || total != "499.00" || source != "request" {
		t.Fatalf("stored prep=%d promised=%s want %s total=%s source=%s", prep, promised, wantPromise, total, source)
	}
	if !o.PromisedAt.Equal(promised) {
		t.Fatalf("response promised_at %s != stored %s", o.PromisedAt, promised)
	}
	eq(t, "orders", count(t, s, `SELECT count(*) FROM orders`), 1)
	eq(t, "idempotency rows", count(t, s, `SELECT count(*) FROM order_idempotency WHERE order_id=$1 AND response_status=201`, o.ID), 1)
	eq(t, "created event v1", count(t, s, `SELECT count(*) FROM order_events WHERE order_id=$1 AND event_seq=1 AND public_version=1 AND type='order_created'`, o.ID), 1)
	eq(t, "outbox", count(t, s, `SELECT count(*) FROM outbox_events WHERE order_id=$1 AND event_seq=1`, o.ID), 1)
	eq(t, "no timers when auto-cancel disabled", count(t, s, `SELECT count(*) FROM dispatch_jobs`), 0)
}

func TestCreateIdempotency(t *testing.T) {
	s := newStack(t, stackOpts{evalMode: true})
	w := newWorld(t, s)
	first := s.createOrder(t, w.Customer, "k-idem", orderJSON(w.Restaurant.ID, "499.00"))
	expect(t, first, 201, "")
	id := decodeOrder(t, first).ID

	t.Run("identical retry replays the original response", func(t *testing.T) {
		r := s.createOrder(t, w.Customer, "k-idem", orderJSON(w.Restaurant.ID, "499.00"))
		expect(t, r, 201, "")
		if !bytes.Equal(r.body, first.body) || r.header.Get("Idempotent-Replayed") != "true" {
			t.Fatalf("replay must be byte-identical and marked: %s vs %s", r.body, first.body)
		}
	})
	t.Run("equivalent normalized request replays", func(t *testing.T) {
		// aliases, key order, whitespace and 499 vs 499.00 do not change identity
		body := fmt.Sprintf(`{ "items":[{"quantity":1,"name":"Meal","price":499}], "delivery_location":{"lng":77.6012,"lat":12.9761},
			"total": 499, "restaurantId":"%s" }`, w.Restaurant.ID)
		r := s.createOrder(t, w.Customer, "k-idem", body)
		expect(t, r, 201, "")
		if decodeOrder(t, r).ID != id {
			t.Fatal("equivalent request must map to the same order")
		}
	})
	t.Run("conflicting retry is 409", func(t *testing.T) {
		r := s.createOrder(t, w.Customer, "k-idem", orderJSON(w.Restaurant.ID, "500.00"))
		expect(t, r, 409, "IDEMPOTENCY_KEY_CONFLICT")
		r = s.createOrder(t, w.Customer, "k-idem", orderJSON(w.Restaurant2.ID, "499.00"))
		expect(t, r, 409, "IDEMPOTENCY_KEY_CONFLICT")
	})
	t.Run("keys are customer-scoped", func(t *testing.T) {
		r := s.createOrder(t, w.Customer2, "k-idem", orderJSON(w.Restaurant.ID, "499.00"))
		expect(t, r, 201, "")
		if decodeOrder(t, r).ID == id {
			t.Fatal("another customer's identical key must create a distinct order")
		}
	})
	var promised1, promised2 time.Time
	_ = s.pool.QueryRow(context.Background(), `SELECT promised_at FROM orders WHERE id=$1`, id).Scan(&promised1)
	time.Sleep(1100 * time.Millisecond) // a recomputed promise would move by >= 1s
	r := s.createOrder(t, w.Customer, "k-idem", orderJSON(w.Restaurant.ID, "499.00"))
	expect(t, r, 201, "")
	_ = s.pool.QueryRow(context.Background(), `SELECT promised_at FROM orders WHERE id=$1`, id).Scan(&promised2)
	if !promised1.Equal(promised2) || !decodeOrder(t, r).PromisedAt.Equal(promised1) {
		t.Fatalf("promised_at must be stable across retries: %s %s", promised1, promised2)
	}
	eq(t, "orders for customer 1", count(t, s, `SELECT count(*) FROM orders WHERE customer_id=$1`, w.Customer.ID), 1)
	eq(t, "events for order", count(t, s, `SELECT count(*) FROM order_events WHERE order_id=$1`, id), 1)
}

func TestCreateValidation(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	body := orderJSON(w.Restaurant.ID, "499.00")
	expect(t, s.callH(t, "POST", "/api/orders", w.Customer.Token, body, nil), 400, "IDEMPOTENCY_KEY_REQUIRED")
	expect(t, s.createOrder(t, w.Customer, strings.Repeat("k", 256), body), 400, "IDEMPOTENCY_KEY_REQUIRED")
	expect(t, s.createOrder(t, w.Restaurant, "k1", body), 403, "FORBIDDEN")
	expect(t, s.callH(t, "POST", "/api/orders", "", body, map[string]string{"Idempotency-Key": "k1"}), 401, "UNAUTHENTICATED")
	expect(t, s.createOrder(t, w.Customer, "k1", orderJSON(uuid.New(), "499.00")), 422, "UNKNOWN_RESTAURANT")
	expect(t, s.createOrder(t, w.Customer, "k1", orderJSON(w.Restaurant.ID, "499.001")), 422, "INVALID_AMOUNT")
	expect(t, s.createOrder(t, w.Customer, "k1", orderJSON(w.Restaurant.ID, `"499.00"`)), 400, "")
	expect(t, s.createOrder(t, w.Customer, "k1", fmt.Sprintf(`{"restaurant_id":"%s","total":10.00,"dropoff":{"lat":1,"lng":1},
		"items":[{"name":"A","quantity":3,"price":0.10}]}`, w.Restaurant.ID)), 422, "TOTAL_MISMATCH")
	// exact decimal arithmetic: 3 x 0.10 == 0.30 (no float drift)
	r := s.createOrder(t, w.Customer, "k-exact", fmt.Sprintf(`{"restaurant_id":"%s","total":0.3,"dropoff":{"lat":1,"lng":1},
		"items":[{"name":"A","quantity":3,"price":0.10}]}`, w.Restaurant.ID))
	expect(t, r, 201, "")
	if !bytes.Contains(r.body, []byte(`"total":0.30`)) {
		t.Fatalf("exact total: %s", r.body)
	}
	eq(t, "only the valid order persisted", count(t, s, `SELECT count(*) FROM orders`), 1)
	eq(t, "no idempotency rows for rejected requests", count(t, s, `SELECT count(*) FROM order_idempotency`), 1)
}

// A failure after the key reservation rolls everything back; the same key can
// then be used successfully.
func TestCreateRollsBackOnFailure(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	ctx := context.Background()
	if _, err := s.pool.Exec(ctx, `
		CREATE FUNCTION test_fail_outbox() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected failure'; END $$;
		CREATE TRIGGER test_fail_outbox BEFORE INSERT ON outbox_events FOR EACH ROW EXECUTE FUNCTION test_fail_outbox();`); err != nil {
		t.Fatal(err)
	}
	body := orderJSON(w.Restaurant.ID, "499.00")
	expect(t, s.createOrder(t, w.Customer, "k-rollback", body), 500, "INTERNAL")
	for _, tbl := range []string{"orders", "order_idempotency", "order_events", "outbox_events", "dispatch_jobs"} {
		eq(t, tbl+" after rollback", count(t, s, `SELECT count(*) FROM `+tbl), 0)
	}
	if _, err := s.pool.Exec(ctx, `DROP TRIGGER test_fail_outbox ON outbox_events; DROP FUNCTION test_fail_outbox();`); err != nil {
		t.Fatal(err)
	}
	r := s.createOrder(t, w.Customer, "k-rollback", body)
	expect(t, r, 201, "")
	if r.header.Get("Idempotent-Replayed") != "" {
		t.Fatal("a rolled-back attempt must not leave a replayable record")
	}
	eq(t, "orders", count(t, s, `SELECT count(*) FROM orders`), 1)
}

func TestGetOrderAuthorization(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	id := s.mustOrder(t, w)
	path := "/api/orders/" + id.String()
	for name, a := range map[string]actor{"owner customer": w.Customer, "owning restaurant": w.Restaurant, "admin": w.Admin} {
		r := s.call(t, "GET", path, a.Token, nil)
		expect(t, r, 200, "")
		o := decodeOrder(t, r)
		if o.ID != id || o.Status != "PLACED" || string(o.Total) != "499.00" {
			t.Fatalf("%s: %+v", name, o)
		}
	}
	// No existence leak: non-owners get the same 404 as an unknown id.
	for name, a := range map[string]actor{"other customer": w.Customer2, "other restaurant": w.Restaurant2, "unassigned rider": w.Rider} {
		expect(t, s.call(t, "GET", path, a.Token, nil), 404, "NOT_FOUND")
		_ = name
	}
	expect(t, s.call(t, "GET", "/api/orders/"+uuid.NewString(), w.Customer.Token, nil), 404, "NOT_FOUND")
	expect(t, s.call(t, "GET", path, "", nil), 401, "UNAUTHENTICATED")
	expect(t, s.call(t, "GET", "/api/orders/not-a-uuid", w.Customer.Token, nil), 400, "")
}

func TestStatusTransitionsAndPaidGate(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	id := s.mustOrder(t, w)

	expect(t, s.setStatus(t, w.Restaurant, id, "ACCEPTED"), 409, "PAYMENT_REQUIRED")
	if st, ps, v, _ := orderState(t, s, id); st != "PLACED" || ps != "PENDING" || v != 1 {
		t.Fatalf("rejected accept changed state: %s %s v%d", st, ps, v)
	}
	expect(t, s.pay(t, "evt_gate_1", id, "499.00"), 200, "")

	expect(t, s.setStatus(t, w.Customer, id, "ACCEPTED"), 403, "FORBIDDEN")
	expect(t, s.setStatus(t, w.Restaurant2, id, "ACCEPTED"), 404, "NOT_FOUND")
	expect(t, s.setStatus(t, w.Rider, id, "PICKED_UP"), 404, "NOT_FOUND")
	expect(t, s.setStatus(t, w.Restaurant, id, "PLACED"), 400, "INVALID_STATUS")
	expect(t, s.setStatus(t, w.Restaurant, id, "SHIPPED"), 400, "INVALID_STATUS")
	expect(t, s.call(t, "POST", "/api/orders/"+id.String()+"/status", w.Restaurant.Token, `{"new_status":"ACCEPTED"}`), 400, "")

	r := s.setStatus(t, w.Restaurant, id, "accepted") // casing normalised
	expect(t, r, 200, "")
	o := decodeOrder(t, r)
	if o.Status != "ACCEPTED" || o.Version != 3 || o.AcceptedAt == nil || o.PrepDueAt == nil ||
		!o.PrepDueAt.Equal(o.AcceptedAt.Add(900*time.Second)) {
		t.Fatalf("accepted: %+v", o)
	}
	_, _, _, seq := orderState(t, s, id)
	// Same-state retry by the authorized actor: 200, no effects.
	r = s.setStatus(t, w.Restaurant, id, "ACCEPTED")
	expect(t, r, 200, "")
	if _, _, v, seq2 := orderState(t, s, id); v != 3 || seq2 != seq {
		t.Fatalf("no-op retry emitted effects: v%d seq %d->%d", v, seq, seq2)
	}
	// READY (P1-04): status, generation 1, its dispatch job and the public
	// event commit together; the HTTP response does not wait for dispatch.
	r = s.setStatus(t, w.Restaurant, id, "READY")
	expect(t, r, 200, "")
	if o := decodeOrder(t, r); o.Status != "READY" || o.Version != 4 || string(o.Assignment) != "null" {
		t.Fatalf("ready: %+v", o)
	}
	eq(t, "dispatch job for generation 1", count(t, s, `SELECT count(*) FROM dispatch_jobs j JOIN orders o ON o.id=j.order_id
		WHERE j.type='DISPATCH_ORDER' AND j.order_id=$1 AND j.expected_generation=1 AND o.dispatch_generation=1
		AND j.dedup_key='dispatch:'||$1::text||':1' AND j.state='QUEUED'`, id), 1)
	eq(t, "no offer created inside the READY request", count(t, s, `SELECT count(*) FROM offers WHERE order_id=$1`, id), 0)
	_, _, _, seq = orderState(t, s, id)
	r = s.setStatus(t, w.Restaurant, id, "READY") // same-state retry
	expect(t, r, 200, "")
	if _, _, v, seq2 := orderState(t, s, id); v != 4 || seq2 != seq {
		t.Fatalf("READY retry emitted effects: v%d", v)
	}
	eq(t, "READY retry adds no job", count(t, s, `SELECT count(*) FROM dispatch_jobs WHERE type='DISPATCH_ORDER'`), 1)
	expect(t, s.setStatus(t, w.Restaurant, id, "PICKED_UP"), 403, "FORBIDDEN")
	expect(t, s.setStatus(t, w.Admin, id, "DELIVERED"), 403, "FORBIDDEN")

	r = s.setStatus(t, w.Customer, id, "CANCELLED")
	expect(t, r, 200, "")
	o = decodeOrder(t, r)
	if o.Status != "CANCELLED" || o.PaymentStatus != "REFUND_PENDING" || o.Version != 5 || o.CancelReason == nil {
		t.Fatalf("cancelled: %+v", o)
	}
	expect(t, s.setStatus(t, w.Restaurant, id, "ACCEPTED"), 409, "ORDER_TERMINAL")

	// public_version contiguous 1..5; event_seq contiguous over all events.
	eq(t, "public versions", count(t, s, `SELECT count(*) FROM order_events WHERE order_id=$1 AND public_version IS NOT NULL`, id), 5)
	eq(t, "seq gaps", count(t, s, `SELECT count(*) FROM (SELECT event_seq, row_number() OVER (ORDER BY event_seq) rn FROM order_events WHERE order_id=$1) x WHERE event_seq<>rn`, id), 0)
	eq(t, "outbox per event", count(t, s, `SELECT count(*) FROM order_events e LEFT JOIN outbox_events o USING (order_id, event_seq) WHERE e.order_id=$1 AND o.event_id IS NULL`, id), 0)
}

func TestEvalStatusAliases(t *testing.T) {
	s := newStack(t, stackOpts{evalMode: true})
	w := newWorld(t, s)
	id := s.mustOrder(t, w)
	expect(t, s.pay(t, "evt_alias", id, "499"), 200, "")
	p := "/api/orders/" + id.String() + "/status"
	expect(t, s.call(t, "POST", p, w.Restaurant.Token, `{"status":"ACCEPTED","newStatus":"CANCELLED"}`), 400, "CONTRADICTORY_ALIASES")
	r := s.call(t, "POST", p, w.Restaurant.Token, `{"new_status":"ACCEPTED","newStatus":"accepted"}`)
	expect(t, r, 200, "")
	if decodeOrder(t, r).Status != "ACCEPTED" {
		t.Fatal("alias not applied")
	}
}
