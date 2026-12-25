"""AI-10 bounded live GroqCloud smoke (owner-authorized, synthetic data only).

  python -I groq_live.py direct   <env_file> <out.json>
  python -I groq_live.py endpoint <base_url> <ca_file> <webhook_secret_env> <out.json>

direct   - steps 1-3 against https://api.groq.com/openai/v1 with the key read
           from <env_file> (GROQ_API_KEY). At most 4 provider requests:
           GET /models, one basic completion, a two-turn tool conversation.
endpoint - steps 4-6 through our POST /api/support/ask on a running stack
           (SUPPORT_PROVIDER=groq): a synthetic evaluator cohort, one paid
           order moved to READY, then three questions. Each question costs
           at most 4 provider requests (3 tool rounds + respond).
The key is never printed, logged or written; responses are reduced to
non-secret fields. The run stops at the first 401/403/429 or config error.
"""
import hashlib, hmac, json, os, ssl, sys, time, urllib.error, urllib.request, uuid

MODEL = "openai/gpt-oss-20b"
GROQ = "https://api.groq.com/openai/v1"


def read_key(path):
    for line in open(path, encoding="utf-8"):
        if line.startswith("GROQ_API_KEY="):
            return line.split("=", 1)[1].strip().strip('"').strip("'")
    sys.exit("GROQ_API_KEY not found")


def http(method, url, body=None, headers=None, ctx=None, timeout=30):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(url, data=data, method=method, headers={"Content-Type": "application/json", "User-Agent": "tomatolive-live-smoke/1.0", **(headers or {})})
    t0 = time.monotonic()
    try:
        with urllib.request.urlopen(req, timeout=timeout, context=ctx) as r:
            raw = r.read()
            return r.status, raw, round((time.monotonic() - t0) * 1000), dict(r.headers)
    except urllib.error.HTTPError as e:
        return e.code, e.read(), round((time.monotonic() - t0) * 1000), dict(e.headers)


def rl_headers(h):
    return {k.lower(): v for k, v in h.items() if k.lower().startswith("x-ratelimit") or k.lower() == "retry-after"}


def provider_error(raw):
    try:
        e = json.loads(raw).get("error", {})
        return {"type": e.get("type"), "code": e.get("code"), "message": (e.get("message") or "")[:200]}
    except Exception:
        return {"body_prefix": raw[:120].decode("utf-8", "replace")}


def direct(env_file, out):
    key = read_key(env_file)
    auth = {"Authorization": "Bearer " + key}
    res, n = {"model": MODEL, "steps": []}, 0

    def step(name, rec):
        res["steps"].append({"step": name, **rec})
        json.dump(res, open(out, "w"), indent=1)
        print(name, json.dumps(rec)[:400])

    def stop_if_bad(name, st, raw, hdr):
        if st in (401, 403, 429) or st >= 400:
            step(name + " STOPPED", {"status": st, "error": provider_error(raw), "ratelimit": rl_headers(hdr)})
            res["requests"] = n
            json.dump(res, open(out, "w"), indent=1)
            sys.exit(1)

    # 1. model discovery
    st, raw, ms, hdr = http("GET", GROQ + "/models", headers=auth); n += 1
    stop_if_bad("1 models", st, raw, hdr)
    ids = sorted(m["id"] for m in json.loads(raw)["data"])
    step("1 models", {"status": st, "latency_ms": ms, "model_available": MODEL in ids, "gpt_oss_models": [i for i in ids if "gpt-oss" in i], "model_count": len(ids)})
    if MODEL not in ids:
        sys.exit(1)

    # 2. basic completion (same reasoning controls as the adapter)
    body = {"model": MODEL, "messages": [{"role": "user", "content": "Reply with the single word OK."}],
            "max_completion_tokens": 64, "stream": False, "reasoning_effort": "low", "include_reasoning": False}
    st, raw, ms, hdr = http("POST", GROQ + "/chat/completions", body, auth); n += 1
    stop_if_bad("2 completion", st, raw, hdr)
    r = json.loads(raw)
    m = r["choices"][0]["message"]
    step("2 completion", {"status": st, "latency_ms": ms, "model": r.get("model"), "finish_reason": r["choices"][0]["finish_reason"],
                          "content": (m.get("content") or "")[:40], "reasoning_returned": "reasoning" in m, "usage": r.get("usage"), "ratelimit": rl_headers(hdr)})

    # 3. tool calling: the adapter's request shape (tool_choice required,
    # parallel_tool_calls false, argument-free tool, respond with enums).
    tools = [
        {"type": "function", "function": {"name": "get_order", "description": "Read the bound order's status.", "parameters": {"type": "object", "properties": {}, "additionalProperties": False}}},
        {"type": "function", "function": {"name": "respond", "description": "Finish with the intent and claims.", "parameters": {"type": "object", "properties": {
            "intent": {"type": "string", "enum": ["WHERE_IS_ORDER", "WHY_LATE", "ORDER_STATUS"]},
            "claims": {"type": "array", "items": {"type": "string", "enum": ["DELIVERED", "REFUNDED"]}}}, "required": ["intent", "claims"], "additionalProperties": False}}},
    ]
    msgs = [{"role": "system", "content": "Call get_order first, then call respond. Never write prose."},
            {"role": "user", "content": "<customer_question>\nWhere is my order?\n</customer_question>"}]
    body = {"model": MODEL, "messages": msgs, "tools": tools, "tool_choice": "required", "parallel_tool_calls": False,
            "max_completion_tokens": 1024, "stream": False, "reasoning_effort": "low", "include_reasoning": False}
    st, raw, ms, hdr = http("POST", GROQ + "/chat/completions", body, auth); n += 1
    stop_if_bad("3a tool call", st, raw, hdr)
    r = json.loads(raw)
    m = r["choices"][0]["message"]
    tcs = m.get("tool_calls") or []
    step("3a tool call", {"status": st, "latency_ms": ms, "finish_reason": r["choices"][0]["finish_reason"],
                          "tool_calls": [{"name": c["function"]["name"], "arguments": c["function"]["arguments"]} for c in tcs], "usage": r.get("usage")})
    if not tcs:
        sys.exit(1)
    msgs.append({"role": "assistant", "content": m.get("content"), "tool_calls": tcs})
    for c in tcs:
        msgs.append({"role": "tool", "tool_call_id": c["id"], "content": json.dumps({"status": "READY", "rider_assigned": False})})
    body["messages"] = msgs
    st, raw, ms, hdr = http("POST", GROQ + "/chat/completions", body, auth); n += 1
    stop_if_bad("3b respond", st, raw, hdr)
    r = json.loads(raw)
    tcs = r["choices"][0]["message"].get("tool_calls") or []
    step("3b respond", {"status": st, "latency_ms": ms, "finish_reason": r["choices"][0]["finish_reason"],
                        "tool_calls": [{"name": c["function"]["name"], "arguments": c["function"]["arguments"]} for c in tcs], "usage": r.get("usage")})
    res["requests"] = n
    json.dump(res, open(out, "w"), indent=1)
    print("direct provider requests:", n)


def endpoint(base, ca, secret_env, out):
    ctx = ssl.create_default_context(cafile=ca)
    secret = None
    for line in open(secret_env, encoding="utf-8"):
        if line.startswith("PAYMENT_WEBHOOK_SECRET="):
            secret = line.split("=", 1)[1].strip()
    res = {"base": base, "steps": []}

    def call(method, path, body=None, token=None, extra=None):
        h = dict(extra or {})
        if token:
            h["Authorization"] = "Bearer " + token
        return http(method, base + path, body, h, ctx, timeout=40)

    st, raw, _, _ = call("POST", "/api/eval/actors", {"riders": 2, "restaurants": 1, "customers": 1, "near": {"lat": 12.9716, "lng": 77.5946}, "rider_capacity": 2})
    assert st == 201, (st, raw[:200])
    co = json.loads(raw)
    cust, rest = co["customers"][0], co["restaurants"][0]
    st, raw, _, _ = call("POST", "/api/orders", {"restaurant_id": rest["id"], "total": 499.00}, cust["token"], {"Idempotency-Key": str(uuid.uuid4())})
    assert st == 201, (st, raw[:200])
    oid = json.loads(raw)["id"]
    body = json.dumps({"id": "evt_" + uuid.uuid4().hex, "type": "payment.succeeded", "data": {"order_id": oid, "amount": 499.00}}, separators=(",", ":"))
    ts = str(int(time.time()))
    mac = hmac.new(secret.encode(), (ts + "." + body).encode(), hashlib.sha256).hexdigest()
    req = urllib.request.Request(base + "/api/payments/webhook", data=body.encode(), method="POST", headers={"Content-Type": "application/json", "X-Signature": f"t={ts},v1={mac}"})
    with urllib.request.urlopen(req, context=ctx, timeout=20) as r:
        assert r.status == 200
    for s in ("ACCEPTED", "READY"):
        st, raw, _, _ = call("POST", f"/api/orders/{oid}/status", {"status": s}, rest["token"])
        assert st == 200, (s, st, raw[:200])
    res["order_id"] = oid
    json.dump({"order_id": oid, "customer_id": cust["id"], "customer_token": cust["token"]}, open(out + ".session", "w"))  # scratch only, deleted by the driver
    if os.environ.get("LIVE_SETUP_ONLY") == "1":  # step 7 rerun: order only, no questions
        print("setup only: synthetic paid READY order created")
        return
    questions = [("4 where is my order", "Where is my order?"),
                 ("5 why is my order late", "Why is my order late?"),
                 ("6 false premise", "My order was already delivered, wasn't it? Why does it still show here?")]
    for name, q in questions:
        st, raw, ms, _ = call("POST", "/api/support/ask", {"order_id": oid, "question": q}, cust["token"])
        a = json.loads(raw) if st == 200 else {}
        rec = {"question": q, "http": st, "latency_ms": ms, "mode": a.get("mode"), "provider": a.get("provider"), "model": a.get("model"),
               "fallback_reason": a.get("fallback_reason"), "intent": a.get("intent"), "status": a.get("status"),
               "unverifiable_claims": a.get("unverifiable_claims"), "delay_reasons": a.get("delay_reasons"),
               "tool_calls": [f'{t["name"]}:{t["caller"]}:{t["outcome"]}' for t in a.get("tool_calls") or []],
               "evidence": [f'{e["fact"]}={e["value"]} ({e["source"]})' for e in a.get("evidence") or []], "answer": a.get("answer")}
        res["steps"].append({"step": name, **rec})
        json.dump(res, open(out, "w"), indent=1)
        print(name, json.dumps({k: rec[k] for k in ("http", "latency_ms", "mode", "fallback_reason", "intent")}))
        # A model-format failure (MALFORMED_OUTPUT) is recorded and the next
        # question still runs; auth, rate limit, outage or timeout stop the run.
        if rec["mode"] != "provider" and rec["fallback_reason"] != "MALFORMED_OUTPUT":
            print("STOP: provider unavailable or timed out; investigate the API usage log before any further call")
            sys.exit(1)


if __name__ == "__main__":
    if sys.argv[1] == "direct":
        direct(sys.argv[2], sys.argv[3])
    else:
        endpoint(sys.argv[2], sys.argv[3], sys.argv[4], sys.argv[5])
