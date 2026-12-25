# Copilot batch 01: AI-10 live check and the operations copilot (COPILOT-01, 04, 05; 06 and 07 partial)

Claude ran every check on 2026-12-25. There was no independent verification; Codex was unavailable.

- **Branch:** `copilot/batch-01`, from `ai/batch-02` @ `cc6f35b`.
- **Unchanged:** `release/publication`, `integration/p1` and the RC tags.
- **Not done:** no merge, push, publish, deploy or history rewrite, and no ML.

## Tested SHAs

| What | SHA | Notes |
|---|---|---|
| AI-10 live check | application code `b41e436` | see [`ai10-live/README.md`](ai10-live/README.md) |
| gofmt, vet, full unit, full host integration | **`bd2af21`** | [`gate/01`](gate/01-static-unit-integration.txt), [`gate/02`](gate/02-integration-summary.txt) |
| Targeted race (container) | **`bd2af21`** | [`gate/03-race.txt`](gate/03-race.txt) |
| Ops Playwright journey (image) | **`bd2af21`** | `ops-journey/0*`; the first run at `a1a437d` is kept as `ops-journey/run1-*` |
| OpenAPI and Redocly | `81439c5` | `api/openapi.json` is unchanged after this commit |
| Frontend vitest and build | `26f563c` | `frontend/` is unchanged after this commit |
| **Final application code** | **`bd2af21`** | later commits change only docs, evidence and the scan tool |

**Rerun after a code change.** The first full unit run, at `a1a437d`, failed `TestLayerDependencies`: `opscopilot` imported `internal/observability`, which the application layer must not do.
- Fix (`bd2af21`): the copilot now declares its own process and Prometheus view types, and `cmd/tomato` adapts the observability views into them.
- Everything with Go code in scope was rerun at `bd2af21`: static checks, unit, integration, race and the ops journey.

## AI-10 live: PARTIAL, not verified

Full detail is in [`ai10-live/README.md`](ai10-live/README.md). The key was the owner's dedicated key, and the data was synthetic orders only. 16 of the 25 authorized requests were used.

| Step | Result |
|---|---|
| 1. Model discovery | PASS (`openai/gpt-oss-20b` available) |
| 2. Basic completion | PASS (95 tokens, 563 ms) |
| 3. Function calling | PARTIAL: turn 1 was correct; turn 2 failed with 400 `tool_use_failed` |
| 4. Where is my order | PASS (3062 ms client, 1435 tokens) |
| 5. Why is my order late | PASS (no invented cause, 2216 tokens) |
| 6. False premise | PASS (ALREADY_DELIVERED contradicted) |
| 7. Frontend label | The live fallback label was correct; a live "GroqCloud-assisted" label was not observed (2 of 2 attempts fell back) |
| 8. Usage | PASS (sanitized per-run usage log) |

- **Multi-turn reliability:** 3 of 6 live attempts succeeded. Each failure fell back safely with MALFORMED_OUTPUT.
- **Names and addresses typed into questions:** gated by D47. Only fixed-vocabulary words leave the host. This narrows exposure but does not guarantee that all personal data is removed.
- **Recommendation:** keep `SUPPORT_PROVIDER=none` for real customers until the owner decides.

## COPILOT-01 reuse audit (VERIFIED, D48)

| Need | Reused | New code |
|---|---|---|
| Dispatch health, waiting orders, delays | `readmodel.AdminOverview` (admin-only, window allowlist, cohort filter) and its delay classification | none |
| Rider shortage, offline vs UNKNOWN | `AdminOverview.Riders` (presence ONLINE, OFFLINE or UNKNOWN, with `presence_measured`) | none |
| Queue and worker failures | `AdminOverview.Jobs`, `observability.Summary`, `promquery` (fixed queries only) | none |
| Surge regions | the surge `Heatmap` (`FEATURE_SURGE_HEATMAP`) | the tool view drops coordinates and keeps at most 10 zones |
| Model, time budget, fallback | the support `Provider` port, GroqCloud adapter and deterministic fallback | an optional `Profile` on `ProviderRequest` |
| UI | `describeMode` and `PROVIDER_NAMES` from `SupportChat.jsx`; the control tower window and cohort filter | `OpsCopilot.jsx` |

No new AI framework, no SQL or PromQL tool, no URL tool and no write path.

## COPILOT-04/05: what was verified

| Check | Evidence | Result |
|---|---|---|
| Admin only; customer, rider and restaurant get 403 before any read or provider call; no token gets 401 | `TestNonAdminRefusedBeforeAnyRead`, `TestAdminCopilotRoute`, `TestOpsCopilotOnRealStack` | PASS |
| 404 unless `FEATURE_OPS_COPILOT=true` and `EVAL_MODE=false` | `TestAdminCopilotRoute` (unwired and eval mode), `TestOpsCopilotCohortIsolationAndEvalMode` | PASS |
| Cohort isolation on real PostgreSQL (orders by restaurant cohort, riders by rider cohort) | `TestOpsCopilotCohortIsolationAndEvalMode` | PASS |
| Strict body; unknown fields (for example `sql`) get 400 | HTTP and integration tests | PASS |
| Fake-GroqCloud tool loop with the ops profile; facts cite only tools that ran; recommendations are advisory | `TestProviderPathUsesProfileAndServerStillGrounds`, `TestOpsCopilotOnRealStack` | PASS |
| Outbound bodies contain no order or rider ids, no credentials and no coordinates | `TestOpsCopilotOnRealStack` | PASS |
| Invalid intent or claim, unknown tool, provider outage, timeout: each falls back | `TestProviderFailuresFallBack`, integration (500 gives `deterministic_fallback`) | PASS |
| Unmeasured values become unknowns, never numbers | `TestUnmeasuredValuesAreUnknownNotInvented` | PASS |
| An asserted cause or outage is not confirmed, and one metric is never called a bottleneck | `TestAssertedCauseOrOutageIsNotConfirmed` | PASS |
| Surge view has no coordinates and keeps at most 10 zones | `TestSurgeToolOmitsCoordinatesAndCapsZones` | PASS |
| The Anthropic adapter refuses ops profiles with no network call | `TestProfileRefusedWithoutNetwork` | PASS |
| OpenAPI documents the route; route table and spec agree | `TestOpenAPIMatchesRouteTable`; Redocly valid (16 warnings, same as base) | PASS |
| Targeted race: opscopilot, support, groq, anthropic, transport/http, config, archtest | `golang:1.26.3-bookworm`, `-race`, at `bd2af21` | PASS, 0 races |
| The application layer does not import observability | `TestLayerDependencies` (archtest) | PASS at `bd2af21` (it failed at `a1a437d`) |

## COPILOT-06/07: PARTIAL

- **What was built:** an operations copilot panel on the existing control tower, below the KPIs. The dashboard was not redesigned.
  - It shows the five suggested questions and the provider, fallback or rules label (reusing `describeMode`).
  - Each answer shows its as-of time, window and cohort, plus the metrics with their source and time, the unknowns and the advisory recommendations.
  - It has loading, error and disabled (404) states.
- **Frontend checks:** vitest 6 new tests; full suite 14 files, 119 tests. `npm run build` exit 0.
- **Targeted ops journey** ([`ops-journey/`](ops-journey/)): a disposable non-eval stack `claude-copilot-ops`, run at `a1a437d` and rerun at `bd2af21` with the same result, with `SUPPORT_PROVIDER=none`, so no GroqCloud requests were made.
  - A provisioned admin opened `/ops` and asked two suggested questions. Both returned 200 with mode `deterministic` and the label "Rules-based answer", showing 14 and 6 metrics, unknowns, and advisory recommendations.
  - The page sent no other non-GET API requests.
  - The stack was empty, so the counts are zero. Screenshots: `04-ops-copilot-{1,2}.png`.
  - The start-up line in `02-stack-up.txt` shows `eval_mode=false feature_ops_copilot=true support=none`. In run 1 a quoting bug in the driver lost that line; it was fixed before the rerun.
- **SPA fallback vs API errors** (`03-spa-vs-api.txt`): `/ops` returns 200 `text/html` (SPA). `/api/definitely-not-a-route` returns 404 with the JSON `NOT_FOUND` envelope, and an unauthenticated copilot call returns 401 JSON. No `/api` path is served the SPA.
- **Not done:** no copilot step in the showcase, and no restaurant or rider workspaces (COPILOT-02/03). Not exercised against live GroqCloud.

## Gate at the final application SHA (`bd2af21`)

| Check | Result |
|---|---|
| gofmt | clean |
| go vet (including the integration tag) | exit 0 |
| `go test ./...` | 42 packages ok, exit 0 |
| Host integration (real PostgreSQL and Redis) | 146 PASS, 0 FAIL, 4 SKIP (real OSRM and VROOM engine tests, as in earlier batches), exit 0 |
| Race: opscopilot, support, groq, anthropic, transport/http, config, archtest | all ok, exit 0 |
| Ops journey (non-eval image) | 2 of 2 questions answered and labelled correctly; no other write requests; exit 0 |
| Redocly (`81439c5`) | valid, 16 warnings (same as base) |
| vitest and build (`26f563c`) | 14 files, 119 tests; build exit 0 |

## Secret scan

See [`gate/secret-scan.txt`](gate/secret-scan.txt).

The scan used the p4 criteria plus the value of `GROQ_API_KEY` and the `gsk_` prefix, over 453 files and both batch patches.
- **Real secrets:** none. No value of the JWT key, the Postgres password or the GroqCloud key appeared anywhere.
- **Pattern hits:** 8, all known fake or test values, classified in the file. One is a non-secret dummy webhook secret that stays in branch history at `a1a437d`.

## Known gaps

- AI-10 live: tool-loop reliability is 3 of 6 on `gpt-oss-20b`, and the live provider label was not observed in the UI.
- The operations copilot has not been run against live GroqCloud; given D47's findings, a live answer would often be a labelled fallback.
- The question vocabulary restriction is an allowlist, not detection.
- Restaurant and rider copilots, the showcase step and COPILOT-08 are NOT STARTED.
