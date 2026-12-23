# Batch 8 evidence: P4-01 … P4-04 (local)

Branch `p4-batch-08`, created from `integration/p1` @ `45c738b` (tag `p3-local-baseline`, unchanged). Implementation `b9b5f2e`; docs, licenses and harness `493ddc6`; final docs and evidence in the batch-8 evidence commit. ADRs D35 (rate limiting) and D36 (surge).

## Gate (`gate/`)

| File | What | Result |
|---|---|---|
| `unit.txt`, `04-unit-final.txt` | `go test ./...` | 35 packages ok (final tree) |
| `integration-host.txt` | `-tags integration ./... -p 2` on the host against the real dev PostgreSQL/Redis | exit 0, 35 packages (at `b9b5f2e`) |
| `race-integration.txt` | full race suite in `golang:1.26.3-bookworm` | exit 0, 35 packages, **0 data races** (at `b9b5f2e`) |
| `05-concurrency-x5-p4.txt` | P4 rate-limit, surge, fallback, breaker and rerank tests ×5 under race | exit 0, 0 races |
| `01-gofmt-vet-modverify.txt` | gofmt, vet (with and without the integration tag), `go mod verify` | clean |
| `08-redocly.txt` | OpenAPI lint | valid, 5 warnings (same as batch 7) |
| `09-negative-control-b8.txt` | 17 mutations (`negative_control.py`) | **17/17 detected**. The first unit run (`09a-…`) found a gap (M6, budget change); a test was added |
| `10-compose-recreate-flags-off.txt` | dev stack recreated on the new image; migration 0008 applied (`[8]`), volumes preserved | healthy |
| `11-smoke-local-flags-off.txt`, `11b-…` | M1–M7 smoke, flags off | 122/122 (both; `11b` uses the fixed forged-token check) |
| `13-invariants-flags-off.txt` | P0/P1 invariant SQL on the dev DB | all 0 |
| `14-secret-scan.txt` | secret scan of evidence, docs and scripts | 0 hits |

## Feature evidence

- `flags-on-smoke*/`: both flags on, isolated project. 122/122, live 429, admin heatmap, invariants 0 (`flags-on-smoke-README.md` covers runs 1–3).
- `ab/`: A/B suite plus two extra B runs; `README.md` gives the interpretation and `SUMMARY.md` the tables. `ab-run1-sql-bug/` is the first attempt, whose DB metrics were lost to a harness SQL bug.
- `observability/`: real OTel collector spans (244 parsed, 48 with 429, 1 admin heatmap) and PromQL over the P4 series, with flags on. `observability-run1-smoke-flake/` is the run that exposed the flaky forged-token smoke check (fixed; see D36).
- `CODEX_HANDOFF.md`: reused Codex spike files; no overlap with `codex/batch-07`.

## Not done / blocked

- The public demonstration (P4-04 public part) needs hosting (P0-15). Repository and CI need authorization (P0-02/P0-17).
- Rate-limit mitigations for the measured Redis latency cost are not implemented (D35).
- JWT strict base64 decoding hardening is not done (D36 note; auth change outside P4).
