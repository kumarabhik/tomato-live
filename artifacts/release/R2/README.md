# Release Preparation R2: evidence index

**Executed by:** Claude only. Codex reached its usage limit, so **nothing in R2 is an independent verification.** Earlier independent Codex results (`artifacts/codex/*`, `docs/CODEX_STATUS.md`) are preserved unchanged and are not extended by any claim here.

## Revisions

| What | Value |
|---|---|
| `integration/p1` before R2 | `bac07a9` |
| `integration/p1` after R2-02 (owner-approved fast-forward; final integrated revision) | `6697d7f57437961153777c597d4a3fe7704a6d9f` = tag `v1.0.0-rc1` |
| R2 branch | `release/r2`, from `de5ac6a` (rc1 plus the R1 SHA record) |
| R2 application tree under test | `9b42c05` (Go/compose changes: D44 and the provider settings pass-through) |
| R2 image | `tomato:r2`, `sha256:8f45dc7443311c7c21b315bee50a906ba352573f715818f9b19c954c92e00219` (`git archive 9b42c05`) |
| R2 candidate tag | `v1.0.0-rc2` (local, annotated; tag object `dd05990`) on commit `0f4f342fe94cae788071eb46f927b4d13f0c8e2a`. This index row was recorded in the next commit, so the tagged tree says "recorded in the commit after the tag". Not merged into `integration/p1` (needs approval) |

## Documents

- `compliance.md`: R2-01 exact audit against the original brief, plus M7 in detail (R2-04).
- `publication-readiness.md`: R2-07.
- `research-decisions.md`: R2-09.
- Updated: `README.md`, `ROADMAP.md`, `docs/SUBMISSION_CHECKLIST.md`, `docs/DEPLOYMENT.md`, `docs/WALKTHROUGH.md`, `docs/EVAL_COMPATIBILITY.md` §10, `docs/DECISIONS.md` D44.

## Gate (`gate/`)

Files with a letter suffix (`07a`, `09a`, `09b`, `11a`, `13a`, `20a`, `21a`) are failing first runs caused by **my test scripts**. Each is kept, its cause is named in the corrected run's header, and none was a product defect.

| # | Check | Result |
|---|---|---|
| 01 | D44 unit test + negative control (old regex) | control FAIL as expected, fixed PASS |
| 02 | image `tomato:r2` | built |
| 03 | gofmt, vet, `go mod verify`, `go mod tidy -diff`, build, unit | clean; 40 packages ok |
| 04 | dependency annotations (R1-04 handoff), Codex spikes compile | no `// indirect` on the 3 modules, tidy clean, verify OK, spikes vet OK, spikes unchanged |
| 05 | profile A up (fresh volumes) | migrations `[1…10]`; Caddy is the only published service |
| 06 | smoke, profile A via Caddy | 122 PASS + 1 explained (SPA fallback, ADR D42) |
| 07 | **brief conformance** (literal brief payloads) | **73/73** (07a: wrong expectation on role vs transition) |
| 08 | SSE Last-Event-ID reconnect through Caddy | 15/15 |
| 09 | support live, deterministic | 51/51 (09a: field names; 09b: over-strict timestamp check) |
| 10 | rehearsal-only override applied, then removed | env confirmed both ways |
| 11 | SSE token expiry (70 s rehearsal token) | 7/7: `stream_end LIFETIME_OR_TOKEN_EXPIRY` at exp + 30 s leeway, reconnect 401 (11a: ignored the documented leeway) |
| 12 | support live, provider unreachable | 52/52, all `deterministic_fallback` / `PROVIDER_UNAVAILABLE` |
| 13 | SQL checkers + `cmd/invariantcheck`, profile A | 0 violations; I12/I14/I16 pending (not SQL-checkable) (13a: helper counted context rows) |
| 14 | exposure, profile A | only Caddy published; `/metrics`, `/debug/pprof/` not served; backend network internal |
| 15 | **backup → restore → invariants** | dump 137 KB / 164 TOC entries; all row counts equal; migrations and partial unique indexes present; 0 violations; `migrate` found nothing pending |
| 16 | **rollback r2 → r1 → r2** | 16 s / 15 s; r1 smoke 122 + 1 explained; rc1 shows the D44 defect live; r2 conformance 68/68; 0 violations |
| 17 | profile B up (VROOM, OSRM synthetic grid, Prometheus), `compose config` for both profiles | all healthy; config exit 0 ×2 |
| 18 | smoke, profile B | 122 PASS + 1 explained |
| 19 | batching demo, profile B | 18/18 |
| 20 | bonus live, profile B | 17/17; rate limit 45 × 429 with `Retry-After` from the internal network (20a: script defaults named the R1 stack) |
| 21 | **demo payment route** (Codex handoff item 1) | 31/31: absent on profile A; 401 / 403 ×3 / 404 / 400; server amount; replay duplicate; late payment refunded once (21a: boolean text in my SQL) |
| 22 | support live, profile B | 51/51 |
| 23 | invariants, profile B | 0 violations |
| 24 | Playwright flags-off, `tomato:r2` | 19/19 |
| 25 | Playwright flags-on, `tomato:r2` | 19/19 passed (18.6 min); screenshots restored afterwards |
| 26 | targeted integration (webhook, refunds, payment races, demo pay, support), real PostgreSQL + Redis | 16 PASS, `ok` |
| 27 | race on the changed packages (payments, anthropic adapter, support), ×3 | 3 packages ok, 0 data races, exit 0 |
| 28 | secret scans (tracked files, history, exact R2 rehearsal values) | worktree: the same 10 hits as R1, all gitignored files or synthetic fixtures; history: 4 new credentialed-URL paths, all placeholders (`***`, `<generated>`, `<secret>`); exact-value check of 6 R2 secrets: 0 hits. No real credential |
| 28a | first worktree scan, run while Playwright was writing traces (condensed) | 17,042 hits, all in Playwright's temporary, gitignored trace directory (test-session JWTs) plus the 10 above; rerun after Playwright finished as 28 |

Scripts written in R2 (each reusable against any base URL):
- `brief_conformance.sh`
- `support_live.sh`
- `sse_token_expiry.sh`
- `demopay_live.sh`
- `backup_restore.sh`
- `inv.sh`

## Reused from R1 (unchanged code)

Full race (R1 `gate/17`), concurrency ×5 (`gate/20`), real OSRM/VROOM (`gate/21`), host integration (`gate/05`, `05b`), vitest/build/licences (`gate/18`), Caddy check (`gate/24`). R2 changed one regex in `internal/application/payments` and two compose environment lines. No dispatch, location, tracking, migration or frontend code changed.

## Skipped, timing-sensitive, unresolved

- **Not run in R2:**
  - full-suite race and the concurrency ×5 set: reused from R1, no affected code;
  - the P3 simulator and the 300 orders / 120 s workload: historical batch 7, no dispatch change;
  - real-road OSRM: no licensed extract;
  - a live LLM call: no authorized key.
- **Timing-sensitive:** four host-integration tests with 700 ms test-only TTLs failed under load in R1 (an isolated rerun passed). They were not rerun in R2. Deployed TTLs are 30 s and 60 s.
- **Rate limiting through Caddy TLS from one sequential client** rarely triggers 429. The budgets are per second, so the burst checks run from the internal network. Recorded, not a defect.
- **Not shown locally:** public reachability, a real ACME certificate, DNS, off-host backups, a production-sized restore, a binary rollback across a migration.

## Docker resources (Claude's own; nothing of Codex's touched)

- `claude-r2-eval` and `claude-r2-demo` were stopped with `down`, **without `-v`**. Their volumes are kept: `claude-r2-eval_{pgdata,caddy_data,caddy_config}` and `claude-r2-demo_{pgdata,caddy_data,caddy_config}`.
- The restore target `claude-r2-restore` is stopped, not deleted. Its volume `claude-r2-restore_pgdata` and network `claude-r2-restore_net` remain.
- The backup dump and rehearsal env files are in a scratch directory outside the repository.
- `tomato-fe` was left running on `tomato:r2` in the flags-on profile after the browser runs.
