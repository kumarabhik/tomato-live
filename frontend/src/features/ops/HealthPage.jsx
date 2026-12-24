// System health (F2-10). Reads GET /api/admin/metrics only: an allowlisted,
// sanitized summary of this API process plus fixed Prometheus queries run by
// the server. The browser never talks to Prometheus or the metrics listener.
// Historical benchmark results live in the evidence artifacts, not here.
import { PageHeader } from "../../components/ui.jsx";
import { Freshness, QueryState, Stat } from "../../components/data.jsx";
import { fmtDuration } from "../../utils/time.js";
import { useMetrics } from "./useOpsData.js";
import { BarChart } from "./BarChart.jsx";

// What each fixed server-side query measures, and how to show its value.
const PROM = {
  dispatch_attempts_rate_5m: { label: "Dispatch attempts", fmt: (v) => `${v.toFixed(2)}/s`, hint: "5 min rate, by result" },
  ready_to_assignment_p95_15m: { label: "Ready → assigned p95", fmt: fmtDuration, hint: "15 min" },
  queue_lag_p95_5m: { label: "Job queue lag p95", fmt: fmtDuration, hint: "5 min, by job type" },
  worker_results_1h: { label: "Worker job results", fmt: (v) => Math.round(v), hint: "last hour, by type and result" },
  db_failures_1h: { label: "Database failures", fmt: (v) => Math.round(v), hint: "last hour" },
  sse_connections: { label: "Open live-tracking streams", fmt: (v) => Math.round(v), hint: "now" },
  rate_limit_1h: { label: "Rate-limit decisions", fmt: (v) => Math.round(v), hint: "last hour, by category and result" },
  planner_p95_15m: { label: "Route planner p95", fmt: (v) => `${Math.round(v * 1000)} ms`, hint: "15 min, by engine" },
  planner_results_1h: { label: "Route planner results", fmt: (v) => Math.round(v), hint: "last hour, includes fallbacks" },
  offer_outcomes_1h: { label: "Offer outcomes", fmt: (v) => Math.round(v), hint: "last hour" },
  presence_removed_1h: { label: "Riders aged out of presence", fmt: (v) => Math.round(v), hint: "last hour" },
  delay_orders: { label: "Orders by delay reason", fmt: (v) => Math.round(v), hint: "now" },
  scrape_up: { label: "Scrape targets up", fmt: (v) => (v >= 1 ? "up" : "down"), hint: "per process" },
};

const labelText = (labels) => Object.entries(labels || {}).map(([k, v]) => `${k}=${v}`).join(", ") || "total";
const lc = (rows) => (rows || []).map((r) => ({ label: labelText(r.labels), value: r.value }));

export function HealthPage() {
  const q = useMetrics();
  return (
    <div className="grid grid-cols-1 gap-8">
      <PageHeader eyebrow="Operations" title="System health">
        <Freshness query={q} every={15} />
      </PageHeader>
      <QueryState query={q} rows={4}>
        {(d) => (
          <>
            <Prometheus p={d.prometheus} />
            <Process p={d.process} />
            <ul className="grid gap-1 text-xs text-muted">
              {(d.notes || []).map((n) => <li key={n}>• {n}</li>)}
              <li>• Load-test and benchmark results are recorded runs kept in the evidence artifacts. They are never mixed into these live values.</li>
            </ul>
          </>
        )}
      </QueryState>
    </div>
  );
}

function Prometheus({ p }) {
  if (!p?.configured) {
    return (
      <section className="card grid gap-2 p-5" data-testid="prom-off">
        <h2 className="font-semibold">Cluster-wide metrics aren't configured</h2>
        <p className="text-sm text-muted">This server has no private Prometheus (PROMETHEUS_URL unset), so worker, queue and planner metrics can't be shown. Process values below are still live.</p>
      </section>
    );
  }
  if (!p.reachable) {
    return (
      <section className="card grid gap-2 p-5" role="alert">
        <h2 className="font-semibold">Prometheus didn't answer</h2>
        <p className="text-sm text-muted">The server could not query its private Prometheus ({p.error || "error"}). Nothing is shown in place of the missing values.</p>
      </section>
    );
  }
  const groups = {};
  for (const s of p.series) (groups[s.query] ||= []).push(s);
  return (
    <section className="grid min-w-0 grid-cols-1 gap-4" aria-labelledby="prom-title" data-testid="prom-on">
      <h2 id="prom-title" className="display text-xl">API and worker (Prometheus)</h2>
      <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
        {Object.entries(PROM).map(([id, meta]) => {
          const rows = groups[id] || [];
          const withValue = rows.filter((r) => r.value != null);
          if (rows.length <= 1 && Object.keys(rows[0]?.labels || {}).length === 0) {
            return <Stat key={id} label={meta.label} value={withValue[0] ? meta.fmt(withValue[0].value) : "no data"} hint={meta.hint} />;
          }
          return (
            <div key={id} className="card grid grid-cols-1 content-start gap-2 p-4">
              <p className="text-xs font-medium text-muted">{meta.label} <span className="font-normal">({meta.hint})</span></p>
              <ul className="grid grid-cols-1 gap-1 text-sm">
                {rows.slice(0, 12).map((r, i) => (
                  <li key={i} className="flex justify-between gap-3"><span className="min-w-0 truncate text-muted" title={labelText(r.labels)}>{labelText(r.labels)}</span><span className="tabular-nums font-medium">{r.value == null ? "no data" : meta.fmt(r.value)}</span></li>
                ))}
              </ul>
            </div>
          );
        })}
      </div>
    </section>
  );
}

function Process({ p }) {
  return (
    <section className="grid min-w-0 grid-cols-1 gap-4" aria-labelledby="proc-title" data-testid="process-metrics">
      <h2 id="proc-title" className="display text-xl">This API process</h2>
      <p className="-mt-2 text-xs text-muted">Totals since this process started; they reset on restart and exclude the worker.</p>
      <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
        <Stat label="Open live-tracking streams" value={p.sse_connections ?? "—"} />
        {Object.entries(p.http_requests_by_status_class || {}).sort().map(([k, v]) => <Stat key={k} label={`HTTP ${k} responses`} value={v} />)}
      </div>
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        {[
          ["Rate-limit decisions", p.rate_limit_decisions],
          ["Offer outcomes", p.offer_outcomes],
          ["Location pings", p.gps_ingestions],
          ["Support answers", p.support_answers],
          ["Support fallbacks", p.support_fallbacks],
          ["Live-tracking streams refused", p.track_streams_rejected],
          ["Payment webhooks", p.payment_webhooks],
        ].map(([t, rows]) => (
          <div key={t} className="card grid grid-cols-1 content-start gap-2 p-4">
            <h3 className="text-sm font-semibold">{t}</h3>
            <BarChart label={t} rows={lc(rows)} empty="None since start." />
          </div>
        ))}
      </div>
    </section>
  );
}
