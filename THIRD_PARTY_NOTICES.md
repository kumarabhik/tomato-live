# Third-party notices

Tomato Live is compiled into one Go binary. The binary statically links the Go modules listed below. **No upstream source files have been copied, vendored or modified into this repository.** (`internal/infrastructure/osrm/client.go` is original code that follows the request/response handling of the project's own Codex spike `spikes/osrm`; it contains no OSRM source.) Every component is used as an unmodified, version-pinned Go module, resolved and checksum-verified through `go.mod`/`go.sum` (`go mod verify` runs in the Docker build).

The full license text of each module, taken from the exact pinned version in the Go module cache, is stored in [LICENSES/third-party/](LICENSES/third-party/). The container image ships those files plus this notice under `/licenses/`.

Tomato Live is MIT-licensed (see [LICENSE](LICENSE)); this file covers third-party code only.

**Scope of the project licence.** The MIT License in [LICENSE](LICENSE) covers the source code, configuration, tests and
documentation written for this repository. It does not cover:

- frontend/public/photos/*.webp: photographs used under the Unsplash License
  (https://unsplash.com/license); photographers are credited in
  frontend/public/photos/CREDITS.md.
- LICENSES/third-party/*: the license texts of third-party components, each
  under its own terms.
- Third-party components installed from package registries (Go modules, npm
  packages including the self-hosted Inter and Fraunces fonts, which are under
  the SIL Open Font License 1.1) and container images. They keep their own
  licenses, listed below.

## Direct dependencies

| Module | Version | Used for | License | Copyright line (from upstream LICENSE) | License file |
|---|---|---|---|---|---|
| [github.com/jackc/pgx/v5](https://github.com/jackc/pgx) | v5.7.2 | PostgreSQL driver and connection pool (`pgxpool`) | MIT | Copyright (c) 2013-2021 Jack Christensen | `github.com_jackc_pgx_v5.txt` |
| [github.com/redis/go-redis/v9](https://github.com/redis/go-redis) | v9.7.0 | Redis client: GEO, presence, Lua scripts | BSD-2-Clause | Copyright (c) 2013 The github.com/redis/go-redis Authors. | `github.com_redis_go-redis_v9.txt` |
| [github.com/golang-jwt/jwt/v5](https://github.com/golang-jwt/jwt) | v5.2.1 | JWT signing and verification (HS256) | MIT | Copyright (c) 2012 Dave Grijalva (and later contributors) | `github.com_golang-jwt_jwt_v5.txt` |
| [github.com/google/uuid](https://github.com/google/uuid) | v1.6.0 | UUID generation and parsing | BSD-3-Clause | Copyright (c) 2009,2014 Google Inc. All rights reserved. | `github.com_google_uuid.txt` |
| [golang.org/x/crypto](https://cs.opensource.google/go/x/crypto) | v0.40.0 | bcrypt password hashing | BSD-3-Clause | Copyright 2009 The Go Authors. | `golang.org_x_crypto.txt` |
| [github.com/anthropics/anthropic-sdk-go/v2](https://github.com/anthropics/anthropic-sdk-go) | v2.26.0 | optional support provider (Messages API tool use), `internal/infrastructure/anthropic` | Apache-2.0 (v2+; the bundled LICENSE-MIT covers pre-v2 contributions) | Copyright 2023 Anthropic, PBC. | `github.com_anthropics_anthropic-sdk-go_v2.txt` |
| [github.com/prometheus/client_golang](https://github.com/prometheus/client_golang) | v1.20.5 | Prometheus metrics registry and exposition (`internal/observability`, P3-07) | Apache-2.0 (with upstream NOTICE, included) | Copyright 2012-2015 The Prometheus Authors | `github.com_prometheus_client_golang.txt` |
| [go.opentelemetry.io/otel/sdk](https://github.com/open-telemetry/opentelemetry-go) | v1.34.0 | tracer provider and batch span processor (opt-in tracing) | Apache-2.0 | Copyright The OpenTelemetry Authors | `go.opentelemetry.io_otel_sdk.txt` |
| [go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp](https://github.com/open-telemetry/opentelemetry-go) | v1.34.0 | OTLP/HTTP span exporter (only when `OTEL_EXPORTER_OTLP_ENDPOINT` is set) | Apache-2.0 | Copyright The OpenTelemetry Authors | `go.opentelemetry.io_otel_exporters_otlp_otlptrace_otlptracehttp.txt` |
| [github.com/go-redis/redis_rate/v10](https://github.com/go-redis/redis_rate) | v10.0.1 | optional distributed rate limiter (GCRA), `internal/infrastructure/redis/ratelimit.go`, only when `FEATURE_RATE_LIMIT=true` (P4-01). The module embeds a GCRA Lua script credited in its source to Pavel Pravosud (`rwz/redis-gcra`); it is used unmodified through the module | BSD-2-Clause | Copyright (c) 2013 The github.com/go-redis/redis_rate Authors. | `github.com_go-redis_redis_rate_v10.txt` |
| [golang.org/x/time](https://cs.opensource.google/go/x/time) | v0.10.0 | bounded per-process fallback limiter (`rate.Limiter`) while Redis is unavailable (P4-01) | BSD-3-Clause (upstream PATENTS grant also applies) | Copyright 2009 The Go Authors. | `golang.org_x_time.txt` |
| [github.com/uber/h3-go/v4](https://github.com/uber/h3-go) | v4.6.0 (pure Go) | optional H3 surge zones, `internal/domain/surge`, only when `FEATURE_SURGE_HEATMAP` or `FEATURE_SURGE` is on (P4-02/03). Never used for nearest-rider search | Apache-2.0 | Copyright 2026 Uber Technologies, Inc. (source headers; the LICENSE file carries no copyright line) | `github.com_uber_h3-go_v4.txt` |

## Indirect dependencies (required by the modules above)

| Module | Version | Pulled in by | License | License file |
|---|---|---|---|---|
| github.com/jackc/pgpassfile | v1.0.0 | pgx | MIT | `github.com_jackc_pgpassfile.txt` |
| github.com/jackc/pgservicefile | v0.0.0-20240606120523-5a60cdf6a761 | pgx | MIT | `github.com_jackc_pgservicefile.txt` |
| github.com/jackc/puddle/v2 | v2.2.2 | pgx (pool) | MIT | `github.com_jackc_puddle_v2.txt` |
| github.com/cespare/xxhash/v2 | v2.3.0 | go-redis, prometheus/client_golang | MIT | `github.com_cespare_xxhash_v2.txt` |
| github.com/dgryski/go-rendezvous | v0.0.0-20200823014737-9f7001d12a5f | go-redis | MIT | `github.com_dgryski_go-rendezvous.txt` |
| golang.org/x/sync | v0.16.0 | pgx pool (puddle semaphore) | BSD-3-Clause | `golang.org_x_sync.txt` |
| golang.org/x/text | v0.27.0 | pgx (`pgconn` SASLprep) | BSD-3-Clause | `golang.org_x_text.txt` |
| github.com/bahlo/generic-list-go | v0.2.0 | anthropic-sdk-go (via invopop/jsonschema) | BSD-3-Clause | `github.com_bahlo_generic-list-go.txt` |
| github.com/buger/jsonparser | v1.1.2 | anthropic-sdk-go (via invopop/jsonschema) | MIT | `github.com_buger_jsonparser.txt` |
| github.com/invopop/jsonschema | v0.14.0 | anthropic-sdk-go | MIT | `github.com_invopop_jsonschema.txt` |
| github.com/pb33f/ordered-map/v2 | v2.3.1 | anthropic-sdk-go (via invopop/jsonschema) | Apache-2.0 | `github.com_pb33f_ordered-map_v2.txt` |
| github.com/standard-webhooks/standard-webhooks/libraries | v0.0.1 | anthropic-sdk-go | MIT | `github.com_standard-webhooks_standard-webhooks_libraries.txt` |
| github.com/tidwall/gjson | v1.18.0 | anthropic-sdk-go | MIT | `github.com_tidwall_gjson.txt` |
| github.com/tidwall/match | v1.1.1 | anthropic-sdk-go (via gjson) | MIT | `github.com_tidwall_match.txt` |
| github.com/tidwall/pretty | v1.2.1 | anthropic-sdk-go (via gjson) | MIT | `github.com_tidwall_pretty.txt` |
| github.com/tidwall/sjson | v1.2.5 | anthropic-sdk-go | MIT | `github.com_tidwall_sjson.txt` |
| go.opentelemetry.io/otel | v1.34.0 | anthropic-sdk-go; tracing (`internal/observability`) | Apache-2.0 | `go.opentelemetry.io_otel.txt` |
| go.opentelemetry.io/otel/metric | v1.34.0 | anthropic-sdk-go (via otel) | Apache-2.0 | `go.opentelemetry.io_otel_metric.txt` |
| go.opentelemetry.io/otel/trace | v1.34.0 | anthropic-sdk-go (via otel) | Apache-2.0 | `go.opentelemetry.io_otel_trace.txt` |
| go.opentelemetry.io/auto/sdk | v1.1.0 | anthropic-sdk-go (via otel) | Apache-2.0 | `go.opentelemetry.io_auto_sdk.txt` |
| github.com/go-logr/logr | v1.4.2 | anthropic-sdk-go (via otel) | Apache-2.0 | `github.com_go-logr_logr.txt` |
| github.com/go-logr/stdr | v1.2.2 | anthropic-sdk-go (via otel) | Apache-2.0 | `github.com_go-logr_stdr.txt` |
| go.yaml.in/yaml/v4 | v4.0.0-rc.2 | anthropic-sdk-go (via invopop/jsonschema) | Apache-2.0 (with upstream NOTICE, included) | `go.yaml.in_yaml_v4.txt` |
| github.com/prometheus/client_model | v0.6.1 | prometheus/client_golang | Apache-2.0 (NOTICE included) | `github.com_prometheus_client_model.txt` |
| github.com/prometheus/common | v0.55.0 | prometheus/client_golang | Apache-2.0 (NOTICE included) | `github.com_prometheus_common.txt` |
| github.com/beorn7/perks | v1.0.1 | prometheus/client_golang | MIT | `github.com_beorn7_perks.txt` |
| github.com/munnerz/goautoneg | v0.0.0-20191010083416-a7dc8b61c822 | prometheus/common | BSD-3-Clause | `github.com_munnerz_goautoneg.txt` |
| github.com/klauspost/compress | v1.17.9 | prometheus/client_golang (gzip exposition) | BSD-3-Clause (with MIT/Apache-2.0 notices for some subpackages, all in the LICENSE file) | `github.com_klauspost_compress.txt` |
| go.opentelemetry.io/otel/exporters/otlp/otlptrace | v1.34.0 | otlptracehttp | Apache-2.0 | `go.opentelemetry.io_otel_exporters_otlp_otlptrace.txt` |
| go.opentelemetry.io/proto/otlp | v1.5.0 | otlptracehttp | Apache-2.0 | `go.opentelemetry.io_proto_otlp.txt` |
| github.com/cenkalti/backoff/v4 | v4.3.0 | otlptracehttp (retry) | MIT | `github.com_cenkalti_backoff_v4.txt` |
| github.com/grpc-ecosystem/grpc-gateway/v2 | v2.25.1 | otlp proto (JSON status types) | BSD-3-Clause | `github.com_grpc-ecosystem_grpc-gateway_v2.txt` |
| google.golang.org/genproto/googleapis/api | v0.0.0-20250115164207-1a7da9e5054f | otlp proto | Apache-2.0 | `google.golang.org_genproto_googleapis_api.txt` |
| google.golang.org/genproto/googleapis/rpc | v0.0.0-20250115164207-1a7da9e5054f | otlp proto | Apache-2.0 | `google.golang.org_genproto_googleapis_rpc.txt` |
| google.golang.org/grpc | v1.69.4 | otlp proto (status codes; no gRPC server or client is started) | Apache-2.0 (NOTICE included) | `google.golang.org_grpc.txt` |
| google.golang.org/protobuf | v1.36.3 | otlp proto encoding, prometheus/client_model | BSD-3-Clause | `google.golang.org_protobuf.txt` |
| golang.org/x/net | v0.41.0 | grpc (linked via otlp proto) | BSD-3-Clause | `golang.org_x_net.txt` |
| golang.org/x/sys | v0.35.0 | prometheus procfs/process collector, grpc | BSD-3-Clause | `golang.org_x_sys.txt` |

The list above is exactly the set of modules `go version -m` reports for the built `tomato` binary at this commit.

The Go standard library and runtime (BSD-3-Clause, The Go Authors) are also linked into the binary.

## Runtime services and tools (not linked, run unmodified)

| Component | Pin | Role | License |
|---|---|---|---|
| PostgreSQL | `postgres:17.2-alpine@sha256:7e5df973…` (digest pinned in `deploy/compose.yaml`) | transactional authority | PostgreSQL License |
| Redis | `redis:7.4.2-alpine@sha256:02419de7…` (digest pinned in `deploy/compose.yaml`) | GEO, presence, session cache | RSALv2 or SSPLv1 (dual license of Redis 7.4). The Redis server is run as an unmodified separate process and is not distributed by this project. |
| Swagger UI (`swagger-ui-dist`) | 5.17.14 from unpkg with SRI, `internal/transport/http/docs.go` | `/docs` page, loaded by the browser | Apache-2.0 |
| Redocly CLI | `redocly/cli:1.25.15` (development only) | OpenAPI lint | MIT |
| Prometheus | `prom/prometheus:v3.1.0` (optional local overlay `deploy/compose.observability.yaml`) | scrapes the internal metrics listeners | Apache-2.0 |
| OpenTelemetry Collector (contrib) | `otel/opentelemetry-collector-contrib:0.116.1` (optional local overlay) | receives OTLP/HTTP traces, prints them (debug exporter) | Apache-2.0 |
| k6 | `grafana/k6:0.55.0` (development only, load profiles in `tests/load/k6`) | load generation | AGPL-3.0, run as a separate unmodified tool; not linked or distributed |
| OSRM (`osrm-backend`, upstream C++ engine) | `ghcr.io/project-osrm/osrm-backend:v6.0.0@sha256:729461bcc9ae9e6aafa92c0f93db9b060a32e85d5e72092c01ae4a4a9f1eb564` (local verification only; optional `ROUTING_PROVIDER=osrm`, default off) | road-aware ETA legs over HTTP; not linked, not distributed | BSD-2-Clause. Verified only on a synthetic grid generated by `deploy/osrm/make_grid.py`; no OpenStreetMap (ODbL) data is used or shipped. |
| VROOM (upstream C++ solver v1.15.0 with vroom-express v0.12.0) | `ghcr.io/vroom-project/vroom-docker:v1.15.0@sha256:247d5683d6745c755d718a156d16b16aac80baccc276a003a68b986c13883b08` (local verification only; optional `FEATURE_BATCHING=true` + `BATCHING_ENGINE=vroom`, default off and engine `exact`) | route-plan proposals over HTTP; not linked, not distributed. `internal/infrastructure/vroom` is original client code | BSD-2-Clause (VROOM: Copyright (c) 2015-2025, Julien Coupey; vroom-express and vroom-docker: BSD-2-Clause per upstream) |

## Architectural references (no code used)

These projects were consulted as design references only. No source code, schema or text from them is part of this repository:

- [Traccar](https://github.com/traccar/traccar): separating a device's last heartbeat from its last trustworthy position, and treating a missing position as unknown rather than offline. See ADR D29 in [docs/DECISIONS.md](docs/DECISIONS.md).
- [Fleetbase Fleet-Ops](https://github.com/fleetbase/fleetops) (AGPL-3.0): per-reason skip counts recorded on each dispatch decision (`offer_created` event, P1-10), and (batch 9) the idea of an optional solver engine with automatic fallback whose engine is recorded with the result (`route_proposals.engine`). No code was used.
- [FoodMatch](https://github.com/idea-iitd/FoodMatch) (no license): accumulate-then-match batching, re-implemented by us only as a benchmark arm in a test file (`internal/application/dispatch/batchbench_test.go`). No code was read or used.

## Datasets used for offline research (not distributed)

- [Cainiao-AI/LaDe](https://huggingface.co/datasets/Cainiao-AI/LaDe), revision `be2cec0`, file `delivery/delivery_jl.csv`. The dataset card declares Apache-2.0 and notes research use. It was used only for the offline experiment in `artifacts/P5/batch-09/ml/`. No records are stored in this repository; only aggregate metrics are. Citation: Wu et al., arXiv:2306.10675.

Planned integrations and their inspected sources are tracked in [docs/OSS_INTEGRATION_MATRIX.md](docs/OSS_INTEGRATION_MATRIX.md). They are not listed above until they are actually in the build.

## Frontend (`frontend/`, optional web app, frontend batches F1–F3)

The web app is a separate, optional build (`frontend/`, Vite). Its npm dependencies are pinned to exact versions in `frontend/package.json` and `frontend/package-lock.json`, are installed unmodified from the npm registry, and are bundled into the static build output. No upstream source file is copied into the repository. `npm run lint:licenses` checks every direct dependency against an allowlist (MIT, ISC, BSD-2/3-Clause, Apache-2.0, OFL-1.1). The license text of each package ships inside the package (`node_modules/<name>/LICENSE`).

**Runtime (bundled):**

| Package | Version | Used for | License | Copyright line (from upstream LICENSE) |
|---|---|---|---|---|
| react, react-dom | 19.3.1 | UI runtime | MIT | Copyright (c) Meta Platforms, Inc. and affiliates. |
| react-router | 8.5.5 | routing | MIT | Copyright (c) React Training LLC 2015-2019 |
| @tanstack/react-query | 5.108.9 | server-state cache | MIT | Copyright (c) 2021-present Tanner Linsley |
| @radix-ui/react-dialog | 1.3.6 | accessible dialogs and sheet | MIT | Copyright (c) 2022 WorkOS |
| zustand | 5.1.1 | session, basket and theme stores | MIT | Copyright (c) 2019 Paul Henschel |
| sonner | 2.0.8 | toasts | MIT | Copyright (c) 2023 Emil Kowalski |
| lucide-react | 1.96.0 | icons | ISC | Copyright (c) 2026 Lucide Icons and Contributors |
| maplibre-gl | 6.23.1 | vector map rendering (lazy-loaded; worker emitted as an asset) | BSD-3-Clause | Copyright (c) 2023, MapLibre contributors |
| h3-js | 4.5.0 (H3 core 4.5.0, compiled to JS) | H3 cell boundaries for the operations surge heatmap (F2-08; operations bundle only, loaded on demand) | Apache-2.0 | Copyright 2017-2021 Uber Technologies, Inc. (from the package NOTICE file, which Apache-2.0 §4(d) requires to be carried; reproduced here) |
| @fontsource-variable/inter | 5.3.2 | Inter variable font (self-hosted) | OFL-1.1 | Copyright 2016 The Inter Project Authors |
| @fontsource-variable/fraunces | 5.3.2 | Fraunces variable font (self-hosted) | OFL-1.1 | Copyright 2020 The Fraunces Project Authors |

**Development only (not shipped):**

| Package | Version | License |
|---|---|---|
| vite | 8.4.5 | MIT |
| @vitejs/plugin-react | 6.4.0 | MIT |
| tailwindcss, @tailwindcss/vite | 4.3.5 | MIT |
| vitest | 5.1.2 | MIT |
| jsdom | 29.1.1 | MIT |
| @testing-library/react | 16.3.3 | MIT |
| @testing-library/jest-dom | 8.0.0 | MIT |
| @testing-library/user-event | 14.6.15 | MIT |
| @playwright/test (and its downloaded Chromium) | 1.66.1 | Apache-2.0 |

**Assets and services:**

| Item | Source | License / terms | Attribution |
|---|---|---|---|
| 10 food photographs (`frontend/public/photos/*.webp`, resized to 1200 px WebP) | Unsplash; each photo's page was checked and shows "Free to use under the Unsplash License" | [Unsplash License](https://unsplash.com/license) | Photographers credited per file in `frontend/public/photos/CREDITS.md`. Used only to illustrate the labelled demo catalogue |
| Map tiles, styles, fonts and sprites | [OpenFreeMap](https://openfreemap.org) public instance (`tiles.openfreemap.org`, styles `positron` and `dark`), loaded by the browser at runtime and not redistributed | OpenFreeMap is free to use with no key. Map data © OpenStreetMap contributors (ODbL 1.0). Styles derive from OpenMapTiles (BSD-3-Clause code, CC-BY 4.0 design) | The required attribution ("OpenFreeMap © OpenMapTiles Data from OpenStreetMap") is shown in the map's attribution control |

**Frontend F3:** no new npm or Go dependency (package and module files unchanged since `integration/p1` @ `2679d2a`). The showcase and evidence pages use only the packages above. The optional VROOM service is also available in the bonus demo overlay `deploy/compose.demo.yaml` (`--profile vroom`), with the same pinned, unmodified image and the BSD-2-Clause terms listed under runtime services.

## Code reused from other agents in this repository (not third-party)

Batch 8 (P4) moved Codex's tested spike code into the application. These are
repository-internal sources, listed so reviewers can trace provenance:

| From (Codex, `integration/p1` @ 45c738b) | To | Change |
|---|---|---|
| `spikes/rate/adapter.go` (`Adapter`, `fallback`) and `adapter_test.go` | `internal/infrastructure/redis/ratelimit.go`, `ratelimit_test.go` | per-category budgets, O(1) LRU + idle sweep, Redis deadline and consecutive-failure breaker; both spike tests kept (adapted signatures) |
| `spikes/h3/aggregation.go` (`AggregateDemandSupply`) and its test | `internal/domain/surge/surge.go`, `surge_test.go` | cohort-scoped zone keys, dispatch presence rule for freshness, free-slot counts per rider; spike test kept (adapted types) |
| `spikes/observability` metric vocabulary | `internal/observability` (batch 7) | unchanged from batch 7 |

The spike modules themselves remain in `spikes/` unchanged (their own `go.mod`).

Frontend batch F1 reuses two repository-internal, Claude-written modules of the minimal tracker (ADR D37):

| From | To | Change |
|---|---|---|
| `internal/transport/http/web/sse.mjs` (`createSSEParser`) | `frontend/src/services/sse.js` | Unchanged apart from a provenance header |
| `internal/transport/http/web/state.mjs` (tracking reducer) | `frontend/src/features/tracking/trackingState.js` | Adds a REST-order seed, a duplicate counter, terminal clearing of rider position and late ETA, acceptance of both rider-id field names, and an ETA classification helper |
