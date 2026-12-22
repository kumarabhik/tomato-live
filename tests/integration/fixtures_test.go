//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tomatolive/internal/application/auth"
	"tomatolive/internal/application/payments"
	"tomatolive/internal/testutil"
)

// actor is a provisioned test actor with a valid token.
type actor struct {
	ID    uuid.UUID
	Token string
}

// world is an isolated set of actors inserted directly (normal-mode actors:
// no eval cohort).
type world struct {
	Customer, Customer2     actor
	Restaurant, Restaurant2 actor
	Rider, Admin            actor
}

const restLat, restLng = 12.9716, 77.5946

func (s *stack) token(t testing.TB, id uuid.UUID, role auth.Role) string {
	t.Helper()
	tok, _, err := s.tokens.Issue(id, role, 1, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func newWorld(t testing.TB, s *stack) world {
	t.Helper()
	ctx := context.Background()
	w := world{}
	mk := func(role auth.Role) actor { id := uuid.New(); return actor{ID: id, Token: s.token(t, id, role)} }
	w.Customer, w.Customer2 = mk(auth.RoleCustomer), mk(auth.RoleCustomer)
	w.Restaurant, w.Restaurant2 = mk(auth.RoleRestaurant), mk(auth.RoleRestaurant)
	w.Rider, w.Admin = mk(auth.RoleRider), mk(auth.RoleAdmin)
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		for _, a := range []struct {
			id   uuid.UUID
			role string
		}{{w.Customer.ID, "customer"}, {w.Customer2.ID, "customer"}, {w.Restaurant.ID, "restaurant"},
			{w.Restaurant2.ID, "restaurant"}, {w.Rider.ID, "rider"}, {w.Admin.ID, "admin"}} {
			if _, err := tx.Exec(ctx, `INSERT INTO actors (id, role) VALUES ($1,$2)`, a.id, a.role); err != nil {
				return err
			}
		}
		for _, c := range []uuid.UUID{w.Customer.ID, w.Customer2.ID} {
			if _, err := tx.Exec(ctx, `INSERT INTO customers (actor_id) VALUES ($1)`, c); err != nil {
				return err
			}
		}
		for i, r := range []uuid.UUID{w.Restaurant.ID, w.Restaurant2.ID} {
			if _, err := tx.Exec(ctx, `INSERT INTO restaurants (actor_id, name, pickup_lat, pickup_lng) VALUES ($1,$2,$3,$4)`,
				r, fmt.Sprintf("Test Kitchen %d", i+1), restLat, restLng); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO riders (actor_id, capacity) VALUES ($1, 2)`, w.Rider.ID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO rider_slots (rider_id, slot_no) VALUES ($1,1),($1,2)`, w.Rider.ID)
		return err
	})
	if err != nil {
		t.Fatalf("seed world: %v", err)
	}
	return w
}

// orderJSON is a normal-mode-valid body: total equals the priced items.
func orderJSON(restaurant uuid.UUID, total string) string {
	return fmt.Sprintf(`{"restaurant_id":"%s","total":%s,"dropoff":{"lat":12.9761,"lng":77.6012},"items":[{"name":"Meal","quantity":1,"price":%s}]}`,
		restaurant, total, total)
}

type orderResp struct {
	ID            uuid.UUID       `json:"id"`
	Status        string          `json:"status"`
	Total         json.RawMessage `json:"total"`
	PaymentStatus string          `json:"payment_status"`
	Assignment    json.RawMessage `json:"assignment"`
	Version       int64           `json:"version"`
	PromisedAt    time.Time       `json:"promised_at"`
	PrepDueAt     *time.Time      `json:"prep_due_at"`
	AcceptedAt    *time.Time      `json:"accepted_at"`
	CancelReason  *string         `json:"cancel_reason"`
}

func decodeOrder(t testing.TB, r resp) orderResp {
	t.Helper()
	var o orderResp
	if err := json.Unmarshal(r.body, &o); err != nil || o.ID == uuid.Nil {
		t.Fatalf("not an order (%d): %s", r.status, r.body)
	}
	return o
}

func (s *stack) createOrder(t *testing.T, a actor, key, body string) resp {
	t.Helper()
	return s.callH(t, "POST", "/api/orders", a.Token, body, map[string]string{"Idempotency-Key": key})
}

// mustOrder creates a 499.00 order and returns its id.
func (s *stack) mustOrder(t *testing.T, w world) uuid.UUID {
	t.Helper()
	r := s.createOrder(t, w.Customer, uuid.NewString(), orderJSON(w.Restaurant.ID, "499.00"))
	expect(t, r, 201, "")
	return decodeOrder(t, r).ID
}

func paymentBody(eventID string, orderID uuid.UUID, amount string) []byte {
	return []byte(fmt.Sprintf(`{"id":"%s","type":"payment.succeeded","data":{"order_id":"%s","amount":%s}}`, eventID, orderID, amount))
}

func (s *stack) webhook(t *testing.T, body []byte, ts int64) resp {
	t.Helper()
	return s.callH(t, "POST", "/api/payments/webhook", "", body,
		map[string]string{"X-Signature": payments.Sign(webhookSecret, ts, body)})
}

func (s *stack) pay(t *testing.T, eventID string, orderID uuid.UUID, amount string) resp {
	t.Helper()
	return s.webhook(t, paymentBody(eventID, orderID, amount), time.Now().Unix())
}

func (s *stack) setStatus(t *testing.T, a actor, id uuid.UUID, status string) resp {
	t.Helper()
	return s.call(t, "POST", "/api/orders/"+id.String()+"/status", a.Token, fmt.Sprintf(`{"status":%q}`, status))
}

type webhookResp struct {
	Received  bool   `json:"received"`
	EventID   string `json:"event_id"`
	Outcome   string `json:"outcome"`
	Duplicate bool   `json:"duplicate"`
}

func decodeWebhook(t testing.TB, r resp) webhookResp {
	t.Helper()
	var w webhookResp
	if err := json.Unmarshal(r.body, &w); err != nil || !w.Received {
		t.Fatalf("not a webhook ack (%d): %s", r.status, r.body)
	}
	return w
}

// raw is a goroutine-safe request helper (no t.Fatal off the test goroutine).
func (s *stack) raw(method, path, token string, body []byte, hdr map[string]string) (int, []byte, error) {
	req, err := http.NewRequest(method, s.srv.URL+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	return res.StatusCode, b, err
}

func (s *stack) signedHeader(body []byte) map[string]string {
	return map[string]string{"X-Signature": payments.Sign(webhookSecret, time.Now().Unix(), body)}
}

func count(t testing.TB, s *stack, sql string, args ...any) int {
	t.Helper()
	return testutil.Count(t, s.pool, sql, args...)
}

func eq(t testing.TB, what string, got, want int) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: got %d want %d", what, got, want)
	}
}

// netPaid = receipts - completed refunds, as an exact decimal string.
func netPaid(t testing.TB, s *stack, orderID uuid.UUID) string {
	t.Helper()
	var v string
	if err := s.pool.QueryRow(context.Background(), `
		SELECT (COALESCE((SELECT sum(amount) FROM payment_receipts WHERE order_id=$1),0)
		      - COALESCE((SELECT sum(f.amount) FROM refunds f JOIN payment_receipts r ON r.id=f.receipt_id
		                  WHERE r.order_id=$1 AND f.state='COMPLETED'),0))::numeric(18,2)::text`, orderID).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func orderState(t testing.TB, s *stack, id uuid.UUID) (status, payment string, version, seq int64) {
	t.Helper()
	if err := s.pool.QueryRow(context.Background(), `SELECT status, payment_status, version, event_seq FROM orders WHERE id=$1`, id).
		Scan(&status, &payment, &version, &seq); err != nil {
		t.Fatal(err)
	}
	return
}
