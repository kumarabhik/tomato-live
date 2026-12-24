// Rider workspace (F2-04..F2-06), mobile first. Everything shown comes from
// GET /api/riders/{id}/overview (presence, session, slots, pending offers
// with database deadlines, assignments, route plan) and
// GET /api/riders/{id}/route (stops + labelled road geometry). Actions use
// the evaluator-compatible rider routes; the server decides every outcome.
import { useEffect, useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Bike, Check, MapPin, Package, Radio, Store, X } from "lucide-react";
import { acceptOffer, declineOffer, riderOverview, riderRoute, setRiderOrderStatus } from "../../services/api.js";
import { useSession } from "../auth/session.js";
import { DemoFlag, ErrorNote, PageHeader, fmtClock } from "../../components/ui.jsx";
import { Empty, Freshness, Loading } from "../../components/data.jsx";
import { WorkspaceMap } from "../../components/WorkspaceMap.jsx";
import { useNow } from "../../hooks/useNow.js";
import { useTheme } from "../../hooks/useTheme.js";
import { fmtDuration } from "../../utils/time.js";
import { fmtDistance, haversineM } from "../../utils/geo.js";
import { errorText } from "../../services/errors.js";
import { NOT_DISPATCHABLE, PLANNER_LABEL, PLAN_OUTCOME, PRESENCE, shortId } from "../shared/orderStatus.js";
import { useLocationSession } from "./locationSession.js";
import { SIM_SPEEDS, useLocationDriver } from "./useLocationDriver.js";

const OVERVIEW_MS = 2000;
const ROUTE_MS = 5000;

export function RiderPage() {
  const session = useSession((s) => s.session);
  const riderId = session.actorId;
  const qc = useQueryClient();
  const now = useNow(500);
  const { resolved } = useTheme();

  const ov = useQuery({
    queryKey: ["rider", "overview", riderId],
    queryFn: async ({ signal }) => ({ data: await riderOverview(session.token, riderId, signal), receivedAt: Date.now() }),
    refetchInterval: OVERVIEW_MS,
  });
  const o = ov.data?.data;
  const hasStops = (o?.route?.stops?.length || 0) > 0;
  const routeQ = useQuery({
    queryKey: ["rider", "route", riderId, o?.route?.route_version ?? -1],
    queryFn: ({ signal }) => riderRoute(session.token, riderId, signal),
    enabled: !!o && hasStops,
    refetchInterval: ROUTE_MS,
    placeholderData: (prev) => prev,
  });
  const route = hasStops ? routeQ.data : null;

  const refresh = () => qc.invalidateQueries({ queryKey: ["rider"] });
  const accept = useMutation({
    mutationFn: (offer) => acceptOffer(session.token, riderId, offer.offer_id),
    onSuccess: (order) => {
      toast.success(`Order #${shortId(order.id)} is yours. Head to the pickup.`);
      refresh();
    },
    onError: (e) => {
      toast.error(errorText(e));
      refresh();
    },
  });
  const decline = useMutation({
    mutationFn: (offer) => declineOffer(session.token, riderId, offer.offer_id),
    onSuccess: (r) => {
      toast.info(r.state === "EXPIRED" ? "That offer had already expired." : "Offer declined.");
      refresh();
    },
    onError: (e) => {
      toast.error(errorText(e));
      refresh();
    },
  });
  const step = useMutation({
    mutationFn: ({ a, target }) => setRiderOrderStatus(session.token, a.order_id, target, a.assignment_id),
    onSuccess: (order, { target }) => {
      toast.success(target === "PICKED_UP" ? `Pickup of #${shortId(order.id)} confirmed.` : `#${shortId(order.id)} delivered. That slot is free again.`);
      refresh();
    },
    onError: (e) => {
      toast.error(errorText(e));
      refresh();
    },
  });

  const startPoint = useMemo(() => {
    const ack = useLocationSession.getState().lastAck;
    if (ack) return { lat: ack.lat, lng: ack.lng };
    if (o?.presence?.position) return o.presence.position;
    const s = o?.route?.stops?.[0];
    return s ? { lat: s.lat, lng: s.lng } : null;
  }, [o]);
  const driver = useLocationDriver({ token: session.token, routeData: route, startPoint });

  // A location session belongs to one rider sign-in; switching identity ends it.
  useEffect(() => {
    const ls = useLocationSession.getState();
    if (ls.riderId && ls.riderId !== riderId) ls.reset();
  }, [riderId]);

  if (ov.isPending) return <Loading rows={4} label="Loading your workspace" />;
  if (ov.isError && !o) return <ErrorNote error={ov.error} />;

  // Offer deadlines are anchored to the server: expires_in_seconds was
  // computed by the database clock at as_of; subtract local time elapsed
  // since this response arrived.
  const elapsed = (now - ov.data.receivedAt) / 1000;

  return (
    <div className="mx-auto grid max-w-6xl gap-6">
      <PageHeader eyebrow="Rider" title="Your shift">
        <Freshness query={ov} every={OVERVIEW_MS / 1000} />
      </PageHeader>

      <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_400px] lg:items-start">
        <div className="grid gap-6">
          <OffersSection offers={o.offers} elapsed={elapsed} presence={o.presence} onAccept={(of) => accept.mutate(of)} onDecline={(of) => decline.mutate(of)} busy={accept.isPending || decline.isPending} />
          <RouteSection overview={o} route={route} routeQ={routeQ} theme={resolved} onStep={(a, target) => step.mutate({ a, target })} busy={step.isPending} sim={driver.sim} />
        </div>
        <div className="grid gap-6">
          <PresenceCard overview={o} />
          <ShareCard driver={driver} startPoint={startPoint} />
          <CapacityCard overview={o} />
        </div>
      </div>
    </div>
  );
}

function PresenceCard({ overview: o }) {
  const p = o.presence;
  const meta = PRESENCE[p.state] || { label: p.state, tone: "pill-neutral" };
  return (
    <section aria-labelledby="presence-title" className="card grid gap-3 p-5" data-testid="rider-presence" data-state={p.state}>
      <div className="flex items-center justify-between gap-2">
        <h2 id="presence-title" className="font-semibold">Presence</h2>
        <span className={`pill ${meta.tone}`}>{meta.label}</span>
      </div>
      <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-sm">
        <dt className="text-muted">Last heartbeat</dt>
        <dd>{p.heartbeat_age_seconds != null ? `${fmtDuration(p.heartbeat_age_seconds)} ago` : "none received"}</dd>
        <dt className="text-muted">Last good fix</dt>
        <dd>{p.good_fix_age_seconds != null ? `${fmtDuration(p.good_fix_age_seconds)} ago` : "none"}</dd>
        <dt className="text-muted">Position</dt>
        <dd className="tabular-nums">
          {p.position ? `${p.position.lat.toFixed(5)}, ${p.position.lng.toFixed(5)}` : "unknown"}
          {p.seed_only && <span className="ml-1 text-xs text-muted">(starting point from the server, not a live ping)</span>}
        </dd>
        <dt className="text-muted">New offers</dt>
        <dd>{p.dispatchable ? "You can receive offers" : `Not offered work: ${NOT_DISPATCHABLE[p.not_dispatchable_reason] || p.not_dispatchable_reason || "unknown"}`}</dd>
      </dl>
      {p.state === "UNKNOWN" && <p className="text-xs text-muted">Unknown means the server has no recent evidence either way. It is not the same as offline.</p>}
      {p.state === "UNAVAILABLE" && <p className="text-xs text-tomato-strong">The presence store could not be read just now. This is not an offline signal.</p>}
    </section>
  );
}

function ShareCard({ driver, startPoint }) {
  const session = useSession((s) => s.session);
  const ls = useLocationSession();
  const [choice, setChoice] = useState("simulation");
  const active = ls.status === "sharing" || ls.status === "retrying" || ls.status === "starting";
  return (
    <section aria-labelledby="share-title" className="card grid gap-3 p-5" data-testid="location-share" data-status={ls.status}>
      <div className="flex items-center justify-between gap-2">
        <h2 id="share-title" className="flex items-center gap-2 font-semibold"><Radio className="size-4" aria-hidden="true" /> Location sharing</h2>
        <span className={`pill ${ls.status === "sharing" ? "pill-basil" : ls.status === "retrying" ? "pill-saffron" : ls.status === "stopped" ? "pill-tomato" : "pill-neutral"}`}>
          {{ idle: "Off", starting: "Starting…", sharing: "Sharing", retrying: "Retrying", stopped: "Stopped" }[ls.status]}
        </span>
      </div>
      {!active ? (
        <>
          <fieldset className="grid gap-2">
            <legend className="mb-1 text-sm text-muted">Source</legend>
            <label className="flex items-start gap-2 text-sm">
              <input type="radio" name="loc-src" value="simulation" checked={choice === "simulation"} onChange={() => setChoice("simulation")} className="mt-1" />
              <span><span className="font-medium">Simulation</span> <DemoFlag>Simulated</DemoFlag><br /><span className="text-muted">Moves along your route plan and sends real, authorized position updates with simulated coordinates.</span></span>
            </label>
            <label className="flex items-start gap-2 text-sm">
              <input type="radio" name="loc-src" value="device" checked={choice === "device"} onChange={() => setChoice("device")} className="mt-1" />
              <span><span className="font-medium">This device's location</span><br /><span className="text-muted">Only while this page is open and visible. Browsers pause it in the background, so it isn't reliable background GPS.</span></span>
            </label>
          </fieldset>
          {choice === "simulation" && !startPoint && <p className="text-xs text-muted">Simulation needs a starting point: the server has no position for you yet. Use the device location first, or accept an order so the route gives a first stop.</p>}
          <button
            type="button"
            className="btn btn-dark"
            disabled={choice === "simulation" && !startPoint}
            onClick={() => {
              driver.resetSim();
              ls.start(session.token, session.actorId, choice);
            }}
          >
            Start sharing
          </button>
        </>
      ) : (
        <>
          <p className="text-sm">
            {ls.source === "simulation" ? <><DemoFlag>Simulated</DemoFlag> Simulated movement, real updates.</> : "Sending this device's location."}
          </p>
          {ls.source === "simulation" && (
            <div className="flex flex-wrap items-center gap-2 text-sm">
              <span className="text-muted">Speed</span>
              {SIM_SPEEDS.map((s) => (
                <button key={s.id} type="button" className="chip" aria-pressed={driver.speed === s.id} onClick={() => driver.setSpeed(s.id)}>{s.label}</button>
              ))}
              {driver.sim.arrived && <span className="pill pill-sky">At the next stop</span>}
              {driver.sim.idle && <span className="text-xs text-muted">No stops: holding position</span>}
            </div>
          )}
          <button type="button" className="btn btn-ghost" onClick={() => ls.stop()}>Stop sharing</button>
        </>
      )}
      <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-xs">
        <dt className="text-muted">Session epoch</dt>
        <dd data-testid="session-epoch">{ls.epoch ?? "—"}</dd>
        <dt className="text-muted">Last sequence</dt>
        <dd className="tabular-nums">{ls.seq || "—"}</dd>
        <dt className="text-muted">Accepted / ignored</dt>
        <dd className="tabular-nums" data-testid="pings-accepted">{ls.sent} / {ls.rejected}</dd>
        <dt className="text-muted">Last accepted</dt>
        <dd>{ls.lastAck ? `${fmtClock(ls.lastAck.server_time)} (${ls.lastAck.position_quality})` : "—"}</dd>
      </dl>
      {driver.geoError && ls.source === "device" && <p className="text-sm text-tomato-strong" role="alert">{driver.geoError}</p>}
      {ls.lastError && <ErrorNote error={ls.lastError} />}
      <p className="text-xs text-muted">The server marks you offline 60 s after the last update, and only uses positions under 55 s old for offers.</p>
    </section>
  );
}

function CapacityCard({ overview: o }) {
  return (
    <section aria-labelledby="cap-title" className="card grid gap-3 p-5" data-testid="rider-capacity" data-free={o.free_slots} data-capacity={o.capacity}>
      <div className="flex items-center justify-between">
        <h2 id="cap-title" className="font-semibold">Capacity</h2>
        <span className="text-sm text-muted">{o.free_slots} of {o.capacity} free</span>
      </div>
      <ul className="grid grid-cols-2 gap-2">
        {o.slots.map((s) => (
          <li key={s.slot_no} className={`rounded-xl border p-3 text-sm ${s.state === "FREE" ? "border-dashed border-line-strong text-muted" : s.state === "RESERVED" ? "border-saffron bg-saffron-soft" : "border-basil bg-basil-soft"}`} data-testid="slot" data-state={s.state}>
            <p className="text-xs text-muted">Slot {s.slot_no}</p>
            <p className="font-medium text-ink">{s.state === "FREE" ? "Free" : s.state === "RESERVED" ? "Held for an offer" : "Carrying"}</p>
            {s.order_id && <p className="font-mono text-xs">#{shortId(s.order_id)}</p>}
          </li>
        ))}
      </ul>
      <p className="text-xs text-muted">A slot stays taken from acceptance until delivery, including after pickup.</p>
    </section>
  );
}

function OffersSection({ offers, elapsed, presence, onAccept, onDecline, busy }) {
  return (
    <section aria-labelledby="offers-title" className="grid gap-3">
      <h2 id="offers-title" className="display text-xl">Offers</h2>
      {offers.length === 0 ? (
        <Empty>
          No offers right now.{" "}
          {presence.dispatchable ? "New offers appear here as soon as dispatch picks you." : "You'll only get offers while you're sharing a recent location."}
        </Empty>
      ) : (
        <ul className="grid gap-3" aria-label="Pending offers">
          {offers.map((of) => {
            const left = of.expires_in_seconds - elapsed;
            const expired = left <= 0;
            const toPickup = presence.position && !presence.seed_only ? haversineM(presence.position, of.pickup) : null;
            const trip = haversineM(of.pickup, of.dropoff);
            return (
              <li key={of.offer_id} className={`card grid gap-3 p-4 ${expired ? "opacity-70" : "border-tomato/50"}`} data-testid="offer" data-offer-id={of.offer_id} data-order-id={of.order_id}>
                <div className="flex items-start justify-between gap-3">
                  <div>
                    <p className="flex items-center gap-1.5 font-semibold text-ink"><Store className="size-4" aria-hidden="true" /> {of.restaurant_name || "Kitchen"}</p>
                    <p className="text-xs text-muted">Order #{shortId(of.order_id)} · {of.item_count} item{of.item_count === 1 ? "" : "s"} · slot {of.slot_no}</p>
                  </div>
                  <p className={`text-right text-sm font-semibold tabular-nums ${expired ? "text-muted" : left < 10 ? "text-tomato-strong" : "text-ink"}`} role="timer" aria-live="off">
                    {expired ? "Expired" : `${Math.ceil(left)} s`}
                    <span className="block text-xs font-normal text-muted">until {fmtClock(of.expires_at)}</span>
                  </p>
                </div>
                <p className="text-sm text-muted">
                  {toPickup != null && <>To pickup {fmtDistance(toPickup)} · </>}Pickup to drop-off {fmtDistance(trip)} <span className="text-xs">(straight-line)</span>
                </p>
                {expired ? (
                  <p className="text-xs text-muted">The server's deadline passed, so it would refuse an accept. The offer disappears at the next refresh.</p>
                ) : (
                  <div className="flex gap-2">
                    <button type="button" className="btn btn-primary flex-1" onClick={() => onAccept(of)} disabled={busy}>
                      <Check className="size-4" aria-hidden="true" /> Accept
                    </button>
                    <button type="button" className="btn btn-ghost" onClick={() => onDecline(of)} disabled={busy}>
                      <X className="size-4" aria-hidden="true" /> Decline
                    </button>
                  </div>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}

function geometryCaption(route) {
  const g = route?.geometry;
  if (!g) return null;
  if (g.source === "osrm") {
    return `Blue line: road route from the server's OSRM routing engine${g.distance_m != null ? `, ${fmtDistance(g.distance_m)}` : ""}${g.duration_s != null ? `, about ${fmtDuration(g.duration_s)}` : ""}.`;
  }
  const why = { NO_ACTIVE_STOPS: "no active stops", ROUTING_NOT_CONFIGURED: "no routing engine is configured", ROUTING_FAILED: "the routing engine did not answer", SINGLE_POINT: "only one point" }[g.reason] || g.reason || "unavailable";
  return `Dashed line: straight connections in stop order, not a road route (road geometry unavailable: ${why}).`;
}

function RouteSection({ overview: o, route, routeQ, theme, onStep, busy, sim }) {
  const stops = o.route.stops;
  const byOrder = Object.fromEntries(o.assignments.map((a) => [a.order_id, a]));
  const pos = o.presence.position && !o.presence.seed_only ? o.presence.position : null;
  const points = [];
  if (pos) points.push({ id: "rider", lat: pos.lat, lng: pos.lng, color: o.presence.state === "ONLINE" ? "#16a34a" : "#94a3b8", size: 9 });
  stops.forEach((s, i) => points.push({ id: `stop-${i}`, lat: s.lat, lng: s.lng, color: s.type === "PICKUP" ? "#111827" : "#e5484d", size: 7 }));
  const lines = [];
  if (route?.geometry?.source === "osrm") lines.push({ id: "road", kind: "road", coords: route.geometry.coordinates });
  else if (stops.length) lines.push({ id: "straight", kind: "illustrative", coords: [...(pos ? [[pos.lng, pos.lat]] : []), ...stops.map((s) => [s.lng, s.lat])] });
  const planners = [...new Set(o.assignments.map((a) => a.plan.planner))];

  return (
    <section aria-labelledby="route-title" className="grid gap-3">
      <div className="flex flex-wrap items-end justify-between gap-2">
        <h2 id="route-title" className="display text-xl">Deliveries</h2>
        <p className="text-xs text-muted">Route plan v{o.route.route_version}{planners.length ? ` · ${planners.map((p) => PLANNER_LABEL[p] || p).join(", ")}` : ""}</p>
      </div>
      {o.assignments.length === 0 ? (
        <Empty>No active deliveries. Accepted orders and their stops appear here.</Empty>
      ) : (
        <>
          <WorkspaceMap
            points={points}
            lines={lines}
            theme={theme}
            fitKey={`${o.route.route_version}-${stops.length}`}
            label="Route map"
            caption={geometryCaption(route) || (routeQ.isError ? "Route geometry could not be loaded." : "Loading route…")}
            fallback={<StopText stops={stops} />}
          />
          <p className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted" aria-label="Map legend">
            <span><span className="mr-1 inline-block size-2.5 rounded-full bg-basil" aria-hidden="true" />You</span>
            <span><span className="mr-1 inline-block size-2.5 rounded-full bg-ink" aria-hidden="true" />Pickup</span>
            <span><span className="mr-1 inline-block size-2.5 rounded-full bg-tomato" aria-hidden="true" />Drop-off</span>
          </p>
          <ol className="grid gap-2" aria-label="Remaining stops in order" data-testid="route-stops">
            {stops.map((s, i) => {
              const a = byOrder[s.order_id];
              const canPickup = s.type === "PICKUP" && a?.status === "READY";
              const canDeliver = s.type === "DROPOFF" && a?.status === "PICKED_UP";
              return (
                <li key={`${s.order_id}-${s.type}`} className="card flex flex-wrap items-center gap-3 p-4" data-testid="route-stop" data-type={s.type} data-order-id={s.order_id}>
                  <span className={`grid size-8 shrink-0 place-items-center rounded-full text-sm font-semibold text-white ${s.type === "PICKUP" ? "bg-ink dark:bg-slate-600" : "bg-tomato"}`} aria-hidden="true">{i + 1}</span>
                  <div className="min-w-0 flex-1 basis-48">
                    <p className="flex flex-wrap items-baseline gap-x-1.5 gap-y-0.5 font-medium text-ink">
                      <span className="inline-flex items-center gap-1.5">
                        {s.type === "PICKUP" ? <Package className="size-4 shrink-0 self-center" aria-hidden="true" /> : <MapPin className="size-4 shrink-0 self-center" aria-hidden="true" />}
                        {s.type === "PICKUP" ? `Pick up at ${a?.restaurant_name || "the kitchen"}` : "Drop off"}
                      </span>
                      <span className="font-mono text-xs text-muted">#{shortId(s.order_id)}</span>
                    </p>
                    <p className="text-xs text-muted">
                      {i === 0 ? "Next stop" : `Stop ${i + 1}`}
                      {pos ? ` · ${fmtDistance(haversineM(pos, s))} straight-line` : ""}
                      {a && s.type === "PICKUP" && a.status !== "READY" ? ` · order is ${a.status.toLowerCase().replace("_", " ")}` : ""}
                    </p>
                    {i === 0 && sim.arrived && <p className="text-xs text-sky">The simulator reached this stop.</p>}
                  </div>
                  {canPickup && (
                    <button type="button" className="btn btn-dark btn-sm ml-auto" onClick={() => onStep(a, "PICKED_UP")} disabled={busy}>
                      <Bike className="size-4" aria-hidden="true" /> Confirm pickup
                    </button>
                  )}
                  {canDeliver && (
                    <button type="button" className="btn btn-primary btn-sm ml-auto" onClick={() => onStep(a, "DELIVERED")} disabled={busy}>
                      <Check className="size-4" aria-hidden="true" /> Confirm delivery
                    </button>
                  )}
                </li>
              );
            })}
          </ol>
          <details className="card p-4 text-sm">
            <summary className="cursor-pointer font-medium">How these orders were planned</summary>
            <ul className="mt-3 grid gap-2">
              {o.assignments.map((a) => (
                <li key={a.assignment_id} className="grid gap-0.5">
                  <span className="font-mono text-xs">#{shortId(a.order_id)}</span>
                  <span>{PLANNER_LABEL[a.plan.planner] || a.plan.planner}: {PLAN_OUTCOME[a.plan.outcome] || a.plan.outcome}</span>
                  {a.plan.metrics?.matrix && <span className="text-xs text-muted">Travel times from: {a.plan.metrics.matrix === "osrm" ? "OSRM road matrix" : "straight-line heuristic"}{a.plan.metrics.fallback ? " (engine fell back)" : ""}</span>}
                </li>
              ))}
            </ul>
          </details>
        </>
      )}
    </section>
  );
}

function StopText({ stops }) {
  return (
    <ol className="text-left">
      {stops.map((s, i) => (
        <li key={i}>{i + 1}. {s.type === "PICKUP" ? "Pickup" : "Drop-off"} #{shortId(s.order_id)} at {s.lat.toFixed(4)}, {s.lng.toFixed(4)}</li>
      ))}
    </ol>
  );
}

