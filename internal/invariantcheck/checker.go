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
		"offers": "SELECT count(*) FROM offers", "slot_claims": "SELECT count(*) FROM slot_claims",
		"wake_events": "SELECT count(*) FROM wake_events", "route_stops": "SELECT count(*) FROM route_stops",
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
		{"I03", "at most one live claim per order", `SELECT count(*) FROM (SELECT order_id FROM slot_claims WHERE state IN ('RESERVED','ASSIGNED') GROUP BY order_id HAVING count(*) > 1) x`, `SELECT count(*) FROM slot_claims`},
		{"I03", "at most one pending offer per order", `SELECT count(*) FROM (SELECT order_id FROM offers WHERE state='PENDING' GROUP BY order_id HAVING count(*) > 1) x`, `SELECT count(*) FROM offers`},
		{"I04", "at most one live claim per physical slot", `SELECT count(*) FROM (SELECT rider_id,slot_no FROM slot_claims WHERE state IN ('RESERVED','ASSIGNED') GROUP BY rider_id,slot_no HAVING count(*) > 1) x`, `SELECT count(*) FROM slot_claims`},
		{"I04", "live claims stay within rider capacity", `SELECT count(*) FROM slot_claims c JOIN riders r ON r.actor_id=c.rider_id WHERE c.state IN ('RESERVED','ASSIGNED') AND c.slot_no > r.capacity`, `SELECT count(*) FROM slot_claims`},
		{"I05", "pending offers have one matching reserved claim", `SELECT count(*) FROM offers o WHERE o.state='PENDING' AND (SELECT count(*) FROM slot_claims c WHERE c.offer_id=o.id AND c.order_id=o.order_id AND c.rider_id=o.rider_id AND c.slot_no=o.slot_no AND c.state='RESERVED') <> 1`, `SELECT count(*) FROM offers`},
		{"I05", "reserved claims point to pending offers", `SELECT count(*) FROM slot_claims c JOIN offers o ON o.id=c.offer_id WHERE c.state='RESERVED' AND o.state <> 'PENDING'`, `SELECT count(*) FROM slot_claims`},
		{"I06", "assigned claims have accepted offers and legal order state", `SELECT count(*) FROM slot_claims c JOIN offers o ON o.id=c.offer_id JOIN orders d ON d.id=c.order_id WHERE c.state='ASSIGNED' AND (o.state <> 'ACCEPTED' OR d.status NOT IN ('READY','PICKED_UP'))`, `SELECT count(*) FROM slot_claims`},
		{"I06", "accepted offers have matching assignment history", `SELECT count(*) FROM offers o JOIN slot_claims c ON c.offer_id=o.id WHERE o.state='ACCEPTED' AND (c.assigned_at IS DISTINCT FROM o.accepted_at OR c.release_reason IN ('EXPIRED','DECLINED'))`, `SELECT count(*) FROM offers`},
		{"I06", "picked-up orders have one live assigned claim", `SELECT count(*) FROM orders d WHERE d.status='PICKED_UP' AND (SELECT count(*) FROM slot_claims c WHERE c.order_id=d.id AND c.state='ASSIGNED') <> 1`, `SELECT count(*) FROM orders`},
		{"I07", "accepted offers are strictly before expiry", `SELECT count(*) FROM offers WHERE accepted_at IS NOT NULL AND accepted_at >= expires_at`, `SELECT count(*) FROM offers`},
		{"I08", "terminal orders have no live claim", `SELECT count(*) FROM slot_claims c JOIN orders d ON d.id=c.order_id WHERE c.state IN ('RESERVED','ASSIGNED') AND d.status IN ('DELIVERED','CANCELLED')`, `SELECT count(*) FROM slot_claims`},
		{"I08", "pending offers require READY and PAID orders", `SELECT count(*) FROM offers o JOIN orders d ON d.id=o.order_id WHERE o.state='PENDING' AND (d.status <> 'READY' OR d.payment_status <> 'PAID')`, `SELECT count(*) FROM offers`},
		{"I08", "released claims have release after reservation", `SELECT count(*) FROM slot_claims WHERE state='RELEASED' AND released_at < reserved_at`, `SELECT count(*) FROM slot_claims`},
		{"I08", "delivered orders have a delivered release", `SELECT count(*) FROM orders d WHERE d.status='DELIVERED' AND (SELECT count(*) FROM slot_claims c WHERE c.order_id=d.id AND c.release_reason='DELIVERED') <> 1`, `SELECT count(*) FROM orders`},
		{"I08", "delivered release belongs to delivered order", `SELECT count(*) FROM slot_claims c JOIN orders d ON d.id=c.order_id WHERE c.release_reason='DELIVERED' AND d.status <> 'DELIVERED'`, `SELECT count(*) FROM slot_claims`},
		{"I08", "terminal orders have no active route stops", `SELECT count(*) FROM route_stops s JOIN orders d ON d.id=s.order_id WHERE s.active AND d.status IN ('DELIVERED','CANCELLED')`, `SELECT count(*) FROM route_stops`},
		{"I10", "pending offers have an expiry job", `SELECT count(*) FROM offers o WHERE o.state='PENDING' AND NOT EXISTS (SELECT 1 FROM dispatch_jobs j WHERE j.type='EXPIRE_OFFER' AND j.offer_id=o.id AND j.dedup_key='expire:'||o.id::text)`, `SELECT count(*) FROM offers`},
		{"I10", "released claims have a durable wake event", `SELECT count(*) FROM slot_claims c WHERE c.state='RELEASED' AND NOT EXISTS (SELECT 1 FROM wake_events w WHERE w.claim_id=c.id)`, `SELECT count(*) FROM slot_claims`},
		{"I13", "offer/job generation is not ahead of order", `SELECT count(*) FROM (SELECT o.id FROM offers o JOIN orders d ON d.id=o.order_id WHERE o.generation > d.dispatch_generation UNION ALL SELECT j.order_id FROM dispatch_jobs j JOIN orders d ON d.id=j.order_id WHERE j.type='DISPATCH_ORDER' AND j.expected_generation > d.dispatch_generation) x`, `SELECT count(*) FROM offers`},
		{"I15", "offline revoke never occurs at or after pickup", `SELECT count(*) FROM slot_claims c JOIN orders d ON d.id=c.order_id WHERE c.release_reason='OFFLINE_REVOKED' AND d.status IN ('PICKED_UP','DELIVERED')`, `SELECT count(*) FROM slot_claims`},
		{"I15", "revoked rider is not offered same order again", `SELECT count(*) FROM offers o WHERE EXISTS (SELECT 1 FROM slot_claims c WHERE c.order_id=o.order_id AND c.rider_id=o.rider_id AND c.release_reason='OFFLINE_REVOKED' AND c.released_at < o.created_at)`, `SELECT count(*) FROM offers`},
		{"I17", "active route stops have unique order/type", `SELECT count(*) FROM (SELECT order_id,type FROM route_stops WHERE active GROUP BY order_id,type HAVING count(*) > 1) x`, `SELECT count(*) FROM route_stops`},
		{"I17", "active stops match live claim identity", `SELECT count(*) FROM route_stops s LEFT JOIN slot_claims c ON c.id=s.claim_id WHERE s.active AND (c.id IS NULL OR c.state <> 'ASSIGNED' OR c.order_id <> s.order_id OR c.rider_id <> s.rider_id)`, `SELECT count(*) FROM route_stops`},
		{"I17", "READY assigned orders have pickup and dropoff stops", `SELECT count(*) FROM slot_claims c JOIN orders d ON d.id=c.order_id WHERE c.state='ASSIGNED' AND d.status='READY' AND ((SELECT count(*) FROM route_stops s WHERE s.claim_id=c.id AND s.active AND s.type='PICKUP') <> 1 OR (SELECT count(*) FROM route_stops s WHERE s.claim_id=c.id AND s.active AND s.type='DROPOFF') <> 1)`, `SELECT count(*) FROM slot_claims`},
		{"I17", "PICKED_UP assigned orders have only dropoff stop", `SELECT count(*) FROM slot_claims c JOIN orders d ON d.id=c.order_id WHERE c.state='ASSIGNED' AND d.status='PICKED_UP' AND ((SELECT count(*) FROM route_stops s WHERE s.claim_id=c.id AND s.active AND s.type='PICKUP') <> 0 OR (SELECT count(*) FROM route_stops s WHERE s.claim_id=c.id AND s.active AND s.type='DROPOFF') <> 1)`, `SELECT count(*) FROM slot_claims`},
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
	pending := map[string]string{
		"I12": "location freshness and SSE visibility are Redis/stream-backed and are not queryable by this SQL checker",
		"I14": "support tools and evidence are not represented in the inspected relational schema",
		"I16": "full session-epoch behavior requires Redis and API checks; only the rider session_epoch column is queryable here",
	}
	for _, inv := range []string{"I12", "I14", "I16"} {
		report.Results = append(report.Results, Result{Invariant: inv, Status: Pending, Details: pending[inv]})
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
