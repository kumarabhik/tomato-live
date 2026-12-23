// Feeds the location session from one source:
//   device      navigator.geolocation.watchPosition, at most one sample / 2 s.
//               Foreground only: browsers pause it when the tab is hidden or
//               the phone sleeps. This is not background GPS.
//   simulation  a labelled simulator: every 2 s it moves along the server's
//               route plan (simulation.js) and sends a REAL authorized ping
//               with the simulated coordinates. No accuracy is claimed.
import { useEffect, useRef, useState } from "react";
import { useLocationSession } from "./locationSession.js";
import { simStep } from "./simulation.js";

export const SIM_SPEEDS = [
  { id: "normal", label: "36 km/h", mps: 10 },
  { id: "fast", label: "Demo ×4 (144 km/h)", mps: 40 },
];
const TICK_MS = 2000;

export function useLocationDriver({ token, routeData, startPoint }) {
  const source = useLocationSession((s) => s.source);
  const status = useLocationSession((s) => s.status);
  const send = useLocationSession((s) => s.send);
  const [geoError, setGeoError] = useState(null);
  const [speed, setSpeed] = useState("normal");
  const [sim, setSim] = useState({ point: null, arrived: false, idle: true });
  const simPos = useRef(null);
  const routeRef = useRef(routeData);
  routeRef.current = routeData;
  const speedRef = useRef(speed);
  speedRef.current = speed;
  const startRef = useRef(startPoint);
  startRef.current = startPoint;
  const sharing = status === "sharing" || status === "retrying";

  useEffect(() => {
    if (source !== "device" || !sharing) return undefined;
    if (!navigator.geolocation) {
      setGeoError("This browser has no location access.");
      return undefined;
    }
    setGeoError(null);
    let last = 0;
    const id = navigator.geolocation.watchPosition(
      (p) => {
        const now = Date.now();
        if (now - last < TICK_MS) return;
        last = now;
        send(token, { lat: p.coords.latitude, lng: p.coords.longitude, accuracy: Math.min(100000, Math.max(0, p.coords.accuracy)) });
      },
      (err) => setGeoError(err.code === 1 ? "Location permission was denied in the browser." : err.message || "The device location is unavailable."),
      { enableHighAccuracy: true, maximumAge: 5000, timeout: 20000 },
    );
    return () => navigator.geolocation.clearWatch(id);
  }, [source, sharing, token, send]);

  useEffect(() => {
    if (source !== "simulation" || !sharing) return undefined;
    if (!simPos.current) simPos.current = startRef.current;
    const tick = () => {
      if (!simPos.current) simPos.current = startRef.current;
      if (!simPos.current) return;
      const mps = SIM_SPEEDS.find((s) => s.id === speedRef.current)?.mps || 10;
      const st = simStep(simPos.current, routeRef.current, (mps * TICK_MS) / 1000);
      simPos.current = st.point;
      setSim(st);
      send(token, { lat: st.point.lat, lng: st.point.lng });
    };
    tick();
    const t = setInterval(tick, TICK_MS);
    return () => clearInterval(t);
  }, [source, sharing, token, send]);

  return { geoError, speed, setSpeed, sim, resetSim: () => (simPos.current = null) };
}
