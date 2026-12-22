# Codex simulator and black-box workload tool

`cmd/simulator` uses only the documented Tomato Live HTTP API. It never opens a
database connection and does not mint or modify actor JWTs; it uses the tokens
returned by the isolated actor hook as Bearer credentials.

Build and run locally:

```text
go run ./cmd/simulator --base-url http://localhost:8080 --seed 20261222 \
  --riders 100 --restaurants 10 --customers 200 --orders 200 --capacity 2 \
  --duration 120s --location-interval 5s --delivery-duration 30s \
  --metrics-out artifacts/codex/baseline-20261222.json
```

The webhook body is signed byte-for-byte with `X-Signature:
t=<unix>,v1=<hex-HMAC-SHA256(secret, t+'.'+raw-body)>`. The default secret is the
documented evaluator secret and should be overridden outside the isolated eval
deployment. JWTs are accepted only from the actor hook response.

## Prepared scenarios

These are configurations, not pass claims. Run only against a functional
integrated deployment and retain the generated JSON plus the backend commit.

| Scenario | Invocation differences |
|---|---|
| A: moving baseline | `--riders 100 --orders 200 --duration 120s --delivery-duration 30s` |
| B: evaluator delivery | `--riders 100 --orders 300 --duration 120s --delivery-duration 10s` |
| C: saturation | Scenario B plus `--no-delivery --accept-rate 1 --decline-rate 0 --timeout-rate 0` |
| D: duplicate retries | Scenario A plus `--duplicate-retries 3` |
| E: disconnect/reconnect | Scenario A plus `--offline-rate .25 --timeout-rate .25` |
| F: production-shaped | `--riders 500 --customers 1000 --restaurants 100 --orders 5000 --duration 900s --burst 10` |

For C, 100 riders at capacity 2 means at most 200 simultaneous occupied slots;
the remaining orders are expected to wait. A waiting order is not a capacity
violation.

The JSON output contains endpoint status distributions and p50/p95/p99 request
latencies, workload counters, seed, and timing. It intentionally does not claim
dispatch or invariant success: those require the independent SQL checker and a
real integrated deployment, which are separate P3 work.

## Deployment preparation checklist

- Set `DATABASE_URL`, `REDIS_URL`, `JWT_SIGNING_KEY`, issuer/audience, and the
  payment webhook secret through the deployment secret manager.
- Keep PostgreSQL and Redis private; Redis must use `noeviction` and persistent
  storage. The API readiness check must require PostgreSQL; Redis degradation
  should be visible in readiness/metrics.
- For SSE, disable reverse-proxy buffering and idle timeouts, forward
  `Last-Event-ID`, and set bounded per-connection/resource limits.
- Smoke `/health/live`, `/health/ready`, `/docs`, actor provisioning, duplicate
  create, signed payment, status transitions, offers, and an authorized SSE
  stream from an external client before a public run.
- Record host resources, backend SHA/version, configuration, seed, complete
  request denominator, status failures, and queue/backlog observations. Never
  publish tokens, secrets, PII, or precise GPS traces.
