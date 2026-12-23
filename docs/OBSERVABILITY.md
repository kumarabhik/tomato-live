# Observability (P3-07)

## How metrics are exposed

**Metrics endpoint.** Each process (`api`, `worker`) serves Prometheus metrics on a **separate internal listener**:
- `METRICS_ADDR` defaults to `:9090`; set it to `off` to disable;
- it may not equal `HTTP_ADDR`, so metrics never share the public port;
- compose does not publish it;
- `GET /metrics` on the public API returns 404 (`TestMetricsNotOnPublicHandler`).

**Registry.** A private registry holds the `tomato_*` metrics plus the Go and process collectors. Names reuse Codex's `spikes/observability` vocabulary where it existed.

**Tracing** is opt-in:
- it turns on when `OTEL_EXPORTER_OTLP_ENDPOINT` (or `…_TRACES_ENDPOINT`) is set, exporting OTLP/HTTP with a batch exporter;
- otherwise OpenTelemetry stays a no-op and nothing leaves the process;
- spans carry **only** `http.request.method`, `http.route` (the template) and `http.response.status_code`;
- the raw path, query string, client address and user agent are deliberately not recorded (`TestTraceHTTPRecordsOnlyBoundedAttributes`; live verification in `artifacts/P3/batch-07/observability/otel-spans.txt`);
- inbound trace headers are ignored (no global propagator), so public clients cannot force sampling or join our traces;
- `/health/*` is not traced.

**Local stack:**

```bash
docker compose -f deploy/compose.yaml -f deploy/compose.observability.yaml --env-file deploy/.env up -d
# Prometheus UI: http://127.0.0.1:9095   (rules: deploy/observability/rules.yml)
docker compose ... logs otel-collector   # spans (debug exporter)
```

## Label policy

Labels come only from fixed sets:
- route **templates** (`GET /api/orders/{id}`, `unmatched`);
- methods (unknown methods map to `OTHER`, `TestHTTPLabelsAreBounded`);
- status codes, job types, outcomes, error codes and delay reason codes.

No order, rider or customer ID, raw path, token or free text is ever used as a label. The one geographic label, `cell` on `tomato_surge_zone_smoothed_ratio`, is a public H3 cell id. It is capped at 20 series per snapshot and identifies no person. A request the client abandoned is recorded as status `499`.

## Metric catalogue

| Area | Metric | Labels |
|---|---|---|
| HTTP | `tomato_http_requests_total`, `tomato_http_request_duration_seconds` (not observed for SSE), `tomato_http_inflight_requests` | route, method, status |
| Dispatch | `tomato_dispatch_attempts_total` | outcome: reserved, obsolete, not_dispatchable, no_candidate, not_found, error |
| | `tomato_dispatch_ready_to_offer_seconds`, `tomato_dispatch_ready_to_assignment_seconds` | (DB `ready_at` → offer reserved / accept committed) |
| | `tomato_offer_outcomes_total` | outcome: accepted, accept_replayed, decline_*, error codes |
| Queue / worker | `tomato_worker_executions_total` | job_type, result: done, retry, deferred, dead, settle_failed |
| | `tomato_worker_job_duration_seconds`, `tomato_dispatch_queue_lag_seconds` (due → leased) | job_type |
| | `tomato_queue_due_jobs`, `tomato_queue_oldest_due_age_seconds`, `tomato_queue_jobs` (worker, scrape-time SQL) | job_type, state |
| | `tomato_outbox_unpublished`, `tomato_outbox_oldest_unpublished_age_seconds`, `tomato_wake_events_unfinished` | |
| | `tomato_orders_active`, `tomato_orders_ready_unclaimed`, `tomato_orders_ready_unclaimed_oldest_age_seconds`, `tomato_live_claims` | status / state |
| DB | `tomato_db_transaction_failures_total` | class: deadlock, serialization, lock_not_available, query_canceled, unique_violation, … |
| | `tomato_db_lock_waiters`, `tomato_db_deadlocks` (pg_stat_activity / pg_stat_database) | |
| | `tomato_db_pool_connections`, `tomato_db_pool_max_connections`, `tomato_db_pool_empty_acquire_total`, `tomato_db_pool_acquire_wait_seconds_total`, `tomato_db_pool_canceled_acquire_total` | role, state |
| Redis | `tomato_redis_commands_total`, `tomato_redis_command_duration_seconds`, `tomato_redis_failures_total` | command, result: ok, nil, error |
| GPS | `tomato_gps_ingestions_total` | result: good, heartbeat_only, error codes |
| | `tomato_presence_sweep_removed_total` | kind: geo_removed, presence_expired |
| SSE | `tomato_sse_connections`, `tomato_sse_events_total` (type), `tomato_sse_event_lag_seconds` (DB change → live frame), `tomato_sse_rejected_total` | reason: too_many_streams, authorization_revoked, error codes |
| ETA | `tomato_eta_computations_total` | method, location |
| | `tomato_eta_provider_requests_total` | provider=osrm, result: ok, cache_hit, timeout, error |
| | `tomato_tracking_snapshot_duration_seconds` | |
| Support | `tomato_support_answers_total` (mode, intent), `tomato_support_fallbacks_total` (reason), `tomato_support_tool_calls_total` (tool, caller, outcome), `tomato_support_answer_duration_seconds` (mode) | |
| Payments | `tomato_payment_webhooks_total` | outcome: APPLIED, duplicate, …, error codes |
| Collector health | `tomato_metrics_collect_errors` (scrape-time SQL collector failures) | |
| Ops delays | `tomato_orders_delay` | reason, assessment |
| | `tomato_orders_delay_aggregated_timestamp_seconds` | |
| Rate limit (P4-01, only with `FEATURE_RATE_LIMIT`) | `tomato_rate_limit_decisions_total` | category (fixed budget names), backend: redis, local; result: allowed, limited |
| Surge (P4-02, only with `FEATURE_SURGE_HEATMAP`) | `tomato_surge_aggregations_total` | result: ok, skipped_other_worker, error |
| | `tomato_surge_zones` (level 0..3), `tomato_surge_zero_supply_zones`, `tomato_surge_demand_orders`, `tomato_surge_free_slots`, `tomato_surge_max_smoothed_ratio`, `tomato_surge_snapshot_timestamp_seconds` | level |
| | `tomato_surge_supply_excluded_riders` | reason: full, unknown, offline, stale_position |
| | `tomato_surge_zone_smoothed_ratio` | cell: H3 cell id, **at most 20 series** (top zones of the latest snapshot; the vector is reset every snapshot) |
| Surge ordering (P4-03, only with `FEATURE_SURGE`) | `tomato_dispatch_surge_policy_total` | result: reordered, unchanged, degraded |

The surge snapshot gauges are set by the worker that wins each tick. Every other worker keeps the values from the last tick it won, and the API process leaves them at 0. With several workers, read the instance whose `tomato_surge_snapshot_timestamp_seconds` is newest. `GET /api/admin/surge` is the authoritative current view. `tomato_dispatch_surge_policy_total` is counted where dispatch runs, in the worker.

## Operations delay aggregation

Every 30 s the worker classifies up to 1000 active orders. It uses the same evidence path as the support "why is it late" answer: snapshot, timeline, dispatch evidence and `delay.Classify`, with a system principal and no provider, and it records no ETA predictions. The resulting counts per (reason, assessment) replace the `tomato_orders_delay` gauges.
- Reason `NONE` means the classifier found no delay reason.
- An order that cannot be classified is counted as failed and logged. It is never guessed.

## PromQL (dashboard queries)

| Panel | Query |
|---|---|
| Request rate by route | `sum by (route) (rate(tomato_http_requests_total[5m]))` |
| p50 / p95 / p99 latency | `histogram_quantile(0.95, sum by (le, route) (rate(tomato_http_request_duration_seconds_bucket[5m])))` (change 0.95) |
| 5xx ratio | `tomato:http_5xx_ratio:5m` (recording rule) |
| Client-abandoned requests | `sum by (route) (rate(tomato_http_requests_total{status="499"}[5m]))` |
| READY → offer p95 | `histogram_quantile(0.95, sum by (le) (rate(tomato_dispatch_ready_to_offer_seconds_bucket[5m])))` |
| READY → assignment p95 | `tomato:ready_to_assignment_p95_seconds:5m` |
| Dispatch outcomes | `sum by (outcome) (rate(tomato_dispatch_attempts_total[5m]))` |
| Queue depth / oldest due job | `sum(tomato_queue_due_jobs)`, `max(tomato_queue_oldest_due_age_seconds)` |
| Worker failures and retries | `sum by (job_type, result) (rate(tomato_worker_executions_total{result!="done"}[5m]))` |
| Waiting READY orders | `tomato_orders_ready_unclaimed`, `tomato_orders_ready_unclaimed_oldest_age_seconds` |
| DB pool saturation | `rate(tomato_db_pool_acquire_wait_seconds_total[5m])`, `rate(tomato_db_pool_empty_acquire_total[5m])` |
| DB errors and lock contention | `sum by (class) (rate(tomato_db_transaction_failures_total[5m]))`, `tomato_db_lock_waiters` |
| Redis errors | `sum by (command) (rate(tomato_redis_commands_total{result="error"}[5m]))` |
| GPS ingest | `sum by (result) (rate(tomato_gps_ingestions_total[5m]))` |
| SSE connections and lag | `tomato_sse_connections`, `histogram_quantile(0.95, sum by (le) (rate(tomato_sse_event_lag_seconds_bucket[5m])))` |
| ETA provider health | `sum by (result) (rate(tomato_eta_provider_requests_total[5m]))` |
| Support fallbacks | `sum by (reason) (rate(tomato_support_fallbacks_total[5m]))` |
| Payment outcomes | `sum by (outcome) (rate(tomato_payment_webhooks_total[5m]))` |
| Delay reasons now | `sum by (reason, assessment) (tomato_orders_delay)` |

**Alerts** in `deploy/observability/rules.yml` (validated with `promtool check rules`) cover a stuck queue, outbox backlog, DEAD jobs, a 5xx ratio above 1%, DB pool saturation and Redis failures. The thresholds are local-baseline starting points, not tuned SLOs.
