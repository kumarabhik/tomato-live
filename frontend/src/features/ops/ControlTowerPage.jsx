// Operations control tower (F2-07): map-first view of active orders, riders
// and (optionally) surge cells, with measured KPIs from GET /api/admin/overview.
// Every number is a server measurement over the selected window; values the
// server could not measure are shown as "—" with its notes.
import { useMemo, useState } from "react";
import { Link } from "react-router";
import { PageHeader } from "../../components/ui.jsx";
import { Freshness, Stat, Tabs, QueryState } from "../../components/data.jsx";
import { WorkspaceMap } from "../../components/WorkspaceMap.jsx";
import { useTheme } from "../../hooks/useTheme.js";
import { useNow } from "../../hooks/useNow.js";
import { fmtDuration, serverNow, secondsSince } from "../../utils/time.js";
import { formatTotal } from "../../utils/money.js";
import { OPS_STATUS_LABEL, PAYMENT_LABEL, PRESENCE, STATUS_COLOR, STATUS_TONE, shortId } from "../shared/orderStatus.js";
import { useActiveOrders, useOverview, useRiders, useSurge } from "./useOpsData.js";
import { zonePolygons } from "./surgeCells.js";
import { BarChart } from "./BarChart.jsx";
import { CohortFilter, useCohort } from "./CohortFilter.jsx";
import { OpsCopilot } from "./OpsCopilot.jsx";
import { useSession } from "../auth/session.js";

const WINDOWS = ["15m", "1h", "6h", "24h"];
const READY_WAIT_S = 120;

const pct = (v) => (v == null ? "—" : fmtDuration(v));

export function ControlTowerPage() {
  const [win, setWin] = useState("1h");
  const [cohort, setCohort] = useCohort();
  const [layers, setLayers] = useState({ orders: true, riders: true, surge: false });
  const [sel, setSel] = useState(null);
  const { resolved } = useTheme();
  const { token } = useSession((s) => s.session);
  const now = useNow(1000);

  const ov = useOverview(win, cohort);
  const orders = useActiveOrders(cohort);
  const riders = useRiders(cohort);
  const surge = useSurge();

  const ref = orders.data ? serverNow(orders.data.asOf, orders.data.receivedAt, now) : now;
  const ord = useMemo(() => orders.data?.items || [], [orders.data]);
  const rid = useMemo(() => riders.data?.items || [], [riders.data]);
  const surgeGeo = useMemo(() => zonePolygons(surge.data?.enabled ? surge.data.zones : []), [surge.data]);

  const points = [];
  if (layers.orders) ord.forEach((o) => points.push({ id: `o:${o.id}`, lat: o.status === "PICKED_UP" && o.dropoff ? o.dropoff.lat : o.pickup.lat, lng: o.status === "PICKED_UP" && o.dropoff ? o.dropoff.lng : o.pickup.lng, color: STATUS_COLOR[o.status], size: 6 }));
  if (layers.riders) rid.filter((r) => r.presence.position).forEach((r) => points.push({ id: `r:${r.rider_id}`, lat: r.presence.position.lat, lng: r.presence.position.lng, color: PRESENCE[r.presence.state]?.color || "#94a3b8", size: 8, ring: "#111827" }));
  const polygons = layers.surge ? surgeGeo.polygons : [];

  const exceptions = ord
    .map((o) => {
      const late = secondsSince(o.promised_at, ref);
      const readyWait = o.status === "READY" && !o.assignment?.active ? secondsSince(o.ready_at, ref) : null;
      const why = [];
      if (late != null && late > 0) why.push(`past promise by ${fmtDuration(late)}`);
      if (readyWait != null && readyWait > READY_WAIT_S) why.push(`ready, no rider for ${fmtDuration(readyWait)}`);
      if (o.status === "PLACED" && o.payment_status === "PAID" && secondsSince(o.paid_at, ref) > 300) why.push(`paid, not accepted for ${fmtDuration(secondsSince(o.paid_at, ref))}`);
      return { o, why, late: late || 0 };
    })
    .filter((x) => x.why.length)
    .sort((a, b) => b.late - a.late);

  const selOrder = sel?.startsWith("o:") ? ord.find((o) => `o:${o.id}` === sel) : null;
  const selRider = sel?.startsWith("r:") ? rid.find((r) => `r:${r.rider_id}` === sel) : null;
  const selZone = sel && !selOrder && !selRider ? surgeGeo.polygons.find((p) => p.id === sel)?.zone : null;

  return (
    <div className="grid gap-6">
      <PageHeader eyebrow="Operations" title="Control tower">
        <Freshness query={ov} every={10} />
      </PageHeader>
      <div className="flex flex-wrap items-end gap-4">
        <div className="grid gap-1">
          <span className="text-xs font-medium text-muted">Time window</span>
          <Tabs label="Time window" value={win} onChange={setWin} options={WINDOWS.map((w) => ({ value: w, label: w }))} />
        </div>
        <CohortFilter value={cohort} onChange={setCohort} />
      </div>

      <QueryState query={ov} rows={2}>
        {({ data: d }) => <Kpis d={d} />}
      </QueryState>

      <OpsCopilot token={token} window={win} cohort={cohort} />

      <section aria-labelledby="map-title" className="grid gap-3">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <h2 id="map-title" className="display text-xl">Live map</h2>
          <div className="flex flex-wrap gap-2" role="group" aria-label="Map layers">
            {[["orders", `Active orders (${ord.length}${orders.data?.more ? "+" : ""})`], ["riders", `Riders (${rid.filter((r) => r.presence.position).length} with position)`], ["surge", surge.data?.enabled ? `Surge cells (${surgeGeo.polygons.length})` : "Surge cells (off)"]].map(([k, l]) => (
              <button key={k} type="button" className="chip" aria-pressed={layers[k]} onClick={() => setLayers((s) => ({ ...s, [k]: !s[k] }))} disabled={k === "surge" && !surge.data?.enabled}>
                {l}
              </button>
            ))}
          </div>
        </div>
        <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_320px]">
          <WorkspaceMap
            points={points}
            polygons={polygons}
            selectedId={sel}
            onSelect={(f) => setSel(f.id)}
            theme={resolved}
            fitKey={`${cohort || "all"}-${points.length > 0}`}
            label="Operations map"
            className="h-[360px] lg:h-[480px]"
            caption="Orders sit at the kitchen until pickup, then at the drop-off. Rider dots show the last reported position."
            fallback={<span>{ord.length} active orders, {rid.length} riders. Use the tables below.</span>}
          />
          <aside className="card grid content-start gap-3 p-4 text-sm" aria-label="Selection details" aria-live="polite">
            {selOrder ? <OrderSel o={selOrder} refMs={ref} /> : selRider ? <RiderSel r={selRider} /> : selZone ? <ZoneSel z={selZone} /> : <p className="text-muted">Select an order, rider or surge cell on the map to see its details here.</p>}
            <Legend />
          </aside>
        </div>
        {orders.data?.more && <p className="text-xs text-muted">The map shows the oldest 300 active orders; more exist. Narrow it with a cohort.</p>}
      </section>

      <section aria-labelledby="exc-title" className="grid gap-3">
        <h2 id="exc-title" className="display text-xl">Exceptions</h2>
        <p className="-mt-2 text-xs text-muted">Active orders past their promised time, ready with no rider for over {READY_WAIT_S / 60} min, or paid but not accepted for over 5 min. Thresholds are display choices; the times are the server's.</p>
        {exceptions.length === 0 ? (
          <p className="text-sm text-muted">No exceptions among the loaded active orders.</p>
        ) : (
          <div className="card overflow-x-auto">
            <table className="w-full min-w-[560px] text-left text-sm">
              <thead className="text-xs text-muted"><tr className="border-b border-line"><th scope="col" className="px-4 py-2 font-medium">Order</th><th scope="col" className="px-4 py-2 font-medium">Status</th><th scope="col" className="px-4 py-2 font-medium">Kitchen</th><th scope="col" className="px-4 py-2 font-medium">Why</th></tr></thead>
              <tbody>
                {exceptions.slice(0, 25).map(({ o, why }) => (
                  <tr key={o.id} className="border-b border-line last:border-0">
                    <td className="px-4 py-2"><Link className="font-mono text-xs underline underline-offset-2" to={`/ops/orders/${o.id}`}>#{shortId(o.id)}</Link></td>
                    <td className="px-4 py-2"><span className={`pill ${STATUS_TONE[o.status]}`}>{OPS_STATUS_LABEL[o.status]}</span></td>
                    <td className="px-4 py-2">{o.restaurant_name}</td>
                    <td className="px-4 py-2 text-muted">{why.join("; ")}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      {ov.data && <Details d={ov.data.data} />}
    </div>
  );
}

function Kpis({ d }) {
  const o = d.orders;
  const r = d.riders;
  return (
    <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6" data-testid="ops-kpis">
      <Stat label="Paid, awaiting acceptance" value={o.awaiting_acceptance} hint={o.oldest_awaiting_acceptance_seconds != null ? `oldest ${fmtDuration(o.oldest_awaiting_acceptance_seconds)}` : null} />
      <Stat label="Ready, no rider" value={o.ready_unassigned} hint={`${o.ready_with_pending_offer} with an offer out`} />
      <Stat label="Active past promise" value={o.active_past_promise} tone={o.active_past_promise ? "text-tomato-strong" : ""} />
      <Stat label={`Ready → assigned p95 (${d.window})`} value={pct(d.dispatch.ready_to_assignment_p95_seconds)} hint={`p50 ${pct(d.dispatch.ready_to_assignment_p50_seconds)} · ${d.dispatch.assignments_in_window} assignments`} />
      <Stat label="Riders online / dispatchable" value={r.presence_measured ? `${r.presence?.ONLINE ?? 0} / ${r.dispatchable}` : "—"} hint={r.presence_measured ? `${r.total} riders${r.presence_truncated ? " (presence sampled)" : ""}` : "presence not measured"} />
      <Stat label="Slots in use" value={`${r.slots_assigned + r.slots_reserved} / ${r.slots_total}`} hint={`${r.slots_reserved} held for offers`} />
      <Stat label={`Delivered (${d.window})`} value={o.delivered_in_window} hint={`${o.delivered_late_in_window} late`} />
      <Stat label={`Cancelled (${d.window})`} value={o.cancelled_in_window} />
      <Stat label="Unpaid, placed" value={o.unpaid_placed} />
      <Stat label="Jobs due now" value={d.jobs.due_now} hint={d.jobs.oldest_due_lag_seconds != null ? `oldest lag ${fmtDuration(d.jobs.oldest_due_lag_seconds)}` : "no lag"} />
      <Stat label="Jobs retrying / dead" value={`${d.jobs.retrying} / ${d.jobs.dead_total}`} tone={d.jobs.dead_total ? "text-tomato-strong" : ""} />
      <Stat label={`Offline revokes (${d.window})`} value={d.dispatch.offline_revokes_in_window} />
    </div>
  );
}

function Details({ d }) {
  const offers = Object.entries(d.dispatch.offers_created_in_window_by_state || {}).map(([k, v]) => ({ label: k.toLowerCase(), value: v }));
  const workload = (d.riders.workload || []).map((b) => ({ label: `${b.live_claims} live claim${b.live_claims === 1 ? "" : "s"}`, value: b.riders }));
  const delay = d.delay;
  return (
    <div className="grid gap-6 lg:grid-cols-2">
      <section className="card grid content-start gap-3 p-5" aria-labelledby="wl-title">
        <h2 id="wl-title" className="font-semibold">Rider workload</h2>
        <BarChart label="Riders by number of live claims" rows={workload} empty="No riders." />
      </section>
      <section className="card grid content-start gap-3 p-5" aria-labelledby="of-title">
        <h2 id="of-title" className="font-semibold">Offers created in the last {d.window}, by current state</h2>
        <BarChart label="Offers by state" rows={offers} empty="No offers in this window." />
      </section>
      <section className="card grid content-start gap-3 p-5" aria-labelledby="dl-title">
        <h2 id="dl-title" className="font-semibold">Why active orders are late</h2>
        {!delay ? (
          <p className="text-sm text-muted">The delay classifier is not available on this server.</p>
        ) : delay.counts.length === 0 ? (
          <p className="text-sm text-muted">No delay reasons among {delay.orders_classified} classified active orders.</p>
        ) : (
          <BarChart label="Active orders by delay reason" rows={delay.counts.map((c) => ({ label: `${c.reason.toLowerCase().replace(/_/g, " ")} (${c.assessment.toLowerCase()})`, value: c.orders }))} />
        )}
        {delay?.truncated && <p className="text-xs text-muted">Only the first {delay.limit} active orders were classified.</p>}
      </section>
      <section className="card grid content-start gap-3 p-5 text-sm" aria-labelledby="rc-title">
        <h2 id="rc-title" className="font-semibold">Recovery and server notes</h2>
        <p>Reconnect wakes in window: <span className="font-semibold tabular-nums">{d.recovery.reconnect_wakes_in_window}</span></p>
        <ul className="grid gap-1 text-xs text-muted">
          {(d.notes || []).map((n) => <li key={n}>• {n}</li>)}
        </ul>
      </section>
    </div>
  );
}

function OrderSel({ o, refMs }) {
  const pay = PAYMENT_LABEL[o.payment_status] || { label: o.payment_status, tone: "pill-neutral" };
  return (
    <div className="grid gap-2">
      <p className="font-semibold">Order #{shortId(o.id)}</p>
      <div className="flex flex-wrap gap-1"><span className={`pill ${STATUS_TONE[o.status]}`}>{OPS_STATUS_LABEL[o.status]}</span><span className={`pill ${pay.tone}`}>{pay.label}</span></div>
      <p>{o.restaurant_name} · {formatTotal(o.total)}</p>
      <p className="text-muted">Age {fmtDuration(secondsSince(o.created_at, refMs))}</p>
      {o.assignment && <p className="text-muted">Rider {shortId(o.assignment.rider_id)}</p>}
      <Link className="btn btn-dark btn-sm w-fit" to={`/ops/orders/${o.id}`}>Open order</Link>
    </div>
  );
}

function RiderSel({ r }) {
  const p = PRESENCE[r.presence.state] || { label: r.presence.state, tone: "pill-neutral" };
  return (
    <div className="grid gap-2">
      <p className="font-semibold">Rider {shortId(r.rider_id)}</p>
      <span className={`pill w-fit ${p.tone}`}>{p.label}</span>
      <p>{r.free_slots} of {r.capacity} slots free · {r.active_stops} stops</p>
      <p className="text-muted">{r.presence.heartbeat_age_seconds != null ? `Last ping ${fmtDuration(r.presence.heartbeat_age_seconds)} ago` : "No ping"}{r.presence.seed_only ? " (seed position)" : ""}</p>
      <Link className="btn btn-dark btn-sm w-fit" to={`/ops/riders?rider=${r.rider_id}`}>Open in riders</Link>
    </div>
  );
}

export function ZoneSel({ z }) {
  return (
    <div className="grid gap-1">
      <p className="font-semibold">Surge cell</p>
      <p className="break-all font-mono text-xs">{z.cell}</p>
      <p>Demand {z.demand} · free slots {z.free_slots}</p>
      <p>Ratio {z.ratio.toFixed(2)} (smoothed {z.smoothed_ratio.toFixed(2)}) · level {z.level}</p>
      {z.zero_supply && <p className="text-tomato-strong">No free rider slots in this cell.</p>}
    </div>
  );
}

function Legend() {
  return (
    <div className="grid gap-1 border-t border-line pt-3 text-xs text-muted" aria-label="Map legend">
      {["PLACED", "ACCEPTED", "READY", "PICKED_UP"].map((s) => (
        <span key={s}><span className="mr-1.5 inline-block size-2.5 rounded-full" style={{ background: STATUS_COLOR[s] }} aria-hidden="true" />Order {OPS_STATUS_LABEL[s].toLowerCase()}</span>
      ))}
      {["ONLINE", "OFFLINE", "UNKNOWN"].map((s) => (
        <span key={s}><span className="mr-1.5 inline-block size-3 rounded-full border-2 border-ink" style={{ background: PRESENCE[s].color }} aria-hidden="true" />Rider {PRESENCE[s].label.toLowerCase()}</span>
      ))}
    </div>
  );
}
