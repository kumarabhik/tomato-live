# FINAL-09 preparation (publication, CI, deployment, public smoke)

**Status: PREPARED, not complete.** No repository has been created, nothing has been pushed, no history has been rewritten, no hosting has been bought and nothing is deployed. FINAL-09 stays open until all three of these are verified:
- the public repository exists with a green GitHub Actions run;
- both profiles are deployed;
- `scripts/public/public_smoke.sh` passes against the real public URLs.

FINAL-10 has not started. Claude executed everything here; there is no independent verification.

## 1. Ancestry, tag and Git state (item 1)

| Check | Result |
|---|---|
| Approved baseline | `release/final-candidate` @ `e99dbdf`; working tree clean before preparation |
| Release tag | `v1.1.0-rc1` (annotated, tag object `e169f49`) → `8034112`, an ancestor of `e99dbdf` (`git merge-base --is-ancestor`) |
| Preparation branch | `release/publication-final`, from `e99dbdf`. `e99dbdf` and `release/final-candidate` are unchanged |
| Preparation commits | `b7ab4f7` (MIT licence), `cd033df` (public smoke harness, API 404 checks, CI frontend job), then this preparation evidence. **No application code changed:** `git diff e99dbdf` is empty for `cmd/ internal/ migrations/ frontend/src/ deploy/ go.mod go.sum`. The Dockerfile gains only `COPY LICENSE /licenses/LICENSE` |
| Existing tags | `p3-local-baseline`, `v1.0.0-rc1`, `v1.0.0-rc2`, `v1.1.0-rc1` unchanged, all contained in the branch |

## 2. Contributions included (item 2)

All 42 local branches were checked with `git merge-base --is-ancestor <branch> HEAD`. Every one is contained except the two recorded as intentionally unmerged (D50):
- `codex/batch-06` @ `c4b8e6c`, the simulator conflict;
- `infra/codex-simulator` @ `e23e625`, superseded.

The branch therefore contains:
- P0–P5 backend;
- F1–F3 frontend;
- R1/R2 release work;
- the PUB publication preparation;
- AI and Groq support;
- the copilot batch (ops copilot);
- the reliability and final-verification batches;
- ML-01 … 12 research and closure;
- FINAL-01 … 08.

## 3. What was prepared (items 3–13)

| Item | Deliverable |
|---|---|
| 3 Publication procedure for `kumarabhik/tomato-live` | `PUBLICATION_PROCEDURE.md`: repository creation, optional P1, final tag, pre-push scan, E1 or E2 push from a fresh clone, Actions |
| 4 MIT licence, Abhishek Kumar | `LICENSE` at the root (commit `b7ab4f7`); the image ships it as `/licenses/LICENSE` (verified in an export of `tomato:pub-final`). Its scope note (in `THIRD_PARTY_NOTICES.md` since the standard-MIT fix, so GitHub detects the licence) excludes the Unsplash photos (`frontend/public/photos/*.webp`, credited in `CREDITS.md`), `LICENSES/third-party/*`, the fonts (SIL OFL 1.1), installed dependencies and container images. `THIRD_PARTY_NOTICES.md`, README, `frontend/package.json` and the lockfile, DEPLOYMENT O9 and checklist A3 updated. Dependencies are unchanged since the R1 audit; vitest 120/120; `npm ci` accepts the lockfile |
| 5 Sanitization options | `SANITIZATION_OPTIONS.md`: P0/P1/P2 for 242 paths in 27 files, and E1/E2/E3 for the address on 157 commits and 4 tags, with a recommendation for each |
| 6 History rewrite only in a separate clone | E2 rehearsed in a throwaway clone (`rehearsal/e2-rehearsal.txt`): 157 commits identical in tree, dates and subjects; 0 objects with the old address after gc. One gap found and fixed in the procedure: carry over the tagger dates |
| 7 No credentials, restricted data, weights or private config | FINAL-08 scan of `v1.1.0-rc1`: 0 of 16 secret values; no provider keys, LaDe raw data or weights. Rerun on the final preparation commit: §5 below. No tracked `.env`, `prod.env`, `stack.env`, key or certificate files |
| 8 GitHub Actions | `.github/workflows/ci.yml`: the backend job now repeats the full `make concurrency` set ×5; a new frontend job runs vitest, a build with no source maps, licences and the bundle secret scan. actionlint 1.7.7: clean. **Not yet run on GitHub** |
| 9 Evaluator profile | `DEPLOYMENT_PROFILES.md` §A, mapped requirement by requirement. Rehearsed: TLS and redirect, exposure, API 404, smoke 127/127, brief 68/68, support 51/51, web checks 12/12 |
| 10 Demo profile | `DEPLOYMENT_PROFILES.md` §B. Rehearsed: smoke 127/127, brief 68/68, batching 18/18, web checks 12/12, invariants PASS, host-side bonus 17/17 ×3 after the isolation fix (`scripts/public/bonus_live.sh`; the first run gave 16/17 from a drained bucket). The ops copilot conflicts with `EVAL_MODE` (decision H6) |
| 11 Infrastructure and hosting decisions | `DEPLOYMENT_PROFILES.md`: VM sizing from compose limits and measured P3 peaks; decisions H1–H7 |
| 12 Public smoke | `scripts/public/public_smoke.sh`, `scripts/public/support_provider_once.sh` and `frontend/tests/public/public.spec.js`. Coverage matrix in `PUBLIC_SMOKE.md` |
| 13 SPA fallback kept, API 404 verified | `smoke.sh`: unknown `/api/*` (GET and POST) → JSON 404 envelope. An unknown non-API path → JSON 404 (API alone) or the SPA page (web build); anything else fails. The old "known failure" is gone: smoke is 127/127 on both profiles |

## 4. Decisions needed from you (item 14)

Items already decided by you: the public repository name `kumarabhik/tomato-live`, and MIT with Abhishek Kumar (applied locally).

| # | Decision | Recommendation |
|---|---|---|
| D1 | Approve creating the public repository `kumarabhik/tomato-live` (step 0) | yes, when ready to publish |
| D2 | Paths: **P0** / **P1** / P1 except Codex's file / P2 | P1 |
| D3 | Email: **E1** keep / **E2** rewrite in a publication clone (give the exact noreply address) / E3 | E2 if the institutional address must stay private; otherwise E1 |
| D4 | Tags to publish: `v1.1.0` (new, on the publication commit) and `v1.1.0-rc1`; also `v1.0.0-rc1` and `v1.0.0-rc2`? | publish `v1.1.0`, `v1.1.0-rc1`, `v1.0.0-rc1`, `v1.0.0-rc2`; keep `p3-local-baseline` local |
| D5 | Fast-forward `integration/p1` to the publication commit? (Local only; the public branch is `main`) | optional; not needed for publication |
| D6 | Enable GitHub Actions (on by default for a new public repository) | yes |
| H1–H3 | Hosting provider and cost, DNS names, backup target | your choice; evaluator 2 vCPU / 2 GB, demo 4 vCPU / 4 GB |
| H4 | GroqCloud on the demo host: dedicated key with a provider-side monthly spend limit, plus consent | yes with a spend limit, or no |
| H5 | OSRM data on the demo host: none, synthetic grid, or a licensed OpenStreetMap extract | synthetic grid or none |
| H6 | Ops copilot in public: C0 recorded evidence only, or C1 a third non-evaluator deployment | C0 |
| H7 | Web app on the evaluator host | ship it (rehearsed; API unchanged) |
| D7 | Publish the live URLs in the README after the public smoke passes | yes, after it passes |

## 5. Exact sequence once approved

1. **Repository** (D1): `gh repo create kumarabhik/tomato-live --public --disable-wiki`, empty.
2. **Paths** (D2 = P1): `PUBLICATION_PROCEDURE.md` step 1, as a forward commit on `release/publication-final`.
3. **Final tag** (D4): `git tag -a v1.1.0 … HEAD` (step 2).
4. **Pre-push scan**: step 3. It must show 0 secret values and 0 keys.
5. **Push**: step 4a (E1) or 4b (E2), from a fresh clone; `main` plus the chosen tags only.
6. **CI**: step 5, `gh run watch … --exit-status`. Record the run URL.
7. **Hosts** (H1, H2): VMs and DNS, then `docs/DEPLOY_RUNBOOK.md` §0, §A (evaluator), §B (demo) at tag `v1.1.0`, and §C only if H4 = yes.
8. **Public smoke**: `PUBLIC_SMOKE.md` for each host, plus the host-side checks. Commit the evidence under `artifacts/release/FINAL-09/public/`.
9. **Close FINAL-09** only when steps 6 and 8 are green. Then the README live URLs (D7).

## 6. Rehearsal evidence

`rehearsal/` holds:
- `public-eval/`, `public-demo/`: the wrapper's per-check files;
- `profile-A-up.txt`, `profile-B-up.txt`;
- `p1-dry-run.txt`;
- `e2-rehearsal.txt`.

Private paths are redacted to `<home>`, `<worktree>` and `<scratch>`.
