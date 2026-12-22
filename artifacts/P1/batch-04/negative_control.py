"""Negative controls for Batch 4 (P1-11..P1-15): each mutation deliberately
breaks one guard in the working tree, runs the test that should catch it, then
restores the original file byte-for-byte (sha256 checked). A mutation that is
NOT detected is a test gap.
Usage (repo root, TEST_DATABASE_URL/TEST_REDIS_URL exported):
    python artifacts/P1/batch-04/negative_control.py [M1 M2 ...]
"""
import hashlib, pathlib, subprocess, sys

INTEG = "./tests/integration/"
MUTATIONS = [
    # Two independent layers: the guarded UPDATE and the 0004 CHECK
    # offers_accept_before_deadline. Both are removed.
    ("M1 guarded accept ignores the DB deadline (UPDATE guard + CHECK)", [
        ("internal/infrastructure/postgres/dispatch.go",
         "WHERE o.id=$1 AND o.state='PENDING' AND n.t < o.expires_at", "WHERE o.id=$1 AND o.state='PENDING'"),
        ("migrations/0004_dispatch.sql",
         "CONSTRAINT offers_accept_before_deadline CHECK (accepted_at IS NULL OR accepted_at < expires_at)",
         "CONSTRAINT offers_accept_before_deadline CHECK (true)"),
    ], "TestAcceptAfterDeadlineExpiresAndRedispatches", INTEG),
    ("M2 delivery does not release the claim", [
        ("internal/infrastructure/postgres/orders.go",
         'ok, err := releaseClaim(ctx, tx, c, rider.CohortID, "DELIVERED")', "ok, err := rider.Eligible || true, error(nil)"),
    ], "TestPickupDeliveryReleaseAndStopPlan", INTEG),
    ("M3 revoke READY guard removed (candidate query + locked check)", [
        ("internal/infrastructure/postgres/dispatch.go",
         "WHERE c.state = 'ASSIGNED' AND o.status = 'READY' AND", "WHERE c.state = 'ASSIGNED' AND"),
        ("internal/infrastructure/postgres/dispatch.go",
         '\t\tif o.Status != "READY" {\n\t\t\treturn nil\n\t\t}\n\t\tr, err := lockRiderRow(ctx, tx, h.RiderID)',
         '\t\t_ = o\n\t\tr, err := lockRiderRow(ctx, tx, h.RiderID)'),
    ], "TestOfflineRevokeNeverWithoutKnownStaleEvidence", INTEG),
    ("M4 rider assignment fence ignored", [
        ("internal/domain/order/order.go", "if r.Role == RoleRider && !fenceMatches(s, r) {", "if false {"),
    ], "TestRiderAssignmentFence", "./internal/domain/order/"),
    ("M5 UNKNOWN presence treated as known offline", [
        ("internal/domain/presence/presence.go", "if Classify(s, nowMS) != Offline {", "if Classify(s, nowMS) == Online {"),
    ], "TestOfflineRevokeNeverWithoutKnownStaleEvidence", INTEG),
    ("M6 pickup leaves the PICKUP stop active", [
        ("internal/infrastructure/postgres/orders.go",
         'if _, err := endOrderStops(ctx, tx, c.RiderID, orderID, "PICKUP", "COMPLETED"); err != nil {', "if false {"),
    ], "TestPickupDeliveryReleaseAndStopPlan", INTEG),
    ("M7 revoke keeps the revoked rider's stops", [
        ("internal/infrastructure/postgres/dispatch.go",
         'if _, err := endOrderStops(ctx, tx, h.RiderID, h.OrderID, "", "REVOKED"); err != nil {', "if false {"),
    ], "TestOfflineRevokeBeforePickup", INTEG),
    ("M8 late accept returns 409 but rolls back the expiry", [
        ("internal/infrastructure/postgres/dispatch.go", "expiredHere = true", "return dispatch.ErrOfferExpired"),
    ], "TestAcceptAfterDeadlineExpiresAndRedispatches", INTEG),
    ("M9 cancel after accept leaves the stops active", [
        ("internal/infrastructure/postgres/orders.go",
         'if _, err = endOrderStops(ctx, tx, c.RiderID, id, "", "CANCELLED"); err != nil {', "if false {"),
    ], "TestPickupDeliveryReleaseAndStopPlan", INTEG),
]


def sha(b):
    return hashlib.sha256(b).hexdigest()


def run(name, edits, test, pkg):
    backups = {}
    try:
        for path, old, new in edits:
            p = pathlib.Path(path)
            if path not in backups:
                backups[path] = p.read_bytes()
            data = p.read_text(encoding="utf-8")
            if data.count(old) != 1:
                return name, f"MUTATION NOT APPLIED (pattern count {data.count(old)})"
            p.write_text(data.replace(old, new, 1), encoding="utf-8", newline="\n")
        r = subprocess.run(["go", "test", "-tags", "integration", "-count=1", "-run", "^" + test + "$", pkg],
                           capture_output=True, text=True)
        out = r.stdout + r.stderr
        if r.returncode == 0:
            return name, "NOT DETECTED (test passed)"
        line = next((l.strip() for l in out.splitlines() if "INVARIANT VIOLATION" in l or "_test.go:" in l),
                    out.strip().splitlines()[-1] if out.strip() else "no output")
        return name, "DETECTED by " + test + ": " + line[:180]
    finally:
        for path, data in backups.items():
            pathlib.Path(path).write_bytes(data)
            assert sha(pathlib.Path(path).read_bytes()) == sha(data), "restore failed: " + path


only = sys.argv[1:]
results = [run(*m) for m in MUTATIONS if not only or any(m[0].startswith(o + " ") for o in only)]
for n, r in results:
    print(f"{n}: {r}")
missed = [n for n, r in results if not r.startswith("DETECTED")]
print(f"\n{len(results) - len(missed)}/{len(results)} mutations detected; all mutated files restored (sha256 verified)")
sys.exit(1 if missed else 0)
