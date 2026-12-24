// ETA, rider freshness and connection state for one order. Every value comes
// from the live stream; unknown is shown as unknown, never estimated locally.
import { useEffect, useState } from "react";
import { Clock, Radio, WifiOff, CircleCheck, Info } from "lucide-react";
import { etaView, staleText, basisText, ageText } from "./trackingState.js";
import { fmtClock } from "../../components/ui.jsx";

export function connText(conn) {
  switch (conn.phase) {
    case "connecting":
      return conn.attempt ? "Reconnecting…" : "Connecting to live updates…";
    case "live":
      return "Live";
    case "reconnecting":
      return `Connection lost. Retrying in ${Math.max(1, Math.round(conn.delayMs / 1000))} s`;
    case "offline":
      return "You're offline. Live updates resume when you reconnect.";
    case "finished":
      return "Order finished. Live updates closed.";
    case "stopped":
      return {
        UNAUTHORIZED: "Your session ended. Sign in again for live updates.",
        TOKEN_EXPIRED: "Your session expired. Sign in again for live updates.",
        AUTHORIZATION_REVOKED: "This account can no longer follow the order.",
        FORBIDDEN: "This account can't follow this order.",
        NOT_FOUND: "This order isn't available to your account.",
      }[conn.reason] || "Live updates stopped.";
    default:
      return "Not connected";
  }
}

function useNow(ms = 1000) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), ms);
    return () => clearInterval(t);
  }, [ms]);
  return now;
}

export function LivePanel({ state, conn }) {
  const now = useNow();
  const v = etaView(state);
  const loc = state.location;
  const live = conn.phase === "live";
  const ConnIcon = live ? Radio : conn.phase === "finished" ? CircleCheck : WifiOff;

  return (
    <section aria-labelledby="eta-title" className="card grid gap-4 p-5">
      <div className="flex items-center justify-between gap-3">
        <h2 id="eta-title" className="eyebrow">Arrival</h2>
        <p role="status" aria-live="polite" data-testid="conn" data-phase={conn.phase} className="flex items-center gap-2 text-xs font-medium text-muted">
          {live ? <span className="live-dot" aria-hidden="true" /> : <ConnIcon className="size-3.5" aria-hidden="true" />}
          {connText(conn)}
        </p>
      </div>

      <div data-testid="eta" data-kind={v.kind}>
        {v.kind === "estimated" || v.kind === "rough" ? (
          <>
            <p className="display text-4xl text-ink">
              {v.minutes} min{v.range && <span className="ml-2 align-middle text-base font-normal text-muted">({v.range[0]}–{v.range[1]} min)</span>}
            </p>
            <p className="mt-1 text-sm text-muted">
              {state.eta.estimated_delivery_at ? `Estimated arrival around ${fmtClock(state.eta.estimated_delivery_at)}` : "Estimated by the server"}
              {state.eta.stops_before ? ` · ${state.eta.stops_before} stop${state.eta.stops_before > 1 ? "s" : ""} before yours` : ""}
            </p>
            {basisText(state.eta) && <p className="mt-2 pill pill-saffron">{basisText(state.eta)}</p>}
            {state.eta.at_risk && <p className="mt-2 pill pill-tomato">Running behind the promised time</p>}
          </>
        ) : v.kind === "final" ? (
          <p className="display text-3xl text-ink">{state.order?.status === "DELIVERED" ? "Delivered" : "Cancelled"}</p>
        ) : v.kind === "stale" ? (
          <>
            <p className="display text-3xl text-ink">ETA unavailable</p>
            <p className="mt-1 text-sm text-muted">{staleText(state.stale)}</p>
          </>
        ) : (
          <>
            <p className="display text-3xl text-ink">Waiting for estimate</p>
            <p className="mt-1 text-sm text-muted">The server hasn't sent an arrival estimate yet.</p>
          </>
        )}
      </div>

      {state.order?.promised_at && v.kind !== "final" && (
        <p className="flex items-center gap-2 text-sm text-muted">
          <Clock className="size-4" aria-hidden="true" /> Promised by {fmtClock(state.order.promised_at)}
        </p>
      )}

      <div className="rounded-xl bg-surface-2 p-3 text-sm" data-testid="rider-pos">
        {loc ? (
          <p className={loc.stale ? "text-saffron-strong" : "text-ink"}>
            Rider position updated {ageText(loc.observed_at, now)}
            {loc.stale && " — stale, may not reflect where the rider is now"}
          </p>
        ) : (
          <p className="flex items-center gap-2 text-muted">
            <Info className="size-4 shrink-0" aria-hidden="true" />
            {v.kind === "final"
              ? "Rider tracking ended with the order."
              : state.order?.assignment?.active
                ? "No live rider position yet."
                : "Rider position appears once a rider is assigned and the order is ready."}
          </p>
        )}
      </div>
    </section>
  );
}

export function UpdateLog({ state }) {
  if (!state.log.length) return null;
  return (
    <details className="card p-5 text-sm">
      <summary className="cursor-pointer font-semibold text-ink">Live update log ({state.log.length})</summary>
      <ol className="mt-3 grid gap-1 font-mono text-xs text-muted">
        {state.log.map((l, i) => (
          <li key={`${l.at?.getTime?.() ?? i}-${i}`}>
            {l.at?.toLocaleTimeString?.([], { hour: "2-digit", minute: "2-digit", second: "2-digit" })} · {l.event} · {l.summary}
          </li>
        ))}
      </ol>
    </details>
  );
}
