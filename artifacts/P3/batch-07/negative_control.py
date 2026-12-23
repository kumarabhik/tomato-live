"""Negative controls for Batch 7 (P3-01..P3-09 regression fixes, observability
privacy/cardinality guards and simulator accounting): each mutation breaks one
guard in the working tree, runs the test that should catch it, then restores
the original file byte-for-byte (sha256 checked). A mutation that is NOT
detected is a test gap.
Usage (repo root, TEST_DATABASE_URL/TEST_REDIS_URL exported):
    python artifacts/P3/batch-07/negative_control.py [B7-M1 B7-M2 ...]
"""
import hashlib, pathlib, subprocess, sys

INTEG = "./tests/integration/"
SIM = "./tests/simulator/"
MUTATIONS = [
    ("B7-M1 wake schedule loses its not-yet-due WHERE predicate", [
        ("internal/infrastructure/postgres/wake.go", "WHERE j.id = ANY($1) AND j.state = 'QUEUED' AND j.run_at > clock_timestamp()",
         "WHERE j.id = ANY($1) AND j.state = 'QUEUED'"),
    ], "TestConcurrentWakeSchedulesNeverShareAJob", INTEG),
    ("B7-M2 tracking stream does not revalidate authorization", [
        ("internal/transport/http/track.go", "\t\tif s.authSvc != nil {", "\t\tif false && s.authSvc != nil {"),
    ], "TestTrackStreamEndsOnAuthorizationRevocation", INTEG),
    ("B7-M3 pool default only applied below 4 connections (pre-fix)", [
        ("internal/infrastructure/postgres/pool.go", '\tif !strings.Contains(url, "pool_max_conns=") {', "\t_ = strings.Contains\n\tif cfg.MaxConns < 4 {"),
    ], "TestPoolConfigSize", "./internal/infrastructure/postgres/"),
    ("B7-M4 client-abandoned request logged as internal error", [
        ("internal/transport/http/errors.go", "\tif errors.Is(r.Context().Err(), context.Canceled) && errors.Is(err, context.Canceled) {",
         "\tif false && errors.Is(r.Context().Err(), context.Canceled) && errors.Is(err, context.Canceled) {"),
    ], "TestWriteErrorClientClosedIsNotInternal", "./internal/transport/http/"),
    ("B7-M5 span records the raw path and query", [
        ("internal/observability/tracing.go", 'trace.WithAttributes(attribute.String("http.request.method", method)))',
         'trace.WithAttributes(attribute.String("http.request.method", method), attribute.String("url.full", r.URL.String())))'),
    ], "TestTraceHTTPRecordsOnlyBoundedAttributes", "./internal/observability/"),
    ("B7-M6 client-chosen HTTP method becomes a label value", [
        ("internal/observability/metrics.go", "\tmethod = boundedMethod(method)\n", "\t_ = boundedMethod\n"),
    ], "TestHTTPLabelsAreBounded", "./internal/observability/"),
    ("B7-M7 HTTP metrics labelled by raw path", [
        ("internal/transport/http/metrics.go", "observability.HTTP(box.route, r.Method,", "observability.HTTP(r.URL.Path, r.Method,"),
    ], "TestHTTPMetricsUseRouteTemplates", "./internal/transport/http/"),
    ("B7-M8 delay aggregation accumulates stale series", [
        ("internal/observability/metrics.go", "\tdelayOrders.Reset()\n", ""),
    ], "TestHandlerExposesTomatoMetrics", "./internal/observability/"),
    ("B7-M9 simulator delivers synchronously (rider stops polling, pre-fix)", [
        ("internal/simulator/workload.go", "\t\t\t\tgo func(orderID string) {\n\t\t\t\t\tdefer deliveries.Done()",
         "\t\t\t\tfunc(orderID string) {\n\t\t\t\t\tdefer deliveries.Done()"),
    ], "TestRiderAcceptsSecondOrderWhileDeliveringAndDecidesOnce", SIM),
    ("B7-M10 simulator never calls the decline endpoint (pre-fix)", [
        ("internal/simulator/workload.go", "\t\t\t\t\tif r.Client.Decline(ctx, r.riders[i].actor, offer) == nil {",
         "\t\t\t\t\tif true {"),
    ], "TestDeclineRateCallsDeclineEndpointOncePerOffer", SIM),
    ("B7-M11 shutdown cancellations counted as failed operations", [
        ("internal/simulator/metrics.go", '\tif m.shuttingDown && reason == "client_canceled" {', '\tif false && m.shuttingDown && reason == "client_canceled" {'),
    ], "TestShutdownCancellationsAreReportedSeparately", SIM),
    ("B7-M12 simulator failure reasons collapsed (no classification)", [
        ("internal/simulator/client.go", "c.metrics.RecordFailure(endpoint, FailureReason(err, 0), err)", 'c.metrics.RecordFailure(endpoint, "failed", err)'),
        ("internal/simulator/client.go", "c.metrics.RecordFailure(endpoint, FailureReason(herr, resp.StatusCode), herr)", 'c.metrics.RecordFailure(endpoint, "failed", herr)'),
    ], "TestClientRecordsClassifiedFailureReasons", SIM),
    ("B7-M13 worker handler inherits shutdown cancellation (pre-fix)", [
        ("internal/infrastructure/jobs/worker.go", "hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), w.Lease)",
         "hctx, cancel := context.WithTimeout(ctx, w.Lease)"),
    ], "TestWorkerShutdownDrainsInFlightJobs", "./internal/infrastructure/postgres/"),
    ("B7-M14 OSRM request without a snap radius (pre-fix)", [
        ("internal/infrastructure/osrm/client.go", '"?overview=false&steps=false&radiuses=" +\n\t\turl.QueryEscape(radiuses(len(points), c.SnapRadiusMeters))',
         '"?overview=false&steps=false" + strings.Repeat("", 0*len(radiuses(len(points), c.SnapRadiusMeters)))'),
    ], "TestLegsParsesAndCaches|TestLegsFailuresReturnErrors", "./internal/infrastructure/osrm/"),
    ("B7-M15 apperr.WithCause mutates the shared sentinel (pre-fix, data race)", [
        ("internal/application/apperr/apperr.go", "func (e *Error) WithCause(cause error) *Error { c := *e; c.Cause = cause; return &c }",
         "func (e *Error) WithCause(cause error) *Error { e.Cause = cause; return e }"),
    ], "TestWithCauseAndDetailsNeverMutateSharedSentinel", "./internal/application/apperr/"),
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
        r = subprocess.run(["go", "test", "-tags", "integration", "-count=1", "-timeout", "300s", "-run", "^(" + test + ")$", pkg],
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
