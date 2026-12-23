// Operations order table: GET /api/orders as an operator, with status,
// active-only, time range and cohort filters, keyset pagination ("Load
// more"), and an order lookup by id.
import { useState } from "react";
import { Link, useNavigate } from "react-router";
import { useInfiniteQuery } from "@tanstack/react-query";
import { Search } from "lucide-react";
import { listOrders } from "../../services/api.js";
import { useSession } from "../auth/session.js";
import { ErrorNote, PageHeader, fmtDateTime } from "../../components/ui.jsx";
import { Empty, Freshness, Loading, Tabs } from "../../components/data.jsx";
import { formatTotal } from "../../utils/money.js";
import { ORDER_STATUSES, OPS_STATUS_LABEL, PAYMENT_LABEL, STATUS_TONE, shortId } from "../shared/orderStatus.js";
import { CohortFilter, useCohort } from "./CohortFilter.jsx";
import { UUID } from "./useOpsData.js";

const RANGES = [
  { value: "1h", label: "Last hour", ms: 3600e3 },
  { value: "24h", label: "Last 24 h", ms: 86400e3 },
  { value: "7d", label: "Last 7 days", ms: 7 * 86400e3 },
  { value: "all", label: "All time", ms: null },
];

export function OpsOrdersPage() {
  const session = useSession((s) => s.session);
  const navigate = useNavigate();
  const [cohort, setCohort] = useCohort();
  const [statuses, setStatuses] = useState([]);
  const [activeOnly, setActiveOnly] = useState(false);
  const [range, setRange] = useState("24h");
  const [lookup, setLookup] = useState("");
  // The range start is fixed when the filter is chosen, so pages stay consistent.
  const [since, setSince] = useState(() => new Date(Date.now() - 86400e3).toISOString().replace(/\.\d+Z$/, "Z"));

  const q = useInfiniteQuery({
    queryKey: ["ops", "orders", cohort, statuses.join(","), activeOnly, since],
    queryFn: ({ pageParam, signal }) => listOrders(session.token, { limit: 50, cursor: pageParam, status: statuses, active: activeOnly || undefined, since: since || undefined, cohort }, signal),
    initialPageParam: undefined,
    getNextPageParam: (last) => last.next_cursor || undefined,
    refetchInterval: 15000,
  });
  const rows = (q.data?.pages || []).flatMap((p) => p.orders);

  function pickRange(v) {
    setRange(v);
    const r = RANGES.find((x) => x.value === v);
    setSince(r.ms ? new Date(Date.now() - r.ms).toISOString().replace(/\.\d+Z$/, "Z") : null);
  }
  function toggle(s) {
    setStatuses((cur) => (cur.includes(s) ? cur.filter((x) => x !== s) : [...cur, s]));
  }

  return (
    <div className="grid gap-6">
      <PageHeader eyebrow="Operations" title="Orders">
        <Freshness query={q} every={15} />
      </PageHeader>

      <form
        className="card flex flex-wrap items-end gap-2 p-4"
        onSubmit={(e) => {
          e.preventDefault();
          if (UUID.test(lookup.trim())) navigate(`/ops/orders/${lookup.trim().toLowerCase()}`);
        }}
      >
        <label className="field min-w-0 flex-1">
          <span>Open an order by id</span>
          <input className="input font-mono text-sm" placeholder="00000000-0000-0000-0000-000000000000" value={lookup} onChange={(e) => setLookup(e.target.value)} spellCheck="false" autoComplete="off" aria-invalid={lookup.trim() !== "" && !UUID.test(lookup.trim())} />
        </label>
        <button type="submit" className="btn btn-dark" disabled={!UUID.test(lookup.trim())}><Search className="size-4" aria-hidden="true" /> Open</button>
      </form>

      <div className="grid gap-3">
        <div className="flex flex-wrap gap-2" role="group" aria-label="Status filter">
          {ORDER_STATUSES.map((s) => (
            <button key={s} type="button" className="chip" aria-pressed={statuses.includes(s)} onClick={() => toggle(s)}>{OPS_STATUS_LABEL[s]}</button>
          ))}
          <button type="button" className="chip" aria-pressed={activeOnly} onClick={() => setActiveOnly((v) => !v)}>Active only</button>
        </div>
        <div className="flex flex-wrap items-end gap-4">
          <div className="grid gap-1">
            <span className="text-xs font-medium text-muted">Placed</span>
            <Tabs label="Time range" value={range} onChange={pickRange} options={RANGES} />
          </div>
          <CohortFilter value={cohort} onChange={setCohort} />
        </div>
      </div>

      {q.isPending ? (
        <Loading rows={4} />
      ) : q.isError && !q.data ? (
        <ErrorNote error={q.error} />
      ) : rows.length === 0 ? (
        <Empty>No orders match these filters.</Empty>
      ) : (
        <div className="card overflow-x-auto">
          <table className="w-full min-w-[760px] text-left text-sm" data-testid="ops-orders">
            <thead className="text-xs text-muted">
              <tr className="border-b border-line">
                {["Order", "Status", "Payment", "Kitchen", "Placed", "Promised", "Rider", "Total"].map((h) => (
                  <th key={h} scope="col" className={`px-4 py-2 font-medium ${h === "Total" ? "text-right" : ""}`}>{h}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.map((o) => {
                const pay = PAYMENT_LABEL[o.payment_status] || { label: o.payment_status, tone: "pill-neutral" };
                return (
                  <tr key={o.id} className="border-b border-line last:border-0">
                    <td className="px-4 py-2"><Link className="font-mono text-xs underline underline-offset-2" to={`/ops/orders/${o.id}`}>#{shortId(o.id)}</Link></td>
                    <td className="px-4 py-2"><span className={`pill ${STATUS_TONE[o.status]}`}>{OPS_STATUS_LABEL[o.status]}</span></td>
                    <td className="px-4 py-2"><span className={`pill ${pay.tone}`}>{pay.label}</span></td>
                    <td className="px-4 py-2">{o.restaurant_name}</td>
                    <td className="px-4 py-2 text-muted">{fmtDateTime(o.created_at)}</td>
                    <td className="px-4 py-2 text-muted">{fmtDateTime(o.promised_at)}</td>
                    <td className="px-4 py-2 font-mono text-xs">{o.assignment ? shortId(o.assignment.rider_id) : o.pending_offer_expires_at ? "offer out" : "—"}</td>
                    <td className="px-4 py-2 text-right tabular-nums">{formatTotal(o.total)}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
      <div className="flex items-center gap-3">
        {q.hasNextPage && (
          <button type="button" className="btn btn-ghost" onClick={() => q.fetchNextPage()} disabled={q.isFetchingNextPage}>{q.isFetchingNextPage ? "Loading…" : "Load more"}</button>
        )}
        <span className="text-xs text-muted">{rows.length} shown, newest first{q.hasNextPage ? "; more available" : ""}.</span>
      </div>
    </div>
  );
}
