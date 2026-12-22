-- Independent read-only invariant checks for the P0 schema (batch 1).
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
    AND o.version <> (SELECT max(public_version) FROM order_events WHERE order_id=o.id);

\echo '== Population (context for the zero counts above) =='
SELECT (SELECT count(*) FROM eval_cohorts WHERE status='READY') AS ready_cohorts,
       (SELECT count(*) FROM eval_cohorts WHERE status<>'READY') AS non_ready_cohorts,
       (SELECT count(*) FROM actors) AS actors,
       (SELECT count(*) FROM riders) AS riders,
       (SELECT count(*) FROM rider_slots) AS slots,
       (SELECT count(*) FROM orders) AS orders,
       (SELECT count(*) FROM payment_receipts) AS receipts;
