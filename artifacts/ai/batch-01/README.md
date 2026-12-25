# AI batch 1: AI-01 … AI-04 (GroqCloud provider, local function calling)

Branch `ai/batch-01`, from `plan/ai-ml-final` @ `f31a2e6`. That branch is based on `release/publication` @ `3285b02`, which is preserved, as are `v1.0.0-rc1` and `v1.0.0-rc2`.

**Every result here is Claude-executed. Codex is unavailable, so nothing is independently verified. No live GroqCloud call was made:** there is no authorized key, and none was approved. Every Groq interaction below is against a local `httptest` fake endpoint.

| Commit | Content |
|---|---|
| `38c89f0` | Adapter, config, wiring, tests, compose, env example, docs, ADR D45 |
| `f5aef94` | Test fix found by the negative control: the oversized-response case. **This is the gated SHA** (gates 01–06) |
| `0cf5e2b` | Compose: the worker gets no provider keys. Docs only otherwise; the Go tree is identical to `f5aef94` (`git diff --stat f5aef94 0cf5e2b -- '*.go' go.mod go.sum` is empty). Gate 07 ran on this tree |
| evidence commit | This folder and the ROADMAP update |

## AI-01: architecture audit (existing code, read at `f31a2e6`)

| Question | Finding |
|---|---|
| Provider interface | `support.Provider` in `internal/application/support/support.go`: `Name() string` and `Run(ctx, ProviderRequest) (ProviderResult, error)`. A provider may only choose a closed-enum `Intent`, closed-enum `Claims` and which tools to call. It never writes the answer. |
| Where tools are requested and executed | The provider asks for a tool by name and calls `ProviderRequest.Exec(ctx, name)`. That is `bundle.exec(ctx, name, "model")`: an idempotent, mutex-guarded executor over the five tools in `ToolSpecs` (get_order, get_assignment, get_tracking, get_timeline, classify_delay). An unknown name returns `ErrProviderUnsupported` and is not recorded. The tools take **no arguments**; they are bound to the order the server resolved and authorized (`Service.resolve`, then `bundle.snapshot`, before the provider runs). |
| How tool results are represented | `Exec` returns the tool's JSON: `orderFacts`, `assignmentFacts`, `trackingFacts`, the timeline and dispatch evidence, or the delay result. Executions are logged as `ToolCall{name, caller, outcome, duration_ms}`; the caller is `model` or `server`. |
| Grounding and claim validation | After the provider, the server runs every tool the intent's template needs (`requiredTools`), then revalidates the order version (`revalidate`) and composes the answer with deterministic templates (`compose`). `runProvider` rejects an intent or claim outside the enums (`MALFORMED_OUTPUT`). Provider claims are merged with the server's own `DetectClaims`, and false premises are checked against the evidence. |
| Timeout and retry | `Service.runProvider` wraps the provider in `context.WithTimeout(SUPPORT_TIMEOUT_MS)`, default 8 s. The Anthropic adapter adds at most one SDK retry and a 4-turn loop. Failures map to `fallback_reason`: `TIMEOUT`, `MALFORMED_OUTPUT`, `REFUSED`, `UNSUPPORTED_TOOL` or `PROVIDER_UNAVAILABLE`, with a deterministic answer (`deterministic_fallback`). |
| Environment configuration | `internal/config/config.go`: `SUPPORT_PROVIDER` (`none`/`anthropic`), `ANTHROPIC_API_KEY` (secret, redacted from `String()`), `SUPPORT_MODEL`, `SUPPORT_TIMEOUT_MS` (500…30000). Compose passes them through `x-app-env`; the runbook keeps the key in mode-600 `deploy/ai.env` (PUB-09). |
| Existing provider tests | `internal/infrastructure/anthropic/provider_test.go` (fake Messages endpoint: tool loop, failure modes, key never in errors, timeout); `internal/application/support/support_test.go` (authorization, cross-order 404, injection, false premises, fallback classes, revalidation, read-only actions); `tests/integration/support_test.go`. |
| How Groq integrates | A second adapter, `internal/infrastructure/groq`, implementing the same interface. It reuses `ToolSpecs` unchanged as function definitions and calls `ProviderRequest.Exec` for every call. It finishes with the same `respond` contract and returns the same failure classes. **No second support service, no second tool registry, no change to the support package, the HTTP handler or the frontend contract.** The Anthropic adapter is untouched. |

## AI-02: configuration decisions

- **Settings:**
  - `SUPPORT_PROVIDER=none|anthropic|groq`;
  - `GROQ_API_KEY` (secret, separate from `ANTHROPIC_API_KEY`, redacted from `String()`; required for `groq`);
  - `SUPPORT_MODEL` is shared, and empty means the provider's default: `claude-opus-5-5` or `openai/gpt-oss-20b`. `openai/gpt-oss-120b` is configurable, and a Claude model id is refused for `groq`.
- **Defaults kept:** `SUPPORT_TIMEOUT_MS` (default 8000, as proposed) is the one overall deadline, applied by the service and again inside the adapter.
- **Limits are code constants** (1024 completion tokens, 3 tool rounds plus the final `respond` round, 5 tool calls), so there is no duplicate configuration. 3 + 1 rounds equals the verified Anthropic adapter's 4 turns.
- **Evaluator default unchanged:** `SUPPORT_PROVIDER=none` in profile A (gate 07).
- **Compose:**
  - `GROQ_API_KEY` is passed through, and the `SUPPORT_MODEL` default changed from `claude-opus-5-5` to empty (it resolves to the same value for `none` and `anthropic`);
  - **the worker gets `SUPPORT_PROVIDER=none` and empty keys**, so keys live only in the `api` container. Previously the Anthropic key also reached the worker;
  - no base-URL variable exists for Groq.
- **Docs:** the `deploy/ai.env` procedure for GroqCloud is in `docs/DEPLOY_RUNBOOK.md` §C, with matching updates to `prod.env.example`, `docs/DEPLOYMENT.md`, `docs/RELEASE_PROFILES.md`, the README and `docs/OSS_INTEGRATION_MATRIX.md`.
- **PUB-08/PUB-09 re-check:** gate 07 rendered the runbook's A2, B2 and C2 (Groq) steps against the real compose files.

## AI-03 / AI-04: adapter and function calling

Design and wire choices are in **ADR D45** (`docs/DECISIONS.md`). In short:

- **Transport and limits:**
  - `net/http` and `encoding/json` only; no new module (`go.mod` and `go.sum` unchanged);
  - fixed host `https://api.groq.com/openai/v1`, `POST /chat/completions`, `Authorization: Bearer`;
  - redirects refused;
  - responses capped at 1 MiB, tool results at 64 KiB;
  - one deadline across all rounds; no retry, so 429 or 5xx falls back at once.
- **Request:**
  - `tool_choice: "required"`, `parallel_tool_calls: false`, `max_completion_tokens: 1024`, `stream: false`;
  - `reasoning_effort: "low"` and `include_reasoning: false` for `openai/gpt-oss-*` only;
  - **`reasoning_format` is never sent**, because GroqCloud's reasoning documentation says GPT-OSS does not support it. This differs from the illustrative request in the brief.
  - Never sent: `response_format`, `disable_tool_validation`, `max_tokens`, `messages[].name`, or reasoning echoed back.
- **Loop:**
  - the assistant message is preserved with its `tool_calls` verbatim, and each result answers its `tool_call_id`;
  - every call in a round is validated (allowlist, strict empty-object arguments, unique id, type `function`, budget) before any of them executes;
  - unknown tools give `UNSUPPORTED_TOOL`;
  - malformed or non-empty arguments (including an `order_id`), duplicate ids, a text answer, empty or invalid responses, `finish_reason: length`, `400 tool_use_failed` and exhausted budgets give `MALFORMED_OUTPUT`;
  - `content_filter` gives `REFUSED`;
  - a tool error is returned to the model as a fixed `{"error":"tool failed: data unavailable"}`, never the internal text.
- **Mandatory security:** no SQL, HTTP, shell, filesystem, web search or remote MCP tools exist; the only callable functions are the five read-only tools and `respond`. No mutation is possible, and the model gains no permission: the order is bound by the server.

## Verification (`gate/`)

| File | Command | Result |
|---|---|---|
| `01-static.txt` | `gofmt -l .`, `go vet ./...`, `go build ./...`, `go mod verify`, `git diff f31a2e6 f5aef94 -- go.mod go.sum` on a `git archive` export of `f5aef94` | all exit 0; no dependency change |
| `02-unit-all.txt` | `go test -count=1 ./...` (export) | **41 packages ok, exit 0** (R2 had 40; the new one is `groq`). Host integration tests (`tests/integration`, build tag `integration`) are not compiled in this unit run |
| `03-targeted-verbose.txt` | `go test -count=1 -v` on groq, config, support, anthropic | **38 top-level tests and 55 subtests PASS, 0 FAIL**: 14 new groq tests (11 adapter, 3 service-level), new config cases, and the **unchanged** support tests (authorization, cross-order 404, injection, false premises, fallback, revalidation) and Anthropic tests |
| `04-repeat-x5.txt` | the same packages `-count=5` | exit 0 (deadline and cancellation tests stable) |
| `05-race.txt` | `go test -race -count=3` in `golang:1.26.3-bookworm` (`--cpus 2`) on groq, config, support, anthropic and `cmd/tomato` | exit 0, no race reported |
| `06a`, `06b`, `06` negative control | `python -I tools/negative_control.py <export>`: 17 mutants, one at a time | first run (`38c89f0`) **16/17**: a real test gap, fixed in `f5aef94`. Second run (`f5aef94`) 16/17: the remaining survivor was an **equivalent mutant** (the limited reader still truncates), so it was retargeted to remove the reader and the check. Final **17/17 caught**; restored source passes |
| `07-compose-validation.txt` | `python -I tools/compose_check.py`: runbook A2/B2/C2 (Groq) rendered with `docker compose config`; nothing started | **PASS**: profile A default `none`; Groq key (canary) only in `api`; worker `none` with no keys; 120b model override propagates; no `*_BASE_URL`; ports 80/443 only; profile B the same |
| `08-secret-path-scan.txt` | key-shape grep over every changed file; environment key presence; home-path grep; `git check-ignore deploy/ai.env` | only the two documented test canaries; no real key in the environment; no local paths; `deploy/ai.env` ignored |

Required checks and the tests that cover them (all in `internal/infrastructure/groq/`):

| Check | Test |
|---|---|
| request URL, method, auth header, configured model, parameters, tool schemas, assistant `tool_calls` preservation, `tool_call_id`, multi-round | `TestRequestShapeAndMultiRoundToolCalling` |
| model propagation (20b, 120b, non-GPT-OSS) and reasoning controls | `TestModelPropagationAndReasoningControls` |
| malformed JSON, unknown tool, missing or empty response, duplicate ids, refusals, provider tool-validation failure, upstream statuses with no retry | `TestFailureModes` |
| loop limits | `TestToolRoundLimit`, `TestToolCallBudget` |
| overall timeout across rounds; caller deadline | `TestOverallDeadline` |
| context cancellation | `TestContextCancellation` |
| credential redaction; redirect refused (target never gets the header); unreachable endpoint | `TestCredentialRedactionAndNoRedirect` |
| fixed production host; respond shadowing | `TestProductionEndpointIsFixed` |
| no second registry | `TestToolNamesMatchSupportRegistry` |
| tool error not leaked | `TestToolErrorIsReportedNotLeaked` |
| provider error fallback through the real `support.Service` (`PROVIDER_UNAVAILABLE`, `MALFORMED_OUTPUT`, `UNSUPPORTED_TOOL`, `REFUSED`, `TIMEOUT`); provider-mode answer still template-composed; ownership and injection unchanged | `TestServiceWithGroqProvider`, `TestServiceFallbackClasses`, `TestServiceOwnershipUnchanged` (`service_test.go`) |
| existing Anthropic and deterministic compatibility | unchanged `internal/infrastructure/anthropic` and `internal/application/support` tests in gates 03–05 |

Reproduce: `bash artifacts/ai/batch-01/tools/run_gate.sh` from the worktree root (needs Docker for gate 05), then `python -I artifacts/ai/batch-01/tools/compose_check.py <repo> <scratch>`.

## Known gaps (not claimed)

- **No live GroqCloud call.** Model ids, parameter acceptance (`include_reasoning`, `reasoning_effort`, `tool_choice: "required"` with GPT-OSS) and real latency are unverified against the service. The fake endpoint encodes the documented wire format only. This is AI-10, and needs an owner-approved dedicated key and consent to send question text and order facts to GroqCloud.
- **Not run in this batch:** host integration (`tests/integration`, which needs the compose stack), the full-suite race, Playwright and the live stack. They were judged out of scope for a change confined to a new adapter, config and compose. The R1/R2 full-suite results remain the baseline for the unchanged code.
- AI-05 … AI-10 are **not started**. In particular: grounding and I14 evidence review (AI-05), live integration (AI-06), rate-limit-specific behaviour beyond "429 falls back at once" (AI-07), a prompt-injection corpus (AI-08) and the frontend label for Groq (AI-09; the existing UI shows `provider` and `model` generically, and the showcase and research pages still name only the Anthropic SDK).
- Earlier publication evidence (PUB gate/11) shows `SUPPORT_MODEL=claude-opus-5-5` in the rendered compose. After this batch the rendered value is empty and resolves to the same default. Gate 07 here supersedes that line for the AI branch only.
