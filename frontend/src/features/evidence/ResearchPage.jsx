// Research and open-source section (F3-06). Separates software that runs in
// or with Tomato Live (imported library, unmodified engine, tool) from ideas
// adapted in our own code and from references that only informed design.
// Source of record: docs/OSS_INTEGRATION_MATRIX.md, docs/RESEARCH_REFERENCES.md,
// THIRD_PARTY_NOTICES.md and frontend/package.json.
import { Link } from "react-router";
import { PageHeader } from "../../components/ui.jsx";
import { ShowcaseNav } from "../showcase/ShowcaseNav.jsx";
import { Klass } from "./EvidencePage.jsx";

const KIND = {
  import: { label: "Imported library", tone: "pill-basil" },
  engine: { label: "Unmodified engine", tone: "pill-sky" },
  service: { label: "Hosted API (optional)", tone: "pill-sky" },
  tool: { label: "Tool (not shipped)", tone: "pill-neutral" },
  adapted: { label: "Idea adapted in our code", tone: "pill-saffron" },
  reference: { label: "Design reference only", tone: "pill-neutral" },
  benchmark: { label: "Benchmark / research only", tone: "pill-tomato" },
};

const BACKEND = [
  { name: "OSRM v6.0.0", license: "BSD-2-Clause", kind: "engine", use: "Optional road ETA and route geometry (ROUTING_PROVIDER=osrm). Verified on a synthetic 21×21 grid, not real roads. Out-of-coverage points fall back to the heuristic ETA.", flag: "ROUTING_PROVIDER=osrm" },
  { name: "VROOM v1.15.0 (vroom-express)", license: "BSD-2-Clause", kind: "engine", use: "Optional stop-sequence solver for batching. The exact Go planner is the default; any VROOM failure falls back to it and the fallback is recorded.", flag: "FEATURE_BATCHING + BATCHING_ENGINE=vroom" },
  { name: "go-redis/redis_rate v10.0.1", license: "BSD-2-Clause", kind: "import", use: "GCRA rate limiting per actor and per IP, imported unmodified, with a local golang.org/x/time/rate fallback when Redis is slow.", flag: "FEATURE_RATE_LIMIT" },
  { name: "uber/h3-go v4.6.0", license: "Apache-2.0", kind: "import", use: "H3 cells for surge demand/supply zones only (pure Go). Candidate search is still the Redis GEO radius ordered by distance.", flag: "FEATURE_SURGE_HEATMAP / FEATURE_SURGE" },
  { name: "OpenTelemetry Go v1.34.0", license: "Apache-2.0", kind: "import", use: "Traces with a custom middleware recording only method, route template and status (otelhttp rejected: it records raw paths and IPs).", flag: "OTEL_EXPORTER_OTLP_ENDPOINT" },
  { name: "Prometheus client_golang v1.20.5", license: "Apache-2.0", kind: "import", use: "Metrics on a private port only; the admin page reads 13 fixed, allowlisted queries through the API.", flag: "always (private)" },
  { name: "k6 0.55.0", license: "AGPL-3.0", kind: "tool", use: "Load generator run as an unmodified container; the scripts are ours. Never redistributed.", flag: "evidence only" },
  { name: "GroqCloud API (no SDK)", license: "Hosted service", kind: "service", use: "Optional support model for intent and tool choice over Groq's OpenAI-compatible chat completions, called with Go's net/http (no new dependency): fixed host, redirects refused, one 8 s budget, no retries, the API key only on the API process. Answers still come from server templates over tool evidence. Default model openai/gpt-oss-120b; a small live demonstration on synthetic orders is recorded (not a reliability claim).", flag: "SUPPORT_PROVIDER=groq" },
  { name: "anthropic-sdk-go v2.26.0", license: "Apache-2.0", kind: "import", use: "Optional support model for intent and tool choice; answers come from server templates over tool evidence. Tested only against fake Messages endpoints: no API key was ever configured.", flag: "SUPPORT_PROVIDER=anthropic" },
];

const FRONTEND = [
  ["React 19, React Router 8", "MIT", "UI and routing"],
  ["TanStack Query 5", "MIT", "Server-state cache and polling"],
  ["Zustand 5", "MIT", "Session and basket stores"],
  ["MapLibre GL 6", "BSD-3-Clause", "Vector maps (OpenFreeMap tiles)"],
  ["h3-js 4.5", "Apache-2.0", "Drawing H3 cell outlines on the surge map"],
  ["Radix Dialog", "MIT", "Accessible dialogs and sheets"],
  ["sonner 2", "MIT", "Toasts"],
  ["lucide-react", "ISC", "Icons"],
  ["Fontsource Inter and Fraunces", "OFL-1.1", "Self-hosted fonts"],
  ["Tailwind CSS 4, Vite, Vitest, Playwright", "MIT / Apache-2.0", "Build and tests (not shipped)"],
];

const RESEARCH = [
  {
    name: "FoodMatch (Joshi et al., VLDB 2021)", kind: "benchmark",
    text: "Accumulation-window batching with matching. The repository has no license, so no code or data was used. Our own 30-second windowed greedy variant is arm D of the offline benchmark: it gave the lowest km per order but added minutes of dispatch delay and conflicts with per-order durable dispatch and exclusive 30 s offers, so it is not integrated. FoodMatch's published results are its own Swiggy/GrubHub experiments, not Tomato Live measurements.",
  },
  {
    name: "Grubhub MDRP (Reyes et al.)", kind: "reference",
    text: "The Meal Delivery Routing Problem framing informed the benchmark's scenarios. The mdrplib instances and evaluator have no license grant, so they were neither run nor redistributed.",
  },
  {
    name: "Traccar", kind: "adapted",
    text: "Apache-2.0 GPS server. Its position filters and the idea that a silent device is UNKNOWN, not offline, informed our heartbeat versus good-fix split and ping validation. Ideas only; no Traccar code is used.",
  },
  {
    name: "Fleetbase / Fleet-Ops", kind: "reference",
    text: "AGPL-3.0. The concept of an optional solver engine with automatic fallback, and the engine recorded with the result, shaped our batching policy. No code was copied.",
  },
  {
    name: "Cainiao LaDe dataset", kind: "benchmark",
    text: "Apache-2.0 dataset card (research use). Our offline acceptance-time ETA experiments (scikit-learn, then LightGBM direct, residual and P50/P90 quantile models with a protocol frozen before results) were evaluated on Jilin and on an untouched Yantai holdout. No model met every frozen gate, so none was adopted; the service keeps its deterministic ETA. No data or model weights are redistributed. The LaDe code repository has no license and was not used.",
  },
];

function Kind({ k }) {
  const c = KIND[k];
  return <span className={`pill ${c.tone}`}>{c.label}</span>;
}

export function ResearchPage() {
  return (
    <section className="grid gap-6">
      <PageHeader eyebrow="Showcase · research & open source" title="What we reused, adapted or only read" />
      <ShowcaseNav />
      <p className="max-w-3xl text-muted">
        Upstream code was cloned at a pinned commit and its license file and source were read before any decision; a README was never treated as
        evidence of reuse. Every optional integration is off in the evaluator profile.
      </p>
      <div className="flex flex-wrap gap-2" aria-label="Kinds of reuse">
        {Object.keys(KIND).map((k) => <Kind key={k} k={k} />)}
      </div>

      <section className="card grid gap-4 p-5 sm:p-6" aria-labelledby="be-title">
        <h2 id="be-title" className="display text-xl">Backend software in use</h2>
        <ul className="grid gap-3 md:grid-cols-2">
          {BACKEND.map((b) => (
            <li key={b.name} className="grid content-start gap-2 rounded-xl bg-surface-2 p-4">
              <div className="flex flex-wrap items-center gap-2">
                <h3 className="mr-auto font-semibold">{b.name}</h3>
                <Kind k={b.kind} />
              </div>
              <p className="text-sm text-muted">{b.use}</p>
              <p className="text-xs text-muted">License {b.license} · switch: <code>{b.flag}</code></p>
            </li>
          ))}
        </ul>
        <p className="text-xs text-muted">Source: docs/OSS_INTEGRATION_MATRIX.md, THIRD_PARTY_NOTICES.md</p>
      </section>

      <section className="card grid gap-4 p-5 sm:p-6" aria-labelledby="fe-title">
        <h2 id="fe-title" className="display text-xl">Web app libraries</h2>
        <div className="overflow-x-auto">
          <table className="w-full min-w-[480px] text-left text-sm">
            <caption className="sr-only">Frontend open-source libraries</caption>
            <thead className="text-xs text-muted"><tr><th scope="col" className="border-b border-line py-2 pr-3 font-medium">Library</th><th scope="col" className="border-b border-line py-2 pr-3 font-medium">License</th><th scope="col" className="border-b border-line py-2 font-medium">Used for</th></tr></thead>
            <tbody>
              {FRONTEND.map(([n, l, u]) => (
                <tr key={n} className="border-b border-line last:border-0"><th scope="row" className="py-2 pr-3 font-medium text-ink">{n}</th><td className="py-2 pr-3">{l}</td><td className="py-2">{u}</td></tr>
              ))}
            </tbody>
          </table>
        </div>
        <p className="text-xs text-muted">Source: frontend/package.json; licenses checked by <code>npm run licenses</code>. Photos: Unsplash License (public/photos/CREDITS.md).</p>
      </section>

      <section className="card grid gap-4 p-5 sm:p-6" aria-labelledby="rs-title">
        <div className="flex flex-wrap items-center gap-2">
          <h2 id="rs-title" className="display mr-auto text-xl">Research references</h2>
          <Klass k="research" />
        </div>
        <ul className="grid gap-3">
          {RESEARCH.map((r) => (
            <li key={r.name} className="grid gap-2 rounded-xl bg-surface-2 p-4">
              <div className="flex flex-wrap items-center gap-2"><h3 className="mr-auto font-semibold">{r.name}</h3><Kind k={r.kind} /></div>
              <p className="text-sm text-muted">{r.text}</p>
            </li>
          ))}
        </ul>
        <p className="text-sm text-muted">
          Results for the benchmark and the LaDe experiment are on <Link className="underline underline-offset-2" to="/showcase/engineering#batching">Engineering evidence</Link>.
          No model runs in the service; the ML results there are offline experiments that were not adopted.
        </p>
        <p className="text-xs text-muted">Source: docs/RESEARCH_REFERENCES.md, artifacts/P5/batch-09/benchmark/README.md, artifacts/P5/batch-09/ml/README.md, artifacts/ml/batch-02/BENCHMARK.md</p>
      </section>
    </section>
  );
}
