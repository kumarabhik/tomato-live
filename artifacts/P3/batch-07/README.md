# Batch 7 evidence: P3-01 … P3-09 (local)

- **Branch:** `p3-batch-07`, from `integration/p1` @ 497374b.
- **Code commits:**
  - 7cf92bb: observability, wake-schedule race fix, pool default, SSE
    revocation, 499 logging, simulator accounting.
  - 00982ba: worker drain fix, chaos/perf tooling.
  - aae8bf0: OSRM snap radius.
  - 5361ee1: simulator failure-reason test, k6/perf harness fixes.
- **Later commits:** docs/evidence, k6 summary hygiene and perf guards. The
  final SHAs are in ROADMAP.md.

Results are summarised in `docs/P3_RESULTS.md`. Nothing here is a public
deployment: P0-15/P0-16 remain BLOCKED.

| Path | What |
|---|---|
| `scenarios/README.md` | P3-03/P3-04 run index; Scenario A "191 failures" investigation; prelim stall explanation |
| `scenarios/official/` | A/B/C × 2 seeds on fresh isolated stacks (image db183615609e @ 7cf92bb); `summary.json` |
| `scenarios/official/a-run1-lock-waits.md` | A-run1 rider-row lock waits: statement identified (`lockRiderRow`), classified as bounded contention |
| `recovery/` | P3-05 chaos run (worker restart/SIGKILL, Redis flush and outage, API restart) with invariants and accounting; README |
| `perf/run1/`, `perf/run1-summary.md`, `perf/run1-host-monitor.csv` | P3-06 stepped open-loop k6 run plus 250-stream SSE; host/VM health log |
| `perf/aborted-5s-steps/` | Unintended 5 s probe at higher rates that hung the shared Docker engine (ceiling evidence; not a result) |
| `observability/` | OTel span attribute check, PromQL verification, smoke run with metrics |
| `osrm/` | Real OSRM v6.0.0 Monaco test, before and after the snap-radius fix; NoSegment probe |
| `fixes/` | Before/after evidence: wake-schedule race, worker drain, fresh-volume migrate |
| `negative_control.py` | 14 mutations B7-M1 … B7-M14 |
| `gate/` | Verification gate outputs, numbered (see below) |
| `CODEX_HANDOFF.md` | Overlap with Codex-owned files and requested independent checks |

## Gate (`gate/`)

| File | Check |
|---|---|
| `01-gofmt-vet.txt` | gofmt (excluding spikes/), go vet with and without `integration`, go mod verify |
| `02-integration-host.txt` | Full `-tags integration` suite on the host against the dev stack |
| `03-race-integration.txt` | Full `-race -tags integration` suite in `golang:1.26.3-bookworm` |
| `04-unit.txt` | Unit tests (includes archtest and the property model) |
| `05-concurrency-x5.txt` | `make concurrency` set plus the new drain/wake tests, ×5 under race |
| `06-migrations.txt` | Migration tests (fresh, idempotent, advisory lock) |
| `08-redocly.txt` | OpenAPI lint |
| `09-negative-control*.txt` | Batch 7 and batch 6 mutation controls |
| `11-smoke-local.txt` | Compose smoke including M1–M7 on the rebuilt dev stack |
| `13-invariants.txt` | P0/P1 invariant SQL after smoke traffic |
| `14-secret-scan.txt` | Secret/JWT scan of this evidence, docs and tooling |
| `integration-host.txt`, `negative-control-b7*.txt` | Earlier in-batch runs, kept for history |
