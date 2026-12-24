// Operations rider table (GET /api/admin/riders) with a route panel for the
// selected rider (GET /api/riders/{id}/route, admin-readable). Presence comes
// from the server's Redis clock; UNKNOWN is never shown as offline.
import { useMemo, useState } from "react";
import { useSearchParams } from "react-router";
import { useQuery } from "@tanstack/react-query";
import { riderRoute } from "../../services/api.js";
import { useSession } from "../auth/session.js";
import { ErrorNote, PageHeader } from "../../components/ui.jsx";
import { Empty, Freshness, Loading, Tabs } from "../../components/data.jsx";
import { WorkspaceMap } from "../../components/WorkspaceMap.jsx";
import { useTheme } from "../../hooks/useTheme.js";
import { fmtDuration } from "../../utils/time.js";
import { fmtDistance } from "../../utils/geo.js";
import { NOT_DISPATCHABLE, PRESENCE, shortId } from "../shared/orderStatus.js";
import { CohortFilter, useCohort } from "./CohortFilter.jsx";
import { useRiders } from "./useOpsData.js";

const FILTERS = [
  { value: "all", label: "All" },
  { value: "ONLINE", label: "Online" },
  { value: "busy", label: "Carrying orders" },
  { value: "free", label: "Has free slots" },
  { value: "UNKNOWN", label: "Unknown" },
  { value: "OFFLINE", label: "Offline" },
];

export function OpsRidersPage() {
  const [cohort, setCohort] = useCohort();
  const [params, setParams] = useSearchParams();
  const [filter, setFilter] = useState("all");
  const q = useRiders(cohort);
  const selected = params.get("rider");
  const riders = useMemo(() => q.data?.items || [], [q.data]);
  const shown = riders.filter((r) =>
    filter === "all" ? true : filter === "busy" ? r.assigned_slots + r.reserved_slots > 0 : filter === "free" ? r.free_slots > 0 : r.presence.state === filter,
  );
  const sel = riders.find((r) => r.rider_id === selected);
  const select = (id) => {
    const next = new URLSearchParams(params);
    if (id) next.set("rider", id);
    else next.delete("rider");
    setParams(next, { replace: true });
  };

  return (
    <div className="grid gap-6">
      <PageHeader eyebrow="Operations" title="Riders">
        <Freshness query={q} every={5} />
      </PageHeader>
      <div className="flex flex-wrap items-end gap-4">
        <Tabs label="Rider filter" value={filter} onChange={setFilter} options={FILTERS} />
        <CohortFilter value={cohort} onChange={setCohort} />
      </div>
      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_420px] xl:items-start">
        <div className="grid gap-2">
          {q.isPending ? (
            <Loading rows={4} />
          ) : q.isError && !q.data ? (
            <ErrorNote error={q.error} />
          ) : shown.length === 0 ? (
            <Empty>No riders match.</Empty>
          ) : (
            <div className="card overflow-x-auto">
              <table className="w-full min-w-[640px] text-left text-sm" data-testid="ops-riders">
                <thead className="text-xs text-muted">
                  <tr className="border-b border-line">
                    {["Rider", "Presence", "Last ping", "Slots (held / carrying / free)", "Stops", "Offers"].map((h) => <th key={h} scope="col" className="px-4 py-2 font-medium">{h}</th>)}
                  </tr>
                </thead>
                <tbody>
                  {shown.map((r) => {
                    const p = PRESENCE[r.presence.state] || { label: r.presence.state, tone: "pill-neutral" };
                    return (
                      <tr key={r.rider_id} className={`border-b border-line last:border-0 ${r.rider_id === selected ? "bg-surface-2" : ""}`}>
                        <td className="px-4 py-2">
                          <button type="button" className="font-mono text-xs underline underline-offset-2" onClick={() => select(r.rider_id)} aria-pressed={r.rider_id === selected}>{shortId(r.rider_id)}</button>
                        </td>
                        <td className="px-4 py-2"><span className={`pill ${p.tone}`}>{p.label}</span></td>
                        <td className="px-4 py-2 text-muted">{r.presence.heartbeat_age_seconds != null ? `${fmtDuration(r.presence.heartbeat_age_seconds)} ago${r.presence.seed_only ? " (seed)" : ""}` : "none"}</td>
                        <td className="px-4 py-2 tabular-nums">{r.reserved_slots} / {r.assigned_slots} / {r.free_slots} <span className="text-muted">of {r.capacity}</span></td>
                        <td className="px-4 py-2 tabular-nums">{r.active_stops}</td>
                        <td className="px-4 py-2 text-muted">{r.presence.dispatchable ? "eligible" : NOT_DISPATCHABLE[r.presence.not_dispatchable_reason] || r.presence.not_dispatchable_reason || "—"}</td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
          <p className="text-xs text-muted">{riders.length} riders loaded{q.data?.more ? " (first 1000; narrow with a cohort)" : ""}.</p>
        </div>
        <aside aria-label="Selected rider">{sel ? <RiderRoutePanel r={sel} onClose={() => select(null)} /> : <Empty>Select a rider to see their route.</Empty>}</aside>
      </div>
    </div>
  );
}

function RiderRoutePanel({ r, onClose }) {
  const session = useSession((s) => s.session);
  const { resolved } = useTheme();
  const q = useQuery({
    queryKey: ["ops", "rider-route", r.rider_id, r.route_version],
    queryFn: ({ signal }) => riderRoute(session.token, r.rider_id, signal),
    refetchInterval: 5000,
  });
  const d = q.data;
  const stops = d?.route.stops || [];
  const points = [];
  if (d?.position) points.push({ id: "rider", lat: d.position.lat, lng: d.position.lng, color: PRESENCE[r.presence.state]?.color || "#94a3b8", size: 9 });
  stops.forEach((s, i) => points.push({ id: `s${i}`, lat: s.lat, lng: s.lng, color: s.type === "PICKUP" ? "#111827" : "#e5484d", size: 7 }));
  const lines = d?.geometry.source === "osrm" ? [{ id: "road", kind: "road", coords: d.geometry.coordinates }] : stops.length ? [{ id: "st", kind: "illustrative", coords: [...(d?.position ? [[d.position.lng, d.position.lat]] : []), ...stops.map((s) => [s.lng, s.lat])] }] : [];
  return (
    <section className="card grid gap-3 p-4 text-sm">
      <div className="flex items-center justify-between">
        <h2 className="font-semibold">Rider {shortId(r.rider_id)}</h2>
        <button type="button" className="btn btn-ghost btn-sm" onClick={onClose}>Close</button>
      </div>
      {q.isPending ? <Loading rows={2} /> : q.isError && !d ? <ErrorNote error={q.error} /> : (
        <>
          <WorkspaceMap points={points} lines={lines} theme={resolved} fitKey={`${r.rider_id}-${d.route.route_version}`} className="h-[260px]" label="Rider route" caption={d.geometry.source === "osrm" ? `Road route (OSRM), ${fmtDistance(d.geometry.distance_m)}` : stops.length ? `Straight connections, not a road route (${d.geometry.reason || "no geometry"})` : "No active stops"} />
          <p className="text-xs text-muted">Route plan v{d.route.route_version} · {stops.length} active stop{stops.length === 1 ? "" : "s"}</p>
          <ol className="grid gap-1">
            {stops.map((s, i) => <li key={i}>{i + 1}. {s.type === "PICKUP" ? "Pickup" : "Drop-off"} <span className="font-mono text-xs">#{shortId(s.order_id)}</span></li>)}
          </ol>
        </>
      )}
    </section>
  );
}
