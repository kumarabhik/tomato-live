"""Negative controls for Batch 8 (P4-01..P4-04). Each mutation breaks one
guard of the rate limiter or the surge feature in the working tree, runs the
test that should catch it, then restores the original file byte-for-byte
(sha256 checked). A mutation that is NOT detected is a test gap.

Mutations whose package is ./tests/integration/ need TEST_DATABASE_URL and
TEST_REDIS_URL (real PostgreSQL/Redis); the others are unit-level.
Usage (repo root):
    python -I artifacts/P4/batch-08/negative_control.py [B8-M1 B8-M2 ...]
    python -I artifacts/P4/batch-08/negative_control.py --unit-only
"""
import hashlib
import pathlib
import subprocess
import sys

INTEG = "./tests/integration/"
MUTATIONS = [
    # --- P4-01 rate limiting -------------------------------------------------
    ("B8-M1 actor budgets keyed by client IP (shared evaluator IP)", [
        ("internal/transport/http/ratelimit.go", "\t\t\tid = p.ID.String()\n", "\t\t\t_ = p\n\t\t\tid = clientIP(r)\n"),
    ], "TestAuthenticatedBudgetsAreKeyedByActorNotSharedIP", "./internal/transport/http/"),
    ("B8-M2 Retry-After truncated instead of rounded up", [
        ("internal/application/ratelimit/ratelimit.go", "\ts := int((d + time.Second - 1) / time.Second)", "\ts := int(d / time.Second)"),
    ], "TestRetryAfterSecondsRoundsUp|TestRateLimitedResponseHasRetryAfterAndEnvelope", "./internal/application/ratelimit/ ./internal/transport/http/"),
    ("B8-M3 fallback never evicts (unbounded memory)", [
        ("internal/infrastructure/redis/ratelimit.go", "\t\tfor len(f.items) >= f.max {", "\t\tfor false && len(f.items) >= f.max {"),
    ], "TestFallbackIsActorIsolatedAndBounded", "./internal/infrastructure/redis/"),
    ("B8-M4 breaker opens on a single Redis failure (pre-fix)", [
        ("internal/infrastructure/redis/ratelimit.go", "a.failures.Add(1) >= a.threshold()", "a.failures.Add(1) >= 1"),
    ], "TestIsolatedFailuresDoNotOpenBreaker", "./internal/infrastructure/redis/"),
    ("B8-M5 idle sweep drops recently used entries", [
        ("internal/infrastructure/redis/ratelimit.go", "\t\tif now.Sub(ent.touched) < f.idleTTL {\n\t\t\tbreak", "\t\tif false && now.Sub(ent.touched) < f.idleTTL {\n\t\t\tbreak"),
    ], "TestFallbackSweepDropsOnlyIdleEntries", "./internal/infrastructure/redis/"),
    ("B8-M6 budget change keeps the old bucket", [
        ("internal/infrastructure/redis/ratelimit.go", "\t\tif ent.budget != b {", "\t\tif false && ent.budget != b {"),
    ], "TestFallbackAppliesChangedBudgetToCachedKey", "./internal/infrastructure/redis/"),
    # --- P4-02 surge aggregation ---------------------------------------------
    ("B8-M7 occupied riders counted as supply", [
        ("internal/domain/surge/surge.go", "\t\tif r.FreeSlots <= 0 {", "\t\tif false && r.FreeSlots <= 0 {"),
    ], "TestSupplyExcludesOfflineUnknownStaleAndOccupied", "./internal/domain/surge/"),
    ("B8-M8 offline/unknown/stale riders counted as supply", [
        ("internal/domain/surge/surge.go", "\t\tif ok, why := presence.Dispatchable(r.Sample, nowMS); !ok {", "\t\tif ok, why := presence.Dispatchable(r.Sample, nowMS); false && !ok {"),
    ], "TestSupplyExcludesOfflineUnknownStaleAndOccupied", "./internal/domain/surge/"),
    ("B8-M9 orders holding a live claim counted as demand", [
        ("internal/domain/surge/surge.go", "\t\tif o.Status != \"READY\" || !o.Waiting {", "\t\tif o.Status != \"READY\" {"),
    ], "TestOrdersHoldingALiveClaimAreNotDemand", "./internal/domain/surge/"),
    ("B8-M10 cohorts sharing a cell merged into one zone", [
        ("internal/domain/surge/surge.go", "\t\tk := ZoneKey{r.Scope, cell}", "\t\tk := ZoneKey{\"\", cell}"),
        ("internal/domain/surge/surge.go", "\t\tk := ZoneKey{o.Scope, cell}", "\t\tk := ZoneKey{\"\", cell}"),
    ], "TestCohortsSharingACellAreSeparateZones", "./internal/domain/surge/"),
    ("B8-M11 SQL supply ignores live claims (reserved slots counted)", [
        ("internal/infrastructure/postgres/surge.go", "\t\t       r.capacity - (SELECT count(*) FROM slot_claims sc WHERE sc.rider_id = r.actor_id AND sc.state IN ('RESERVED','ASSIGNED'))",
         "\t\t       r.capacity - (SELECT count(*) FROM slot_claims sc WHERE sc.rider_id = r.actor_id AND false)"),
    ], "TestSurgeAggregationCountsOnlyWaitingDemandAndAvailableSupply", INTEG),
    ("B8-M12 SQL demand includes orders with a pending offer", [
        ("internal/infrastructure/postgres/surge.go", "\t\t  AND NOT EXISTS (SELECT 1 FROM slot_claims c WHERE c.order_id = o.id AND c.state IN ('RESERVED','ASSIGNED'))\n", ""),
    ], "TestSurgeAggregationCountsOnlyWaitingDemandAndAvailableSupply", INTEG),
    # --- P4-03 surge-aware ordering ------------------------------------------
    ("B8-M13 rerank ignores the distance window", [
        ("internal/domain/surge/score.go", "\t\tfor n < len(s) && s[n].ExactM <= nearest+p.WindowM {", "\t\tfor n < len(s) {"),
    ], "TestRerankNeverJumpsMoreThanWindow", "./internal/domain/surge/"),
    ("B8-M14 age guard disabled (old orders still re-scored)", [
        ("internal/domain/surge/score.go", "\tg := 1 - float64(age)/float64(p.AgeGuard)", "\tg := 1 - 0*float64(age)/float64(p.AgeGuard)"),
    ], "TestRerankAtAgeGuardIsExactlyBaseline", "./internal/domain/surge/"),
    ("B8-M15 tried riders mixed with untried", [
        ("internal/domain/surge/score.go", "\tpart(out[:split])\n\tpart(out[split:])", "\t_ = split\n\tpart(out)"),
    ], "TestRerankKeepsTriedRidersBehindUntried", "./internal/domain/surge/"),
    ("B8-M16 surge evidence written even with the policy off", [
        ("internal/application/dispatch/service.go", "\t\tif surgeEv != nil { // only with FEATURE_SURGE: baseline evidence is unchanged",
         "\t\tif surgeEv = map[string]any{\"policy\": \"nearest\"}; surgeEv != nil {"),
    ], "TestSurgeOffIsStrictNearestWithBaselineEvidence", "./internal/application/dispatch/"),
    ("B8-M17 surge reorder computed but discarded (integration: idle-far pick)", [
        ("internal/application/dispatch/service.go", "\t\torder, choice, surgeEv = s.Surge.rerank(ctx, oc, order)", "\t\t_, choice, surgeEv = s.Surge.rerank(ctx, oc, order)"),
    ], "TestSurgeOnPrefersIdleRiderAndKeepsInvariants", INTEG),
]


def sha(b):
    return hashlib.sha256(b).hexdigest()


def run(name, edits, test, pkgs):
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
        cmd = ["go", "test", "-tags", "integration", "-count=1", "-timeout", "300s", "-run", "^(" + test + ")$"] + pkgs.split()
        r = subprocess.run(cmd, capture_output=True, text=True)
        out = r.stdout + r.stderr
        if r.returncode == 0:
            return name, "NOT DETECTED (test passed)"
        line = next((l.strip() for l in out.splitlines() if "_test.go:" in l or "panic:" in l),
                    out.strip().splitlines()[-1] if out.strip() else "no output")
        return name, "DETECTED by " + test + ": " + line[:180]
    finally:
        for path, data in backups.items():
            pathlib.Path(path).write_bytes(data)
            assert sha(pathlib.Path(path).read_bytes()) == sha(data), "restore failed: " + path


args = sys.argv[1:]
unit_only = "--unit-only" in args
only = [a for a in args if a != "--unit-only"]
sel = [m for m in MUTATIONS if (not only or any(m[0].startswith(o + " ") for o in only)) and not (unit_only and m[3] == INTEG)]
results = [run(*m) for m in sel]
for n, r in results:
    print(f"{n}: {r}")
det = sum(1 for _, r in results if r.startswith("DETECTED"))
print(f"\nnegative control: {det}/{len(results)} mutations detected")
sys.exit(0 if det == len(results) else 1)
