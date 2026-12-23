"""Negative controls for Batch 9 (P5 batching, P4 hardening). Each mutation
breaks one guard in the working tree, runs the tests that should catch it,
then restores the original file byte-for-byte (sha256 checked). A mutation
that is NOT detected is a test gap. Same harness as batch 8.

Mutations whose package is ./tests/integration/ need TEST_DATABASE_URL and
TEST_REDIS_URL (real PostgreSQL/Redis); the others are unit-level.
Usage (repo root):
    python -I artifacts/P5/batch-09/negative_control.py [B9-M1 ...] [--unit-only]
"""
import hashlib
import pathlib
import subprocess
import sys

INTEG = "./tests/integration/"
B = "internal/domain/batch/batch.go"
PG = "internal/infrastructure/postgres/batching.go"
MUTATIONS = [
    # --- domain planner ------------------------------------------------------
    # The per-step load check alone is an equivalent mutant: Validate already
    # rejects more orders than capacity, so load can never exceed it. M1
    # removes both guards (batch 9 finding, see gate README).
    ("B9-M1 capacity not checked (up-front and per-step)", [
        (B, "\tif p.Capacity < len(p.Orders) {", "\tif false && p.Capacity < len(p.Orders) {"),
        (B, "\t\t\tload++\n\t\t\tif load > p.Capacity {", "\t\t\tload++\n\t\t\tif false && load > p.Capacity {"),
    ], "TestThirdOrderExceedsCapacity|TestLoadNeverExceedsCapacityAtAnyStep|TestEvaluateRejectsOverCapacityInterleaving", "./internal/domain/batch/"),
    ("B9-M2 existing orders' detour/promise bound ignored", [
        (B, "\t\tif arr.After(p.Deadline(id, base)) {", "\t\tif info.New && arr.After(p.Deadline(id, base)) {"),
    ], "TestPromiseOfExistingOrderIsPreserved|TestExcessiveDetourIsRejected|TestSolveIsDeterministicAndOptimal", "./internal/domain/batch/"),
    ("B9-M3 new order's deadline ignored", [
        (B, "\t\tif arr.After(p.Deadline(id, base)) {", "\t\tif !info.New && arr.After(p.Deadline(id, base)) {"),
    ], "TestExcessiveDetourIsRejected|TestSolveIsDeterministicAndOptimal", "./internal/domain/batch/"),
    # --- engine validation ---------------------------------------------------
    ("B9-M4 engine output used without re-validation", [
        ("internal/application/batching/batching.go", "\t\t\tif verr == nil {", "\t\t\tif verr == nil || true {"),
    ], "TestEngineFailuresFallBackToExact", "./internal/application/batching/"),
    # --- dispatch ranking ----------------------------------------------------
    ("B9-M5 route-infeasible riders not dropped", [
        ("internal/application/dispatch/batching.go", "\t\tif !d.Feasible {", "\t\tif false && !d.Feasible {"),
    ], "TestBatchingRejectsExcessiveDetour|TestBatchingThirdOrderCannotExceedCapacity", INTEG),
    ("B9-M6 age guard removed (starvation)", [
        ("internal/application/dispatch/batching.go", "\tif oc.ReadyAt == nil || now.Sub(*oc.ReadyAt) >= ageGuard {", "\tif oc.ReadyAt == nil {"),
    ], "TestBatchingAgeGuardPreventsStarvation", INTEG),
    # --- route_version fence -------------------------------------------------
    ("B9-M7 stale proposal applied at accept (version fence removed)", [
        (PG, "\tif cur != base {\n\t\tout.Outcome = \"STALE_FIFO\"", "\tif false && cur != base {\n\t\tout.Outcome = \"STALE_FIFO\""),
    ], "TestBatchingStaleProposalAtAcceptUsesFIFO|TestBatchingCancelBeforeAcceptUsesFIFO", INTEG),
    ("B9-M8 stale proposal accepted at reserve", [
        ("internal/infrastructure/postgres/dispatch.go", "\t\t\tif v != in.Proposal.BaseRouteVersion {", "\t\t\tif false && v != in.Proposal.BaseRouteVersion {"),
    ], "TestBatchingStaleProposalAtReserveIsRefused", INTEG),
    ("B9-M9 proposal applied without checking the exact active stop set", [
        (PG, "\tif len(seq) != len(active)+2 {", "\tif false && len(seq) != len(active)+2 {"),
        (PG, "\tif newP < 0 || newD < 0 || newP > newD || len(seen) != len(active) {", "\tif newP < 0 || newD < 0 || newP > newD {"),
    ], "TestBatchingMalformedProposalAtAcceptUsesFIFO", INTEG),
    # --- P4 hardening --------------------------------------------------------
    ("B9-M10 fallback limiter not seeded from Redis (fresh burst)", [
        ("internal/infrastructure/redis/ratelimit.go", "\t\t\ta.local.seed(key, b, r.Remaining, now)", "\t\t\t_ = r.Remaining"),
    ], "TestRateLimitFallbackDoesNotGrantFreshBurstAfterRedisUse", INTEG),
    ("B9-M11 bcrypt slot never released", [
        ("internal/application/auth/service.go", "\tcmpErr := bcrypt.CompareHashAndPassword(hash, []byte(password))\n\t<-bcryptSlots\n", "\tcmpErr := bcrypt.CompareHashAndPassword(hash, []byte(password))\n"),
    ], "TestLoginBcryptBound", "./internal/application/auth/"),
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
