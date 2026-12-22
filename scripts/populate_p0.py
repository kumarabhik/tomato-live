#!/usr/bin/env python3
"""Populate a P0 deployment with legitimate, API-produced data so the
independent invariant SQL (tests/sql/p0_invariants.sql) runs against a
realistic mix instead of an empty database.

    WEBHOOK_SECRET=... python3 scripts/populate_p0.py [base_url] [orders] [seed]

Everything goes through the public API (eval hook, orders, signed webhooks,
status changes); nothing is written to the database directly. Deterministic
for a given seed. Prints only aggregate counts (never tokens or secrets).
"""
import hashlib
import hmac
import json
import os
import random
import sys
import threading
import time
import urllib.error
import urllib.request
from concurrent.futures import ThreadPoolExecutor

BASE = sys.argv[1] if len(sys.argv) > 1 else "http://127.0.0.1:8080"
N = int(sys.argv[2]) if len(sys.argv) > 2 else 200
SEED = int(sys.argv[3]) if len(sys.argv) > 3 else 20261222
SECRET = os.environ["WEBHOOK_SECRET"].encode()
rng = random.Random(SEED)
RUN = f"{SEED}-{int(time.time())}"
stats = {}
lock = threading.Lock()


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


def pay(event_id, order_id, amount="499.00"):
    raw = ('{"id":"%s","type":"payment.succeeded","data":{"order_id":"%s","amount":%s}}' % (event_id, order_id, amount)).encode()
    ts = str(int(time.time()))
    sig = hmac.new(SECRET, ts.encode() + b"." + raw, hashlib.sha256).hexdigest()
    st, b = call("POST", "/api/payments/webhook", raw=raw, headers={"X-Signature": f"t={ts},v1={sig}"})
    bump(f"webhook_{st}")
    if st == 200:
        bump("dup_ack" if b["duplicate"] else "outcome_" + b["outcome"])
    return st, b


def status(token, oid, s):
    st, _ = call("POST", f"/api/orders/{oid}/status", token, {"status": s})
    bump(f"status_{s}_{st}")
    return st


st, actors = call("POST", "/api/eval/actors", body={"riders": 20, "restaurants": 5, "customers": 40,
                                                    "near": {"lat": 12.9716, "lng": 77.5946}, "rider_capacity": 2})
assert st == 201, st
custs, rests = actors["customers"], actors["restaurants"]


def create(cust, rest, key, total="499.00"):
    body = {"restaurant_id": rest["id"], "total": float(total), "dropoff": {"lat": 12.9761, "lng": 77.6012},
            "items": [{"name": "Meal", "quantity": 1, "price": float(total)}]}
    st, b = call("POST", "/api/orders", cust["token"], body, {"Idempotency-Key": key})
    bump(f"create_{st}")
    return b["id"] if st == 201 else None


def scenario(i):
    r = random.Random(SEED * 1000 + i)
    cust, rest = r.choice(custs), r.choice(rests)
    oid = create(cust, rest, f"pop-{RUN}-{i}")
    if oid is None:
        return
    p = r.random()
    ev = f"evt_pop_{RUN}_{i}"
    if p < 0.30:                                   # paid, accepted
        pay(ev, oid)
        status(rest["token"], oid, "ACCEPTED")
    elif p < 0.45:                                 # paid only
        pay(ev, oid)
    elif p < 0.55:                                 # paid + two extra payments
        for k in range(3):
            pay(f"{ev}_{k}", oid)
    elif p < 0.65:                                 # unpaid cancelled by customer
        status(cust["token"], oid, "CANCELLED")
    elif p < 0.75:                                 # paid, accepted, cancelled by restaurant
        pay(ev, oid)
        status(rest["token"], oid, "ACCEPTED")
        status(rest["token"], oid, "CANCELLED")
    elif p < 0.82:                                 # cancelled, then late payment
        status(cust["token"], oid, "CANCELLED")
        pay(ev, oid)
    elif p < 0.88:                                 # wrong amount, then corrected same id
        pay(ev, oid, "1.00")
        pay(ev, oid)
    elif p < 0.94:                                 # 8 concurrent duplicate deliveries
        with ThreadPoolExecutor(8) as ex:
            list(ex.map(lambda _: pay(ev, oid), range(8)))
    else:                                          # concurrent pay vs cancel
        with ThreadPoolExecutor(2) as ex:
            ex.submit(pay, ev, oid)
            ex.submit(status, cust["token"], oid, "CANCELLED")
    status(rest["token"], oid, "ACCEPTED") if r.random() < 0.1 else None  # illegal/no-op retries


with ThreadPoolExecutor(16) as ex:
    list(ex.map(scenario, range(N)))

# 30 concurrent same-key creates (one order) and 30 same-key mixed payloads.
c, rest = custs[0], rests[0]
with ThreadPoolExecutor(30) as ex:
    ids = set(filter(None, ex.map(lambda _: create(c, rest, f"race-{RUN}"), range(30))))
bump("race_same_key_distinct_ids", len(ids))
with ThreadPoolExecutor(30) as ex:
    list(ex.map(lambda k: create(c, rest, f"race-mixed-{RUN}", "499.00" if k % 2 else "450.00"), range(30)))

print(json.dumps({"base": BASE, "seed": SEED, "orders_requested": N, "counts": dict(sorted(stats.items()))}, indent=1))
