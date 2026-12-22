#!/usr/bin/env python3
"""Drive real P1 dispatch traffic through a deployment so the independent
invariant SQL (tests/sql/p1_invariants.sql) runs against offers, claims,
expiries, redispatches, cancellations and capacity contention produced by the
real API + worker with the DEPLOYED 30 s offer deadline, plus accepts,
declines, pickups, deliveries and cancel-after-accept (P1-11..P1-13).

    WEBHOOK_SECRET=... python3 scripts/populate_p1.py [base_url] [orders] [riders] [seed]

Everything goes through the public API (eval hook, rider location pings,
orders, signed webhooks, status changes, offer polling). Nothing is written
to the database directly. Phase 1 lets offers expire at their real deadline
or be cancelled; phase 2 makes riders act on their visible offers with a
seeded choice (accept / decline / ignore), then deliver, pick up only, or be
cancelled on part of the accepted orders. Prints only aggregate counts (never
tokens or secrets).
"""
import hashlib
import hmac
import json
import math
import os
import random
import sys
import threading
import time
import urllib.error
import urllib.request
from concurrent.futures import ThreadPoolExecutor

BASE = sys.argv[1] if len(sys.argv) > 1 else "http://127.0.0.1:8080"
N = int(sys.argv[2]) if len(sys.argv) > 2 else 60
RIDERS = int(sys.argv[3]) if len(sys.argv) > 3 else 10
SEED = int(sys.argv[4]) if len(sys.argv) > 4 else 20261222
SECRET = os.environ["WEBHOOK_SECRET"].encode()
rng = random.Random(SEED)
RUN = f"p1-{SEED}-{int(time.time())}"
NEAR = (12.9611, 77.6387)
stats, lock = {}, threading.Lock()


def bump(k, n=1):
    with lock:
        stats[k] = stats.get(k, 0) + n


def call(method, path, token=None, body=None, headers=None, raw=None):
    data = raw if raw is not None else (json.dumps(body).encode() if body is not None else None)
    req = urllib.request.Request(BASE + path, data=data, method=method)
    req.add_header("Content-Type", "application/json")
    if token:
        req.add_header("Authorization", "Bearer " + token)
    for k, v in (headers or {}).items():
        req.add_header(k, v)
    try:
        with urllib.request.urlopen(req, timeout=30) as r:
            return r.status, json.loads(r.read() or b"null")
    except urllib.error.HTTPError as e:
        return e.code, json.loads(e.read() or b"null")


def pay(order_id, amount):
    raw = ('{"id":"evt_%s_%s","type":"payment.succeeded","data":{"order_id":"%s","amount":%s}}'
           % (RUN, order_id, order_id, amount)).encode()
    ts = str(int(time.time()))
    sig = hmac.new(SECRET, ts.encode() + b"." + raw, hashlib.sha256).hexdigest()
    st, _ = call("POST", "/api/payments/webhook", raw=raw, headers={"X-Signature": f"t={ts},v1={sig}"})
    return st


def offset(lat, lng, metres, bearing):
    r = 6371008.8
    d, b = metres / r, math.radians(bearing)
    la, lo = math.radians(lat), math.radians(lng)
    la2 = math.asin(math.sin(la) * math.cos(d) + math.cos(la) * math.sin(d) * math.cos(b))
    lo2 = lo + math.atan2(math.sin(b) * math.sin(d) * math.cos(la), math.cos(d) - math.sin(la) * math.sin(la2))
    return math.degrees(la2), (math.degrees(lo2) + 540) % 360 - 180


def main():
    st, hook = call("POST", "/api/eval/actors", body={"riders": RIDERS, "restaurants": 3, "customers": 20,
                                                       "near": {"lat": NEAR[0], "lng": NEAR[1]}, "rider_capacity": 2})
    assert st == 201, (st, hook)
    riders = hook["riders"]
    positions = {r["id"]: offset(NEAR[0], NEAR[1], rng.uniform(150, 1800), rng.uniform(0, 360)) for r in riders}
    stop = threading.Event()

    def pinger():  # every rider pings every ~4 s (stationary valid fixes)
        while not stop.is_set():
            for r in riders:
                la, lo = positions[r["id"]]
                s, _ = call("POST", f"/api/riders/{r['id']}/location", r["token"], {"lat": la, "lng": lo})
                bump(f"ping_{s}")
            stop.wait(4)

    pt = threading.Thread(target=pinger, daemon=True)
    pt.start()
    time.sleep(1)

    def order(i):
        rest = hook["restaurants"][i % len(hook["restaurants"])]
        cust = hook["customers"][i % len(hook["customers"])]
        amount = "%d.%02d" % (rng.randint(100, 900), rng.randint(0, 99))
        s, o = call("POST", "/api/orders", cust["token"], {"restaurant_id": rest["id"], "total": float(amount)},
                    headers={"Idempotency-Key": f"{RUN}-{i}"})
        if s != 201:
            bump(f"create_{s}")
            return None
        oid = o["id"]
        if pay(oid, o["total"] if isinstance(o["total"], str) else amount) != 200:
            bump("pay_fail")
            return None
        for target in ("ACCEPTED", "READY"):
            s, _ = call("POST", f"/api/orders/{oid}/status", rest["token"], {"status": target})
            bump(f"{target.lower()}_{s}")
        return (oid, cust["token"])

    with ThreadPoolExecutor(8) as ex:
        orders = [o for o in ex.map(order, range(N)) if o]

    def offers_now():
        total, per = 0, []
        for r in riders:
            s, b = call("GET", f"/api/riders/{r['id']}/offers", r["token"])
            bump(f"poll_{s}")
            n = len(b["offers"]) if s == 200 else 0
            assert s != 200 or all(sorted(x) == ["offer_id", "order_id"] for x in b["offers"]), b
            total += n
            per.append(n)
        return total, max(per) if per else 0

    time.sleep(3)
    first, mx = offers_now()
    stats["offers_visible_after_ready"] = first
    stats["max_offers_one_rider_after_ready"] = mx
    # Cancel a deterministic 20% while offers are pending (releases claims).
    for oid, ctok in orders[: max(1, len(orders) // 5)]:
        s, _ = call("POST", f"/api/orders/{oid}/status", ctok, {"status": "CANCELLED"})
        bump(f"cancel_{s}")
    # Let two real 30 s deadlines pass: expiries, new generations, redispatch.
    time.sleep(70)
    after, mx2 = offers_now()
    stats["offers_visible_after_70s"] = after
    stats["max_offers_one_rider_after_70s"] = mx2
    cust_of = dict(orders)
    # Phase 2: riders act on what they see. Seeded and serial, so repeatable.
    accepted = []
    for r in riders:
        s, b = call("GET", f"/api/riders/{r['id']}/offers", r["token"])
        for off in (b["offers"] if s == 200 else []):
            roll = rng.random()
            if roll < 0.6:
                s2, o = call("POST", f"/api/riders/{r['id']}/offers/{off['offer_id']}/accept", r["token"])
                bump(f"accept_{s2}")
                if s2 == 200:
                    assert o["assignment"]["rider_id"] == r["id"], o
                    s3, _ = call("POST", f"/api/riders/{r['id']}/offers/{off['offer_id']}/accept", r["token"])
                    bump(f"accept_replay_{s3}")
                    accepted.append((off["order_id"], r))
            elif roll < 0.8:
                s2, _ = call("POST", f"/api/riders/{r['id']}/offers/{off['offer_id']}/decline", r["token"])
                bump(f"decline_{s2}")
            else:
                bump("offer_ignored")
    for i, (oid, r) in enumerate(accepted):
        kind = i % 4  # 0,1 deliver; 2 pick up only; 3 customer cancels while assigned
        if kind == 3:
            s, _ = call("POST", f"/api/orders/{oid}/status", cust_of[oid], {"status": "CANCELLED"})
            bump(f"cancel_assigned_{s}")
            continue
        s, _ = call("POST", f"/api/orders/{oid}/status", r["token"], {"status": "PICKED_UP"})
        bump(f"picked_up_{s}")
        if kind < 2:
            s, _ = call("POST", f"/api/orders/{oid}/status", r["token"], {"status": "DELIVERED"})
            bump(f"delivered_{s}")
            s, _ = call("POST", f"/api/orders/{oid}/status", r["token"], {"status": "DELIVERED"})
            bump(f"delivered_replay_{s}")
    time.sleep(3)  # let redispatch jobs from declines / freed capacity run
    stop.set()
    pt.join(timeout=10)
    stats["orders_ready"] = len(orders)
    print(json.dumps({"base": BASE, "seed": SEED, "orders": N, "riders": RIDERS, "capacity_total": 2 * RIDERS,
                      "stats": dict(sorted(stats.items()))}, indent=2))


if __name__ == "__main__":
    main()
