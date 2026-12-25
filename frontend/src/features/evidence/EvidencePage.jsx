// Engineering evidence workspace (F3-05). Presents RECORDED evidence only,
// each block labelled with its class (historical, synthetic, independent,
// research, projection) and its source artifact. Live operational numbers
// stay on the operator pages, which read the running server.
import { Link } from "react-router";
import { PageHeader } from "../../components/ui.jsx";
import { BarChart } from "../ops/BarChart.jsx";
import { ShowcaseNav } from "../showcase/ShowcaseNav.jsx";
import {
  BENCH, CHAOS_TIMELINE, CLASSES, INDEPENDENT, K6_STEPS, MACHINE, ML, ML2, ML2_SUMMARY, MUTATIONS, RACE_RUNS, SCENARIO_RUNS, SURGE_AB, VROOM_AGREEMENT,
} from "./evidence.js";

const SECTIONS = [
  ["architecture", "Architecture"],
  ["assignment", "Assignment safety"],
  ["payments", "Payments"],
  ["capacity", "Rider capacity"],
  ["recovery", "Recovery"],
  ["sse", "SSE"],
  ["tests", "Race & mutation tests"],
  ["load", "Load tests"],
  ["surge", "Surge fairness"],
  ["planner", "Exact vs VROOM"],
  ["batching", "Batching benchmark"],
  ["ml", "ML research"],
  ["projection", "Capacity projection"],
  ["independent", "Independent checks"],
];

export function Klass({ k }) {
  const c = CLASSES[k];
  return <span className={`pill ${c.tone}`} title={c.text}>{c.label}</span>;
}

function Source({ children }) {
  return <p className="text-xs text-muted">Source: <code className="break-all">{children}</code></p>;
}

function Section({ id, title, klass = [], children, source }) {
  return (
    <section id={id} aria-labelledby={`${id}-title`} className="card grid min-w-0 scroll-mt-24 gap-4 p-5 sm:p-6">
      <div className="flex flex-wrap items-center gap-2">
        <h2 id={`${id}-title`} className="display mr-auto text-xl">{title}</h2>
        {klass.map((k) => <Klass key={k} k={k} />)}
      </div>
      {children}
      {source && <Source>{source}</Source>}
    </section>
  );
}

function Table({ caption, head, rows, numeric = [] }) {
  return (
    <div className="overflow-x-auto">
      <table className="w-full min-w-[560px] text-left text-sm">
        <caption className="sr-only">{caption}</caption>
        <thead className="text-xs text-muted">
          <tr>{head.map((h, i) => <th key={h} scope="col" className={`border-b border-line py-2 pr-3 font-medium ${numeric.includes(i) ? "text-right" : ""}`}>{h}</th>)}</tr>
        </thead>
        <tbody>
          {rows.map((r, ri) => (
            <tr key={ri} className="border-b border-line last:border-0">
              {r.map((c, i) => (i === 0
                ? <th key={i} scope="row" className="py-2 pr-3 font-medium text-ink">{c}</th>
                : <td key={i} className={`py-2 pr-3 ${numeric.includes(i) ? "text-right tabular-nums" : ""}`}>{c}</td>))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function Stat({ value, label }) {
  return (
    <div className="rounded-xl bg-surface-2 p-4">
      <p className="display text-2xl text-ink">{value}</p>
      <p className="mt-1 text-sm text-muted">{label}</p>
    </div>
  );
}

function Architecture() {
  const box = "rounded-xl border border-line bg-surface p-3 text-sm";
  return (
    <div className="grid gap-3" role="group" aria-label="Runtime architecture">
      <div className="grid gap-3 sm:grid-cols-2">
        <div className={box}><p className="font-semibold">Clients</p><p className="text-muted">Evaluator (HTTP, signed webhook), this web app, the minimal /track page</p></div>
        <div className={box}><p className="font-semibold">Caddy</p><p className="text-muted">TLS, backend routes first, static web app and SPA fallback last</p></div>
      </div>
      <p className="text-center text-xs text-muted" aria-hidden="true">↓ same origin</p>
      <div className="grid gap-3 sm:grid-cols-2">
        <div className={`${box} border-ink/30`}>
          <p className="font-semibold">api (Go)</p>
          <p className="text-muted">HTTP, JWT and roles, validation, OpenAPI, SSE. Never dispatches inside a request: it commits durable jobs.</p>
        </div>
        <div className={`${box} border-ink/30`}>
          <p className="font-semibold">worker (Go, same image)</p>
          <p className="text-muted">Leases jobs: dispatch, offer expiry, refunds, offline revoke, reconciler, outbox relay, wake.</p>
        </div>
      </div>
      <p className="text-center text-xs text-muted" aria-hidden="true">↓</p>
      <div className="grid gap-3 sm:grid-cols-2">
        <div className={box}><p className="font-semibold">PostgreSQL: the authority</p><p className="text-muted">Order state, receipts, capacity slots and claims, offers, jobs and leases, route stops, session epochs, outbox</p></div>
        <div className={box}><p className="font-semibold">Redis: ephemeral</p><p className="text-muted">Presence and GEO, latest positions, session-epoch cache, change fan-out, optional rate limits. Losing it loses no business state.</p></div>
      </div>
      <div className="grid gap-3 sm:grid-cols-4">
        {[["OSRM", "optional road ETA and geometry"], ["VROOM", "optional route solver"], ["Prometheus / OTel", "private metrics and traces"], ["GroqCloud / Anthropic", "optional support model"]].map(([t, d]) => (
          <div key={t} className={`${box} border-dashed`}><p className="font-semibold">{t}</p><p className="text-muted">{d}</p></div>
        ))}
      </div>
      <p className="text-sm text-muted">
        Inside each process: pure <code>domain</code> packages (state machine, money, slots), <code>application</code> use cases that own the
        transaction boundary, <code>infrastructure</code> adapters (PostgreSQL, Redis, OSRM, VROOM, Prometheus), and thin <code>transport/http</code>
        handlers, wired in one composition root.
      </p>
    </div>
  );
}

export function EvidencePage() {
  const p95 = K6_STEPS.map((s) => ({ label: s.step, value: s.p95 }));
  const c2d = BENCH.map((b) => ({ label: `${b.scenario} · ${b.arm.split(" (")[0]}`, value: b.c2d }));
  return (
    <section className="grid gap-6">
      <PageHeader eyebrow="Showcase · engineering evidence" title="What was measured, and how far it goes" />
      <ShowcaseNav />
      <div className="grid gap-3 lg:grid-cols-[minmax(0,1fr)_320px]">
        <p className="max-w-3xl text-muted">
          Every figure on this page comes from a committed evidence file, named under each block. Each block says what kind of evidence it is.
          Live numbers from a running server are only on the operator pages (<Link className="underline underline-offset-2" to="/ops/health">System health</Link>,{" "}
          <Link className="underline underline-offset-2" to="/ops">Control tower</Link>), which need an operator sign-in.
        </p>
        <dl className="card grid gap-2 p-4 text-sm" aria-label="Evidence classes">
          {Object.keys(CLASSES).map((k) => (
            <div key={k} className="grid gap-1">
              <dt><Klass k={k} /></dt>
              <dd className="text-xs text-muted">{CLASSES[k].text}</dd>
            </div>
          ))}
        </dl>
      </div>

      <nav aria-label="On this page" className="flex flex-wrap gap-2 text-sm">
        {SECTIONS.map(([id, t]) => <a key={id} href={`#${id}`} className="chip">{t}</a>)}
      </nav>

      <Section id="architecture" title="Architecture and module boundaries" source="SYSTEM.md, docs/design_doc_v1.1.md">
        <Architecture />
      </Section>

      <Section id="assignment" title="Transactional assignment safety" klass={["historical"]} source="artifacts/P1/batch-04/README.md, docs/INVARIANT_MAP.md, tests/integration/concurrency_test.go">
        <ul className="grid list-disc gap-1 pl-5 text-sm">
          <li>One lock order everywhere: orders, then riders, then capacity slots, then offer or claim, then the route plan.</li>
          <li>Partial unique indexes are the final guard: one live claim per order, one per physical slot, one applied receipt per order. There is no counter to drift.</li>
          <li>Acceptance reads the database clock after taking its locks; an accept at or after the 30 s deadline is OFFER_EXPIRED.</li>
          <li>Race tests use barriers and run under the Go race detector. In P1 batch 4 the accept-versus-expiry boundary test saw both outcomes across five runs (7/3 accepted/expired four times, 8/2 once), so the interleaving was really exercised.</li>
        </ul>
      </Section>

      <Section id="payments" title="Payment idempotency" klass={["historical"]} source="docs/RECOVERY_MATRIX.md, tests/integration/payments_test.go, docs/P3_RESULTS.md">
        <div className="grid gap-3 sm:grid-cols-3">
          <Stat value="2 270 = 2 270" label="orders created and webhooks APPLIED in the k6 run (one per order)" />
          <Stat value="0" label="second applications in the duplicate-delivery tests (a fresh duplicate is 200 with no effect)" />
          <Stat value="1 per receipt" label="refunds for extra or late payments, by a durable job" />
        </div>
        <p className="text-sm text-muted">
          Signature and timestamp are checked on the raw body before parsing; forged or stale events are 401 with no effect; an event id reused
          with different content is 409; a wrong amount is audited separately and does not consume the id. Tests: TestWebhookDedupConflictAndAmountCorrection,
          TestConcurrentDuplicateWebhooks, TestDistinctPaymentsAndRefunds, TestDeterministicPaymentRaceOrderings, TestDemoPayment (F3).
        </p>
      </Section>

      <Section id="capacity" title="Rider capacity guarantees" klass={["historical"]} source="docs/P3_RESULTS.md (artifacts/P3/batch-07/scenarios/official/)">
        <p className="text-sm text-muted">Simulator scenarios on fresh stacks; capacity 2 per rider, so 100 riders have 200 slots. {MACHINE}</p>
        <Table
          caption="Simulator scenario outcomes"
          head={["Run", "Created", "Delivered", "Live claims / slots at end", "Over capacity", "Offers expired / declined", "Invariant violations"]}
          numeric={[1, 2, 4, 6]}
          rows={SCENARIO_RUNS.map((r) => [r.run, r.created, r.delivered, r.claims, r.over, `${r.expired} / ${r.declined}`, r.violations])}
        />
        <p className="text-sm text-muted">Scenario C keeps every rider full with no deliveries: 100 orders waited, and live claims never exceeded the 200 slots.</p>
      </Section>

      <Section id="recovery" title="Worker crash recovery and Redis outage" klass={["historical"]} source="docs/RECOVERY_MATRIX.md, artifacts/P3/batch-07/recovery/README.md">
        <ol className="grid gap-2" aria-label="Injected faults">
          {CHAOS_TIMELINE.map((e) => (
            <li key={e.t} className="grid gap-x-4 rounded-xl bg-surface-2 p-3 text-sm sm:grid-cols-[6rem_14rem_1fr]">
              <span className="font-mono text-xs text-muted">{e.t}</span>
              <span className="font-medium text-ink">{e.event}</span>
              <span className="text-muted">{e.expect}</span>
            </li>
          ))}
        </ol>
        <div className="grid gap-3 sm:grid-cols-4">
          <Stat value="300 / 300" label="orders assigned and picked up" />
          <Stat value="268" label="delivered; the other 32 stayed legally PICKED_UP (their DELIVERED calls hit the API restart)" />
          <Stat value="0" label="SQL invariant violations, dead jobs or unpublished outbox rows" />
          <Stat value="0" label="riders revoked by the Redis flush or outage" />
        </div>
        <p className="text-sm text-muted">All 379 client-side failures fell inside the injected fault windows. Two real defects were found and fixed in that batch: graceful worker shutdown cancelled in-flight jobs, and OSRM returned invented routes outside its extract.</p>
      </Section>

      <Section id="sse" title="SSE replay and reconnect" klass={["historical"]} source="docs/P3_RESULTS.md (artifacts/P3/batch-07/perf/run1/sse.json), docs/RECOVERY_MATRIX.md">
        <div className="grid gap-3 sm:grid-cols-4">
          <Stat value="250" label="concurrent streams over 50 orders, all held for 60 s" />
          <Stat value="259 / 318 / 345 ms" label="time to first frame p50 / p95 / p99" />
          <Stat value="0" label="stream errors" />
          <Stat value="versions" label="replay sends only visible versions; repeats are dropped by version" />
        </div>
        <p className="text-sm text-muted">Reconnect with Last-Event-ID: TestTrackReplayAndDuplicatePublication. The browser client reconnect is exercised in the F1 journey (the API container is restarted mid-stream) and in the SSE scenario on the Scenarios page.</p>
      </Section>

      <Section id="tests" title="Race detector and mutation tests" klass={["historical", "independent"]} source="per-batch README.md files under artifacts/">
        <h3 className="font-semibold">Race detector (golang:1.26.3, real PostgreSQL and Redis)</h3>
        <Table caption="Race detector runs" head={["Batch", "Full suite", "Concurrency set ×5", "Data races", "Log"]} numeric={[3]} rows={RACE_RUNS.map((r) => [r.batch, r.suite, r.x5, r.races, <code key="s" className="text-xs">{r.source}</code>])} />
        <h3 className="font-semibold">Mutation negative controls</h3>
        <p className="text-sm text-muted">Each control deliberately breaks the code and requires a test to fail. Gaps found on a first run are listed, not hidden.</p>
        <Table caption="Mutation negative controls" head={["Batch", "Detected", "Notes"]} rows={MUTATIONS.map((m) => [m.batch, m.result, m.note || "—"])} />
        <h3 className="font-semibold">SQL invariant checks</h3>
        <p className="text-sm text-muted">The P0/P1 invariant SQL and Codex&rsquo;s read-only <code>cmd/invariantcheck</code> ran after every P3 scenario and after the chaos run: 0 violations. By P5 the SQL set had grown to 84 checks, also 0 violations on the dev and flags-on stacks. I12, I14 and I16 are not relational; they are covered by integration tests and reported as pending by the SQL checker, never as passed.</p>
      </Section>

      <Section id="load" title="Recorded load tests (k6)" klass={["historical"]} source="docs/P3_RESULTS.md (artifacts/P3/batch-07/perf/run1/)">
        <p className="text-sm text-muted">Open-loop constant arrival rate, 60 s per step, k6 in a container on the same VM. Every step reached its target with 0 dropped iterations and 0 failed checks. {MACHINE}</p>
        <BarChart rows={p95} label="p95 latency per k6 step, milliseconds" unit=" ms" />
        <Table caption="k6 steps" head={["Step", "Achieved", "p50 ms", "p95 ms", "p99 ms"]} numeric={[2, 3, 4]} rows={K6_STEPS.map((s) => [s.step, s.achieved, s.p50, s.p95, s.p99])} />
        <p className="text-sm text-muted">The p95/p99 growth at 250–500/s coincides with the API&rsquo;s PostgreSQL pool (max 20) running empty, not with CPU limits. 1 000 GPS writes/s, 1 000 SSE streams and 5 000 offer reads/s were <strong>not achieved</strong>: an earlier probe at those rates hung the shared Docker engine.</p>
      </Section>

      <Section id="surge" title="Surge fairness experiment (A/B)" klass={["historical"]} source="artifacts/P4/batch-08/ab/README.md">
        <p className="text-sm text-muted">FEATURE_SURGE off → on, same seeds and fleet; one sample per arm, so differences are observations, not established effects. 0 invariant violations in every run.</p>
        <Table caption="Surge A/B results" head={["Metric", "A seed 1", "A seed 2", "B", "C saturation"]} rows={SURGE_AB.map((r) => [r.metric, r.a1, r.a2, r.b, r.c])} />
        <p className="text-sm text-muted">Consistent: work spread over about twice as many riders and less stacking on loaded riders. Consistent cost: longer pickup trips. No wait-time improvement is claimed. Under saturation the policy has nothing to choose between.</p>
      </Section>

      <Section id="planner" title="Exact planner versus VROOM" klass={["historical", "synthetic"]} source={`${VROOM_AGREEMENT.source}, artifacts/P5/batch-09/benchmark/README.md`}>
        <div className="grid gap-3 sm:grid-cols-4">
          <Stat value={`${VROOM_AGREEMENT.disagreements} of ${VROOM_AGREEMENT.problems}`} label="feasibility disagreements on random problems" />
          <Stat value={`${VROOM_AGREEMENT.equalDuration} of ${VROOM_AGREEMENT.bothFeasible}`} label="feasible problems with equal route duration" />
          <Stat value={`${VROOM_AGREEMENT.p50} / ${VROOM_AGREEMENT.p95} ms`} label="VROOM latency p50 / p95 (1 CPU)" />
          <Stat value="identical" label="per-order outcomes in the benchmark; VROOM took 9.5–34.3 s of wall time against 14–37 ms" />
        </div>
        <p className="text-sm text-muted">The exact Go planner is the default. VROOM runs only when BATCHING_ENGINE=vroom, and any failure falls back to the exact planner. Each live assignment records which engine produced its stop order (and any fallback): see the capacity scenario on the Scenarios page. Not every batched route is VROOM-generated, and this page does not say so.</p>
      </Section>

      <Section id="batching" title="Synthetic batching experiments" klass={["synthetic"]} source="artifacts/P5/batch-09/benchmark/README.md">
        <p className="text-sm text-muted">Seeded offline courier simulation driving the production ranking code; instant acceptance, straight-line travel, no traffic. Means over three seeds.</p>
        <BarChart rows={c2d} label="Mean click-to-door time by scenario and arm, minutes" unit=" min" />
        <Table caption="Batching benchmark" head={["Scenario · arm", "Click-to-door mean", "p95 (min)", "Ready→assigned mean / p95 (s)", "Late %", "km / order"]} numeric={[1, 2, 4, 5]} rows={BENCH.map((b) => [`${b.scenario} · ${b.arm}`, b.c2d, b.p95, b.wait, b.late, b.km])} />
        <p className="text-sm text-muted">Batching helps when riders have slack (dense −11 %, sparse −15 % mean) and is neutral or slightly worse when saturated. The windowed FoodMatch-like arm adds minutes of dispatch delay and conflicts with per-order durable dispatch, so it stays benchmark-only. Late rates are high in every arm because of the synthetic promise formula: compare arms, not absolute values.</p>
      </Section>

      <Section id="ml" title="ML research: LaDe ETA experiments (offline; no model adopted)" klass={["research"]} source="artifacts/ml/batch-02/BENCHMARK.md">
        <ul className="list-disc space-y-1 pl-5 text-sm text-muted">
          <li><strong>Production ETA (what the service uses):</strong> the deterministic route-plan ETA (OSRM or the built-in heuristic, plus dwell times). No ML model runs in Tomato Live.</li>
          <li><strong>Published research:</strong> the LaDe dataset (Wu et al., arXiv:2306.10675; Apache-2.0 card, research use). We use only its data; we do not reproduce or compare against the paper's reported numbers.</li>
          <li><strong>Our offline experiments:</strong> acceptance-time ETA on LaDe parcel deliveries (hours, not food minutes). Selection rules and gates were frozen before results (commit {ML2_SUMMARY.protocolCommit}).</li>
          <li><strong>Rejected experimental models:</strong> every learned model below was rejected for production; none is shown as an order fact anywhere in the app.</li>
        </ul>
        <Table caption="LaDe acceptance-time ETA, minutes (bias = prediction − actual)" head={["Model", "Status", "Jilin MAE", "Jilin p95 AE", "Jilin bias", "Yantai MAE", "Yantai p95 AE", "Yantai bias"]} numeric={[2, 3, 4, 5, 6, 7]} rows={ML2.map((m) => [m.model, m.kind === "baseline" ? "deterministic baseline" : "rejected", m.bMae, m.bP95, m.bBias, m.hMae, m.hP95, m.hBias])} />
        <p className="text-sm text-muted">
          Jilin: {ML2_SUMMARY.benchmarkRows.toLocaleString("en")} previously examined rows (exploratory). Yantai: {ML2_SUMMARY.holdoutRows.toLocaleString("en")} untouched cross-city rows, scored once.
          MAE gain of the selected model over SPEED: {ML2_SUMMARY.maeGainBenchmark} on Jilin (below the frozen 5 % gate) and {ML2_SUMMARY.maeGainHoldout} on Yantai; tail errors improve on both.
          Quantile P90 coverage: {ML2_SUMMARY.p90Coverage}. Single-task orders, the most food-like case, are the weakest subgroup, and an October shift in Jilin is not explained by the features.
          <strong> Not adopted.</strong> Parcel results do not transfer to food delivery without target-domain data.
        </p>
        <details className="text-sm text-muted">
          <summary>Earlier batch-9 experiment (reproduced exactly in ML-01)</summary>
          <Table caption="LaDe residual ETA results, batch 9" head={["Model", "MAE", "Median", "p90", "p95", "Bias"]} numeric={[1, 2, 3, 4, 5]} rows={ML.map((m) => [m.model, m.mae, m.median, m.p90, m.p95, m.bias])} />
        </details>
      </Section>

      <Section id="projection" title="What the numbers do not prove" klass={["projection"]} source="docs/P3_RESULTS.md">
        <p className="text-sm text-muted">
          50 000 orders a day averages about 0.58 orders per second. The recorded 60-second step created and paid 25 orders per second on one
          machine. That arithmetic is <strong>not</strong> evidence of 50 000 orders/day production capacity: no run lasted hours, peak-hour
          concentration and full dispatch-plus-delivery at that volume were not measured, there was one node, and the load generator shared the VM.
        </p>
      </Section>

      <Section id="independent" title="Independent test evidence" klass={["independent"]}>
        <ul className="grid gap-2 text-sm">
          {INDEPENDENT.map((i) => (
            <li key={i.source} className="grid gap-1 rounded-xl bg-surface-2 p-3">
              <span><strong>{i.who}:</strong> {i.what}</span>
              <code className="break-all text-xs text-muted">{i.source}</code>
            </li>
          ))}
        </ul>
      </Section>
    </section>
  );
}
