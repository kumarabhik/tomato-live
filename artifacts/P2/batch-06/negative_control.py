"""Negative controls for Batch 6 (P2-01..P2-09): each mutation deliberately
breaks one guard in the working tree, runs the test that should catch it,
then restores the original file byte-for-byte (sha256 checked). A mutation
that is NOT detected is a test gap.
Usage (repo root, TEST_DATABASE_URL/TEST_REDIS_URL exported):
    python artifacts/P2/batch-06/negative_control.py [B6-M1 B6-M2 ...]
"""
import hashlib, pathlib, subprocess, sys

INTEG = "./tests/integration/"
MUTATIONS = [
    ("B6-M1 plan fence always passes (position shown after the claim ended)", [
        ("internal/application/tracking/tracking.go", "\t\tif fenced {", "\t\tfenced = true\n\t\tif fenced {"),
    ], "TestPlanFenceHidesPositionWhenClaimEnded", "./internal/application/tracking/"),
    ("B6-M2 sweep counts every stale presence member again (pre-fix behaviour)", [
        ("internal/infrastructure/redis/location.go", "l.Client.ZScan(ctx, GeoKey(scope), cur,", "l.Client.ZScan(ctx, PresenceKey(scope), cur,"),
        ("internal/infrastructure/redis/location.go", "  if n > 0 then return 1 end", "  return 1"),
    ], "TestSweeperCountsActualRemovalsBeyondBatch", INTEG),
    ("B6-M3 outbox lease ignores live leases (double lease)", [
        ("internal/infrastructure/postgres/outbox.go", "WHERE published_at IS NULL AND (lease_until IS NULL OR lease_until < clock_timestamp())",
         "WHERE published_at IS NULL"),
    ], "TestOutboxRelayAtLeastOnceCrashAndRetry", INTEG),
    ("B6-M4 SSE re-sends an already-sent version", [
        ("internal/transport/http/track.go", "\t\tif cur.Order.Version > lastVersion {", "\t\tif cur.Order.Version >= lastVersion {"),
    ], "TestTrackReplayAndDuplicatePublication", INTEG),
    ("B6-M5 stream outlives the token", [
        ("internal/transport/http/track.go", "end = min(end, time.Until(ap.ExpiresAt.Add(auth.ClockLeeway)))", "end = min(end, end+0*time.Until(ap.ExpiresAt.Add(auth.ClockLeeway)))"),
    ], "TestTrackBoundsAndTokenExpiry", INTEG),
    ("B6-M6 no write deadline (slow consumer never closed)", [
        ("internal/transport/http/track.go", "\t\treturn err\n\t}\n\t_ = s.rc.SetWriteDeadline(time.Now().Add(s.timeout))", "\t\treturn err\n\t}\n\t_ = s.rc.SetWriteDeadline(time.Time{})"),
        ("internal/transport/http/track.go", "func (s *stream) comment(text string) error {\n\t_ = s.rc.SetWriteDeadline(time.Now().Add(s.timeout))",
         "func (s *stream) comment(text string) error {\n\t_ = s.rc.SetWriteDeadline(time.Time{})"),
    ], "TestTrackSlowConsumerIsClosedByWriteDeadline", "./internal/transport/http/"),
    ("B6-M7 graceful shutdown does not end streams", [
        ("internal/transport/http/track.go", "\t\tcase <-s.closing:\n", "\t\tcase <-make(chan struct{}):\n"),
    ], "TestTrackServerShutdownEndsStreams", INTEG),
    ("B6-M8 NO_ELIGIBLE_RIDER claimed without recorded evidence", [
        ("internal/domain/delay/delay.go", "\t\t\tif in.NoCandidate {", "\t\t\tif true {"),
    ], "TestReadyWithoutEvidenceDoesNotInventRiderShortage", "./internal/application/support/"),
    ("B6-M9 accident premise silently accepted", [
        ("internal/application/support/compose.go", '\t\t\tout = append(out, "I have no information about any accident and cannot confirm one.")', "\t\t\t_ = out"),
    ], "TestFalsePremises", "./internal/application/support/"),
    ("B6-M10 provider intent not validated", [
        ("internal/application/support/support.go", "\tif !validIntent(pr.Intent) {", "\tif false {"),
    ], "TestProviderFailuresFallBack", "./internal/application/support/"),
    ("B6-M11 own pickup counted as a stop before yours", [
        ("internal/domain/eta/live.go", "\t\tif st.OrderID != target {\n\t\t\tbefore++\n\t\t}", "\t\tbefore++"),
    ], "TestSecondOrderIncludesPrecedingStops", "./internal/domain/eta/"),
    ("B6-M12 outbox row not written with the business event", [
        ("internal/infrastructure/postgres/orders.go", "INSERT INTO outbox_events", "INSERT INTO outbox_events_disabled"),
    ], "TestOutboxRelayAtLeastOnceCrashAndRetry", INTEG),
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
        r = subprocess.run(["go", "test", "-tags", "integration", "-count=1", "-timeout", "180s", "-run", "^" + test + "$", pkg],
                           capture_output=True, text=True)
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


only = sys.argv[1:]
results = [run(*m) for m in MUTATIONS if not only or any(m[0].startswith(o + " ") for o in only)]
for n, r in results:
    print(f"{n}: {r}")
det = sum(1 for _, r in results if r.startswith("DETECTED"))
print(f"\nnegative control: {det}/{len(results)} mutations detected")
sys.exit(0 if det == len(results) else 1)
