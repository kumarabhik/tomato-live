-- Independent read-only invariant checks for the P0 schema (batches 1-2).
-- Every "violation" query must return 0. Run: psql -f tests/sql/p0_invariants.sql
-- This is a precursor to the full invariant checker (P3-02), not a replacement.
\pset footer off
\echo '== P0 invariant checks (each violations column must be 0) =='

SELECT 'I04 riders whose slots are not exactly 1..capacity' AS check, count(*) AS violations FROM (
  SELECT r.actor_id FROM riders r LEFT JOIN rider_slots s ON s.rider_id = r.actor_id
  GROUP BY r.actor_id, r.capacity
  HAVING count(s.slot_no) <> r.capacity OR coalesce(max(s.slot_no),0) <> r.capacity OR coalesce(min(s.slot_no),0) <> 1) x
UNION ALL
SELECT 'identity: role rows referencing wrong-role actors', count(*) FROM (
  SELECT r.actor_id FROM riders r JOIN actors a ON a.id=r.actor_id WHERE a.role <> 'rider'
  UNION ALL SELECT x.actor_id FROM restaurants x JOIN actors a ON a.id=x.actor_id WHERE a.role <> 'restaurant'
  UNION ALL SELECT c.actor_id FROM customers c JOIN actors a ON a.id=c.actor_id WHERE a.role <> 'customer') y
UNION ALL
SELECT 'identity: READY-cohort actors missing their role row', count(*) FROM actors a JOIN eval_cohorts c ON c.id=a.cohort_id AND c.status='READY'
  WHERE (a.role='rider' AND NOT EXISTS (SELECT 1 FROM riders WHERE actor_id=a.id))
     OR (a.role='restaurant' AND NOT EXISTS (SELECT 1 FROM restaurants WHERE actor_id=a.id))
     OR (a.role='customer' AND NOT EXISTS (SELECT 1 FROM customers WHERE actor_id=a.id))
UNION ALL
SELECT 'eval: cohort actor counts differ from recorded counts', count(*) FROM eval_cohorts c
  WHERE c.status='READY' AND (c.rider_count, c.restaurant_count, c.customer_count) <>
   ((SELECT count(*) FROM actors WHERE cohort_id=c.id AND role='rider')::int,
    (SELECT count(*) FROM actors WHERE cohort_id=c.id AND role='restaurant')::int,
    (SELECT count(*) FROM actors WHERE cohort_id=c.id AND role='customer')::int)
UNION ALL
SELECT 'eval: restaurant pickup not exactly at cohort near', count(*) FROM restaurants r
  JOIN actors a ON a.id=r.actor_id JOIN eval_cohorts c ON c.id=a.cohort_id
  WHERE r.pickup_lat <> c.near_lat OR r.pickup_lng <> c.near_lng
UNION ALL
SELECT 'auth: admins inside an eval cohort', count(*) FROM actors WHERE role='admin' AND cohort_id IS NOT NULL
UNION ALL
SELECT 'I01 duplicate (customer, idempotency key)', count(*) FROM (
  SELECT customer_id, idem_key FROM order_idempotency GROUP BY 1,2 HAVING count(*) > 1) x
UNION ALL
SELECT 'I02 orders past PLACED without PAID', count(*) FROM orders
  WHERE status IN ('ACCEPTED','READY','PICKED_UP','DELIVERED') AND payment_status <> 'PAID'
UNION ALL
SELECT 'I02 orders ACCEPTED+ without an applied receipt', count(*) FROM orders o
  WHERE o.status IN ('ACCEPTED','READY','PICKED_UP','DELIVERED')
    AND NOT EXISTS (SELECT 1 FROM payment_receipts r WHERE r.order_id=o.id AND r.applied_to_order)
UNION ALL
SELECT 'I09 orders with more than one applied receipt', count(*) FROM (
  SELECT order_id FROM payment_receipts WHERE applied_to_order GROUP BY 1 HAVING count(*) > 1) x
UNION ALL
SELECT 'I09 receipts whose event belongs to another order', count(*) FROM payment_receipts r
  JOIN payment_events e ON e.provider_event_id = r.provider_event_id WHERE e.order_id <> r.order_id
UNION ALL
SELECT 'I09 refunds per receipt > 1 or amount <> receipt', count(*) FROM (
  SELECT r.id FROM payment_receipts r JOIN refunds f ON f.receipt_id=r.id
  GROUP BY r.id, r.amount HAVING count(*) > 1 OR bool_or(f.amount <> r.amount)) x
UNION ALL
SELECT 'I09 applied receipt amount <> order total', count(*) FROM payment_receipts r JOIN orders o ON o.id=r.order_id
  WHERE r.applied_to_order AND r.amount <> o.total
UNION ALL
SELECT 'I11 duplicate public_version per order', count(*) FROM (
  SELECT order_id, public_version FROM order_events WHERE public_version IS NOT NULL GROUP BY 1,2 HAVING count(*) > 1) x
UNION ALL
SELECT 'I11 orders.event_seq <> max(order_events.event_seq)', count(*) FROM orders o
  WHERE o.event_seq <> coalesce((SELECT max(event_seq) FROM order_events WHERE order_id=o.id), 0)
UNION ALL
SELECT 'I11 orders.version <> max(public_version)', count(*) FROM orders o
  WHERE EXISTS (SELECT 1 FROM order_events WHERE order_id=o.id AND public_version IS NOT NULL)
    AND o.version <> (SELECT max(public_version) FROM order_events WHERE order_id=o.id)
UNION ALL
SELECT 'I11 event_seq gaps (must be 1..event_seq contiguous)', count(*) FROM orders o
  WHERE o.event_seq <> (SELECT count(*) FROM order_events WHERE order_id=o.id)
UNION ALL
SELECT 'I11 public_version gaps (must be 1..version contiguous)', count(*) FROM orders o
  WHERE o.version <> (SELECT count(*) FROM order_events WHERE order_id=o.id AND public_version IS NOT NULL)
UNION ALL
SELECT 'I11 public_version not increasing with event_seq', count(*) FROM (
  SELECT public_version, lag(public_version) OVER (PARTITION BY order_id ORDER BY event_seq) prev
  FROM order_events WHERE public_version IS NOT NULL) x WHERE prev IS NOT NULL AND public_version <= prev
UNION ALL
SELECT 'I10 events without their outbox row', count(*) FROM order_events e
  WHERE NOT EXISTS (SELECT 1 FROM outbox_events o WHERE o.order_id=e.order_id AND o.event_seq=e.event_seq)
UNION ALL
SELECT 'I01 orders without exactly one idempotency row', count(*) FROM orders o
  WHERE (SELECT count(*) FROM order_idempotency i WHERE i.order_id=o.id) <> 1
UNION ALL
SELECT 'I01 idempotency rows with an empty stored response', count(*) FROM order_idempotency WHERE length(response_body) = 0
UNION ALL
SELECT 'I01 idempotency customer <> order customer', count(*) FROM order_idempotency i JOIN orders o ON o.id=i.order_id
  WHERE i.customer_id <> o.customer_id
UNION ALL
SELECT 'I09 processed events without exactly one receipt', count(*) FROM payment_events e
  WHERE (SELECT count(*) FROM payment_receipts r WHERE r.provider_event_id=e.provider_event_id) <> 1
UNION ALL
SELECT 'I09 outcome APPLIED <> receipt applied flag', count(*) FROM payment_events e
  JOIN payment_receipts r ON r.provider_event_id=e.provider_event_id
  WHERE (e.outcome='APPLIED') <> r.applied_to_order
UNION ALL
SELECT 'I09 non-applied receipt without a refund', count(*) FROM payment_receipts r
  WHERE NOT r.applied_to_order AND NOT EXISTS (SELECT 1 FROM refunds f WHERE f.receipt_id=r.id)
UNION ALL
SELECT 'I09 applied receipt refunded but order not cancelled', count(*) FROM payment_receipts r
  JOIN refunds f ON f.receipt_id=r.id JOIN orders o ON o.id=r.order_id
  WHERE r.applied_to_order AND o.status <> 'CANCELLED'
UNION ALL
SELECT 'I09 payment_status inconsistent with applied receipt/refund', count(*) FROM orders o
  LEFT JOIN payment_receipts r ON r.order_id=o.id AND r.applied_to_order
  LEFT JOIN refunds f ON f.receipt_id=r.id
  WHERE NOT ((o.payment_status='PENDING' AND r.id IS NULL)
          OR (o.payment_status='PAID' AND r.id IS NOT NULL AND f.id IS NULL)
          OR (o.payment_status='REFUND_PENDING' AND f.id IS NOT NULL AND f.state<>'COMPLETED')
          OR (o.payment_status='REFUNDED' AND f.state='COMPLETED'))
UNION ALL
SELECT 'I09 refund idempotency key <> refund:<receipt>', count(*) FROM refunds WHERE idempotency_key <> 'refund:' || receipt_id
UNION ALL
SELECT 'I10 refund without its durable REFUND job', count(*) FROM refunds f
  WHERE NOT EXISTS (SELECT 1 FROM dispatch_jobs j WHERE j.type='REFUND' AND j.receipt_id=f.receipt_id)
UNION ALL
SELECT 'I09 completed refund without exactly one mock provider movement', count(*) FROM refunds f
  WHERE f.state='COMPLETED' AND (SELECT count(*) FROM mock_payment_provider_refunds m
                                 WHERE m.idempotency_key=f.idempotency_key AND m.amount=f.amount) <> 1
UNION ALL
SELECT 'I09 mock provider movement without a refund record', count(*) FROM mock_payment_provider_refunds m
  WHERE NOT EXISTS (SELECT 1 FROM refunds f WHERE f.idempotency_key=m.idempotency_key)
UNION ALL
SELECT 'I09 settled net paid wrong (net must be total if live-paid, else 0)', count(*) FROM orders o
  WHERE NOT EXISTS (SELECT 1 FROM refunds f JOIN payment_receipts r ON r.id=f.receipt_id
                    WHERE r.order_id=o.id AND f.state<>'COMPLETED')
    AND COALESCE((SELECT sum(amount) FROM payment_receipts WHERE order_id=o.id),0)
      - COALESCE((SELECT sum(f.amount) FROM refunds f JOIN payment_receipts r ON r.id=f.receipt_id WHERE r.order_id=o.id),0)
     <> CASE WHEN o.payment_status='PAID' THEN o.total ELSE 0 END
UNION ALL
SELECT 'I18 processed payment events whose amount <> order total', count(*) FROM payment_events e
  JOIN orders o ON o.id=e.order_id WHERE e.amount <> o.total
UNION ALL
SELECT 'jobs: RUNNING without lease / DONE without completion (constraint cross-check)', count(*) FROM dispatch_jobs
  WHERE (state='RUNNING') <> (lease_token IS NOT NULL) OR (state='DONE') <> (completed_at IS NOT NULL)
UNION ALL
SELECT 'jobs: DEAD jobs (must be investigated)', count(*) FROM dispatch_jobs WHERE state='DEAD'
UNION ALL
SELECT 'lifecycle: cancelled after pickup', count(*) FROM orders WHERE status='CANCELLED' AND picked_up_at IS NOT NULL
UNION ALL
SELECT 'lifecycle: prep_due_at <> accepted_at + prep estimate', count(*) FROM orders
  WHERE accepted_at IS NOT NULL AND prep_due_at <> accepted_at + make_interval(secs => prep_estimate_seconds);

\echo '== Population (context for the zero counts above) =='
SELECT (SELECT count(*) FROM eval_cohorts WHERE status='READY') AS ready_cohorts,
       (SELECT count(*) FROM eval_cohorts WHERE status<>'READY') AS non_ready_cohorts,
       (SELECT count(*) FROM actors) AS actors,
       (SELECT count(*) FROM riders) AS riders,
       (SELECT count(*) FROM rider_slots) AS slots,
       (SELECT count(*) FROM orders) AS orders,
       (SELECT count(*) FROM order_events) AS order_events,
       (SELECT count(*) FROM order_events WHERE public_version IS NOT NULL) AS public_events,
       (SELECT count(*) FROM outbox_events) AS outbox,
       (SELECT count(*) FROM order_idempotency) AS idempotency_rows;
SELECT (SELECT count(*) FROM payment_events) AS payment_events,
       (SELECT count(*) FROM payment_receipts) AS receipts,
       (SELECT count(*) FROM payment_receipts WHERE applied_to_order) AS applied_receipts,
       (SELECT count(*) FROM refunds) AS refunds,
       (SELECT count(*) FROM refunds WHERE state='COMPLETED') AS refunds_completed,
       (SELECT count(*) FROM mock_payment_provider_refunds) AS provider_refunds,
       (SELECT count(*) FROM payment_rejections) AS rejections,
       (SELECT count(*) FROM dispatch_jobs) AS jobs,
       (SELECT count(*) FROM dispatch_jobs WHERE state='DONE') AS jobs_done;
SELECT status, payment_status, count(*) FROM orders GROUP BY 1,2 ORDER BY 1,2;
