// Surge heatmap and batching (F2-08). Reads GET /api/admin/surge (H3 zone
// aggregation of waiting demand vs free rider slots) and the batching section
// of GET /api/admin/overview. Surge here only informs dispatch; it never
// changes prices, and nothing on this page can toggle a feature: flags are
// server start-up configuration.
import { useMemo, useState } from "react";
import { PageHeader } from "../../components/ui.jsx";
import { Empty, Freshness, QueryState, Stat } from "../../components/data.jsx";
import { WorkspaceMap } from "../../components/WorkspaceMap.jsx";
import { useTheme } from "../../hooks/useTheme.js";
import { fmtDuration } from "../../utils/time.js";
import { useOverview, useSurge } from "./useOpsData.js";
import { LEVEL_COLOR, LEVEL_LABEL, zonePolygons } from "./surgeCells.js";
import { ZoneSel } from "./ControlTowerPage.jsx";
import { BarChart } from "./BarChart.jsx";

export function SurgePage() {
  const surge = useSurge();
  const ov = useOverview("1h", null, 15000);
  return (
    <div className="grid gap-8">
      <PageHeader eyebrow="Operations" title="Surge & batching">
        <Freshness query={surge} every={5} />
      </PageHeader>
      <QueryState query={surge} rows={3}>{(d) => <Surge d={d} />}</QueryState>
      <QueryState query={ov} rows={2}>{({ data }) => <Batching d={data} />}</QueryState>
    </div>
  );
}

function Surge({ d }) {
  const { resolved } = useTheme();
  const [sel, setSel] = useState(null);
  const geo = useMemo(() => zonePolygons(d.zones), [d.zones]);
  const zone = geo.polygons.find((p) => p.id === sel)?.zone;
  if (!d.enabled) {
    return (
      <section className="card grid gap-2 p-5" data-testid="surge-disabled">
        <h2 className="font-semibold">Surge heatmap is off on this server</h2>
        <p className="text-sm text-muted">The server was started with FEATURE_SURGE_HEATMAP off, so no zones are aggregated. It's a start-up setting; this page can't turn it on. Assignment policy: {d.assignment_policy}.</p>
      </section>
    );
  }
  const sorted = [...d.zones].sort((a, b) => b.smoothed_ratio - a.smoothed_ratio);
  return (
    <section className="grid gap-4" aria-labelledby="surge-title" data-testid="surge-enabled">
      <h2 id="surge-title" className="display text-xl">Demand vs supply by H3 cell</h2>
      <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
        <Stat label="Snapshot age" value={d.age_seconds != null ? fmtDuration(d.age_seconds) : "—"} hint={d.fresh ? "fresh" : "stale: aggregation may have stopped"} tone={d.fresh ? "" : "text-tomato-strong"} />
        <Stat label="Waiting orders counted" value={d.demand_orders_counted} />
        <Stat label="Free slots counted" value={d.free_slots_counted} />
        <Stat label="Cells" value={d.zones.length} hint={`H3 resolution ${d.resolution}`} />
      </div>
      <p className="text-sm text-muted">
        Assignment policy: <span className="font-medium text-ink">{d.assignment_policy === "surge" ? "surge-aware dispatch" : "nearest rider (surge display only)"}</span>. Surge never changes what customers pay.
        {d.truncated && " The snapshot hit its size limits, so some demand or supply was not counted."}
      </p>
      <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_300px]">
        <WorkspaceMap
          polygons={geo.polygons}
          selectedId={sel}
          onSelect={(f) => setSel(f.id)}
          theme={resolved}
          fitKey={`${geo.polygons.length > 0}`}
          label="Surge cells map"
          className="h-[360px] lg:h-[440px]"
          caption="Cell shade = surge level (darker is higher). Bolder fill = no free rider slots."
          fallback={<span>{d.zones.length} cells; see the table.</span>}
        />
        <aside className="card grid content-start gap-3 p-4 text-sm" aria-live="polite">
          {zone ? <ZoneSel z={zone} /> : <p className="text-muted">Select a cell to see its counts.</p>}
          <div className="grid gap-1 border-t border-line pt-3 text-xs text-muted" aria-label="Legend">
            {LEVEL_LABEL.map((l, i) => <span key={l}><span className="mr-1.5 inline-block size-3 rounded-sm" style={{ background: LEVEL_COLOR[i] }} aria-hidden="true" />{l}</span>)}
          </div>
        </aside>
      </div>
      {geo.invalid > 0 && <p className="text-xs text-tomato-strong">{geo.invalid} cell id(s) could not be drawn.</p>}
      {sorted.length === 0 ? (
        <Empty>No waiting demand or free supply in any cell right now.</Empty>
      ) : (
        <div className="card overflow-x-auto">
          <table className="w-full min-w-[600px] text-left text-sm" data-testid="surge-zones">
            <thead className="text-xs text-muted"><tr className="border-b border-line">{["Cell", "Scope", "Demand", "Free slots", "Ratio", "Smoothed", "Level"].map((h) => <th key={h} scope="col" className="px-4 py-2 font-medium">{h}</th>)}</tr></thead>
            <tbody>
              {sorted.slice(0, 50).map((z) => (
                <tr key={`${z.scope}:${z.cell}`} className={`border-b border-line last:border-0 ${sel === `${z.scope}:${z.cell}` ? "bg-surface-2" : ""}`}>
                  <td className="px-4 py-2"><button type="button" className="font-mono text-xs underline underline-offset-2" onClick={() => setSel(`${z.scope}:${z.cell}`)}>{z.cell}</button></td>
                  <td className="px-4 py-2 text-xs text-muted">{z.scope === "global" ? "global" : `cohort ${z.scope.slice(0, 8)}`}</td>
                  <td className="px-4 py-2 tabular-nums">{z.demand}</td>
                  <td className="px-4 py-2 tabular-nums">{z.free_slots}{z.zero_supply ? " (none)" : ""}</td>
                  <td className="px-4 py-2 tabular-nums">{z.ratio.toFixed(2)}</td>
                  <td className="px-4 py-2 tabular-nums">{z.smoothed_ratio.toFixed(2)}</td>
                  <td className="px-4 py-2 tabular-nums">{z.level}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <details className="card p-4 text-sm">
        <summary className="cursor-pointer font-medium">Aggregation details</summary>
        <dl className="mt-3 grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-xs">
          {Object.entries(d.skipped || {}).map(([k, v]) => <div key={k} className="contents"><dt className="text-muted">Skipped: {k.replace(/_/g, " ")}</dt><dd className="tabular-nums">{v}</dd></div>)}
          <dt className="text-muted">Limits</dt><dd>demand {d.limits.demand_limit}{d.limits.demand_capped ? " (capped)" : ""}, supply {d.limits.supply_limit}{d.limits.supply_capped ? " (capped)" : ""}</dd>
          <dt className="text-muted">As of</dt><dd>{d.as_of || "—"}</dd>
        </dl>
      </details>
    </section>
  );
}

function Batching({ d }) {
  const f = d.features || {};
  const b = d.batching;
  const rows = (b.proposals_in_window || []).map((p) => ({ label: `${p.engine} · ${p.outcome.toLowerCase().replace(/_/g, " ")}`, value: p.count }));
  return (
    <section className="grid gap-4" aria-labelledby="batch-title" data-testid="batching">
      <h2 id="batch-title" className="display text-xl">Route-aware batching</h2>
      <div className="card grid gap-2 p-5 text-sm">
        <p className="font-medium">Server configuration (read-only, set at start-up)</p>
        <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-1">
          {Object.entries(f).map(([k, v]) => <div key={k} className="contents"><dt className="text-muted">{k}</dt><dd className="font-mono text-xs">{String(v)}</dd></div>)}
        </dl>
      </div>
      {!f.feature_batching ? (
        <p className="text-sm text-muted">Batching is off: each rider's stops follow the baseline first-in, first-out order.</p>
      ) : (
        <div className="grid gap-4 lg:grid-cols-2">
          <div className="card grid content-start gap-3 p-5">
            <h3 className="font-semibold">Route proposals in the last {d.window}</h3>
            <BarChart label="Route proposals by engine and outcome" rows={rows} empty="No proposals in this window." />
          </div>
          <div className="grid grid-cols-2 content-start gap-3">
            <Stat label="Engine fell back to exact planner" value={b.engine_fallbacks_in_window} />
            <Stat label="Travel times from OSRM" value={b.matrix_osrm_in_window} />
            <Stat label="Travel times from heuristic" value={b.matrix_heuristic_in_window} />
          </div>
        </div>
      )}
    </section>
  );
}
