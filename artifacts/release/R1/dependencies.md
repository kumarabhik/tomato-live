# R1-04 Dependency and license check

**Branch:** `release/r1`. **Toolchain:** Go 1.26.3, Node 24.

## Go module graph

**Change.** `go mod tidy` made the following changes; its full preview is below.
- `github.com/go-redis/redis_rate/v10 v10.0.1`, `github.com/uber/h3-go/v4 v4.6.0` and `golang.org/x/time v0.10.0` moved from `// indirect` to the direct `require` block. `internal/infrastructure/redis/ratelimit.go` and `internal/domain/surge` import them directly.
- Two unused `go.sum` lines for `golang.org/x/time v0.5.0` were removed.

**Results:**
- **Version changes:** none. Every module keeps its exact version (checked by diffing the module/version pairs before and after).
- `go mod verify`: all modules verified.
- `go build ./...`: OK.
- Full regression after the change: see `gate/`.
- **Upgrades:** none.

```
 require (
 	github.com/anthropics/anthropic-sdk-go/v2 v2.26.0
+	github.com/go-redis/redis_rate/v10 v10.0.1
 	...
+	github.com/uber/h3-go/v4 v4.6.0
 	...
+	golang.org/x/time v0.10.0
 )
-	github.com/go-redis/redis_rate/v10 v10.0.1 // indirect
-	github.com/uber/h3-go/v4 v4.6.0 // indirect
-	golang.org/x/time v0.10.0 // indirect
go.sum: -golang.org/x/time v0.5.0 h1:… / go.mod h1:…
```

## Release binary versus notices

- **Build:** `CGO_ENABLED=0 go build -trimpath ./cmd/tomato`, then `go version -m` lists 50 linked modules.
- **License files:** every one has a file in `LICENSES/third-party/` (50 files).
- **Notices:** every one is listed in `THIRD_PARTY_NOTICES.md` with the same version as in the binary.

## Frontend

- **Allowlist check.** `npm run lint:licenses` exits 0. Every direct dependency is on the allowlist (MIT, ISC, BSD-2/3-Clause, Apache-2.0, OFL-1.1).
- **Runtime packages.** The lockfile has 62 non-dev packages:

  | License | Packages |
  |---|---|
  | MIT | 43 |
  | ISC | 9 |
  | BSD-3-Clause | 3 |
  | BSD-2-Clause | 2 |
  | OFL-1.1 | 2 (fonts) |
  | Apache-2.0 | 1 |
  | MIT OR Apache-2.0 | 1 |
  | 0BSD | 1 |

  No copyleft package is bundled.

## Services run unmodified (not linked or bundled)

| Service | License | Use |
|---|---|---|
| PostgreSQL | PostgreSQL License | — |
| Redis 7.4.2 | BSD-3-Clause | Redis 7.4 is the last BSD release line; later versions changed license, so the pin matters |
| Caddy | Apache-2.0 | — |
| OSRM | BSD-2-Clause | optional |
| VROOM | BSD-2-Clause | optional |
| Prometheus | Apache-2.0 | optional |
| k6 | AGPL-3.0 | a test tool only, never distributed |

## Data and references

- **OpenStreetMap data:** ODbL. It is used only by an operator-provisioned OSRM; the repository ships no map data (the synthetic grid only).
- **Reference repositories:** FoodMatch, mdrplib, mdrp-sim and the LaDe code have no license, so none of their code is used. Fleet-Ops is AGPL and only its concept is used. See `docs/RESEARCH_REFERENCES.md`.
- **Codex batch 11:** its FoodMatch experiment is independent SciPy code that only reads the upstream for algorithm identification; nothing was copied.

## Owner decision still needed (not made here)

**The project's own license.** There is no root `LICENSE` file, deliberately.

**Facts that constrain the choice:**
- Every linked or bundled dependency is permissive. The candidates are Apache-2.0 (anthropic-sdk-go, OpenTelemetry), MIT, BSD and ISC, so MIT, Apache-2.0 and BSD-3-Clause are all compatible.
- Apache-2.0 dependencies require their `NOTICE` content to be kept. That is already done in `LICENSES/third-party/`.
- No AGPL or unlicensed code is in the repository.

**Before publishing:**
1. Add the chosen `LICENSE` file.
2. State the license in the README.
