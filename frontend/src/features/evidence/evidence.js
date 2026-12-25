// Recorded engineering evidence (F3-05). Every number below is copied from a
// committed artifact, named in `source`, and carries the class of evidence it
// is. Nothing here is measured live by the page: live operational numbers are
// only on the operator pages (/ops, /ops/health), which read the running
// server. Do not add a number without its artifact.

export const CLASSES = {
  live: { label: "Live operational", tone: "pill-basil", text: "Read from the running server on the operator pages; not shown here." },
  historical: { label: "Historical measurement", tone: "pill-sky", text: "Measured once on one Windows workstation with a shared 6-CPU Docker VM. Achieved here, at this rate; not a production capacity claim." },
  synthetic: { label: "Synthetic benchmark", tone: "pill-saffron", text: "Seeded offline simulation with simplifications that favour planning; compare arms with each other, not with the real world." },
  independent: { label: "Independent verification", tone: "pill-neutral", text: "Re-run or reviewed by another agent (Codex, Kiro) in its own worktree, from the committed code." },
  research: { label: "Research only", tone: "pill-tomato", text: "An experiment that is not part of the running service." },
  projection: { label: "Untested projection", tone: "pill-tomato", text: "Arithmetic from measured numbers. Nothing measured a day-scale or multi-node workload." },
};

export const MACHINE = "Windows 11, 16 logical CPUs; Docker Desktop VM 6 CPU / ~9.7 GiB shared with other agents' stacks; API limited to 2 CPU / 512 MiB, worker 1 CPU / 256 MiB; PostgreSQL 17.2, Redis 7.4.2.";

// P3 simulator scenarios, docs/P3_RESULTS.md (artifacts/P3/batch-07/scenarios/official).
export const SCENARIO_RUNS = [
  { run: "A run 1", riders: 100, created: 200, delivered: 200, claims: "0 / 200", over: 0, expired: 40, declined: 23, violations: 0, firstOfferP95: 2990, assignP50: 1491 },
  { run: "A run 2", riders: 100, created: 200, delivered: 200, claims: "0 / 200", over: 0, expired: 33, declined: 19, violations: 0, firstOfferP95: 257, assignP50: 762 },
  { run: "B run 1", riders: 100, created: 300, delivered: 300, claims: "0 / 200", over: 0, expired: 59, declined: 44, violations: 0, firstOfferP95: 571, assignP50: 1083 },
  { run: "B run 2", riders: 100, created: 300, delivered: 300, claims: "0 / 200", over: 0, expired: 43, declined: 34, violations: 0, firstOfferP95: 255, assignP50: 770 },
  { run: "C run 1 (saturation)", riders: 100, created: 300, delivered: 0, claims: "198 / 200", over: 0, expired: 0, declined: 0, violations: 0, firstOfferP95: 250, assignP50: 691 },
  { run: "C run 2 (saturation)", riders: 100, created: 300, delivered: 0, claims: "200 / 200", over: 0, expired: 0, declined: 0, violations: 0, firstOfferP95: 391, assignP50: 740 },
];

// k6 run 1, docs/P3_RESULTS.md (artifacts/P3/batch-07/perf/run1/).
export const K6_STEPS = [
  { step: "orders 10/s", achieved: "600 (10.0/s)", p50: 26, p95: 66, p99: 103 },
  { step: "orders 25/s", achieved: "1500 (25.0/s)", p50: 28, p95: 161, p99: 319 },
  { step: "gps 100/s", achieved: "6000 (100.0/s)", p50: 3, p95: 12, p99: 26 },
  { step: "gps 250/s", achieved: "14998 (250.0/s)", p50: 5, p95: 134, p99: 377 },
  { step: "offers 100/s", achieved: "6001 (100.0/s)", p50: 3, p95: 17, p99: 43 },
  { step: "offers 250/s", achieved: "15000 (250.0/s)", p50: 4, p95: 81, p99: 239 },
  { step: "offers 500/s", achieved: "30000 (500.0/s)", p50: 10, p95: 441, p99: 856 },
  { step: "track snapshot 100/s", achieved: "6001 (100.0/s)", p50: 4, p95: 23, p99: 61 },
  { step: "support 5/s", achieved: "301 (5.0/s)", p50: 12, p95: 39, p99: 87 },
  { step: "support 10/s", achieved: "601 (10.0/s)", p50: 12, p95: 35, p99: 65 },
];

// Chaos run chaos-b-run1, docs/RECOVERY_MATRIX.md and artifacts/P3/batch-07/recovery/.
export const CHAOS_TIMELINE = [
  { t: "t+30 s", event: "Worker graceful restart", expect: "In-flight jobs drain; leasing resumes" },
  { t: "t+50 s", event: "Redis FLUSHALL", expect: "Presence rebuilt by pings; session epochs re-hydrated from PostgreSQL" },
  { t: "t+70–85 s", event: "Redis stopped for 14 s, then started", expect: "Location UNKNOWN (never offline); pings 503; nobody revoked" },
  { t: "t+100 s", event: "Worker SIGKILL", expect: "Unacked jobs re-leased after the 30 s lease" },
  { t: "t+120 s", event: "API restart", expect: "Streams end with SERVER_SHUTDOWN; clients retry idempotently" },
  { t: "t+140 s", event: "Worker SIGKILL again", expect: "Same as above" },
];

// Race detector and repeated concurrency runs, per batch README.
export const RACE_RUNS = [
  { batch: "P1 batch 3", suite: "129 tests + 21 subtests", x5: "115/115", races: 0, source: "artifacts/P1/batch-03/race_full.log" },
  { batch: "P1 batch 4", suite: "147 tests + 21 subtests", x5: "155/155", races: 0, source: "artifacts/P1/batch-04/gate/04_race_full.log" },
  { batch: "P1 batch 5", suite: "166 tests + 32 subtests", x5: "220/220", races: 0, source: "artifacts/P1/batch-05/03-race-full.txt" },
  { batch: "P2 batch 6", suite: "all packages (1 spec-ordering rerun)", x5: "270/270", races: 0, source: "artifacts/P2/batch-06/03-race-integration.txt" },
  { batch: "P5 batch 9", suite: "339 top-level tests, 39 packages", x5: "130 passed", races: 0, source: "artifacts/P5/batch-09/gate/04-race-full.txt" },
  { batch: "Frontend F2", suite: "full -race -tags integration", x5: "—", races: 0, source: "artifacts/frontend/F2/backend/race-full.txt" },
];

// Mutation negative controls: deliberately broken code must fail a test.
export const MUTATIONS = [
  { batch: "P1 batch 3", result: "9/9", note: "" },
  { batch: "P1 batch 4", result: "9/9", note: "" },
  { batch: "P1 batch 5", result: "11/11", note: "" },
  { batch: "P2 batch 6", result: "12/12", note: "First run found two gaps; tests added before the recorded run" },
  { batch: "P3 batch 7", result: "15/15", note: "First run 13/14 (B7-M12 undetected); a test was added, then 1/1" },
  { batch: "P4 batch 8", result: "17/17", note: "First unit run missed M6 (budget change); a test was added" },
  { batch: "P5 batch 9", result: "11/11", note: "First run 9/11: M9 (exact active stop set at accept) was a real gap" },
  { batch: "Frontend F3", result: "1/1", note: "Demo payment route widened to admins: the integration test failed as it should" },
];

// Surge-aware ordering A/B, artifacts/P4/batch-08/ab/README.md (one sample per arm).
export const SURGE_AB = [
  { metric: "Riders used (of 100)", a1: "47 → 76", a2: "40 → 76", b: "34 → 74", c: "98 → 98" },
  { metric: "Gini of assignments per rider", a1: "0.675 → 0.502", a2: "0.710 → 0.520", b: "0.784 → 0.625", c: "0.02 → 0.02" },
  { metric: "Assignments to an already-loaded rider", a1: "126 → 57", a2: "141 → 53", b: "247 → 83", c: "98 → 98" },
  { metric: "Pickup distance mean / p95 (on − off)", a1: "+108 / +272 m", a2: "+100 / +231 m", b: "+88 / +200 m", c: "+6 / −51 m" },
  { metric: "Ready→assignment p95 (on − off)", a1: "−0.21 s", a2: "−0.21 s", b: "+0.01 s", c: "+0.07 s" },
  { metric: "Delivered / assigned", a1: "200 = 200", a2: "200 = 200", b: "300 = 300", c: "196 = 196 (104 waiting)" },
];

// Offline batching benchmark, artifacts/P5/batch-09/benchmark/README.md (means over 3 seeds).
export const BENCH = [
  { scenario: "Dense", arm: "A nearest + FIFO", c2d: 47.9, p95: 66.8, wait: "16 / 84", late: 84.2, km: 4.19 },
  { scenario: "Dense", arm: "C batching (exact)", c2d: 42.7, p95: 64.9, wait: "5 / 29", late: 75.6, km: 3.97 },
  { scenario: "Dense", arm: "D windowed (FoodMatch-like)", c2d: 41.6, p95: 65.0, wait: "427 / 1538", late: 78.9, km: 3.5 },
  { scenario: "Sparse", arm: "A nearest + FIFO", c2d: 43.2, p95: 67.9, wait: "3 / 5", late: 57.2, km: 4.47 },
  { scenario: "Sparse", arm: "C batching (exact)", c2d: 36.5, p95: 48.9, wait: "3 / 5", late: 48.9, km: 4.07 },
  { scenario: "Sparse", arm: "D windowed (FoodMatch-like)", c2d: 36.1, p95: 47.8, wait: "51 / 237", late: 52.8, km: 3.98 },
  { scenario: "Saturated", arm: "A nearest + FIFO", c2d: 113.9, p95: 203.9, wait: "3315 / 8301", late: 94.6, km: 5.38 },
  { scenario: "Saturated", arm: "C batching (exact)", c2d: 113.9, p95: 205.5, wait: "3296 / 8326", late: 95.2, km: 5.39 },
  { scenario: "Saturated", arm: "D windowed (FoodMatch-like)", c2d: 100.5, p95: 198.5, wait: "3795 / 9487", late: 95.5, km: 3.87 },
];

// LaDe residual-ETA experiment, artifacts/P5/batch-09/ml/README.md (test set, minutes).
export const ML = [
  { model: "B0 global median", mae: 106.89, median: 83.0, p90: 224.0, p95: 318.0, bias: -38.35 },
  { model: "B1 deterministic (143.3 min + 22.7 min/km)", mae: 103.92, median: 85.58, p90: 200.74, p95: 290.17, bias: -13.06 },
  { model: "R1 B1 + binned-median residual", mae: 98.21, median: 70.25, p90: 211.7, p95: 296.53, bias: -28.79 },
  { model: "R2 B1 + gradient-boosted residual", mae: 92.16, median: 63.51, p90: 207.11, p95: 298.94, bias: -31.07 },
];

// ML batch 02 (ML-05 … ML-08): recorded results only (artifacts/ml/batch-02/BENCHMARK.md). Minutes; bias = prediction − actual.
// "benchmark" = previously examined Jilin rows (exploratory); "holdout" = untouched Yantai rows, scored once.
export const ML2 = [
  { model: "Historical SPEED (deterministic reference)", kind: "baseline", bMae: 94.63, bP95: 294.34, bBias: -25.37, hMae: 127.57, hP95: 317.26, hBias: 16.69 },
  { model: "Route-aware deterministic", kind: "baseline", bMae: 104.41, bP95: 290.42, bBias: -14.52, hMae: 125.4, hP95: 322.44, hBias: 1.49 },
  { model: "Previous residual (batch 9, HGB L1)", kind: "rejected", bMae: 94.19, bP95: 308.66, bBias: -42.57, hMae: 128.46, hP95: 349.01, hBias: -5.19 },
  { model: "Direct LightGBM, Huber (selected on validation)", kind: "rejected", bMae: 93.84, bP95: 288.68, bBias: -8.19, hMae: 118.91, hP95: 293.48, hBias: 12.25 },
];
export const ML2_SUMMARY = {
  benchmarkRows: 7309, holdoutRows: 63924, protocolCommit: "174969f",
  maeGainBenchmark: "0.8 % (95 % CI of ΔMAE −3.50 … +1.67 min)", maeGainHoldout: "6.8 % (95 % CI of ΔMAE −9.87 … −7.44 min)",
  p90Coverage: "0.898 benchmark / 0.887 holdout overall; 0.33 / 0.53 for the longest deliveries",
  source: "artifacts/ml/batch-02/BENCHMARK.md",
};

export const VROOM_AGREEMENT = {
  problems: 200, bothFeasible: 143, equalDuration: 138, vroomShorterWorseObjective: 5, bothInfeasible: 57, disagreements: 0,
  p50: 41, p95: 96, max: 134, source: "artifacts/P5/batch-09/vroom/real-vroom-vs-exact.txt",
};

export const INDEPENDENT = [
  { who: "Codex", what: "F1 frontend independently verified (CODEX-106)", source: "artifacts/codex/CODEX-106-F1-VERIFICATION.md" },
  { who: "Codex", what: "Found the unsigned pagination cursor issue; later verified the signed-cursor fix by unit and race tests (CODEX-98–107)", source: "artifacts/codex/CODEX-98-107-FINAL-HANDOFF.md" },
  { who: "Codex", what: "Chaos and negative-control re-runs for P2/P3 (batch 7)", source: "artifacts/codex/batch-07/verification-summary.md" },
  { who: "Codex", what: "VROOM output and infeasible-case checks", source: "artifacts/codex/batch-07/vroom-output.json" },
  { who: "Kiro", what: "Unit run against the P0 batch 1 tree only (historical)", source: "artifacts/kiro/README.md" },
];
