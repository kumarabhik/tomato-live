"""Negative controls for Batch 3: each mutation deliberately breaks one guard
in the working tree, runs the test that should catch it, then restores the
original file byte-for-byte. A mutation that is NOT detected is a test gap.
Usage (repo root, TEST_DATABASE_URL/TEST_REDIS_URL exported):
    python artifacts/P1/batch-03/negative_control.py
"""
import subprocess, sys, pathlib

MUTATIONS = [
    # Cohort isolation has three independent layers: the cohort-scoped GEO
    # search key, the ranking filter and the locked reservation check. All
    # three must be removed for a ghost rider to be offered an order.
    ("M1 cohort isolation removed (scope + rank + reservation)", [
        ("internal/application/dispatch/service.go", "scope := location.ScopeFor(oc.CohortID)", "scope := location.GlobalScope"),
        ("internal/domain/dispatch/rank.go", "case !p.Fallback && !sameCohort(a.CohortID, p.OrderCohort):", "case false:"),
        ("internal/infrastructure/postgres/dispatch.go", "cohortOK := in.Fallback ||", "cohortOK := true ||"),
    ], "TestCohortIsolationGhostRiders"),
    ("M2 free-slot filter and uq_live_slot_claim removed", [
        ("internal/infrastructure/postgres/locks.go", "AND NOT EXISTS (SELECT 1 FROM slot_claims c\n\t\t                  WHERE c.rider_id = s.rider_id AND c.slot_no = s.slot_no AND c.state IN ('RESERVED','ASSIGNED'))", ""),
        ("migrations/0004_dispatch.sql", "CREATE UNIQUE INDEX uq_live_slot_claim ON slot_claims(rider_id, slot_no) WHERE state IN ('RESERVED','ASSIGNED');", ""),
    ], "TestConcurrentReservationsLastFreeSlot"),
    ("M3 sequence fence removed from ingest script", [
        ("internal/infrastructure/redis/location.go", "tonumber(ARGV[7]) <= tonumber(last[2])", "false"),
    ], "TestStrictSessionOutOfOrderSequence"),
    ("M4 expiry ignores the DB deadline", [
        ("internal/infrastructure/postgres/dispatch.go", "WHERE id=$1 AND state='PENDING' AND clock_timestamp() >= expires_at`, offerID)", "WHERE id=$1 AND state='PENDING'`, offerID)"),
    ], "TestOfferExpiryRedispatchesUntriedThenReuses"),
    ("M5 non-monotone epoch activation", [
        ("internal/infrastructure/redis/location.go", "if cur and tonumber(cur) > n then n = tonumber(cur) end", ""),
    ], "TestNoCacheBootstrapFromJWT"),
    ("M6 READY without its dispatch job", [
        ("internal/infrastructure/postgres/orders.go", "_, err = jobs.Enqueue(ctx, tx, jobs.NewJob{DedupKey: fmt.Sprintf(\"dispatch:%s:%d\", id, gen),", "_, err = gen, nil\n\t\t\t\t_ = (jobs.NewJob{DedupKey: fmt.Sprintf(\"dispatch:%s:%d\", id, gen),"),
    ], "TestReadyAtomicWithDispatchJob"),
    ("M7 stale trustworthy GPS treated as dispatchable", [
        ("internal/domain/presence/presence.go", "if s.GoodMS <= 0 || nowMS-s.GoodMS >= DispatchFreshness.Milliseconds() {", "if false {"),
    ], "TestNearestUnavailableNextEligibleChosen"),
    ("M8 old session epoch accepted", [
        ("internal/infrastructure/redis/location.go", "if tonumber(ARGV[6]) ~= cur then", "if false then"),
    ], "TestOldSessionRejectedAfterRotation"),
    ("M9 cancel does not release the claim", [
        ("internal/infrastructure/postgres/orders.go", "if released, err = releaseOrderClaims(ctx, tx, id, \"CANCELLED\", \"CANCELLED\"); err != nil {", "if false {"),
    ], "TestCancelReleasesPendingOffer"),
]

def run(name, edits, test):
    backups = {}
    try:
        for path, old, new in edits:
            p = pathlib.Path(path)
            data = backups.setdefault(path, p.read_bytes()).decode("utf-8") if path not in backups else p.read_text(encoding="utf-8")
            if old not in data:
                return name, "MUTATION NOT APPLIED (pattern missing)"
            p.write_text(data.replace(old, new, 1), encoding="utf-8", newline="\n")
        r = subprocess.run(["go", "test", "-tags", "integration", "-count=1", "-run", "^" + test + "$", "./tests/integration/"],
                           capture_output=True, text=True)
        out = (r.stdout + r.stderr)
        if r.returncode == 0:
            return name, "NOT DETECTED (test passed)"
        line = next((l.strip() for l in out.splitlines() if "INVARIANT VIOLATION" in l or ".go:" in l), out.strip().splitlines()[-1])
        return name, "DETECTED by " + test + ": " + line[:160]
    finally:
        for path, data in backups.items():
            pathlib.Path(path).write_bytes(data)

only = sys.argv[1:]
results = [run(*m) for m in MUTATIONS if not only or any(m[0].startswith(o) for o in only)]
for n, r in results:
    print(f"{n}: {r}")
missed = [n for n, r in results if not r.startswith("DETECTED")]
print(f"\n{len(results) - len(missed)}/{len(results)} mutations detected")
sys.exit(1 if missed else 0)
