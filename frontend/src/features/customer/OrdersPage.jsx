import { Link } from "react-router";
import { useQueries } from "@tanstack/react-query";
import { ChevronRight } from "lucide-react";
import { getOrder } from "../../services/api.js";
import { useCustomer } from "./useCustomer.js";
import { listOrders } from "./history.js";
import { bySlug } from "./catalog.js";
import { STATUS_LABEL, TERMINAL } from "../tracking/trackingState.js";
import { PAYMENT } from "./OrderPage.jsx";
import { PageHeader, fmtDateTime } from "../../components/ui.jsx";
import { errorText } from "../../services/errors.js";
import { formatTotal } from "../../utils/money.js";

const SHOWN = 20;

export function OrdersPage() {
  const { session } = useCustomer();
  const entries = listOrders(session.actorId).slice(0, SHOWN);
  const results = useQueries({
    queries: entries.map((e) => ({
      queryKey: ["order", e.id, session.actorId],
      queryFn: ({ signal }) => getOrder(session.token, e.id, signal),
    })),
  });
  const rows = entries.map((e, i) => ({ e, q: results[i] }));
  const active = rows.filter((r) => r.q.data && !TERMINAL.has(r.q.data.status));
  const past = rows.filter((r) => !r.q.data || TERMINAL.has(r.q.data.status));

  return (
    <div className="grid gap-8">
      <PageHeader eyebrow="Orders placed from this browser" title="Your orders" />
      <p className="-mt-4 max-w-2xl text-sm text-muted">
        The backend has no order-list endpoint yet, so this page remembers the orders placed in this browser and re-reads
        each one from the server.
      </p>
      {entries.length === 0 ? (
        <div className="card grid justify-items-center gap-3 p-10 text-center">
          <p className="text-ink">You haven't placed any orders from this browser yet.</p>
          <Link to="/customer" className="btn btn-primary">Browse kitchens</Link>
        </div>
      ) : (
        <>
          <OrderList title="Active" rows={active} empty="No active orders." />
          <OrderList title="Past and unavailable" rows={past} empty="No past orders." />
        </>
      )}
    </div>
  );
}

function OrderList({ title, rows, empty }) {
  return (
    <section aria-labelledby={`h-${title}`} className="grid gap-3">
      <h2 id={`h-${title}`} className="display text-xl">{title}</h2>
      {rows.length === 0 ? (
        <p className="text-sm text-muted">{empty}</p>
      ) : (
        <ul className="grid gap-2">
          {rows.map(({ e, q }) => {
            const r = bySlug(e.slug);
            const o = q.data;
            return (
              <li key={e.id}>
                <Link to={`/customer/orders/${e.id}`} className="card flex items-center gap-4 p-4 hover:shadow-pop">
                  {r && <img src={r.photo} alt="" className="size-14 shrink-0 rounded-xl object-cover" width="56" height="56" />}
                  <div className="min-w-0 flex-1">
                    <p className="font-semibold text-ink">{r?.name || "Order"} <span className="font-normal text-muted">· #{e.id.slice(0, 8)}</span></p>
                    <p className="text-sm text-muted">
                      {q.isPending ? "Loading…" : q.error ? errorText(q.error) : `${STATUS_LABEL[o.status]} · ${fmtDateTime(o.created_at)}`}
                    </p>
                  </div>
                  {o && (
                    <div className="hidden text-right sm:block">
                      <p className="font-semibold tabular-nums">{formatTotal(o.total)}</p>
                      <span className={`pill ${PAYMENT[o.payment_status]?.tone || "pill-neutral"}`}>{PAYMENT[o.payment_status]?.label || o.payment_status}</span>
                    </div>
                  )}
                  <ChevronRight className="size-4 shrink-0 text-muted" aria-hidden="true" />
                </Link>
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}
