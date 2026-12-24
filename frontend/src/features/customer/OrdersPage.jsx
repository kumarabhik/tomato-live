// Customer order history from GET /api/orders: the server returns only this
// customer's orders, newest first, with keyset pagination. Kitchen photos
// come from the demo catalog when this browser placed the order.
import { Link } from "react-router";
import { useInfiniteQuery } from "@tanstack/react-query";
import { ChevronRight } from "lucide-react";
import { listOrders as listMyOrders } from "../../services/api.js";
import { useCustomer } from "./useCustomer.js";
import { orderSlug } from "./history.js";
import { bySlug } from "./catalog.js";
import { STATUS_LABEL, TERMINAL } from "../tracking/trackingState.js";
import { PAYMENT } from "./OrderPage.jsx";
import { ErrorNote, PageHeader, fmtDateTime } from "../../components/ui.jsx";
import { Loading } from "../../components/data.jsx";
import { formatTotal } from "../../utils/money.js";

export function OrdersPage() {
  const { session } = useCustomer();
  const q = useInfiniteQuery({
    queryKey: ["my-orders", session.actorId],
    queryFn: ({ pageParam, signal }) => listMyOrders(session.token, { limit: 20, cursor: pageParam }, signal),
    initialPageParam: undefined,
    getNextPageParam: (last) => last.next_cursor || undefined,
    refetchInterval: 15000,
  });
  const orders = (q.data?.pages || []).flatMap((p) => p.orders);
  const active = orders.filter((o) => !TERMINAL.has(o.status));
  const past = orders.filter((o) => TERMINAL.has(o.status));

  return (
    <div className="grid gap-8">
      <PageHeader eyebrow="Your account" title="Your orders" />
      {q.isPending ? (
        <Loading rows={3} label="Loading your orders" />
      ) : q.isError && !q.data ? (
        <ErrorNote error={q.error} />
      ) : orders.length === 0 ? (
        <div className="card grid justify-items-center gap-3 p-10 text-center">
          <p className="text-ink">You haven't placed any orders yet.</p>
          <Link to="/customer" className="btn btn-primary">Browse kitchens</Link>
        </div>
      ) : (
        <>
          <OrderList title="Active" rows={active} empty="No active orders." customerId={session.actorId} />
          <OrderList title="Past" rows={past} empty="No past orders." customerId={session.actorId} />
          {q.hasNextPage && (
            <button type="button" className="btn btn-ghost w-fit" onClick={() => q.fetchNextPage()} disabled={q.isFetchingNextPage}>
              {q.isFetchingNextPage ? "Loading…" : "Load older orders"}
            </button>
          )}
        </>
      )}
    </div>
  );
}

function OrderList({ title, rows, empty, customerId }) {
  return (
    <section aria-labelledby={`h-${title}`} className="grid gap-3">
      <h2 id={`h-${title}`} className="display text-xl">{title}</h2>
      {rows.length === 0 ? (
        <p className="text-sm text-muted">{empty}</p>
      ) : (
        <ul className="grid gap-2">
          {rows.map((o) => {
            const r = bySlug(orderSlug(customerId, o.id));
            const pm = PAYMENT[o.payment_status];
            return (
              <li key={o.id}>
                <Link to={`/customer/orders/${o.id}`} className="card flex items-center gap-4 p-4 hover:shadow-pop" data-testid="my-order" data-order-id={o.id}>
                  {r && <img src={r.photo} alt="" className="size-14 shrink-0 rounded-xl object-cover" width="56" height="56" />}
                  <div className="min-w-0 flex-1">
                    <p className="font-semibold text-ink">{o.restaurant_name || r?.name || "Order"} <span className="font-normal text-muted">· #{o.id.slice(0, 8)}</span></p>
                    <p className="text-sm text-muted">{STATUS_LABEL[o.status] || o.status} · {fmtDateTime(o.created_at)}</p>
                  </div>
                  <div className="hidden text-right sm:block">
                    <p className="font-semibold tabular-nums">{formatTotal(o.total)}</p>
                    <span className={`pill ${pm?.tone || "pill-neutral"}`}>{pm?.label || o.payment_status}</span>
                  </div>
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
