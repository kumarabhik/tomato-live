# Open-source integration matrix (reuse-first)

**Status:** decision record, written in Batch 4 (2026-12-22). It replaces nothing in the frozen design; each integration lands in its own phase ticket behind its gate.

**Method:** each upstream was shallow-cloned at the commit below. The license file and the specific source files named here were read; READMEs alone were not treated as evidence. "Integrated" means code in this repository, either an import or a running engine. Nothing in this table is integrated yet except where the "State" column says so.

Four reuse kinds, as required for README and THIRD_PARTY_NOTICES:
- **Import:** a direct Go module dependency.
- **Engine:** an unmodified external binary or container.
- **Adapted:** copied or adapted upstream source.
- **Reference:** architectural reference only, no code.

## Inspected upstreams (pins)

| Repository | Commit inspected (date) | Latest release seen | License (file read) | Language |
|---|---|---|---|---|
| Project-OSRM/osrm-backend | `c694f3e` (2026-12-17) | v26.11.0 | BSD-2-Clause (`LICENSE.TXT`) | C++ |
| VROOM-Project/vroom | `3408457` (2026-12-09) | v1.15.0 | BSD-2-Clause (`LICENSE`) | C++ |
| fleetbase/fleetbase | `333d54f` (2026-12-22) | — | AGPL-3.0 (`LICENSE.md`) | PHP/Ember |
| fleetbase/fleetops | `a70247e` (2026-12-22) | — | AGPL-3.0 (`LICENSE.md`) | PHP/Ember |
| traccar/traccar | `fa9e6b2` (2026-12-22) | — | Apache-2.0 (`LICENSE.txt`) | Java |
| mehdihadeli/go-food-delivery-microservices | `4a59535` (2024-09-19) | — | MIT (`LICENSE`) | Go |
| coopcycle/coopcycle-web | `e0cf5a1` (2026-12-22) | — | CoopCycle License: commercial use reserved to co-operatives (`LICENSE`) | PHP |
| tastyigniter/TastyIgniter | `4c88a56` (2026-12-11) | — | MIT (`LICENSE.md`); logic lives in `tastyigniter/core` | PHP |
| enatega/food-delivery-multivendor | `d9eb29e` (2026-10-07) | — | MIT for the frontends in the repo. The README says the backend/API is proprietary and it is not in the repo | JS/React Native |
| uber/h3-go | `6b1428a` (2026-12-21) | v4.6.0 | Apache-2.0 | **pure Go since v4.6.0** |
| go-redis/redis_rate | `8eadf45` (2023-04-02) | v10.0.1 | BSD-2-Clause | Go |
| open-telemetry/opentelemetry-go | `a846750` (2026-12-18) | v1.48.0 | Apache-2.0 | Go (go 1.26) |
| prometheus/client_golang | `07a649b` (2026-12-17) | v1.25.0 | Apache-2.0 | Go (go 1.26) |
| grafana/k6 | `682f848` (2026-12-21) | — | AGPL-3.0 (`LICENSE.md`) | Go |
| firebase/firebase-admin-go | `bb5befc` (2026-11-11) | — | Apache-2.0 | Go (go 1.26) |
| anthropics/anthropic-sdk-go | `9fa7bac` | v2.26.0 | Apache-2.0 | Go (go 1.25) |

## Integration matrix

| Feature requirement | Candidate | Exact reusable unit (inspected) | Kind and strategy | Effort | Dependencies and risks | Ticket | Verification |
|---|---|---|---|---|---|---|---|
| Road-aware ETA (optional provider) | OSRM | HTTP `GET /route/v1/{profile}/{coords}` and `/table/v1` (`docs/http.md`: durations in s, distances in m, `null` = unreachable, `fallback_speed`) | **Engine:** official `ghcr.io/project-osrm/osrm-backend` image pinned by digest. Go `RoutingProvider` interface with an `osrm` adapter and the existing deterministic Haversine ETA as fallback (timeout, error, `null` cell, disabled flag) | 1–1.5 d incl. OSM extract preprocessing | Needs an OSM extract (ODbL attribution) and RAM for preprocessing. Not in any transaction. Never decides dispatch eligibility | P2-02 | Adapter contract tests against a recorded response and a live container; fallback on timeout/`null`; ETA unchanged with the flag off |
| Rider position quality and liveness | Traccar | `handler/FilterHandler.java` (zero, future, accuracy, duplicate, max-speed, min-period filters); `session/ConnectionManager.java` (`sweepIdleSessions` → UNKNOWN after `STATUS_TIMEOUT`, OFFLINE only on explicit disconnect) | **Reference.** Heartbeat vs good-fix split already done (ADR D29). Candidates for P2: future-timestamp and zero-coordinate filters, *optional and off in eval mode*. We keep the brief's 60 s OFFLINE rule, which differs from Traccar's idle→UNKNOWN | 0.25 d | No Java runtime; Apache-2.0 would need NOTICE if any snippet were copied (none planned) | P1-05/06 (done), P2-04 | Unit tests per filter; eval-mode-off test |
| Pickup/dropoff stops, dwell, task lists | CoopCycle | `src/Action/TaskList/*`, `ShiftDispatchSync` (task list per courier, optimise action) | **Reference only.** The license reserves commercial use to co-operatives, so no code is used | — | License incompatible for reuse | P1-13, P2-01 | n/a |
| Dispatch decision records, engine fallback | Fleet-Ops | `server/src/Orchestration/OrchestrationEngineRegistry.php` (`allocateWithFallback`), `Engines/VroomOrchestrationEngine.php`, `Engines/GreedyOrchestrationEngine.php`, `Jobs/ProcessAllocationJob.php` | **Reference only (AGPL-3.0).** Concepts used: skip-reason counts on the offer event (done in P1-10); for P5, a solver engine with automatic fallback to our greedy baseline and the engine recorded in the result | — | AGPL: no code copied without explicit owner approval | P1-10 (done), P5-02 | n/a |
| Batching / multi-stop optimisation | VROOM | `docs/API.md` input: `shipments` (pickup+delivery pairs), `vehicles.capacity`, `time_windows`, custom `matrices` | **Engine:** pinned VROOM build or `vroom-express`, fed our own cost matrix (OSRM table or Haversine). Called outside DB transactions, result revalidated under locks, greedy fallback (Fleet-Ops pattern) | 1.5–2 d | C++ build/container; solver latency budget; route-plan revalidation complexity | P5-01..03 | Seeded A/B vs baseline (distance, wait, promise); fallback on timeout; all race/invariant suites rerun with the flag on and off |
| Surge zone aggregation | h3-go | `latlng.go` `LatLngToCell`, `grid.go` `GridDisk`; v4.6.0 removed cgo (CHANGELOG: "h3-go is now pure Go") | **Import** `github.com/uber/h3-go/v4 v4.6.0`. Compatible with our `CGO_ENABLED=0` distroless build | 0.5 d | Breaking change in v4.6 (`DirectedEdge#Cells`), unused by us | P4-02 | Unit: known cell ids for fixed coordinates; build with CGO off; flag off means no behaviour change |
| Distributed rate limiting | redis_rate v10 | `lua.go` (GCRA: `emission_interval = period/rate`, `tat`, `burst_offset`), `rate.go` `Limiter.Allow/AllowN`, `PerSecond/PerMinute` | **Import** `github.com/go-redis/redis_rate/v10 v10.0.1` (requires go-redis v9; we have v9.7.0). **GCRA, not a token bucket:** equivalent steady rate plus burst, but the design says "token bucket", so the ADR records the refinement before adoption | 0.5 d | Last commit 2023-04 (stable, low churn); Redis down needs local fallback | P4-01 | Burst/steady tests on real Redis; 429 `Retry-After` from `Result.RetryAfter`; Redis-down fallback test |
| Local fallback limiter | golang.org/x/time/rate | `rate.Limiter` (token bucket) | **Import** (BSD-3-Clause) | 0.1 d | Per-process only, so never used for correctness | P4-01 | Unit |
| Traces | OpenTelemetry Go | `go.opentelemetry.io/otel`, `sdk/trace`, OTLP exporter | **Import** v1.48.0 | 0.5–1 d | Exporter endpoint optional; spans must not carry tokens, PII or GPS | P3-07 | Span emitted in test exporter; no secrets in attributes |
| Metrics | Prometheus client_golang | `prometheus`, `promhttp` | **Import** v1.25.0; `/metrics` on an internal port only | 0.5 d | Label cardinality (no order/rider ids as labels) | P3-07 | Scrape test; cardinality review |
| Instrumentation helpers | go-food-delivery-microservices | `internal/pkg/otel/tracing/custom_tracer.go` (40 lines wrapping `otel.Tracer`; it discards the result of `ContextWithParentSpan`, so that call is a no-op); `internal/pkg/otel/metrics/metrics.go` (tied to `go.uber.org/fx`, Echo, otel v1.19) | **Not adopted.** Nothing self-contained worth copying: the useful part is the official SDK calls, which we import directly. The Fx/Echo wiring conflicts with our composition root | — | Copying would pull Fx/Echo patterns or carry the no-op bug | P3-07 | n/a |
| Load testing | k6 | CLI (AGPL-3.0) | **Engine:** unmodified CLI run by Codex against the deployment; scripts are ours. The Go simulator and SQL invariants remain the evidence of record | owned by Codex | AGPL obligations only if redistributed (not planned) | P3-03..06 | Codex evidence under `artifacts/codex/` |
| Offer push notifications (optional) | firebase-admin-go | `messaging/messaging.go` `Client.Send`, `AndroidConfig{Priority, TTL}` | **Import** `firebase.google.com/go/v4`, behind a flag, sent from an outbox job *after* commit and never inside a lock. GET offers polling remains the contract | 0.5–1 d | Large transitive tree (Cloud APIs, gRPC, `golang-jwt/jwt/v4`); needs FCM credentials; device tokens are PII | P5 (optional) | Fake FCM endpoint test; assignment unaffected when sending fails |
| AI tool calling for support | anthropic-sdk-go | official Messages API with tool use | **Import** `github.com/anthropics/anthropic-sdk-go/v2` (v2.26.0) behind a provider interface; deterministic templates as the fallback | 0.5 d | API key (secret); timeouts; outputs validated against tool evidence | P2-07 | Recorded tool-call fixture tests; timeout falls back to template |
| Prep-time estimate | TastyIgniter | lead-time settings in `tastyigniter/core` (not in this repo) | **Reference only.** A small Go EWMA per restaurant is cheaper than pulling PHP logic | 0.25 d | — | P2-02 | Unit |
| Rider app notification flow | Enatega | rider app frontend (`enatega-multivendor-rider`) | **Reference only.** Backend is proprietary per README; no assets or UI reproduced | — | Proprietary backend | P5 | n/a |

## Batch 4 (P1-11 … P1-15): reuse decision

Accept, decline/expiry generations, claim release on pickup/delivery, race barriers and offline revocation are the challenge's core transactional invariants (I04–I08, I13, I15). They are implemented directly on PostgreSQL row locks and partial unique indexes. None of the inspected projects offers a reusable component for them:
- Fleet-Ops and CoopCycle are AGPL or restricted PHP applications built around their own data models.
- VROOM and OSRM solve routing, not reservation.

**No new dependency is added in Batch 4.** The existing pgx, go-redis and uuid imports are reused.

## Codex spike handoff (isolated, not merged before the phase gate)

The spikes below are suitable for Codex in its own worktree. Rules:
- No edits to `internal/` application packages, `migrations/` or `api/`.
- Artifacts go under `artifacts/codex/spikes/<name>/`.
- Each spike produces an adapter sketch plus contract tests against the real engine or library, with a pinned version and license note.
- Integration happens only after owner approval at the phase gate.

1. **OSRM:** run the pinned container with a small regional extract. Record `/route` and `/table` fixtures for 5 coordinate pairs near the eval coordinates. Measure timeout behaviour.
2. **h3-go v4.6.0:** `CGO_ENABLED=0` build inside our distroless Dockerfile stage. Resolution-8 cells for the eval coordinates. `GridDisk(k=1)` aggregation benchmark.
3. **redis_rate v10.0.1:** GCRA burst/steady behaviour against Redis 7.4.2 with `noeviction`. Write down the `Retry-After` and `Remaining` semantics.
4. **OpenTelemetry v1.48.0 + client_golang v1.25.0:** minimal tracer/meter provider with an in-memory exporter. Confirm Go 1.26.3 module resolution and binary size delta.
5. **VROOM v1.15.0:** a 2-vehicle, 4-shipment input with a custom matrix. Record output and solve time.

## Batch 6 integration status (2026-12-22)

| Component | Status | Evidence | Notes |
|---|---|---|---|
| OSRM (`osrm-backend`) | **Integrated as an optional provider** (`ROUTING_PROVIDER=osrm`, default `none`) | `internal/infrastructure/osrm/client_test.go` and `tests/integration/route_eta_test.go` with `TEST_OSRM_URL`, against the real engine `ghcr.io/project-osrm/osrm-backend:v6.0.0@sha256:729461bc…` | The image tag matching release v26.11.0 does not exist, so v6.0.0 is pinned by digest. Verified on a **synthetic 21×21 grid** (`deploy/osrm/make_grid.py`), not real roads; production map data (ODbL attribution) and hosting are undecided and unauthorized. Client follows Codex `spikes/osrm`. |
| anthropic-sdk-go v2.26.0 | **Integrated as an optional provider** (`SUPPORT_PROVIDER=anthropic`, default `none`) | `internal/infrastructure/anthropic/provider_test.go` and `tests/integration/support_test.go` against **local fake Messages endpoints** | No live Anthropic call was made (no key provisioned). The model chooses intent and tools only; answers come from templates. |
| GroqCloud Chat Completions API (AI batch 1, AI-03) | **Integrated as an optional provider** (`SUPPORT_PROVIDER=groq`, default `none`), with **no new module**: our own `net/http` + `encoding/json` adapter `internal/infrastructure/groq` | `internal/infrastructure/groq/provider_test.go`, `service_test.go` against a **local fake chat-completions endpoint**; `artifacts/ai/batch-01/` | No Groq SDK or agent framework (LangChain, LangGraph) adopted: the wire format is small and an SDK would add a dependency for one endpoint. Same tools, templates and fallback as Anthropic (ADR D45). No live Groq call was made (no authorized key). |
| Codex SSE parser (`internal/verification/sse.go`) | **Reused** by the SSE integration tests | `tests/integration/tracking_test.go` | Unmodified. |
| prometheus/client_golang v1.20.5 | **Integrated (batch 7, P3-07)**: private registry, `/metrics` on the internal `METRICS_ADDR` only | `internal/observability/metrics_test.go` (bounded labels, route templates), `internal/transport/http/metrics_test.go` (not on the public handler) | Same version as Codex's `spikes/observability`, not the newer v1.25.0 assessed above, to keep one coordinated dependency set. Metric names reused from the spike; the spike wrapper itself was not imported. |
| OpenTelemetry Go v1.34.0 (`otel`, `sdk`, `otlptracehttp`) | **Integrated (batch 7)**, off unless `OTEL_EXPORTER_OTLP_ENDPOINT` is set | `internal/observability/tracing_test.go`; collector span check in `artifacts/P3/batch-07/observability/` | `otelhttp` **not adopted**: it records the raw path, peer IP and user agent. A custom middleware records only method, route template and status. |
| Codex simulator (`internal/simulator`, `cmd/simulator`) and checker (`cmd/invariantcheck`) | **Reused and extended (batch 7, P3-01/02)** | `tests/simulator/*`, scenario evidence `artifacts/P3/batch-07/scenarios/` | Changes are listed in `artifacts/P3/batch-07/CODEX_HANDOFF.md`. Codex's uncommitted `RecordFailure` change conflicts; it was not overwritten. |
| k6 (unmodified CLI, `grafana/k6:0.55.0` image) | **Used as a tool (batch 7, P3-06)**; script `tests/load/k6/p3-perf.js` is ours | `artifacts/P3/batch-07/perf/` | AGPL tool, run only, never redistributed. Codex's k6 profiles unchanged. |
| go-redis/redis_rate v10.0.1 + golang.org/x/time v0.10.0 | **Integrated (batch 8, P4-01)**, optional `FEATURE_RATE_LIMIT` (default `false`) | `internal/infrastructure/redis/ratelimit_test.go`, `internal/transport/http/ratelimit_test.go`, `tests/integration/ratelimit_test.go` (real Redis, two instances, outage via TCP cut-proxy) | The GCRA script is imported unmodified (ADR D35 records the refinement from the design's token bucket). Adapter moved from Codex `spikes/rate/adapter.go` with a bounded LRU, idle sweep and failure breaker. The Redis-down fallback is per-process, **not global**. |
| uber/h3-go v4.6.0 | **Integrated (batch 8, P4-02/03)**, optional `FEATURE_SURGE_HEATMAP` / `FEATURE_SURGE` (default `false`) | `internal/domain/surge/surge_test.go`, `internal/application/dispatch/surge_test.go`, `tests/integration/surge_test.go` | Pure Go, builds with `CGO_ENABLED=0`. Used only for zone cells; candidate search is still the Redis GEO radius search ordered by distance (unchanged). Aggregation moved from Codex `spikes/h3/aggregation.go`. ADR D36. |
| VROOM | **Integrated as an optional engine (batch 9, P5)**: `FEATURE_BATCHING=true` + `BATCHING_ENGINE=vroom` + `VROOM_URL` (defaults: batching off, engine `exact`) | `internal/infrastructure/vroom/client_test.go`, `tests/integration/batching_test.go` (`TestBatchingWithRealVROOM`, `TEST_VROOM_URL`), `artifacts/P5/batch-09/vroom/real-vroom-vs-exact.txt` (200 seeded problems, 0 disagreements) | Unmodified `ghcr.io/vroom-project/vroom-docker:v1.15.0@sha256:247d5683…` (VROOM v1.15.0 + vroom-express, BSD-2). Proposals only: the engine never touches the database; every failure falls back to the in-process exact planner. Client follows Codex `spikes/vroom` v1.15.0 findings. ADR D38. |

## Batch 9 (P5) audit

The research and solver repositories audited for P5 (FoodMatch, VROOM, OR-Tools, mdrplib, mdrp-sim, reinterpretcat/vrp, jsprit, Traccar, Fleet-Ops, LaDe) are recorded with commit, license evidence, source paths and verdict in [RESEARCH_REFERENCES.md](RESEARCH_REFERENCES.md). Summary:
- **Adopted:** VROOM v1.15.0 (engine, optional).
- **Benchmark-only:** FoodMatch (idea only; repository unlicensed) and the LaDe dataset (Apache-2.0 card; offline experiment, not integrated).
- **Reference only:** Fleet-Ops (AGPL-3.0, no code) and Traccar (filters already covered; no new adoption).
- **Rejected:** OR-Tools, reinterpretcat/vrp and jsprit (runtime cost without benefit at 2–3 orders); mdrplib, mdrp-sim and the LaDe code (no license).

## Frontend F3 (showcase, demo profile): no new dependency

- **No new dependencies.** F3 adds no Go module and no npm package; `go.mod`, `go.sum`, `frontend/package.json` and `frontend/package-lock.json` are unchanged since `integration/p1` @ `2679d2a`. `npm run lint:licenses` passes (`artifacts/frontend/F3/regression/frontend-build.txt`).
- **VROOM placement.** The same pinned, unmodified VROOM image (`vroom-docker:v1.15.0@sha256:247d5683…`) can also start from the bonus demo overlay `deploy/compose.demo.yaml`, under `--profile vroom` on the internal network only. The evaluator profile (`compose.prod.yaml`) does not include it.
- **The `/showcase/research` page** summarises this matrix, `RESEARCH_REFERENCES.md` and `THIRD_PARTY_NOTICES.md` in three separate groups:
  - software that runs, with its license and flag;
  - frontend libraries, with licenses read from `node_modules`;
  - references that were only read or whose ideas were adapted.

  It makes no claim beyond these files.
- **Minor finding, resolved in R1-04.** `go.mod` marked `github.com/go-redis/redis_rate/v10`, `github.com/uber/h3-go/v4` and `golang.org/x/time` as `// indirect` although `internal/` imports them directly. `go mod tidy` (release `release/r1`) moved them to the direct block and dropped two unused `go.sum` lines for `golang.org/x/time v0.5.0`. No version changed and `go mod verify` passes (`artifacts/release/R1/dependencies.md`).
