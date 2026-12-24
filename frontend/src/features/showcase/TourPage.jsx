// Guided end-to-end journey (F3-03). Runs the 12 steps of journey.js, each as
// one real demo actor, and shows what the server confirmed. The customer's
// live map and ETA come from the real authenticated stream for that order.
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useNavigate } from "react-router";
import { useQueryClient } from "@tanstack/react-query";
import { Bike, Check, CircleDashed, Loader2, Play, RotateCcw, Square, Store, UserRound, Cpu, X } from "lucide-react";
import { useSession, ROLE_HOME } from "../auth/session.js";
import { useLocationSession } from "../rider/locationSession.js";
import { DemoFlag, ErrorNote, PageHeader } from "../../components/ui.jsx";
import { useTheme } from "../../hooks/useTheme.js";
import { useOrderTracking } from "../tracking/useOrderTracking.js";
import { TrackingMap } from "../tracking/TrackingMap.jsx";
import { LivePanel } from "../tracking/LivePanel.jsx";
import { tokenExpiry } from "../../services/jwt.js";
import { ShowcaseNav } from "./ShowcaseNav.jsx";
import { DemoCityGate } from "./DemoCityGate.jsx";
import { STEPS, demoCast } from "./journey.js";
import { createDriver, DRIVE_SPEEDS } from "./driver.js";

const ACTOR_ICON = { customer: UserRound, restaurant: Store, rider: Bike, system: Cpu };
const ACTOR_TEXT = { customer: "Demo customer 1", restaurant: "Demo kitchen 1", rider: "The offered rider", system: "Backend worker (no browser action)" };

function freshSteps() {
  return STEPS.map(() => ({ state: "pending", facts: null, error: null }));
}

export function TourPage() {
  return (
    <section className="grid gap-6">
      <PageHeader eyebrow="Showcase · guided journey" title="One order, end to end">
        <DemoFlag>Evaluator demo · real API</DemoFlag>
      </PageHeader>
      <ShowcaseNav />
      <p className="max-w-3xl text-muted">
        Twelve steps, each performed by one real demo account with its own token, against the live backend. A step turns green only when the
        server confirms it. The only simulated part is the rider&rsquo;s movement, and it sends real authorised location pings.
      </p>
      <DemoCityGate>
        <Journey />
      </DemoCityGate>
    </section>
  );
}

function Journey() {
  const demo = useSession((s) => s.demo);
  const signInAsDemo = useSession((s) => s.signInAsDemo);
  const navigate = useNavigate();
  const qc = useQueryClient();
  const { resolved } = useTheme();
  const cast = useMemo(() => demoCast(demo), [demo]);
  const [steps, setSteps] = useState(freshSteps);
  const [running, setRunning] = useState(false);
  const [seedOrder, setSeedOrder] = useState(null);
  const [rider, setRider] = useState(null);
  const [drive, setDrive] = useState(null);
  const [speed, setSpeed] = useState(DRIVE_SPEEDS[0].id);
  const ctx = useRef({});
  const abort = useRef(null);
  const driver = useRef(null);
  const trackRef = useRef(null);
  const connRef = useRef({ phase: "idle" });

  const customerToken = useCallback(() => (cast.customer ? { token: cast.customer.token, expiresAt: tokenExpiry(cast.customer.token) } : null), [cast]);
  const { state: track, conn } = useOrderTracking(seedOrder?.id, seedOrder, !!seedOrder, customerToken);
  trackRef.current = track;
  connRef.current = conn;

  const stopDriver = useCallback(() => driver.current?.stop(), []);
  useEffect(() => () => {
    abort.current?.abort();
    driver.current?.stop();
  }, []);
  useEffect(() => driver.current?.setSpeed(speed), [speed]);

  const ready = cast.customer && cast.kitchen && cast.riders.length > 0;
  const next = steps.findIndex((s) => s.state !== "done");
  const failed = steps.some((s) => s.state === "failed");
  const finished = next === -1;

  function context() {
    Object.assign(ctx.current, {
      cast,
      track: () => trackRef.current,
      conn: () => connRef.current,
      drive: () => driver.current?.state() || {},
      planChanged: () => driver.current?.planChanged(),
      stopDriver,
      startDriver: async () => {
        driver.current?.stop();
        driver.current = createDriver({ rider: ctx.current.rider, start: ctx.current.startPos, onChange: setDrive });
        driver.current.setSpeed(speed);
        await driver.current.begin();
      },
    });
    return ctx.current;
  }

  async function runStep(i, signal) {
    setSteps((s) => s.map((x, j) => (j === i ? { state: "running", facts: null, error: null } : x)));
    try {
      const res = await STEPS[i].run(context(), signal);
      if (i === 0) setSeedOrder(ctx.current.order);
      if (ctx.current.rider) setRider(ctx.current.rider);
      setSteps((s) => s.map((x, j) => (j === i ? { state: "done", facts: res.facts, error: null } : x)));
      return true;
    } catch (e) {
      if (e?.name === "AbortError") {
        setSteps((s) => s.map((x, j) => (j === i ? { state: "pending", facts: null, error: null } : x)));
      } else {
        setSteps((s) => s.map((x, j) => (j === i ? { state: "failed", facts: null, error: e } : x)));
      }
      return false;
    }
  }

  async function run(all) {
    if (running || next < 0) return;
    const ac = new AbortController();
    abort.current = ac;
    setRunning(true);
    let i = next;
    do {
      const ok = await runStep(i, ac.signal);
      if (!ok || ac.signal.aborted) break;
      i += 1;
    } while (all && i < STEPS.length);
    setRunning(false);
  }

  function stop() {
    abort.current?.abort();
    stopDriver();
  }

  function restart() {
    stop();
    ctx.current = {};
    driver.current = null;
    setDrive(null);
    setRider(null);
    setSeedOrder(null);
    setSteps(freshSteps());
  }

  function openWorkspace(identity) {
    qc.clear();
    useLocationSession.getState().reset();
    signInAsDemo(identity);
    navigate(identity.role === "customer" && seedOrder ? `/customer/orders/${seedOrder.id}` : ROLE_HOME[identity.role]);
  }

  if (!ready) return <ErrorNote error={new Error("This demo city has no customer, kitchen or rider. Create a new demo city.")} />;
  const riderPos = track.location ? { lat: track.location.lat, lng: track.location.lng, stale: track.location.stale } : null;

  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-6 lg:grid-cols-[minmax(0,1fr)_400px] lg:items-start">
      <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-4">
        <div className="card flex flex-wrap items-center gap-2 p-4" role="group" aria-label="Journey controls">
          <button type="button" className="btn btn-primary btn-sm" onClick={() => run(false)} disabled={running || finished} data-testid="tour-next">
            <Play className="size-4" aria-hidden="true" /> {failed ? "Retry step" : "Run next step"}
          </button>
          <button type="button" className="btn btn-dark btn-sm" onClick={() => run(true)} disabled={running || finished} data-testid="tour-all">
            Run all remaining
          </button>
          <button type="button" className="btn btn-ghost btn-sm" onClick={stop} disabled={!running}>
            <Square className="size-4" aria-hidden="true" /> Stop
          </button>
          <button type="button" className="btn btn-ghost btn-sm" onClick={restart} disabled={running}>
            <RotateCcw className="size-4" aria-hidden="true" /> New order
          </button>
          <label className="ml-auto flex items-center gap-2 text-sm text-muted">
            Rider simulator
            <select className="input w-auto text-sm" value={speed} onChange={(e) => setSpeed(e.target.value)}>
              {DRIVE_SPEEDS.map((s) => <option key={s.id} value={s.id}>{s.label}</option>)}
            </select>
          </label>
        </div>

        <ol className="grid gap-3" aria-label="Journey steps">
          {STEPS.map((s, i) => (
            <StepCard key={s.id} n={i + 1} step={s} st={steps[i]} current={i === next} />
          ))}
        </ol>
        {finished && (
          <p className="rounded-xl border border-line bg-surface-2 p-4 text-sm text-ink" role="status" data-testid="tour-finished">
            All twelve steps were confirmed by the server. Start a new order to run it again, or open any account below to see the same order in
            its own workspace.
          </p>
        )}
      </div>

      <aside className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-4" aria-label="Live view">
        <section className="card grid gap-3 p-4" aria-labelledby="cast-title">
          <h2 id="cast-title" className="font-semibold">Demo accounts in this journey</h2>
          <p className="text-xs text-muted">Opening a workspace signs this tab in as that account with its own backend token.</p>
          <ul className="grid gap-2 text-sm">
            <CastRow icon={UserRound} label={cast.customer.label} role="Customer" onOpen={() => openWorkspace(cast.customer)} />
            <CastRow icon={Store} label={cast.kitchen.label} role="Kitchen" onOpen={() => openWorkspace(cast.kitchen)} />
            {rider ? (
              <CastRow icon={Bike} label={rider.label} role="Rider (offered)" onOpen={() => openWorkspace(rider)} />
            ) : (
              <li className="text-muted">Rider: chosen by the server&rsquo;s dispatch at step 5.</li>
            )}
          </ul>
        </section>

        {seedOrder ? (
          <>
            <TrackingMap pickup={seedOrder.pickup} dropoff={seedOrder.dropoff} rider={riderPos} status={track.order?.status || seedOrder.status} theme={resolved} />
            <LivePanel state={track} conn={conn} />
          </>
        ) : (
          <p className="card p-4 text-sm text-muted">The customer&rsquo;s live map appears once the order exists.</p>
        )}

        {drive && (
          <section className="card grid gap-2 p-4 text-sm" aria-labelledby="sim-title" data-testid="tour-sim">
            <div className="flex items-center justify-between gap-2">
              <h2 id="sim-title" className="font-semibold">Rider simulator</h2>
              <DemoFlag>Simulated movement</DemoFlag>
            </div>
            <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1">
              <dt className="text-muted">State</dt><dd>{drive.running ? "driving" : "stopped"}</dd>
              <dt className="text-muted">Next stop</dt><dd>{drive.next ? `${drive.next.type === "PICKUP" ? "Kitchen" : "Drop-off"}${drive.distanceM != null ? ` · ${drive.distanceM} m` : ""}${drive.arrived ? " · reached" : ""}` : "none"}</dd>
              <dt className="text-muted">Pings accepted</dt><dd data-testid="tour-pings">{drive.sent} / {drive.sent + drive.rejected}</dd>
              <dt className="text-muted">Session epoch</dt><dd>{drive.epoch ?? "—"}</dd>
            </dl>
            <ErrorNote error={drive.error} />
          </section>
        )}
      </aside>
    </div>
  );
}

function CastRow({ icon: Icon, label, role, onOpen }) {
  return (
    <li className="flex flex-wrap items-center justify-between gap-x-2 gap-y-1">
      <span className="flex min-w-0 items-center gap-2">
        <Icon className="size-4 shrink-0 text-tomato-strong" aria-hidden="true" />
        <span className="truncate">{label}</span>
        <span className="text-xs text-muted">{role}</span>
      </span>
      <button type="button" className="btn btn-ghost btn-sm shrink-0" onClick={onOpen}>Open workspace</button>
    </li>
  );
}

function StepCard({ n, step, st, current }) {
  const Icon = ACTOR_ICON[step.actor];
  const badge = {
    pending: { icon: CircleDashed, text: "Not run", tone: "pill-neutral" },
    running: { icon: Loader2, text: "Waiting for the server", tone: "pill-sky" },
    done: { icon: Check, text: "Confirmed by the server", tone: "pill-basil" },
    failed: { icon: X, text: "Not confirmed", tone: "pill-tomato" },
  }[st.state];
  const B = badge.icon;
  return (
    <li
      className={`card grid gap-2 p-4 ${current ? "ring-2 ring-[var(--line-strong)]" : ""}`}
      data-testid="tour-step"
      data-step={step.id}
      data-state={st.state}
      aria-current={current ? "step" : undefined}
    >
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <span className="grid size-7 shrink-0 place-items-center rounded-full bg-surface-2 text-sm font-semibold" aria-hidden="true">{n}</span>
        <h3 className="min-w-0 flex-1 basis-56 font-semibold">{step.title}</h3>
        <span className={`pill ${badge.tone}`} role="status">
          <B className={`size-3.5 ${st.state === "running" ? "animate-spin motion-reduce:animate-none" : ""}`} aria-hidden="true" /> {badge.text}
        </span>
      </div>
      <p className="flex items-center gap-1.5 text-xs text-muted">
        <Icon className="size-3.5" aria-hidden="true" /> Acting as: {ACTOR_TEXT[step.actor]}
      </p>
      <p className="text-sm text-muted">{step.explain}</p>
      {st.facts && (
        <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 rounded-xl bg-surface-2 p-3 text-sm">
          {st.facts.map(([k, v]) => (
            <div key={k} className="contents">
              <dt className="text-muted">{k}</dt>
              <dd className="min-w-0 break-words font-medium text-ink">{v}</dd>
            </div>
          ))}
        </dl>
      )}
      <ErrorNote error={st.error} />
    </li>
  );
}
