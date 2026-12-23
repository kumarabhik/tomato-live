// Data display primitives for the workspaces: stat tiles, freshness badge,
// empty and loading states. Values are always passed in from server
// responses; "—" means the server did not report one.
import { RefreshCw } from "lucide-react";
import { useNow } from "../hooks/useNow.js";
import { fmtDuration } from "../utils/time.js";
import { ErrorNote } from "./ui.jsx";

export function Stat({ label, value, hint, tone = "", testId }) {
  return (
    <div className="card grid content-start gap-1 p-4" data-testid={testId}>
      <p className="text-xs font-medium text-muted">{label}</p>
      <p className={`text-2xl font-semibold tabular-nums text-ink ${tone}`}>{value ?? "—"}</p>
      {hint && <p className="text-xs text-muted">{hint}</p>}
    </div>
  );
}

// Freshness: when the data was received, whether a refresh is running, and
// a manual refresh. A failed refresh keeps the last data visible and says so.
export function Freshness({ query, label = "Updated", every }) {
  const now = useNow(1000);
  const at = query.dataUpdatedAt;
  const age = at ? (now - at) / 1000 : null;
  return (
    <div className="flex flex-wrap items-center gap-2 text-xs text-muted" aria-live="polite">
      <span>
        {at ? `${label} ${fmtDuration(age)} ago` : "Loading…"}
        {every ? ` · refreshes every ${every} s` : ""}
      </span>
      {query.isError && query.data && <span className="pill pill-tomato">Refresh failed, showing last data</span>}
      <button
        type="button"
        className="btn btn-ghost btn-sm"
        onClick={() => query.refetch()}
        disabled={query.isFetching}
        aria-label="Refresh now"
      >
        <RefreshCw className={`size-3.5 ${query.isFetching ? "animate-spin" : ""}`} aria-hidden="true" />
        <span className="hidden sm:inline">Refresh</span>
      </button>
    </div>
  );
}

export function Empty({ children, action }) {
  return (
    <div className="grid justify-items-center gap-2 rounded-2xl border border-dashed border-line-strong p-8 text-center text-sm text-muted">
      <p>{children}</p>
      {action}
    </div>
  );
}

export function Loading({ rows = 3, label = "Loading" }) {
  return (
    <div className="grid gap-2" aria-busy="true" aria-label={label}>
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} className="skeleton h-16" />
      ))}
    </div>
  );
}

// QueryState renders loading / error-without-data / content.
export function QueryState({ query, children, rows }) {
  if (query.isPending) return <Loading rows={rows} />;
  if (query.isError && !query.data) return <ErrorNote error={query.error} />;
  return children(query.data);
}

export function Tabs({ value, onChange, options, label }) {
  return (
    <div role="tablist" aria-label={label} className="flex flex-wrap gap-2">
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          role="tab"
          aria-selected={value === o.value}
          className="chip"
          aria-pressed={value === o.value}
          onClick={() => onChange(o.value)}
        >
          {o.label}
          {o.count != null && <span className="tabular-nums opacity-75">{o.count}</span>}
        </button>
      ))}
    </div>
  );
}
