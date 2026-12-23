-- Database-side accounting for one isolated scenario run (P3-01).
-- Run against a fresh database that contains exactly one simulator run.
-- Read-only. Every count comes from authoritative PostgreSQL state, independent
-- of the simulator's own client-side counters.
\pset footer off
SELECT 'orders_total' AS what, count(*) AS n FROM orders
UNION ALL SELECT 'idempotency_rows', count(*) FROM order_idempotency
UNION ALL SELECT 'orders_paid', count(*) FROM orders WHERE payment_status='PAID'
UNION ALL SELECT 'payment_events', count(*) FROM payment_events
UNION ALL SELECT 'payment_receipts_applied', count(*) FROM payment_receipts WHERE applied_to_order
UNION ALL SELECT 'orders_ever_ready', count(*) FROM orders WHERE ready_at IS NOT NULL
UNION ALL SELECT 'offers_total', count(*) FROM offers
UNION ALL SELECT 'orders_ever_offered', count(DISTINCT order_id) FROM offers
UNION ALL SELECT 'offers_accepted', count(*) FROM offers WHERE state='ACCEPTED'
UNION ALL SELECT 'offers_expired', count(*) FROM offers WHERE state='EXPIRED'
UNION ALL SELECT 'offers_declined', count(*) FROM offers WHERE state='DECLINED'
UNION ALL SELECT 'offers_pending_now', count(*) FROM offers WHERE state='PENDING'
UNION ALL SELECT 'offers_cancelled', count(*) FROM offers WHERE state='CANCELLED'
UNION ALL SELECT 'orders_confirmed_assignment', count(DISTINCT order_id) FROM slot_claims WHERE assigned_at IS NOT NULL
UNION ALL SELECT 'orders_picked_up', count(*) FROM orders WHERE picked_up_at IS NOT NULL
UNION ALL SELECT 'orders_delivered', count(*) FROM orders WHERE status='DELIVERED'
UNION ALL SELECT 'orders_cancelled', count(*) FROM orders WHERE status='CANCELLED'
UNION ALL SELECT 'orders_ready_unassigned_now (queued)', count(*) FROM orders d WHERE d.status='READY' AND NOT EXISTS (SELECT 1 FROM slot_claims c WHERE c.order_id=d.id AND c.state='ASSIGNED')
UNION ALL SELECT 'orders_ready_with_pending_offer_now', count(*) FROM orders d WHERE d.status='READY' AND EXISTS (SELECT 1 FROM offers o WHERE o.order_id=d.id AND o.state='PENDING')
UNION ALL SELECT 'orders_assigned_in_progress_now', count(*) FROM orders d WHERE d.status IN ('READY','PICKED_UP') AND EXISTS (SELECT 1 FROM slot_claims c WHERE c.order_id=d.id AND c.state='ASSIGNED')
UNION ALL SELECT 'live_claims_now', count(*) FROM slot_claims WHERE state IN ('RESERVED','ASSIGNED')
UNION ALL SELECT 'rider_capacity_total', coalesce(sum(capacity),0) FROM riders
UNION ALL SELECT 'riders_over_capacity_now', count(*) FROM (SELECT c.rider_id FROM slot_claims c JOIN riders r ON r.actor_id=c.rider_id WHERE c.state IN ('RESERVED','ASSIGNED') GROUP BY c.rider_id, r.capacity HAVING count(*) > r.capacity) x
UNION ALL SELECT 'dispatch_jobs_unfinished', count(*) FROM dispatch_jobs WHERE state IN ('QUEUED','RUNNING')
UNION ALL SELECT 'dispatch_jobs_dead', count(*) FROM dispatch_jobs WHERE state='DEAD'
UNION ALL SELECT 'outbox_unpublished', count(*) FROM outbox_events WHERE published_at IS NULL;

-- Order status distribution.
SELECT status, count(*) FROM orders GROUP BY status ORDER BY status;

-- READY -> first offer and READY -> confirmed assignment, from DB timestamps (ms).
WITH f AS (
  SELECT d.id, d.ready_at, min(o.created_at) AS first_offer, min(c.assigned_at) AS assigned
  FROM orders d LEFT JOIN offers o ON o.order_id=d.id LEFT JOIN slot_claims c ON c.order_id=d.id AND c.assigned_at IS NOT NULL
  WHERE d.ready_at IS NOT NULL GROUP BY d.id, d.ready_at)
SELECT 'ready_to_first_offer_ms' AS metric, count(first_offer) AS n,
  round(percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM first_offer-ready_at)*1000)::numeric,1) AS p50,
  round(percentile_cont(0.95) WITHIN GROUP (ORDER BY extract(epoch FROM first_offer-ready_at)*1000)::numeric,1) AS p95,
  round(percentile_cont(0.99) WITHIN GROUP (ORDER BY extract(epoch FROM first_offer-ready_at)*1000)::numeric,1) AS p99,
  round(max(extract(epoch FROM first_offer-ready_at)*1000)::numeric,1) AS max
FROM f WHERE first_offer IS NOT NULL
UNION ALL
SELECT 'ready_to_assignment_ms', count(assigned),
  round(percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM assigned-ready_at)*1000)::numeric,1),
  round(percentile_cont(0.95) WITHIN GROUP (ORDER BY extract(epoch FROM assigned-ready_at)*1000)::numeric,1),
  round(percentile_cont(0.99) WITHIN GROUP (ORDER BY extract(epoch FROM assigned-ready_at)*1000)::numeric,1),
  round(max(extract(epoch FROM assigned-ready_at)*1000)::numeric,1)
FROM f WHERE assigned IS NOT NULL;
