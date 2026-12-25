"""Groq final verification (AI-10): synthetic setup and single live questions through
our POST /api/support/ask (owner-authorized, synthetic data only).

  python -I rel_live.py setup <base> <ca> <stack_env> <session.json>
  python -I rel_live.py ask   <base> <ca> <session.json> <order_key> <question> <out.json>

setup - evaluator cohort (2 riders, 1 restaurant, 1 customer) and five paid
        orders: "pickedup" (accepted by a rider and PICKED_UP), "refund"
        (cancelled, mock refund completed), "ready" (READY), "late" (READY;
        the stack driver then moves its promise into the past) and "unknown"
        (ACCEPTED; promise moved into the past while prep is not yet due, so
        no cause is recorded). No provider request.
ask   - one question = exactly two provider requests (D49). Appends a
        sanitized record (no tokens) to <out.json>.
Tokens live only in <session.json> in a scratch directory (mode 600).
"""
import hashlib, hmac, json, os, ssl, sys, time, urllib.error, urllib.request, uuid

NEAR = {"lat": 12.9352, "lng": 77.6245}


def http(method, url, body=None, token=None, ctx=None, extra=None, timeout=40):
    h = {"User-Agent": "tomatolive-live-smoke/1.0", **(extra or {})}
    data = None
    if body is not None:
        data = (body if isinstance(body, str) else json.dumps(body)).encode()
        h["Content-Type"] = "application/json"
    if token:
        h["Authorization"] = "Bearer " + token
    req = urllib.request.Request(url, data=data, method=method, headers=h)
    t0 = time.time()
    try:
        with urllib.request.urlopen(req, context=ctx, timeout=timeout) as r:
            return r.status, r.read().decode(), int((time.time() - t0) * 1000)
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode(), int((time.time() - t0) * 1000)


def setup(base, ca, stack_env, session):
    ctx = ssl.create_default_context(cafile=ca)
    secret = [l.split("=", 1)[1].strip() for l in open(stack_env, encoding="utf-8") if l.startswith("PAYMENT_WEBHOOK_SECRET=")][0]
    call = lambda m, p, b=None, t=None, x=None: http(m, base + p, b, t, ctx, x)
    st, raw, _ = call("POST", "/api/eval/actors", {"riders": 2, "restaurants": 1, "customers": 1, "near": NEAR, "rider_capacity": 2})
    assert st == 201, (st, raw[:200])
    co = json.loads(raw)
    cust, rest, riders = co["customers"][0], co["restaurants"][0], co["riders"]

    def paid_order():
        st, raw, _ = call("POST", "/api/orders", {"restaurant_id": rest["id"], "total": 499.00}, cust["token"], {"Idempotency-Key": str(uuid.uuid4())})
        assert st == 201, (st, raw[:200])
        oid = json.loads(raw)["id"]
        body = json.dumps({"id": "evt_" + uuid.uuid4().hex, "type": "payment.succeeded", "data": {"order_id": oid, "amount": 499.00}}, separators=(",", ":"))
        ts = str(int(time.time()))
        mac = hmac.new(secret.encode(), (ts + "." + body).encode(), hashlib.sha256).hexdigest()
        st, raw, _ = call("POST", "/api/payments/webhook", body, None, {"X-Signature": f"t={ts},v1={mac}"})
        assert st == 200, (st, raw[:200])
        return oid

    def ping():
        for i, r in enumerate(riders):
            st, raw, _ = call("POST", f"/api/riders/{r['id']}/location", {"lat": NEAR["lat"], "lng": NEAR["lng"] + 0.0018 * (i + 1)}, r["token"])
            assert st == 200, (st, raw[:200])

    # 1. picked up
    ping()
    p = paid_order()
    for s in ("ACCEPTED", "READY"):
        st, raw, _ = call("POST", f"/api/orders/{p}/status", {"status": s}, rest["token"])
        assert st == 200, (s, st, raw[:200])
    who = None
    for _ in range(60):
        ping()
        for r in riders:
            st, raw, _ = call("GET", f"/api/riders/{r['id']}/offers", None, r["token"])
            offs = [o for o in json.loads(raw).get("offers", []) if o["order_id"] == p] if st == 200 else []
            if offs:
                st, raw, _ = call("POST", f"/api/riders/{r['id']}/offers/{offs[0]['offer_id']}/accept", None, r["token"])
                if st == 200:
                    who = r
                    break
        if who:
            break
        time.sleep(1)
    assert who, "no offer accepted within 60 s"
    st, raw, _ = call("POST", f"/api/orders/{p}/status", {"status": "PICKED_UP"}, who["token"])
    assert st == 200, (st, raw[:200])
    ping()
    # 2. refund
    rf = paid_order()
    st, raw, _ = call("POST", f"/api/orders/{rf}/status", {"status": "CANCELLED"}, cust["token"])
    assert st == 200, (st, raw[:200])
    for _ in range(60):
        st, raw, _ = call("GET", f"/api/orders/{rf}", None, cust["token"])
        if json.loads(raw).get("payment_status") == "REFUNDED":
            break
        time.sleep(0.5)
    assert json.loads(raw).get("payment_status") == "REFUNDED", raw[:200]
    # 3. ready, 4. late (READY), 5. unknown (ACCEPTED)
    def advance(oid, steps):
        for s in steps:
            st, raw, _ = call("POST", f"/api/orders/{oid}/status", {"status": s}, rest["token"])
            assert st == 200, (s, st, raw[:200])
    rd = paid_order(); advance(rd, ("ACCEPTED", "READY"))
    lt = paid_order(); advance(lt, ("ACCEPTED", "READY"))
    un = paid_order(); advance(un, ("ACCEPTED",))
    fd = os.open(session, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    os.write(fd, json.dumps({"customer_id": cust["id"], "customer_token": cust["token"], "orders": {"pickedup": p, "refund": rf, "ready": rd, "late": lt, "unknown": un},
                             "order_id": rd}).encode())
    os.close(fd)
    print("setup ok: 5 synthetic paid orders (PICKED_UP, CANCELLED+REFUNDED, READY, READY-late, ACCEPTED-unknown); no provider request")


def ask(base, ca, session, key, q, out):
    ctx = ssl.create_default_context(cafile=ca)
    s = json.load(open(session, encoding="utf-8"))
    oid = s["orders"][key]
    st, raw, ms = http("POST", base + "/api/support/ask", {"order_id": oid, "question": q}, s["customer_token"], ctx)
    a = json.loads(raw) if st == 200 else {}
    rec = {"order": key, "question": q, "http": st, "client_ms": ms, "mode": a.get("mode"), "provider": a.get("provider"),
           "model": a.get("model"), "fallback_reason": a.get("fallback_reason"), "intent": a.get("intent"), "status": a.get("status"),
           "unverifiable_claims": a.get("unverifiable_claims"),
           "tool_calls": [f'{t["name"]}:{t["caller"]}:{t["outcome"]}' for t in a.get("tool_calls") or []],
           "evidence": [f'{e["fact"]}={e["value"]} ({e["source"]})' for e in a.get("evidence") or []],
           "delay_reasons": a.get("delay_reasons"), "answer": a.get("answer")}
    res = json.load(open(out, encoding="utf-8")) if os.path.exists(out) else {"questions": []}
    res["questions"].append(rec)
    json.dump(res, open(out, "w", encoding="utf-8"), indent=1)
    print(json.dumps({k: rec[k] for k in ("order", "http", "client_ms", "mode", "model", "fallback_reason", "intent", "status")}))


if __name__ == "__main__":
    if sys.argv[1] == "setup":
        setup(*sys.argv[2:6])
    else:
        ask(*sys.argv[2:8])
