# Publication preparation: evidence index

Every check here was executed by Claude on one workstation. Codex was unavailable (usage limit), so none of this has been independently verified. Nothing was published, deployed or provisioned. The full R2 regression was **not** repeated: R2 evidence (`artifacts/release/R2/`) covers the unchanged backend, and the checks below cover only what changed (a frontend build setting, the Caddyfile, one new Go test, docs) plus the publication questions.

## Baseline

| Item | Value |
|---|---|
| `integration/p1` | fast-forwarded `6697d7f` → **`0f4f342`** (`v1.0.0-rc2`) with owner approval, after checking that the tree was clean and that `integration/p1` was an ancestor of rc2 (`git merge --ff-only`) |
| Tags | `v1.0.0-rc1` → `6697d7f`, `v1.0.0-rc2` → `0f4f342` (annotated, local, unchanged) |
| `release/r2` | `b95b50b`, preserved. It holds one documentation commit after rc2, which records the rc2 SHA in the R2 evidence index |
| `release/publication` | created from `b95b50b`; holds the publication-preparation commit(s). It is not merged into `integration/p1` (owner checklist item 5) |
| Tested backend tree | unchanged from rc2 except one new test (`internal/infrastructure/anthropic/provider_test.go`) |

## Changes

| File | Change |
|---|---|
| `frontend/vite.config.js` | `build.sourcemap: true` → `false` |
| `deploy/Caddyfile` | `/assets/*`: `@sourcemap path *.map` → `respond 404` before `file_server` |
| `frontend/src/test/deployGuard.test.js` | new guard: the build config emits no maps, and Caddy refuses them |
| `frontend/tests/deploy/caddy.spec.js` | new deploy check: no `.map` in `dist`; every `sourceMappingURL` target and every `<asset>.map` is a 404 |
| `internal/infrastructure/anthropic/provider_test.go` | new `TestAPIKeyNeverInErrors` (401, 403, 529 with the key echoed by upstream, and an unreachable endpoint) |
| `docs/DEPLOY_RUNBOOK.md` | new: exact commands for both profiles, the secure AI provider configuration, rollback |
| `README.md`, `docs/DEPLOYMENT.md`, `docs/SUBMISSION_CHECKLIST.md`, `ROADMAP.md` | links, licence status, A6/A9, repository name |
| this folder | proposals, owner checklist, tools, evidence |

## Evidence

| # | Check | Result |
|---|---|---|
| 01 | negative control: the new source-map guard run against the old `vite.config.js` | fails as expected (1 failed, 4 passed) |
| 02 | frontend build plus full vitest | build ok; 0 `.map` files; credential shapes in `dist`: 0 files; vitest 13 files / 105 tests passed |
| 03 | Caddy deploy check (pinned Caddy 2.8.4, real Caddyfile, new `dist`, local `tomato-fe` stack on `tomato:r2`) | 6/6, including "no source maps are published" |
| 04 | Caddy rule control: a probe `.map` placed in `dist` | old Caddyfile 200, new Caddyfile 404; probe removed |
| 05 | provider key handling: gofmt, vet, `TestAPIKeyNeverInErrors` plus the existing redaction and failure-mode tests; the anthropic, config and support packages | all pass; no negative control (it would need a deliberate leak in the adapter) |
| 06 | publication-scope scan: 109 commits, 2,069 blobs, commit messages; 25 exact secret values from 10 local files; 11 key shapes; emails; local paths | 0 value hits; only the known fixtures and placeholders match; the owner's institutional email is the identity on every commit; 242 local paths in 27 tip files (28 blob paths in history) |
| 07 | licence compatibility for MIT | Go: 50 linked modules, all in the notices; frontend runtime: 62 packages, all permissive; no copyleft linked or bundled; the photos are under the Unsplash License |
| 08 | path redaction rehearsal on an exported copy | 242 occurrences in 27 files redacted, 0 left; only redacted lines changed; JSON parse unchanged (12 changed files all parse) |
| 09 | email rewrite rehearsal in a separate clone (option E2) | 109 → 109 commits; trees, dates and subjects identical; 0 objects with the old email after the tags were recreated and backup refs deleted; the original repo is untouched |
| 10 | runbook web build in `node:22-bookworm-slim` (digest pinned) from a clean export | ok; 0 maps; same bundle hash as the local build |
| 11 | runbook validation: A2/B2/C2 heredocs extracted from the runbook, run with test values, and the real compose files rendered | profile A: bonus flags off; profile B: every bonus on with VROOM and Prometheus; `ai.env` turns the provider on in both; only 80/443 published; secrets 64 hex chars |
| 12 | pre-commit check of the 27 changed or new files | 0 secret values, 0 key shapes, 0 local paths, 0 email-domain mentions |

R2 `gate/28` (secret scans of the tree and history at rc2) and R2 `gate/24`–`25` (Playwright both profiles on `tomato:r2`) are reused. The source-map change does not affect the Playwright suites. The Caddy deploy check (03) covers the build that Caddy serves.

## Documents

- [sanitization-proposal.md](sanitization-proposal.md): findings, options for paths (P1) and email (E1/E2), the exact procedure.
- [license-proposal.md](license-proposal.md) and [LICENSE.MIT.proposed](LICENSE.MIT.proposed): MIT, scope exceptions, compatibility, follow-up edits.
- [OWNER_CHECKLIST.md](OWNER_CHECKLIST.md): only the decisions that need authorization.
- [../../../docs/DEPLOY_RUNBOOK.md](../../../docs/DEPLOY_RUNBOOK.md): exact deployment commands for both profiles, and the AI provider configuration.
- [tools/redact_local_paths.py](tools/redact_local_paths.py): the forward redaction tool (dry run by default).
