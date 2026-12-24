// Labelled rider SIMULATOR for the guided showcase. It opens a real location
// session for one demo rider (POST /api/riders/{id}/session, with that rider's
// own token) and sends one real authorized ping per tick, moving toward the
// next stop of the SERVER's route plan (GET /api/riders/{id}/route), reusing
// the rider workspace's path logic (rider/simulation.js). It never confirms a
// stop itself: pickup and delivery are separate, explicit rider actions.
//
// Bounded: one ping per second (inside the default 2/s rider budget), stops
// on demand or on unmount, and halts after repeated failures.
import { riderRoute, sendLocation, startLocationSession } from "../../services/api.js";
import { simStep } from "../rider/simulation.js";
import { haversineM } from "../../utils/geo.js";

export const DRIVE_SPEEDS = [
  { id: "x4", label: "Simulated ×4 (40 m/s)", mps: 40 },
  { id: "x10", label: "Fast-forward ×10 (100 m/s)", mps: 100 },
];

const TICK_MS = 1000;
const MAX_FAILURES = 8;

export function createDriver({ rider, start, onChange, api = { riderRoute, sendLocation, startLocationSession }, tickMs = TICK_MS }) {
  let timer = null;
  let session = null;
  let seq = 0;
  let route = null;
  let routeAge = Infinity;
  let failures = 0;
  let stopped = false;
  let mps = DRIVE_SPEEDS[0].mps;
  const st = { pos: start, next: null, distanceM: null, arrived: false, sent: 0, rejected: 0, error: null, running: false, epoch: null };

  const emit = () => onChange?.({ ...st });

  async function refreshRoute(force) {
    if (!force && routeAge < 3) return;
    route = await api.riderRoute(rider.token, rider.id);
    routeAge = 0;
  }

  async function tick() {
    if (stopped) return;
    try {
      routeAge += 1;
      await refreshRoute(false);
      const next = route?.route?.stops?.[0] || null;
      const step = simStep(st.pos, route, (mps * tickMs) / 1000);
      st.pos = step.point;
      st.next = next;
      st.arrived = !!next && step.arrived;
      st.distanceM = next ? Math.round(haversineM(st.pos, { lat: next.lat, lng: next.lng })) : null;
      seq += 1;
      try {
        await api.sendLocation(session.token, rider.id, { lat: st.pos.lat, lng: st.pos.lng, seq });
        st.sent += 1;
        st.error = null;
        failures = 0;
      } catch (e) {
        st.rejected += 1;
        st.error = e;
        failures += 1;
        if (e?.code === "SESSION_SUPERSEDED") throw e;
        if (e?.code === "SESSION_RECOVERY_REQUIRED" || e?.code === "SESSION_REQUIRED") await openSession();
      }
    } catch (e) {
      st.error = e;
      failures += 1;
    }
    if (failures >= MAX_FAILURES) {
      stop();
      st.error = st.error || new Error("The simulator stopped after repeated failures.");
    }
    emit();
    if (!stopped) timer = setTimeout(tick, tickMs);
  }

  async function openSession() {
    session = await api.startLocationSession(rider.token, rider.id);
    seq = 0;
    st.epoch = session.session_epoch;
  }

  async function begin() {
    stopped = false;
    st.running = true;
    emit();
    await openSession();
    await refreshRoute(true);
    tick();
  }

  function stop() {
    stopped = true;
    st.running = false;
    if (timer) clearTimeout(timer);
    timer = null;
    emit();
  }

  return {
    begin,
    stop,
    // A stop was confirmed: re-read the plan before moving on.
    planChanged: () => {
      routeAge = Infinity;
      st.arrived = false;
    },
    setSpeed: (v) => {
      mps = DRIVE_SPEEDS.find((s) => s.id === v)?.mps || mps;
    },
    state: () => ({ ...st }),
  };
}
