"""FINAL-09 bounded public check: one evaluator cohort, exactly ONE order, full lifecycle.
usage: WEBHOOK_SECRET=... STATE=<private file outside git> python single_order_e2e.py <https base> <evidence json> [hold seconds]
Tokens and the secret go only to the STATE file / memory; the evidence holds none.
One SSE stream stays open for the hold time (default 140 s) to observe proxy limits."""
import hashlib, hmac, http.client, json, os, sys, threading, time, uuid
from urllib.parse import urlparse

BASE = sys.argv[1].rstrip("/"); OUT = sys.argv[2]; HOLD = float(sys.argv[3]) if len(sys.argv) > 3 else 140
HOST = urlparse(BASE).netloc; SECRET = os.environ["WEBHOOK_SECRET"]
T0 = time.time(); checks = []; RUN = uuid.uuid4().hex[:12]
KEEP = ("cache-control", "cdn-cache-control", "age", "x-vercel-cache", "content-type", "server", "x-request-id", "idempotent-replayed", "strict-transport-security", "x-content-type-options", "x-frame-options", "content-security-policy")
el = lambda: round(time.time() - T0, 2)

def check(name, want, got):
    ok = want == got; checks.append({"t": el(), "check": name, "want": want, "got": got, "pass": ok})
    print("PASS" if ok else "FAIL", el(), name, "" if ok else f"want={want!r} got={got!r}", flush=True)

def call(method, path, token=None, body=None, headers=None):
    raw = None if body is None else (body if isinstance(body, bytes) else json.dumps(body).encode())
    h = {"Accept": "application/json", "User-Agent": "public-smoke", **(headers or {})}
    if raw is not None: h["Content-Type"] = "application/json"
    if token: h["Authorization"] = "Bearer " + token
    c = http.client.HTTPSConnection(HOST, timeout=30); t = time.time()
    c.request(method, path, raw, h); r = c.getresponse(); data = r.read(); c.close()
    hd = {k.lower(): v for k, v in r.getheaders()}
    try: d = json.loads(data)
    except ValueError: d = {"_raw": data[:80].decode("utf8", "replace")}
    return r.status, d, {k: hd[k] for k in KEEP if k in hd}, round((time.time() - t) * 1000)

class Stream(threading.Thread):
    def __init__(s, path, token, lei=None, limit=600):
        super().__init__(daemon=True); s.path, s.token, s.lei, s.limit = path, token, lei, limit
        s.events = []; s.keepalives = []; s.status = None; s.headers = {}; s.end = None; s.duration = None; s.stop = False
    def run(s):
        t = time.time(); c = http.client.HTTPSConnection(HOST, timeout=40)
        h = {"Accept": "text/event-stream", "Authorization": "Bearer " + s.token, "User-Agent": "public-smoke"}
        if s.lei is not None: h["Last-Event-ID"] = str(s.lei)
        try:
            c.request("GET", s.path, headers=h); r = c.getresponse(); s.status = r.status
            s.headers = {k.lower(): v for k, v in r.getheaders() if k.lower() in KEEP}
            ev = {}; s.end = "server closed cleanly"
            while time.time() - t < s.limit and not s.stop:
                line = r.readline()
                if not line: break
                line = line.decode().rstrip("\r\n")
                if line.startswith(":"): s.keepalives.append(el())
                elif line.startswith("event:"): ev["event"] = line[6:].strip()
                elif line.startswith("id:"): ev["id"] = line[3:].strip()
                elif line.startswith("data:"): ev["data"] = json.loads(line[5:])
                elif not line and ev:
                    d = ev.get("data") or {}
                    s.events.append({"t": el(), "event": ev.get("event"), "id": ev.get("id"), **{k: d[k] for k in ("status", "version", "type", "eta_seconds", "reason") if k in d}}); ev = {}
            else: s.end = "client stopped"
        except Exception as e: s.end = f"{type(e).__name__}: {e}"
        s.duration = round(time.time() - t, 1); c.close()
    def summary(s):
        return {"http_status": s.status, "headers": s.headers, "duration_s": s.duration, "end": s.end, "keepalives_at": s.keepalives, "events": s.events}

def wait(pred, secs):
    e = time.time() + secs
    while time.time() < e:
        if pred(): return True
        time.sleep(0.25)
    return False

ev = {"base": BASE, "started_utc": time.strftime("%FT%TZ" if os.name != "nt" else "%Y-%m-%dT%H:%M:%SZ", time.gmtime())}
st, a, _, _ = call("POST", "/api/eval/actors", body={"riders": 2, "restaurants": 1, "customers": 2, "near": {"lat": 12.9352, "lng": 77.6245}, "rider_capacity": 1})
check("actor hook 201", 201, st)
if st != 201: print(a); sys.exit(1)
RA, RB = a["riders"]; K = a["restaurants"][0]; C1, C2 = a["customers"]
ping = lambda r, lat, lng: call("POST", f"/api/riders/{r['id']}/location", r["token"], {"lat": lat, "lng": lng})[0]
check("near rider ping", 200, ping(RA, 12.9353, 77.6247)); check("far rider ping", 200, ping(RB, 12.9450, 77.6350))

order = {"restaurant_id": K["id"], "total": 249.50, "items": [{"name": "Thali", "quantity": 1, "price": 249.50}]}
key = {"Idempotency-Key": "public-" + RUN}
check("order without Idempotency-Key 400", 400, call("POST", "/api/orders", C1["token"], order)[0])
check("order without token 401", 401, call("POST", "/api/orders", None, order, key)[0])
check("rider cannot create order 403", 403, call("POST", "/api/orders", RA["token"], order, key)[0])
st, o, h, ms = call("POST", "/api/orders", C1["token"], order, key); check("create order 201", 201, st)
OID = o["id"]; P = f"/api/orders/{OID}"; ev["order_id"] = OID; ev["create_headers"] = h
if os.environ.get("STATE"): json.dump({"actors": a, "order_id": OID, "key": key, "order": order}, open(os.environ["STATE"], "w"))
st, r, h, _ = call("POST", "/api/orders", C1["token"], order, key)
check("same key replays the same order", [OID, "true"], [r.get("id"), h.get("idempotent-replayed")])
st, r, _, _ = call("POST", "/api/orders", C1["token"], {**order, "total": 250.50}, key); check("same key, different body refused 4xx", True, 400 <= st < 500); ev["idempotency_conflict"] = [st, r.get("error", {}).get("code")]
check("other customer cannot read order 404", 404, call("GET", P, C2["token"])[0])
check("no token 401", 401, call("GET", P)[0])
check("other customer cannot track 404", 404, call("GET", P + "/track", C2["token"])[0])

long = Stream(P + "/track", C1["token"]); long.start()
check("stream delivers the first snapshot", True, wait(lambda: long.events, 15)); check("stream is text/event-stream", True, long.headers.get("content-type", "").startswith("text/event-stream"))

setst = lambda tok, s: call("POST", P + "/status", tok, {"status": s})
check("ACCEPTED before payment refused 409", 409, setst(K["token"], "ACCEPTED")[0])
pay = json.dumps({"id": "evt_public_" + RUN, "type": "payment.succeeded", "data": {"order_id": OID, "amount": 249.50}}).encode()
def hook(ts, bad=False):
    m = hmac.new(SECRET.encode(), str(ts).encode() + b"." + pay, hashlib.sha256).hexdigest()
    return call("POST", "/api/payments/webhook", None, pay, {"X-Signature": f"t={ts},v1={'0'*64 if bad else m}"})
now = lambda: int(time.time())
check("forged signature 401", 401, hook(now(), True)[0]); check("stale signature 401", 401, hook(now() - 900)[0])
st, r, _, _ = hook(now()); check("signed payment applied", [200, "APPLIED"], [st, r.get("outcome")])
st, r, _, _ = hook(now()); check("duplicate payment has no effect", [200, True], [st, r.get("duplicate")])
check("customer cannot mark ACCEPTED 403", 403, setst(C1["token"], "ACCEPTED")[0])
check("restaurant ACCEPTED", 200, setst(K["token"], "ACCEPTED")[0])
st, r, _, _ = setst(K["token"], "READY"); ready = time.time(); check("restaurant READY", [200, "READY"], [st, r.get("status")])
offers = lambda r: call("GET", f"/api/riders/{r['id']}/offers", r["token"])[1].get("offers", [])
got = []; ok = wait(lambda: got.extend(offers(RA)) or got, 25); ev["dispatch_seconds_after_ready"] = round(time.time() - ready, 2)
check("worker dispatched an offer to the nearest rider", OID, got[0]["order_id"] if ok else None)
if not ok: json.dump({**ev, "checks": checks}, open(OUT, "w"), indent=1); sys.exit(1)
F = got[0]["offer_id"]; check("far rider has no offer", [], offers(RB))
check("other rider cannot accept 404", 404, call("POST", f"/api/riders/{RB['id']}/offers/{F}/accept", RB["token"])[0])
check("nearest rider accepts", 200, call("POST", f"/api/riders/{RA['id']}/offers/{F}/accept", RA["token"])[0])
check("same accept again 200", 200, call("POST", f"/api/riders/{RA['id']}/offers/{F}/accept", RA["token"])[0])
check("other rider cannot pick up", True, setst(RB["token"], "PICKED_UP")[0] in (403, 404))
check("rider PICKED_UP", 200, setst(RA["token"], "PICKED_UP")[0])

i = 0
while long.is_alive() and time.time() - T0 < HOLD:   # rider moves, stream held open
    i += 1; ping(RA, 12.9353 + i * 0.0003, 77.6247 + i * 0.0003); time.sleep(5)
ev["stream_alive_at_hold_end"] = long.is_alive(); mid = [e for e in long.events if e["id"]]
rc = Stream(P + "/track", C1["token"], lei=mid[0]["id"], limit=6); rc.start(); rc.join(25)
ids = [int(e["id"]) for e in rc.events if e["event"] == "order_event"]
check("reconnect with Last-Event-ID replays only newer events, in order", True, bool(ids) and min(ids) > int(mid[0]["id"]) and ids == sorted(set(ids)))
cur = [e for e in rc.events if e["event"] == "order_status"]; check("reconnect ends on the current snapshot", "PICKED_UP", cur[-1]["status"] if cur else None)
check("rider DELIVERED", [200, "DELIVERED"], [(x := setst(RA["token"], "DELIVERED"))[0], x[1].get("status")])
if ev["stream_alive_at_hold_end"]:
    long.join(15); s = [e for e in long.events if e["event"] == "order_status"]
    check("open stream shows DELIVERED and closes", ["DELIVERED", False], [s[-1]["status"], long.is_alive()])
long.stop = True
check("location updates arrived on the stream", True, any(e["event"] == "rider_location" for e in long.events)); check("ETA present on the stream", True, any("eta" in (e["event"] or "") or e.get("eta_seconds") is not None for e in long.events))
check("DELIVERED cannot go back 409", 409, setst(K["token"], "READY")[0])
st, r, h1, _ = call("GET", P, C1["token"]); st2, _, h2, _ = call("GET", P, C1["token"])
check("final order DELIVERED, PAID, 249.5", ["DELIVERED", "PAID", 249.5], [r.get("status"), r.get("payment_status"), float(r.get("total"))])
check("authenticated reads are no-store and distinct", True, h1.get("cache-control") == h2.get("cache-control") == "no-store" and h1.get("x-request-id") != h2.get("x-request-id"))
ev["read_headers"] = [h1, h2]
ev["stream_long"] = long.summary(); ev["stream_reconnect"] = rc.summary(); ev["checks"] = checks
bad = [c["check"] for c in checks if not c["pass"]]; ev["passed"] = len(checks) - len(bad); ev["failed"] = bad
json.dump(ev, open(OUT, "w", newline="\n"), indent=1)
print(f"passed={ev['passed']} failed={len(bad)} dispatch={ev['dispatch_seconds_after_ready']}s stream={long.duration}s end={long.end}"); sys.exit(1 if bad else 0)
