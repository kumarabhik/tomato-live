-- P4-04 A/B metrics for one finished scenario run (surge off vs on).
-- Read-only. Every value comes from rows in this run's fresh database; the
-- assigned pickup distance is the dispatch worker's own recorded distance
-- (offer evidence distance_m) for the offer that was actually accepted.
\set QUIET on
\pset format unaligned
\pset tuples_only on
WITH
ord AS (SELECT id, status, ready_at, delivered_at FROM orders),
first_offer AS (
  SELECT order_id, min(occurred_at) AS t FROM order_events WHERE type = 'offer_created' GROUP BY order_id),
-- the accepted (assigned) claim of each order, joined to its own offer evidence
acc AS (
  SELECT c.order_id, c.rider_id, c.reserved_at, c.assigned_at, c.released_at,
         (e.payload->>'distance_m')::int AS dist_m,
         (e.payload->>'rank')::int AS rank,
         e.payload->'surge'->>'result' AS surge_result,
         (e.payload->'surge'->>'baseline_rank')::int AS baseline_rank
  FROM slot_claims c
  JOIN order_events e ON e.order_id = c.order_id AND e.type = 'offer_created' AND e.payload->>'offer_id' = c.offer_id::text
  WHERE c.assigned_at IS NOT NULL),
-- load at reservation: did the rider already hold another live claim?
acc_load AS (
  SELECT a.*, EXISTS (SELECT 1 FROM slot_claims x WHERE x.rider_id = a.rider_id AND x.order_id <> a.order_id
                        AND x.reserved_at < a.reserved_at AND (x.released_at IS NULL OR x.released_at > a.reserved_at)) AS doubled
  FROM acc a),
per_rider AS (
  SELECT r.actor_id, count(a.order_id) AS n FROM riders r LEFT JOIN acc a ON a.rider_id = r.actor_id GROUP BY r.actor_id),
gini AS (
  SELECT CASE WHEN sum(n) = 0 THEN NULL ELSE
    (SELECT sum(abs(p.n - q.n)) FROM per_rider p CROSS JOIN per_rider q)::numeric / (2 * count(*)::numeric * count(*) * avg(n)) END AS g,
    CASE WHEN sum(n * n) = 0 THEN NULL ELSE (sum(n)::numeric * sum(n) / (count(*) * sum(n * n))) END AS jain,
    count(*) AS riders, count(*) FILTER (WHERE n > 0) AS riders_used, max(n) AS max_n,
    round(stddev_pop(n)::numeric, 3) AS sd_n, round(avg(n)::numeric, 3) AS mean_n
  FROM per_rider),
offer_wait AS (SELECT extract(epoch FROM f.t - o.ready_at) AS s FROM ord o JOIN first_offer f ON f.order_id = o.id WHERE o.ready_at IS NOT NULL),
assign_wait AS (SELECT extract(epoch FROM a.assigned_at - o.ready_at) AS s FROM ord o JOIN acc a ON a.order_id = o.id),
span AS (SELECT min(ready_at) AS t0, max(delivered_at) AS t1 FROM ord)
SELECT json_build_object(
  'orders_created', (SELECT count(*) FROM ord),
  'orders_ready_or_later', (SELECT count(*) FROM ord WHERE ready_at IS NOT NULL),
  'orders_assigned', (SELECT count(*) FROM acc),
  'orders_delivered', (SELECT count(*) FROM ord WHERE status = 'DELIVERED'),
  'completion_rate', round((SELECT count(*) FILTER (WHERE status = 'DELIVERED')::numeric / nullif(count(*), 0) FROM ord), 4),
  'throughput_delivered_per_min', round((SELECT count(*) FILTER (WHERE status = 'DELIVERED') FROM ord)::numeric
       / nullif(extract(epoch FROM (SELECT t1 - t0 FROM span)) / 60, 0)::numeric, 2),
  'ready_to_first_offer_s', (SELECT json_build_object('n', count(*),
       'p50', round(percentile_cont(.5) WITHIN GROUP (ORDER BY s)::numeric, 3),
       'p95', round(percentile_cont(.95) WITHIN GROUP (ORDER BY s)::numeric, 3),
       'p99', round(percentile_cont(.99) WITHIN GROUP (ORDER BY s)::numeric, 3),
       'max', round(max(s)::numeric, 3)) FROM offer_wait),
  'ready_to_assignment_s', (SELECT json_build_object('n', count(*),
       'p50', round(percentile_cont(.5) WITHIN GROUP (ORDER BY s)::numeric, 3),
       'p95', round(percentile_cont(.95) WITHIN GROUP (ORDER BY s)::numeric, 3),
       'p99', round(percentile_cont(.99) WITHIN GROUP (ORDER BY s)::numeric, 3),
       'max', round(max(s)::numeric, 3)) FROM assign_wait),
  'assigned_pickup_distance_m', (SELECT json_build_object('n', count(dist_m),
       'mean', round(avg(dist_m)::numeric, 1),
       'p50', percentile_disc(.5) WITHIN GROUP (ORDER BY dist_m),
       'p95', percentile_disc(.95) WITHIN GROUP (ORDER BY dist_m),
       'max', max(dist_m)) FROM acc),
  'offers_total', (SELECT count(*) FROM offers),
  'offers_per_assigned_order', round((SELECT count(*) FROM offers)::numeric / nullif((SELECT count(*) FROM acc), 0), 3),
  'offers_by_state', (SELECT json_object_agg(state, n) FROM (SELECT state, count(*) n FROM offers GROUP BY state) x),
  'assignments_to_rider_already_carrying', (SELECT count(*) FILTER (WHERE doubled) FROM acc_load),
  'accepted_offers_surge_reordered', (SELECT count(*) FILTER (WHERE surge_result = 'reordered' AND baseline_rank <> rank) FROM acc),
  'accepted_offers_with_surge_evidence', (SELECT count(*) FILTER (WHERE surge_result IS NOT NULL) FROM acc),
  'all_offers_surge_reordered', (SELECT count(*) FROM order_events WHERE type = 'offer_created' AND payload->'surge'->>'result' = 'reordered'),
  'rider_utilization', (SELECT json_build_object('riders', riders, 'riders_used', riders_used, 'assignments_mean', mean_n,
       'assignments_sd', sd_n, 'assignments_max', max_n, 'gini', round(g, 4), 'jain_index', round(jain, 4)) FROM gini)
);
