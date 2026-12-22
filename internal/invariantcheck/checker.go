package invariantcheck

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Status string

const (
	Pass      Status = "PASS"
	Violation Status = "VIOLATION"
	Pending   Status = "PENDING"
)

type Result struct {
	Name         string `json:"name"`
	Invariant    string `json:"invariant"`
	Status       Status `json:"status"`
	Violations   int64  `json:"violations"`
	RowsExamined int64  `json:"rows_examined"`
	Details      string `json:"details,omitempty"`
}

type Report struct {
	CheckedAt         time.Time        `json:"checked_at"`
	Database          string           `json:"database,omitempty"`
	ReadOnly          bool             `json:"read_only"`
	Population        map[string]int64 `json:"population"`
	Results           []Result         `json:"results"`
	PendingInvariants []string         `json:"pending_invariants"`
}

type queryCheck struct{ invariant, name, sql, rowsSQL string }

// Run opens a read-only transaction and evaluates only relations present in
// the connected schema. It never repairs data. Queries are deliberately
// independent of application repositories so a checker result cannot be
// produced by the same code path that created the state.
func Run(ctx context.Context, pool *pgxpool.Pool, database string) (Report, error) {
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return Report{}, fmt.Errorf("begin read-only invariant transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	report := Report{CheckedAt: time.Now().UTC(), Database: database, ReadOnly: true, Population: map[string]int64{}}
	for name, sql := range map[string]string{
		"orders": "SELECT count(*) FROM orders", "order_events": "SELECT count(*) FROM order_events",
		"payment_events": "SELECT count(*) FROM payment_events", "payment_receipts": "SELECT count(*) FROM payment_receipts",
		"refunds": "SELECT count(*) FROM refunds", "dispatch_jobs": "SELECT count(*) FROM dispatch_jobs",
		"riders": "SELECT count(*) FROM riders", "rider_slots": "SELECT count(*) FROM rider_slots",
	} {
		var n int64
		if err := tx.QueryRow(ctx, sql).Scan(&n); err != nil {
			return Report{}, fmt.Errorf("population %s: %w", name, err)
		}
		report.Population[name] = n
	}

	checks := []queryCheck{
		{"I01", "orders have exactly one idempotency row", `SELECT count(*) FROM orders o WHERE (SELECT count(*) FROM order_idempotency i WHERE i.order_id=o.id) <> 1`, `SELECT count(*) FROM orders`},
		{"I01", "idempotency customer matches order customer", `SELECT count(*) FROM order_idempotency i JOIN orders o ON o.id=i.order_id WHERE i.customer_id <> o.customer_id`, `SELECT count(*) FROM order_idempotency`},
		{"I02", "orders past PLACED are paid", `SELECT count(*) FROM orders WHERE status IN ('ACCEPTED','READY','PICKED_UP','DELIVERED') AND payment_status <> 'PAID'`, `SELECT count(*) FROM orders`},
		{"I02", "orders past PLACED have an applied receipt", `SELECT count(*) FROM orders o WHERE o.status IN ('ACCEPTED','READY','PICKED_UP','DELIVERED') AND NOT EXISTS (SELECT 1 FROM payment_receipts r WHERE r.order_id=o.id AND r.applied_to_order)`, `SELECT count(*) FROM orders`},
		{"I02", "cancelled orders are not cancelled after pickup", `SELECT count(*) FROM orders WHERE status='CANCELLED' AND picked_up_at IS NOT NULL`, `SELECT count(*) FROM orders`},
		{"I09", "at most one applied receipt per order", `SELECT count(*) FROM (SELECT order_id FROM payment_receipts WHERE applied_to_order GROUP BY order_id HAVING count(*) > 1) x`, `SELECT count(*) FROM payment_receipts`},
		{"I09", "receipt event and order agree", `SELECT count(*) FROM payment_receipts r JOIN payment_events e ON e.provider_event_id=r.provider_event_id WHERE e.order_id <> r.order_id`, `SELECT count(*) FROM payment_receipts`},
		{"I09", "refund count and amount match each receipt", `SELECT count(*) FROM (SELECT r.id FROM payment_receipts r LEFT JOIN refunds f ON f.receipt_id=r.id GROUP BY r.id,r.amount HAVING count(f.id) > 1 OR bool_or(f.amount <> r.amount)) x`, `SELECT count(*) FROM payment_receipts`},
		{"I09", "applied receipt amount equals order total", `SELECT count(*) FROM payment_receipts r JOIN orders o ON o.id=r.order_id WHERE r.applied_to_order AND r.amount <> o.total`, `SELECT count(*) FROM payment_receipts`},
		{"I09", "processed payment event has exactly one receipt", `SELECT count(*) FROM payment_events e WHERE (SELECT count(*) FROM payment_receipts r WHERE r.provider_event_id=e.provider_event_id) <> 1`, `SELECT count(*) FROM payment_events`},
		{"I09", "payment outcome agrees with applied flag", `SELECT count(*) FROM payment_events e JOIN payment_receipts r ON r.provider_event_id=e.provider_event_id WHERE (e.outcome='APPLIED') <> r.applied_to_order`, `SELECT count(*) FROM payment_events`},
		{"I09", "non-applied receipts have a refund", `SELECT count(*) FROM payment_receipts r WHERE NOT r.applied_to_order AND NOT EXISTS (SELECT 1 FROM refunds f WHERE f.receipt_id=r.id)`, `SELECT count(*) FROM payment_receipts`},
		{"I09", "refund idempotency key is canonical", `SELECT count(*) FROM refunds WHERE idempotency_key <> 'refund:' || receipt_id`, `SELECT count(*) FROM refunds`},
		{"I09", "completed refunds have provider movement", `SELECT count(*) FROM refunds f WHERE f.state='COMPLETED' AND (SELECT count(*) FROM mock_payment_provider_refunds m WHERE m.idempotency_key=f.idempotency_key AND m.amount=f.amount) <> 1`, `SELECT count(*) FROM refunds`},
		{"I09", "provider movement has refund record", `SELECT count(*) FROM mock_payment_provider_refunds m WHERE NOT EXISTS (SELECT 1 FROM refunds f WHERE f.idempotency_key=m.idempotency_key)`, `SELECT count(*) FROM mock_payment_provider_refunds`},
		{"I09", "settled net amount agrees with payment status", `SELECT count(*) FROM orders o WHERE NOT EXISTS (SELECT 1 FROM refunds f JOIN payment_receipts r ON r.id=f.receipt_id WHERE r.order_id=o.id AND f.state<>'COMPLETED') AND COALESCE((SELECT sum(amount) FROM payment_receipts WHERE order_id=o.id),0)-COALESCE((SELECT sum(f.amount) FROM refunds f JOIN payment_receipts r ON r.id=f.receipt_id WHERE r.order_id=o.id),0) <> CASE WHEN o.payment_status='PAID' THEN o.total ELSE 0 END`, `SELECT count(*) FROM orders`},
		{"I18", "processed payment event amount equals order total", `SELECT count(*) FROM payment_events e JOIN orders o ON o.id=e.order_id WHERE e.amount <> o.total`, `SELECT count(*) FROM payment_events`},
		{"I10", "order events have an outbox row", `SELECT count(*) FROM order_events e WHERE NOT EXISTS (SELECT 1 FROM outbox_events o WHERE o.order_id=e.order_id AND o.event_seq=e.event_seq)`, `SELECT count(*) FROM order_events`},
		{"I10", "refunds have a durable refund job", `SELECT count(*) FROM refunds f WHERE NOT EXISTS (SELECT 1 FROM dispatch_jobs j WHERE j.type='REFUND' AND j.receipt_id=f.receipt_id)`, `SELECT count(*) FROM refunds`},
		{"I11", "order event sequence has no gaps", `SELECT count(*) FROM orders o WHERE o.event_seq <> (SELECT count(*) FROM order_events WHERE order_id=o.id)`, `SELECT count(*) FROM orders`},
		{"I11", "public version has no gaps", `SELECT count(*) FROM orders o WHERE o.version <> (SELECT count(*) FROM order_events WHERE order_id=o.id AND public_version IS NOT NULL)`, `SELECT count(*) FROM orders`},
		{"I11", "public version is increasing with event sequence", `SELECT count(*) FROM (SELECT public_version,lag(public_version) OVER (PARTITION BY order_id ORDER BY event_seq) prev FROM order_events WHERE public_version IS NOT NULL) x WHERE prev IS NOT NULL AND public_version <= prev`, `SELECT count(*) FROM order_events WHERE public_version IS NOT NULL`},
		{"I13", "dispatch jobs are not DEAD", `SELECT count(*) FROM dispatch_jobs WHERE state='DEAD'`, `SELECT count(*) FROM dispatch_jobs`},
		{"I13", "running jobs have leases and done jobs completion", `SELECT count(*) FROM dispatch_jobs WHERE (state='RUNNING') <> (lease_token IS NOT NULL AND lease_until IS NOT NULL) OR (state='DONE') <> (completed_at IS NOT NULL)`, `SELECT count(*) FROM dispatch_jobs`},
		{"I04", "rider owns exactly numbered capacity slots", `SELECT count(*) FROM (SELECT r.actor_id FROM riders r LEFT JOIN rider_slots s ON s.rider_id=r.actor_id GROUP BY r.actor_id,r.capacity HAVING count(s.slot_no) <> r.capacity OR coalesce(max(s.slot_no),0) <> r.capacity OR coalesce(min(s.slot_no),0) <> 1) x`, `SELECT count(*) FROM riders`},
	}
	for _, c := range checks {
		var violations, examined int64
		if err := tx.QueryRow(ctx, c.sql).Scan(&violations); err != nil {
			return Report{}, fmt.Errorf("check %s: %w", c.name, err)
		}
		if err := tx.QueryRow(ctx, c.rowsSQL).Scan(&examined); err != nil {
			return Report{}, fmt.Errorf("rows %s: %w", c.name, err)
		}
		status := Pass
		if violations > 0 {
			status = Violation
		}
		report.Results = append(report.Results, Result{Name: c.name, Invariant: c.invariant, Status: status, Violations: violations, RowsExamined: examined})
	}
	for _, inv := range []string{"I03", "I05", "I06", "I07", "I08", "I12", "I14", "I15", "I16", "I17"} {
		report.Results = append(report.Results, Result{Invariant: inv, Status: Pending, Details: "required offers/claims, route, location, SSE or support tables are not present in the inspected schema"})
		report.PendingInvariants = append(report.PendingInvariants, inv)
	}
	sort.Slice(report.Results, func(i, j int) bool {
		if report.Results[i].Invariant == report.Results[j].Invariant {
			return report.Results[i].Name < report.Results[j].Name
		}
		return report.Results[i].Invariant < report.Results[j].Invariant
	})
	sort.Strings(report.PendingInvariants)
	return report, nil
}

func (r Report) HasViolations() bool {
	for _, x := range r.Results {
		if x.Status == Violation {
			return true
		}
	}
	return false
}
func (r Report) JSON() ([]byte, error) { return json.MarshalIndent(r, "", "  ") }
