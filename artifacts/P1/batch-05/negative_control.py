"""Negative controls for Batch 5 (checkpoint + P1-16..P1-18): each mutation
deliberately breaks one guard in the working tree, runs the test that should
catch it, then restores the original file byte-for-byte (sha256 checked). A
mutation that is NOT detected is a test gap.
Usage (repo root, TEST_DATABASE_URL/TEST_REDIS_URL exported):
    python artifacts/P1/batch-05/negative_control.py [B5-M1 B5-M2 ...]
"""
import hashlib, pathlib, subprocess, sys

INTEG = "./tests/integration/"
MUTATIONS = [
    ("B5-M1 pickup releases the rider's slot", [
        ("internal/infrastructure/postgres/orders.go",
         "\t\t_, err = tx.Exec(ctx, `UPDATE orders SET status='PICKED_UP', picked_up_at=clock_timestamp() WHERE id=$1`, orderID)\n\t\treturn err",
         "\t\tif _, err := releaseClaim(ctx, tx, c, rider.CohortID, \"DELIVERED\"); err != nil {\n\t\t\treturn err\n\t\t}\n\t\t_, err = tx.Exec(ctx, `UPDATE orders SET status='PICKED_UP', picked_up_at=clock_timestamp() WHERE id=$1`, orderID)\n\t\treturn err"),
    ], "TestPickupKeepsCapacityUntilDelivery", INTEG),
    ("B5-M2 session recovery flag ignored after a Redis flush", [
        ("internal/infrastructure/redis/location.go", "  if sess[3] == '1' then", "  if false then"),
    ], "TestRedisFlushAndRecovery", INTEG),
    ("B5-M3 sequence kept only in loc (not with the epoch)", [
        ("internal/infrastructure/redis/location.go", "  redis.call('HSET', KEYS[4], 'seq', ARGV[7])\n", ""),
    ], "TestSessionSequenceStateNotResurrected", INTEG),
    ("B5-M4 wake ignores unfinished (RUNNING/locked) candidates", [
        ("internal/infrastructure/postgres/wake.go", "\t\tcase res.Unfinished == 0:", "\t\tcase true:"),
    ], "TestWakeRetriesWhileCandidateRunningOrLocked", INTEG),
    ("B5-M5 wake ignores the dispatch radius", [
        ("internal/application/wake/wake.go", "p, radius*1000, limit)", "p, radius*1000*100, limit)"),
    ], "TestWakeSchedulesOldestEligibleWithinRadius", INTEG),
    ("B5-M6 UNKNOWN presence ends the wake like known offline", [
        ("internal/application/wake/wake.go", "if why == presence.ReasonUnknown && ev.Attempts", "if false && ev.Attempts"),
    ], "TestWakeDecisionTable", "./internal/application/wake/"),
    ("B5-M7 reconciler dispatch repair disabled", [
        ("internal/infrastructure/postgres/recovery.go", "WHERE `+readyWithoutWork+` AND rc.n < $1", "WHERE false AND `+readyWithoutWork+` AND rc.n < $1"),
    ], "TestReconcilerRestoresMissingAndDeadDispatchJobs", INTEG),
    ("B5-M8 reconciler per-generation cap removed", [
        ("internal/infrastructure/postgres/recovery.go", "WHERE `+readyWithoutWork+` AND rc.n < $1", "WHERE `+readyWithoutWork+` AND rc.n >= 0 AND $1::int > 0"),
    ], "TestReconcilerRestoresMissingAndDeadDispatchJobs", INTEG),
    ("B5-M9 reconciler never expires overdue offers", [
        ("internal/application/recovery/recovery.go", "for _, id := range late {", "for _, id := range late[:0] {"),
    ], "TestReconcilerRepairsMissingAndOverdueExpiry", INTEG),
    ("B5-M10 reconnect hint never emitted", [
        ("internal/application/location/location.go", "if res.Reconnected && s.Hints != nil {", "if false && s.Hints != nil {"),
    ], "TestReconnectEmitsCoalescedWakeHint", INTEG),
    ("B5-M11 application imports infrastructure again", [
        ("internal/application/dispatch/service.go", '\t"tomatolive/internal/application/jobresult"', '\tjobresult "tomatolive/internal/infrastructure/jobs"'),
    ], "TestLayerDependencies", "./internal/archtest/"),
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
