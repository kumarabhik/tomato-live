# Combined Claude + Codex regression on `integration/p1` @ `1fa3faa`

`1fa3faa` is two `--no-ff` merges on top of `3dfc672`:
- `d790461` merges `p2-batch-06` (`38032e1`, `0ac627b`, `3769efb`);
- `1fa3faa` merges `codex/batch-05` @ `bfdec60`. That branch carries Codex's independent P1 verification, `docs/CODEX_STATUS.md`, the spike gofmt and `TestDrainLivenessWithWorkArrivingDuringDrain`.

Both merges were conflict-free. No file in a Codex worktree was edited. All runs were by Claude on 2026-12-23, with the same environment as `../README.md`.

| # | Check | Exit | Result | File |
|---|---|---|---|---|
| 1 | `gofmt -l .` (whole repo incl. `spikes/`), `go vet` (plain and integration tags), `go build ./...`, unit, `go mod verify` | 0 | gofmt clean everywhere, including the Codex spikes; all unit packages ok | `01-fmt-vet-build-unit.txt` |
| 2 | full integration under race (container, `-v`) | 0 | 224 tests + 68 subtests pass, 0 FAIL, 0 `DATA RACE`. 3 env-gated skips: `TestLegsAgainstRealEngine` and `TestRoutePlanETAWithRealOSRM` (no OSRM inside the container; run in 4) and Codex's black-box `TestDispatchRaceScenarios`. Codex's drain-liveness test passes | `02-race-full.txt` |
| 3 | spike modules (`spikes/h3`, `spikes/rate`, `spikes/observability`): `go vet` + `go test` | 0 | ok (observability has no tests). They are still isolated and not imported by the application | `03-spike-modules.txt` |
| 4 | host integration with self-hosted OSRM v6.0.0 | 0 | All packages ok; both real-engine tests pass | `04-integration-host-osrm.txt` |
| 5 | compose rebuild | 0 | Healthy; schema_migrations `1..7` | `05-compose-rebuild.txt` |
| 6 | compose smoke (P0 + P1 + P2 M1–M7) | 0 | 122 passed / 0 failed | `06-smoke-local.txt` |
| 7 | P0/P1 invariant SQL + Codex `cmd/invariantcheck` | 0/0/0 | 0 violations; I12/I14/I16 pending (not relational) | `07-invariants.txt` |
| 8 | secret scan | — | CLEAN | `08-secret-scan.txt` |

The OSRM test container `tomato-osrm-test` (started by Claude for these runs) was stopped and removed afterwards.
