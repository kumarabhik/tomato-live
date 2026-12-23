-- Independent read-only invariant checks for the P1 dispatch schema (batch 3,
-- ROADMAP P1-01..P1-10; batch 4 adds assignment, stop-plan, delivery and
-- offline-revocation checks for P1-11..P1-15). Every "violations" value must be 0.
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
  WHERE type IN ('offer_created','offer_expired','offer_declined') AND public_version IS NOT NULL
UNION ALL
SELECT 'D06 assignment events that did not bump the public version', count(*) FROM order_events
  WHERE type IN ('assignment_confirmed','assignment_revoked') AND public_version IS NULL
UNION ALL
SELECT 'wake: RUNNING without lease (constraint cross-check)', count(*) FROM wake_events
  WHERE state = 'RUNNING' AND (lease_token IS NULL OR lease_until IS NULL)
UNION ALL
SELECT 'stops: duplicate active stop per order and type', count(*) FROM (
  SELECT order_id, type FROM route_stops WHERE active GROUP BY 1,2 HAVING count(*) > 1) x
UNION ALL
SELECT 'I06 ACCEPTED offers whose claim was never assigned or assigned at another time', count(*) FROM offers o
  JOIN slot_claims c ON c.offer_id = o.id
  WHERE o.state = 'ACCEPTED' AND (c.assigned_at IS DISTINCT FROM o.accepted_at OR c.release_reason IN ('EXPIRED','DECLINED'))
UNION ALL
SELECT 'I06 PICKED_UP orders without exactly one live ASSIGNED claim', count(*) FROM orders d
  WHERE d.status = 'PICKED_UP' AND (SELECT count(*) FROM slot_claims c WHERE c.order_id = d.id AND c.state = 'ASSIGNED') <> 1
UNION ALL
SELECT 'I08 DELIVERED orders without exactly one claim released DELIVERED', count(*) FROM orders d
  WHERE d.status = 'DELIVERED' AND (SELECT count(*) FROM slot_claims c WHERE c.order_id = d.id AND c.release_reason = 'DELIVERED') <> 1
UNION ALL
SELECT 'I08 claims released DELIVERED on orders that are not DELIVERED', count(*) FROM slot_claims c JOIN orders d ON d.id = c.order_id
  WHERE c.release_reason = 'DELIVERED' AND d.status <> 'DELIVERED'
UNION ALL
SELECT 'I08 terminal orders with active stops', count(*) FROM route_stops s JOIN orders d ON d.id = s.order_id
  WHERE s.active AND d.status IN ('DELIVERED','CANCELLED')
UNION ALL
SELECT 'I17 active stops whose claim is not a live ASSIGNED claim of that rider and order', count(*) FROM route_stops s
  LEFT JOIN slot_claims c ON c.id = s.claim_id
  WHERE s.active AND (c.state IS DISTINCT FROM 'ASSIGNED' OR c.rider_id <> s.rider_id OR c.order_id <> s.order_id)
UNION ALL
SELECT 'I17 ASSIGNED READY orders without exactly an active PICKUP and DROPOFF', count(*) FROM slot_claims c JOIN orders d ON d.id = c.order_id
  WHERE c.state = 'ASSIGNED' AND d.status = 'READY' AND (
    (SELECT count(*) FROM route_stops s WHERE s.claim_id = c.id AND s.active AND s.type = 'PICKUP') <> 1 OR
    (SELECT count(*) FROM route_stops s WHERE s.claim_id = c.id AND s.active AND s.type = 'DROPOFF') <> 1)
UNION ALL
SELECT 'I17 ASSIGNED PICKED_UP orders without exactly one active DROPOFF and no PICKUP', count(*) FROM slot_claims c JOIN orders d ON d.id = c.order_id
  WHERE c.state = 'ASSIGNED' AND d.status = 'PICKED_UP' AND (
    (SELECT count(*) FROM route_stops s WHERE s.claim_id = c.id AND s.active AND s.type = 'PICKUP') <> 0 OR
    (SELECT count(*) FROM route_stops s WHERE s.claim_id = c.id AND s.active AND s.type = 'DROPOFF') <> 1)
UNION ALL
SELECT 'I17 active pickup not before its dropoff', count(*) FROM route_stops p JOIN route_stops q
  ON q.order_id = p.order_id AND q.active AND q.type = 'DROPOFF'
  WHERE p.active AND p.type = 'PICKUP' AND p.position >= q.position
UNION ALL
SELECT 'I17 riders whose active stop positions are not 0..n-1', count(*) FROM (
  SELECT rider_id FROM (SELECT rider_id, position, row_number() OVER (PARTITION BY rider_id ORDER BY position) - 1 AS want
                        FROM route_stops WHERE active) x WHERE position <> want GROUP BY rider_id) y
UNION ALL
SELECT 'I17 inactive stops without an end reason (constraint cross-check)', count(*) FROM route_stops
  WHERE NOT active AND (end_reason IS NULL OR completed_at IS NULL)
UNION ALL
SELECT 'I15 assignments revoked at or after pickup', count(*) FROM slot_claims c JOIN orders d ON d.id = c.order_id
  WHERE c.release_reason = 'OFFLINE_REVOKED' AND d.picked_up_at IS NOT NULL AND d.picked_up_at <= c.released_at
UNION ALL
SELECT 'I15 revoked rider offered the same order again', count(*) FROM offers o
  WHERE EXISTS (SELECT 1 FROM slot_claims c WHERE c.order_id = o.order_id AND c.rider_id = o.rider_id
                AND c.release_reason = 'OFFLINE_REVOKED' AND c.released_at <= o.created_at)
UNION ALL
SELECT 'W01 release wakes that disagree with their claim (rider, reason, released)', count(*) FROM wake_events w
  JOIN slot_claims c ON c.id = w.claim_id
  WHERE w.rider_id <> c.rider_id OR c.state <> 'RELEASED' OR w.release_reason <> c.release_reason
UNION ALL
SELECT 'W02 RECONNECT wakes with a claim, or release wakes without one', count(*) FROM wake_events
  WHERE (release_reason = 'RECONNECT') <> (claim_id IS NULL)
UNION ALL
SELECT 'W03 CONSUMED wakes whose scheduled job is not a DISPATCH_ORDER job', count(*) FROM wake_events w
  WHERE w.state = 'CONSUMED' AND NOT EXISTS (SELECT 1 FROM dispatch_jobs j WHERE j.id = w.scheduled_job_id AND j.type = 'DISPATCH_ORDER')
UNION ALL
SELECT 'W04 riders with more than one unfinished RECONNECT wake (index cross-check)', count(*) FROM (
  SELECT rider_id FROM wake_events WHERE release_reason = 'RECONNECT' AND state IN ('QUEUED','RUNNING')
  GROUP BY rider_id HAVING count(*) > 1) x
UNION ALL
SELECT 'W05 finished wakes without an outcome reason', count(*) FROM wake_events
  WHERE state IN ('CONSUMED','NO_ELIGIBLE_WORK','OBSOLETE','DEAD') AND outcome_reason IS NULL
UNION ALL
SELECT 'P5 route proposals whose order or rider differs from their offer', count(*) FROM route_proposals p
  JOIN offers o ON o.id = p.offer_id WHERE p.order_id <> o.order_id OR p.rider_id <> o.rider_id
UNION ALL
SELECT 'P5 decided route proposals whose offer was never accepted', count(*) FROM route_proposals p
  JOIN offers o ON o.id = p.offer_id WHERE p.outcome IS NOT NULL AND o.accepted_at IS NULL
UNION ALL
SELECT 'P5 accepted offers with an undecided route proposal', count(*) FROM route_proposals p
  JOIN offers o ON o.id = p.offer_id WHERE p.outcome IS NULL AND o.accepted_at IS NOT NULL;

\echo '== P1 population (context, not violations) =='
SELECT 'offers' AS what, state, count(*) FROM offers GROUP BY state
UNION ALL SELECT 'slot_claims', state || coalesce(':' || release_reason, ''), count(*) FROM slot_claims GROUP BY 2
UNION ALL SELECT 'wake_events', state || ':' || release_reason, count(*) FROM wake_events GROUP BY 2
UNION ALL SELECT 'route_stops', CASE WHEN active THEN 'ACTIVE:' || type ELSE 'ENDED:' || end_reason END, count(*) FROM route_stops GROUP BY 2
UNION ALL SELECT 'orders', status, count(*) FROM orders GROUP BY status
UNION ALL SELECT 'dispatch_jobs', type || ':' || state, count(*) FROM dispatch_jobs WHERE type IN ('DISPATCH_ORDER','EXPIRE_OFFER') GROUP BY 2
UNION ALL SELECT 'route_proposals', engine || ':' || coalesce(outcome, 'UNDECIDED'), count(*) FROM route_proposals GROUP BY 2
ORDER BY 1, 2;
