-- Independent read-only invariant checks for the P1 dispatch schema (batch 3,
-- ROADMAP P1-01..P1-10). Every "violations" value must be 0.
-- Run after p0_invariants.sql: psql -f tests/sql/p1_invariants.sql
-- The integration suite executes this same file (tests/integration) after
-- every dispatch race test, so the SQL is the single source of truth.
\pset footer off
\echo '== P1 dispatch invariant checks (each violations column must be 0) =='

SELECT 'I03 orders with more than one live claim' AS check, count(*) AS violations FROM (
  SELECT order_id FROM slot_claims WHERE state IN ('RESERVED','ASSIGNED') GROUP BY order_id HAVING count(*) > 1) x
UNION ALL
SELECT 'I03 orders with more than one PENDING offer', count(*) FROM (
  SELECT order_id FROM offers WHERE state = 'PENDING' GROUP BY order_id HAVING count(*) > 1) x
UNION ALL
SELECT 'I04 physical slots with more than one live claim', count(*) FROM (
  SELECT rider_id, slot_no FROM slot_claims WHERE state IN ('RESERVED','ASSIGNED') GROUP BY 1,2 HAVING count(*) > 1) x
UNION ALL
SELECT 'I04 riders with more live claims than capacity', count(*) FROM (
  SELECT c.rider_id FROM slot_claims c JOIN riders r ON r.actor_id = c.rider_id
  WHERE c.state IN ('RESERVED','ASSIGNED') GROUP BY c.rider_id, r.capacity HAVING count(*) > r.capacity) x
UNION ALL
SELECT 'I04 live claims on a slot number above rider capacity', count(*) FROM slot_claims c JOIN riders r ON r.actor_id = c.rider_id
  WHERE c.state IN ('RESERVED','ASSIGNED') AND c.slot_no > r.capacity
UNION ALL
SELECT 'I05 PENDING offers without exactly one matching RESERVED claim', count(*) FROM offers o
  WHERE o.state = 'PENDING' AND (SELECT count(*) FROM slot_claims c
    WHERE c.offer_id = o.id AND c.order_id = o.order_id AND c.rider_id = o.rider_id AND c.slot_no = o.slot_no AND c.state = 'RESERVED') <> 1
UNION ALL
SELECT 'I05 RESERVED claims whose offer is not PENDING', count(*) FROM slot_claims c JOIN offers o ON o.id = c.offer_id
  WHERE c.state = 'RESERVED' AND o.state <> 'PENDING'
UNION ALL
SELECT 'I06 ASSIGNED claims without an ACCEPTED offer or outside READY/PICKED_UP', count(*) FROM slot_claims c
  JOIN offers o ON o.id = c.offer_id JOIN orders d ON d.id = c.order_id
  WHERE c.state = 'ASSIGNED' AND (o.state <> 'ACCEPTED' OR d.status NOT IN ('READY','PICKED_UP'))
UNION ALL
SELECT 'I07 offers accepted at or after their deadline', count(*) FROM offers WHERE accepted_at IS NOT NULL AND accepted_at >= expires_at
UNION ALL
SELECT 'I08 terminal orders holding a live claim', count(*) FROM slot_claims c JOIN orders d ON d.id = c.order_id
  WHERE c.state IN ('RESERVED','ASSIGNED') AND d.status IN ('DELIVERED','CANCELLED')
UNION ALL
SELECT 'I08 PENDING offers on orders that are not READY+PAID', count(*) FROM offers o JOIN orders d ON d.id = o.order_id
  WHERE o.state = 'PENDING' AND (d.status <> 'READY' OR d.payment_status <> 'PAID')
UNION ALL
SELECT 'I08 released claims with release before reservation', count(*) FROM slot_claims WHERE released_at < reserved_at
UNION ALL
SELECT 'I10 PENDING offers without their EXPIRE_OFFER job due by the deadline', count(*) FROM offers o
  WHERE o.state = 'PENDING' AND NOT EXISTS (SELECT 1 FROM dispatch_jobs j
    WHERE j.type = 'EXPIRE_OFFER' AND j.offer_id = o.id AND j.dedup_key = 'expire:' || o.id::text
      AND j.run_at <= o.expires_at + interval '5 seconds')
UNION ALL
SELECT 'I10 READY orders without a dispatch job for their current generation', count(*) FROM orders d
  WHERE d.status = 'READY' AND NOT EXISTS (SELECT 1 FROM dispatch_jobs j
    WHERE j.type = 'DISPATCH_ORDER' AND j.order_id = d.id AND j.expected_generation = d.dispatch_generation)
UNION ALL
SELECT 'I10 released claims without a durable wake event', count(*) FROM slot_claims c
  WHERE c.state = 'RELEASED' AND NOT EXISTS (SELECT 1 FROM wake_events w WHERE w.claim_id = c.id AND w.source_key = 'release:' || c.id::text)
UNION ALL
SELECT 'I13 offers or jobs ahead of their order generation', count(*) FROM (
  SELECT o.id FROM offers o JOIN orders d ON d.id = o.order_id WHERE o.generation > d.dispatch_generation
  UNION ALL
  SELECT j.id FROM dispatch_jobs j JOIN orders d ON d.id = j.order_id
  WHERE j.expected_generation IS NOT NULL AND j.expected_generation > d.dispatch_generation) x
UNION ALL
SELECT 'I13 READY/later orders that never got a dispatch generation', count(*) FROM orders
  WHERE status IN ('READY','PICKED_UP','DELIVERED') AND dispatch_generation < 1
UNION ALL
SELECT 'D08 offers to a rider outside the restaurant cohort (non-fallback)', count(*) FROM offers o
  JOIN orders d ON d.id = o.order_id JOIN actors ra ON ra.id = d.restaurant_id JOIN actors rr ON rr.id = o.rider_id
  WHERE rr.cohort_id IS DISTINCT FROM ra.cohort_id
    AND NOT (ra.cohort_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM actors x WHERE x.cohort_id = ra.cohort_id AND x.role = 'rider'))
UNION ALL
SELECT 'D04 offer lifetime is not the 30 s contract', count(*) FROM offers WHERE expires_at - created_at <> interval '30 seconds'
UNION ALL
SELECT 'history: offers that left PENDING without an end/accept time (constraint cross-check)', count(*) FROM offers
  WHERE (state IN ('EXPIRED','DECLINED','CANCELLED') AND ended_at IS NULL) OR (state = 'ACCEPTED' AND accepted_at IS NULL)
UNION ALL
SELECT 'history: claims RELEASED without a reason (constraint cross-check)', count(*) FROM slot_claims
  WHERE state = 'RELEASED' AND (release_reason IS NULL OR released_at IS NULL)
UNION ALL
SELECT 'D06 offer audit events that bumped the public version', count(*) FROM order_events
  WHERE type IN ('offer_created','offer_expired') AND public_version IS NOT NULL
UNION ALL
SELECT 'wake: RUNNING without lease (constraint cross-check)', count(*) FROM wake_events
  WHERE state = 'RUNNING' AND (lease_token IS NULL OR lease_until IS NULL)
UNION ALL
SELECT 'stops: duplicate active stop per order and type', count(*) FROM (
  SELECT order_id, type FROM route_stops WHERE active GROUP BY 1,2 HAVING count(*) > 1) x;

\echo '== P1 population (context, not violations) =='
SELECT 'offers' AS what, state, count(*) FROM offers GROUP BY state
UNION ALL SELECT 'slot_claims', state || coalesce(':' || release_reason, ''), count(*) FROM slot_claims GROUP BY 2
UNION ALL SELECT 'wake_events', state, count(*) FROM wake_events GROUP BY state
UNION ALL SELECT 'dispatch_jobs', type || ':' || state, count(*) FROM dispatch_jobs WHERE type IN ('DISPATCH_ORDER','EXPIRE_OFFER') GROUP BY 2
ORDER BY 1, 2;
