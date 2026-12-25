# Groq reliability batch (AI-10 live)

Claude ran every check on 2026-12-25. There was no independent verification.

- **Branch:** `ai/reliability`, from `copilot/batch-01` @ `18d101a`.
- **Application code tested:** `0f3d934`. Later commits change only docs and evidence.
- **Not done:** no merge, push, publish or deploy.
- **Data:** synthetic evaluator orders only. No real customer data was sent.

## Live budget and sample size

| | Requests |
|---|---|
| Authorized in total | 25 |
| Used in the earlier batch (`artifacts/copilot/batch-01/ai10-live/`) | 16 |
| **Used in this batch** | **8** (4 questions × 2 requests) |
| Left unused | 1 (a question needs 2) |

**Sample size: 4 live questions.** This is a smoke test, not a statistical reliability measurement.

## 1. Root cause

**Evidence:**
- the raw failure body from the earlier direct step 3b (`../../copilot/batch-01/ai10-live/01-direct-steps1-3.json`);
- the sanitized usage lines of every live run (`…/06-usage-log.jsonl`, `r2-06…`, `r3-06…`);
- the adapter code.

| Candidate cause | Evidence | Verdict |
|---|---|---|
| Invalid tool arguments | Turn 1 produced `get_order` with `{}` in 6 of 6 attempts | no |
| Unsupported tool selection | The rejected name was `assistant<\|channel\|>respond`: Harmony channel markup leaked into the name, so no real tool was chosen | the generated name, not the choice of tool |
| Incorrect tool-call sequencing | Failures happen before any tool call reaches the server | no |
| Invalid respond claims | Claim validation was never reached | no |
| Model-generated free text | No text answer was returned; the request was rejected | no |
| Completion token exhaustion | 24–32 completion tokens in the failed runs; `finish_reason` was never `length` | no |
| Request timeout | 851–1,197 ms of an 8,000 ms budget | no |
| Provider-side errors | HTTP 400 `tool_use_failed`: **GroqCloud's validator rejected the model's generation** | **the observed failure** |
| Grounding validation | Never reached | no |

**Conclusion.** Every failure (3 of 6 earlier, plus 1 in this batch) was GroqCloud rejecting a malformed generated tool name at the turn after a tool result.

Our request shape was examined, not assumed innocent:
- The tool-use docs send `name` on tool messages; the adapter omits it.
- Groq's OpenAI-compatibility page lists `messages[].name` as unsupported (returns 400), so it was not tried.
- Groq-hosted GPT-OSS `tool_choice` handling is reported in community threads; those pages were not readable here.

## 2. Change: two-stage protocol (D49)

| | Before | After |
|---|---|---|
| Requests per question | up to 4 (3 tool rounds + respond) | exactly 2 |
| Stage 1 | all tools plus `respond`, `required` | evidence tools only, `required` |
| Stage 2 | the model names the next tool | `respond` forced by name |
| Server checks | allowlist, no arguments, 5-call cap, re-validated enums, server-composed answer | unchanged |
| Budget | one 8 s deadline | unchanged |
| Failure telemetry | `outcome` only | plus `failure` (fixed class) and `failed_stage`; never `failed_generation` |

The `Provider` interface, authorization, the operations copilot `Profile`, the deterministic templates and the fallbacks are unchanged.

## 3. Live results (`live/`)

**Stack.** `claude-ai-rel`, EVAL_MODE=true, image built from `0f3d934` (`live/01-image.txt`).
- The key was set only in the `api` container, 56 characters (`live/02-stack-up.txt`). The worker's copy was empty, and Caddy had none.
- Synthetic setup (`live/03-setup.txt`):
  - one order PICKED_UP by a rider;
  - one order CANCELLED, with the mock refund REFUNDED;
  - one READY order.

| # | Model | Question | Mode | Intent / status | Provider tokens | Provider ms | Client ms |
|---|---|---|---|---|---|---|---|
| 1 | gpt-oss-20b | Has my rider picked up the order? | `deterministic_fallback` (MALFORMED_OUTPUT: `tool_use_failed`, stage 2) | ORDER_STATUS / PICKED_UP | 541 (stage 1 only) | 881 | 3,055 |
| 2 | gpt-oss-120b | Has my rider picked up the order? | `provider` | ORDER_STATUS / PICKED_UP | 1,360 | 891 | 3,092 |
| 3 | gpt-oss-120b | Where is my order? (**real frontend**) | `provider` | not recorded by the label check / READY (from the shown answer) | 1,296 | 879 | n/a |
| 4 | gpt-oss-120b | Has my refund completed? | `provider` | ORDER_STATUS / CANCELLED | 1,310 | 748 | 2,869 |

Sources: `live/04-questions.json`, `live/05-frontend-label.txt`, `live/05-frontend-label.png` and `live/06-usage-log.jsonl`. The question-1 usage line was transcribed from the console capture, because recreating the API container for the model switch discarded its log; this is noted in the file.

**Grounding.** Every answer cites only evidence from tools that ran:
- Pickup: `order_status=PICKED_UP`.
- Refund: `order_status=CANCELLED` and `payment_status=REFUNDED`, answered as "Our records show the payment for this order was refunded."
- Frontend: READY, the dispatch attempts, the expired offers, location unknown, and no invented ETA.

No unsupported fact appears. The fallback in question 1 is still correct, and labelled as a fallback.

**Frontend.** The real UI showed **"GroqCloud-assisted answer"**, with `data-provider=groq` and the note naming `openai/gpt-oss-120b`. The answer was real, not mocked. This label had not been observed live before.

**Comparison** (same protocol, same synthetic data):

| | gpt-oss-20b | gpt-oss-120b |
|---|---|---|
| Validated provider answers | 0 / 1 | 3 / 3 |
| Tool-call reliability (stage 2 accepted) | 0 / 1 | 3 / 3 |
| Fallbacks | 1 | 0 |
| Tokens per answer | n/a | 1,296–1,360 |
| Provider time per answer | n/a | 748–891 ms |

Earlier batch, old protocol, gpt-oss-20b: 3 of 6.

**What this shows.** It indicates the failure is model-specific: forcing the name did not help 20b, and 120b passed 3 of 3. It does not establish it:
- The samples are tiny.
- 120b was never run on the old protocol, so the protocol change and the model are confounded.
- No production-grade reliability is claimed.

**Not re-run live** under the new protocol (budget): "Why is my order late?", the false premise, and the operations copilot.
- The first two passed live on the old protocol in the earlier batch.
- All three are covered by fake-provider tests. The ops copilot uses the same adapter path, with its `Profile`.
- The ops live driver is ready: `tools/opslive/` (2 requests, synthetic overview).

## 4. Acceptance criteria

| Criterion | Result |
|---|---|
| Improvement over the previous live tool-calling result | Yes, on gpt-oss-120b: 3 of 3 against 3 of 6 earlier. Not on gpt-oss-20b (0 of 1). Small sample. |
| No unsupported factual claims | Yes, in all 4 live answers and in the I14 tests |
| No authorization regression | Yes: the HTTP auth matrix, cross-cohort and admin-only copilot tests pass |
| No additional write capabilities | Yes: the tools are unchanged and read-only |
| Timeout and resource budgets preserved | Yes: 8 s single deadline, 5-call cap, max tokens, response cap. Requests per question went from up to 4 to exactly 2. |
| Deterministic fallback works | Yes: live question 1, plus unit and integration tests |
| Evaluator profile unchanged | Yes: `SUPPORT_PROVIDER` defaults to `none`, and no config or default changed |
| No secrets exposed | See `gate/secret-scan.txt` |

## 5. Verification (`gate/`, at `0f3d934`)

| Check | Result |
|---|---|
| gofmt | clean |
| go vet (default, `integration` and `live` tags) | exit 0 |
| `go test ./...` | 42 packages ok |
| Host integration (real PostgreSQL and Redis; fake GroqCloud on loopback) | 146 PASS, 0 FAIL, 4 SKIP (real OSRM and VROOM engine tests, as before), exit 0 |
| Race: groq, support, opscopilot, anthropic, transport/http, archtest | all ok, exit 0 |
| Grounding (I14 suite in groq, support unit tests, integration I14 properties) | pass |
| Operations copilot with the new protocol (unit with Profile; `TestOpsCopilotOnRealStack`, which runs the real adapter against fake GroqCloud) | pass |
| Frontend vitest / build (`frontend/src` unchanged) | 14 files, 119 tests / exit 0 |
| Secret scan | 0 real credentials; 2 known fake test values ([`gate/secret-scan.txt`](gate/secret-scan.txt)) |

## 6. Commands

```sh
# protocol and grounding (no network)
go test -count=1 ./internal/infrastructure/groq/ ./internal/application/support/ ./internal/application/opscopilot/
# integration on real PostgreSQL/Redis (fake GroqCloud on loopback)
TEST_DATABASE_URL=... TEST_REDIS_URL=... go test -tags integration -count=1 ./tests/integration/
# live (owner-authorized; synthetic; 2 requests per question)
REL_SCRATCH=<scratch> bash artifacts/ai/reliability/tools/rel_stack.sh up ../Accio/deploy/.env artifacts/ai/reliability/live
REL_SCRATCH=<scratch> bash artifacts/ai/reliability/tools/rel_stack.sh ask artifacts/ai/reliability/live pickedup "Has my rider picked up the order?"
#   model switch for questions 2-4: SUPPORT_MODEL=openai/gpt-oss-120b in the scratch ai.env, then `docker compose ... up -d --wait api`
REL_SCRATCH=<scratch> bash artifacts/ai/reliability/tools/rel_stack.sh label artifacts/ai/reliability/live
REL_SCRATCH=<scratch> bash artifacts/ai/reliability/tools/rel_stack.sh ask artifacts/ai/reliability/live refund "Has my refund completed?"
REL_SCRATCH=<scratch> bash artifacts/ai/reliability/tools/rel_stack.sh down artifacts/ai/reliability/live
```

## Remaining limitations

- **Default model.** The default remains gpt-oss-20b, which still fails the respond turn intermittently. Switching to 120b (`SUPPORT_MODEL=openai/gpt-oss-120b`) is an owner decision; it costs more and has its own rate limits.
- **Sample size.** 4 live questions in total; any reliability estimate needs a larger authorized sample.
- **Not live-verified under the new protocol:** the operations copilot, "Why is my order late?" and the false premise.
- **Privacy.** D47 narrows what free text reaches GroqCloud but does not guarantee removal of personal data. Keep `SUPPORT_PROVIDER=none` for real customers until the owner decides.
