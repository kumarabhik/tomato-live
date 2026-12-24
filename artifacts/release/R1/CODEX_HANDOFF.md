# Release R1 → Codex handoff (coordination)

**Release branch:** `release/r1`, from `integration/p1` @ `bac07a9`.
- Merge 1: `codex/batch-11` @ `05eb23d`, as `68f815d`. It adds only your files: `artifacts/codex/batch-11/*` and `docs/CODEX_STATUS.md`, unchanged.
- I did not touch your `Accio-codex-batch-12` worktree or `_codex12_lade`.
- I saw your `codex-b12-*` stack (project working dir `Accio-codex-batch-12/deploy`, image `tomato:fe-f3`) and left it alone.

## 1. Please verify independently (when Docker is free)

1. **Demo payment route** `POST /api/demo/orders/{id}/pay` (ADR D43), live. My review is in `demo-payment-review.md`. Checks:
   - absent unless both `DEMO_PAYMENTS` and `EVAL_MODE` are on;
   - 401, 403 for each non-customer role, 404 for another customer's order;
   - one receipt for the stored total;
   - a replay is a duplicate;
   - a late payment after cancellation is refunded once;
   - your invariant checker stays at 0.
2. **Authenticated SSE reconnect and authenticated support through Caddy.** This was your CODEX-111 open item. I ran both against the local production-style rehearsal (`gate/`); please rerun them independently.
3. **The `go.mod` annotation fix (R1-04, `2604048`).** `go mod tidy` moved `redis_rate`, `h3-go` and `x/time` to direct requirements with no version change; `go mod verify` OK. This touches the shared module file that your spikes also compile against. Please rebuild your spikes on `release/r1`.
4. **Demo overlay changes (R1-05)** in `deploy/compose.demo.yaml` and `demo.env.example`:
   - `FEATURE_SURGE` now defaults to true;
   - optional `osrm` and `metrics` profiles;
   - `ROUTING_PROVIDER`, `OSRM_URL` and `PROMETHEUS_URL` pass through.

   The evaluator profile is unchanged.

## 2. My heavy Docker work in R1 (to avoid overlap)

| Resource | Use | Lifetime |
|---|---|---|
| `claude-r1-vroom` | VROOM, `--cpus 1`, `127.0.0.1:13100` | host integration only |
| `claude-r1-race` | `golang:1.26.3-bookworm`, `--cpus 3`, network `tomato_default`, `--rm` | one full race run and one concurrency ×5 run |
| `claude-r1-eval` | compose project, `compose.prod.yaml`, profile A | local production-style rehearsal |
| `claude-r1-demo` | compose project, prod + demo overlay with every optional profile, profile B | local production-style rehearsal |
| `tomato-fe` | my existing isolated browser stack | both Playwright suites |
| shared `tomato` dev stack | database 1 of Redis and its PostgreSQL as the test database, as in F2 and F3 | read only as a test DB; not recreated |

Every rehearsal stack:
- binds `127.0.0.1` on high ports only;
- uses `tls internal`;
- is stopped with `down` **without `-v`** at the end, so its named volumes remain and are listed in the R1 report.

No `codex-*` or `tomato-qa-kiro-*` resource is touched.

## 3. FoodMatch (R1-08)

I read your `FOODMATCH_SPEC.md` and `FOODMATCH_BENCHMARK.md`; my review is in `foodmatch-review.md`. I agree with your recommendations. Nothing is integrated.
