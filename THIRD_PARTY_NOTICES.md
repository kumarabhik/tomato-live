# Third-party notices

Tomato Live is compiled into one Go binary. The binary statically links the Go modules listed below. **No upstream source files have been copied, vendored or modified into this repository.** (`internal/infrastructure/osrm/client.go` is original code that follows the request/response handling of the project's own Codex spike `spikes/osrm`; it contains no OSRM source.) Every component is used as an unmodified, version-pinned Go module, resolved and checksum-verified through `go.mod`/`go.sum` (`go mod verify` runs in the Docker build).

The full license text of each module, taken from the exact pinned version in the Go module cache, is stored in [LICENSES/third-party/](LICENSES/third-party/). The container image ships those files plus this notice under `/licenses/`.

The project's own license has not been selected yet; this file covers third-party code only.

## Direct dependencies

| Module | Version | Used for | License | Copyright line (from upstream LICENSE) | License file |
|---|---|---|---|---|---|
| [github.com/jackc/pgx/v5](https://github.com/jackc/pgx) | v5.7.2 | PostgreSQL driver and connection pool (`pgxpool`) | MIT | Copyright (c) 2013-2021 Jack Christensen | `github.com_jackc_pgx_v5.txt` |
| [github.com/redis/go-redis/v9](https://github.com/redis/go-redis) | v9.7.0 | Redis client: GEO, presence, Lua scripts | BSD-2-Clause | Copyright (c) 2013 The github.com/redis/go-redis Authors. | `github.com_redis_go-redis_v9.txt` |
| [github.com/golang-jwt/jwt/v5](https://github.com/golang-jwt/jwt) | v5.2.1 | JWT signing and verification (HS256) | MIT | Copyright (c) 2012 Dave Grijalva (and later contributors) | `github.com_golang-jwt_jwt_v5.txt` |
| [github.com/google/uuid](https://github.com/google/uuid) | v1.6.0 | UUID generation and parsing | BSD-3-Clause | Copyright (c) 2009,2014 Google Inc. All rights reserved. | `github.com_google_uuid.txt` |
| [golang.org/x/crypto](https://cs.opensource.google/go/x/crypto) | v0.40.0 | bcrypt password hashing | BSD-3-Clause | Copyright 2009 The Go Authors. | `golang.org_x_crypto.txt` |
| [github.com/anthropics/anthropic-sdk-go/v2](https://github.com/anthropics/anthropic-sdk-go) | v2.26.0 | optional support provider (Messages API tool use), `internal/infrastructure/anthropic` | Apache-2.0 (v2+; the bundled LICENSE-MIT covers pre-v2 contributions) | Copyright 2023 Anthropic, PBC. | `github.com_anthropics_anthropic-sdk-go_v2.txt` |

## Indirect dependencies (required by the modules above)

| Module | Version | Pulled in by | License | License file |
|---|---|---|---|---|
| github.com/jackc/pgpassfile | v1.0.0 | pgx | MIT | `github.com_jackc_pgpassfile.txt` |
| github.com/jackc/pgservicefile | v0.0.0-20240606120523-5a60cdf6a761 | pgx | MIT | `github.com_jackc_pgservicefile.txt` |
| github.com/jackc/puddle/v2 | v2.2.2 | pgx (pool) | MIT | `github.com_jackc_puddle_v2.txt` |
| github.com/cespare/xxhash/v2 | v2.2.0 | go-redis | MIT | `github.com_cespare_xxhash_v2.txt` |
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
| go.opentelemetry.io/otel | v1.33.0 | anthropic-sdk-go | Apache-2.0 | `go.opentelemetry.io_otel.txt` |
| go.opentelemetry.io/otel/metric | v1.33.0 | anthropic-sdk-go (via otel) | Apache-2.0 | `go.opentelemetry.io_otel_metric.txt` |
| go.opentelemetry.io/otel/trace | v1.33.0 | anthropic-sdk-go (via otel) | Apache-2.0 | `go.opentelemetry.io_otel_trace.txt` |
| go.opentelemetry.io/auto/sdk | v1.1.0 | anthropic-sdk-go (via otel) | Apache-2.0 | `go.opentelemetry.io_auto_sdk.txt` |
| github.com/go-logr/logr | v1.4.2 | anthropic-sdk-go (via otel) | Apache-2.0 | `github.com_go-logr_logr.txt` |
| github.com/go-logr/stdr | v1.2.2 | anthropic-sdk-go (via otel) | Apache-2.0 | `github.com_go-logr_stdr.txt` |
| go.yaml.in/yaml/v4 | v4.0.0-rc.2 | anthropic-sdk-go (via invopop/jsonschema) | Apache-2.0 (with upstream NOTICE, included) | `go.yaml.in_yaml_v4.txt` |

The list above is exactly the set of modules `go version -m` reports for the built `tomato` binary at this commit.

The Go standard library and runtime (BSD-3-Clause, The Go Authors) are also linked into the binary.

## Runtime services and tools (not linked, run unmodified)

| Component | Pin | Role | License |
|---|---|---|---|
| PostgreSQL | `postgres:17.2-alpine@sha256:7e5df973…` (digest pinned in `deploy/compose.yaml`) | transactional authority | PostgreSQL License |
| Redis | `redis:7.4.2-alpine@sha256:02419de7…` (digest pinned in `deploy/compose.yaml`) | GEO, presence, session cache | RSALv2 or SSPLv1 (dual license of Redis 7.4). The Redis server is run as an unmodified separate process and is not distributed by this project. |
| Swagger UI (`swagger-ui-dist`) | 5.17.14 from unpkg with SRI, `internal/transport/http/docs.go` | `/docs` page, loaded by the browser | Apache-2.0 |
| Redocly CLI | `redocly/cli:1.25.15` (development only) | OpenAPI lint | MIT |
| OSRM (`osrm-backend`, upstream C++ engine) | `ghcr.io/project-osrm/osrm-backend:v6.0.0@sha256:729461bcc9ae9e6aafa92c0f93db9b060a32e85d5e72092c01ae4a4a9f1eb564` (local verification only; optional `ROUTING_PROVIDER=osrm`, default off) | road-aware ETA legs over HTTP; not linked, not distributed | BSD-2-Clause. Verified only on a synthetic grid generated by `deploy/osrm/make_grid.py`; no OpenStreetMap (ODbL) data is used or shipped. |

## Architectural references (no code used)

These projects were consulted as design references only. No source code, schema or text from them is part of this repository:

- [Traccar](https://github.com/traccar/traccar): separating a device's last heartbeat from its last trustworthy position, and treating a missing position as unknown rather than offline. See ADR D29 in [docs/DECISIONS.md](docs/DECISIONS.md).
- [Fleetbase Fleet-Ops](https://github.com/fleetbase/fleetops) (AGPL-3.0): per-reason skip counts recorded on each dispatch decision (`offer_created` event, P1-10). No code was used.

Planned integrations and their inspected sources are tracked in [docs/OSS_INTEGRATION_MATRIX.md](docs/OSS_INTEGRATION_MATRIX.md). They are not listed above until they are actually in the build.
