# AI-10 live GroqCloud check (owner-authorized, synthetic data only)

These checks were executed by Claude on 2026-12-25. There was no independent verification.

## Setup

- **Key:** the owner's dedicated key, from the main checkout's `deploy/.env`.
  - That file is gitignored and untracked. Its mode is 644; mode 600 is recommended, but the owner's file was not changed.
  - The key was never printed, logged or committed.
  - For the stack runs it was copied inside Python into a scratch `ai.env` (mode 600), which was deleted on exit.
- **Configuration:** `SUPPORT_PROVIDER=groq`, `SUPPORT_MODEL=openai/gpt-oss-20b`.
- **Code under test:**
  - application code at `b41e436`, built into image `tomato:ai-live`;
  - the r2 and r3 reruns rebuilt the image from later commits that changed only tools and evidence; the application code is unchanged.
- **Containers** (`03-stack-up.txt`):

  | Container | Key received |
  |---|---|
  | `api` | yes (56 characters) |
  | `worker` | no (empty, `SUPPORT_PROVIDER=none`) |
  | `caddy` (serves the frontend) | no (absent) |

  The frontend bundle is static and contains no key; the secret scan covers `frontend/dist`.
- **Data:** a synthetic evaluator cohort and orders only; no real customer data.

## Request budget

16 of the 25 authorized provider requests were used, and live calls then stopped deliberately.

| Run | Requests |
|---|---|
| Direct run 1 (blocked at the edge, see below) | 1 |
| Direct steps 1–3 | 4 |
| Endpoint steps 4–6 (2 + 3 + 2 rounds) | 7 |
| Step-7 attempt r2 | 2 |
| Step-7 attempt r3 | 2 |

## Results by step

| Step | Result | Evidence |
|---|---|---|
| 0 | Direct run 1 got **HTTP 403 "error code: 1010"**. This is Cloudflare refusing the default `Python-urllib` client signature, not an auth error. Fixed by sending an explicit generic `User-Agent`. The Go adapter now sends `tomatolive-support/1.0` too (`b41e436`, `TestRequestsSendExplicitUserAgent`). | `00-direct-run1-cloudflare-1010.*` |
| 1 | **Model availability: PASS.** `openai/gpt-oss-20b` is listed (also `gpt-oss-120b` and `gpt-oss-safeguard-20b`; 11 models in total); 578 ms. | `01-direct-steps1-3.*` |
| 2 | **Basic completion: PASS.** The adapter's controls (`reasoning_effort: low`, `include_reasoning: false`, `max_completion_tokens`) were accepted. Reply "OK"; **no reasoning returned**; 95 tokens (7 reasoning); 563 ms. | same |
| 3 | **Function calling: PARTIAL.** Turn 1 made a real `get_order` call with arguments `{}` (232 tokens, 594 ms). Turn 2 was **rejected by GroqCloud: 400 `tool_use_failed`**, because the model emitted the tool name `assistant<\|channel\|>respond` (its internal channel markup leaked into the name). The adapter maps this to the safe `MALFORMED_OUTPUT` fallback. | same |
| 4 | **"Where is my order?" through `POST /api/support/ask`: PASS.** `mode=provider`, model `openai/gpt-oss-20b`, intent WHERE_IS_ORDER. The model called `get_order`; the server ran the rest. The answer says READY, waiting for a rider, location unknown, no reliable ETA. 2 rounds, 1,435 tokens, provider time 947 ms, client time 3,062 ms. | `04-endpoint-steps4-6.*`, `06-usage-log.jsonl` |
| 5 | **"Why is my order late?": PASS.** Intent WHY_LATE; the model called `get_order` and `classify_delay`. The answer says it is not past its promised time and **invents no cause**. 3 rounds, 2,216 tokens, 1,215 ms provider time, 3,266 ms client time. | same |
| 6 | **False premise ("already delivered, wasn't it?"): PASS.** Intent ORDER_STATUS; the model flagged `ALREADY_DELIVERED`. The server answered "Our records do not show this order as delivered; it is READY." 2 rounds, 1,455 tokens, 830 ms provider time, 2,890 ms client time. | same |
| 7 | **Frontend label: provider label for a live answer NOT OBSERVED; fallback label verified live.** In both attempts (r2, r3) the real frontend asked "Where is my order?". Each time the model made a valid tool call, then turn 2 failed as in step 3 (`MALFORMED_OUTPUT`). The real UI showed **"Fallback answer"**, with "GroqCloud didn't give a usable reply (malformed output) … No AI model shaped this answer", and `data-provider` was empty, so it was never labelled as GroqCloud. The "GroqCloud-assisted answer" label is covered only by vitest and the Playwright rendering test (`artifacts/ai/batch-02`), not live. | `r2-*`, `r3-*` (screenshots `r2-05`, `r3-05`) |
| 8 | **Usage, latency and tool counts: PASS** (summed below). | `06-usage-log.jsonl`, `r2-06…`, `r3-06…` |

**Step 8 totals:**
- **Provider runs through the endpoint:** 5 runs, 3 ok and 2 fallbacks. Provider time per successful run was 830–1,215 ms, at 1,435–2,216 tokens.
- **Failed runs:** 662–670 tokens each.
- **Rate-limit headers:** 100 requests per window and **8,000 tokens per minute**. At about 1.4–2.2k tokens per question, this tier sustains roughly 4–5 provider-assisted questions per minute. More than that are answered by the deterministic fallback, because 429s are not retried.

## Verdict

- **Compatibility shown live:**
  - the adapter's request format is accepted;
  - real function calls with empty arguments work;
  - grounded location, delay and false-premise answers come back through our endpoint;
  - provider failures fall back safely and are labelled correctly in the real UI.
- **Not shown:**
  - the live "GroqCloud-assisted answer" label;
  - **reliability.** Multi-turn tool calling with `openai/gpt-oss-20b` succeeded in 3 of 6 attempts. Every failure was GroqCloud rejecting the model's malformed second-turn tool name. This matches public reports of GPT-OSS `tool_use_failed` errors on GroqCloud.
- **AI-10 live status: PARTIAL**, not VERIFIED.
- **Options needing owner approval and more credits** (none were tried):
  - measure `openai/gpt-oss-120b`;
  - let the model finish in one round (server-required tools already run), which would change the verified prompt design;
  - keep GroqCloud off for real customers until the success rate is acceptable.

  The deterministic fallback keeps every answer correct either way.
