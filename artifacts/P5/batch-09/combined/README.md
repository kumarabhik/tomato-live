# Batch 9 combined regression on `integration/p1`

**Merges:**
- `2886b32`: merges `p5-batch-09` @ `5824bc7` into `integration/p1` @ `de90fcf`.
- `4cc00b3`: merges `codex/batch-08` @ `78e1a18` unchanged (Codex CODEX-73…84: P4 verification and research).
  - The only conflict was the add/add in `docs/RESEARCH_REFERENCES.md`. Claude's audit was kept, and Codex's text was appended verbatim as its own section.
  - `docs/CODEX_STATUS.md` merged automatically: Codex's batch-8 section was appended after Claude's verbatim insertion of the batch-6 section.

**Scope of the merges:** Go code, migrations, the API and the base compose file are identical to the gated tree `47f2269` (empty `git diff --stat`, recorded in `01-static-unit-integration.txt`). The Codex merge added only docs and artifacts.

| File | Check | Result |
|---|---|---|
| `01-static-unit-integration.txt` | gofmt, vet (both tags), build, unit, host integration on real PostgreSQL, Redis and VROOM @ `4cc00b3` | clean; unit 38 ok; integration 39 ok (`integration-host.txt`) |
| `02-smoke-flags-off.txt` | `scripts/smoke.sh` against the dev stack (image `sha256:7afd87ae0595`, same code, migrations `[9]`) | 124/124 |
| `03-invariants.txt` | P0 + P1 (+P5) invariant SQL on the dev DB after the smoke | 84 checks, 0 violations |

The full race, concurrency ×5, negative controls and the flags-on smoke ran on the identical code in `../gate/`. They were not repeated here.

**Codex next step:** independent P5 verification (CODEX-82) at `integration/p1` @ `4cc00b3`, or its evidence commit.
