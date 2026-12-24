// Kitchen workspace (F2-03). Reads GET /api/orders, which the server scopes
// to this restaurant's own orders, and refreshes every 5 s. Actions are the
// restaurant's legal transitions only (accept, ready, cancel); pickup is
// confirmed by the rider's app, never here.
import { useMemo, useState } from "react";
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Bike, Clock, Search, Timer } from "lucide-react";
import { listOrders, setOrderStatus } from "../../services/api.js";
import { useSession } from "../auth/session.js";
import { ConfirmDialog, ErrorNote, PageHeader, Sheet, fmtClock, fmtDateTime } from "../../components/ui.jsx";
import { Empty, Freshness, Loading, Tabs } from "../../components/data.jsx";
import { useNow } from "../../hooks/useNow.js";
import { fmtDuration, serverNow, secondsSince } from "../../utils/time.js";
import { formatTotal } from "../../utils/money.js";
import { errorText } from "../../services/errors.js";
import { LANES, laneOf, actionsFor, ACTION_LABEL, matches, prepState } from "./lanes.js";
import { OPS_STATUS_LABEL, PAYMENT_LABEL, STATUS_TONE, shortId } from "../shared/orderStatus.js";

const REFRESH_S = 5;
const ACTIVE_LIMIT = 100;
const ACTIVE_LANES = ["new", "preparing", "waiting", "assigned", "unpaid", "out"];

export function KitchenPage() {
  const session = useSession((s) => s.session);
  const qc = useQueryClient();
  const [lane, setLane] = useState("all");
  const [q, setQ] = useState("");
  const [openId, setOpenId] = useState(null);
  const [confirm, setConfirm] = useState(null); // {order, target}
  const now = useNow(1000);

  const active = useQuery({
    queryKey: ["kitchen", "active", session.actorId],
    queryFn: async ({ signal }) => ({ page: await listOrders(session.token, { active: true, limit: ACTIVE_LIMIT }, signal), receivedAt: Date.now() }),
    refetchInterval: REFRESH_S * 1000,
  });

  const history = useInfiniteQuery({
    queryKey: ["kitchen", "history", session.actorId],
    queryFn: ({ pageParam, signal }) => listOrders(session.token, { status: ["DELIVERED", "CANCELLED"], limit: 20, cursor: pageParam }, signal),
    initialPageParam: undefined,
    getNextPageParam: (last) => last.next_cursor || undefined,
    refetchInterval: 30000,
  });

  const act = useMutation({
    mutationFn: ({ order, target }) => setOrderStatus(session.token, order.id, target),
    onSuccess: (o, { target }) => {
      toast.success(
        target === "ACCEPTED" ? `Order #${shortId(o.id)} accepted.` : target === "READY" ? `Order #${shortId(o.id)} is ready. Dispatch is finding a rider.` : `Order #${shortId(o.id)} cancelled.`,
      );
      setConfirm(null);
      qc.invalidateQueries({ queryKey: ["kitchen"] });
    },
    onError: (e) => {
      toast.error(errorText(e));
      setConfirm(null);
      qc.invalidateQueries({ queryKey: ["kitchen"] });
    },
  });

  const page = active.data?.page;
  const ref = page ? serverNow(page.as_of, active.data.receivedAt, now) : now;
  const orders = useMemo(() => page?.orders || [], [page]);
  const restaurantName = orders[0]?.restaurant_name || history.data?.pages[0]?.orders[0]?.restaurant_name;
  const counts = useMemo(() => {
    const c = {};
    orders.forEach((o) => (c[laneOf(o)] = (c[laneOf(o)] || 0) + 1));
    return c;
  }, [orders]);
  const shown = orders
    .filter((o) => (lane === "all" ? true : laneOf(o) === lane))
    .filter((o) => matches(o, q))
    .sort((a, b) => ACTIVE_LANES.indexOf(laneOf(a)) - ACTIVE_LANES.indexOf(laneOf(b)) || Date.parse(a.created_at) - Date.parse(b.created_at));
  const pastOrders = (history.data?.pages || []).flatMap((p) => p.orders).filter((o) => matches(o, q));
  const openOrder = orders.find((o) => o.id === openId) || pastOrders.find((o) => o.id === openId);

  function request(order, target) {
    if (target === "CANCELLED") setConfirm({ order, target });
    else act.mutate({ order, target });
  }

  return (
    <div className="grid gap-6">
      <PageHeader eyebrow={restaurantName ? `Kitchen · ${restaurantName}` : "Kitchen"} title="Order queue">
        <Freshness query={active} every={REFRESH_S} />
      </PageHeader>

      <div className="grid gap-3 sm:grid-cols-[1fr_auto] sm:items-center">
        <label className="relative">
          <span className="sr-only">Search orders</span>
          <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted" aria-hidden="true" />
          <input className="input pl-9" placeholder="Search by order number or item" value={q} onChange={(e) => setQ(e.target.value)} />
        </label>
        <p className="text-xs text-muted" data-testid="kitchen-count">
          {page ? `${orders.length} active order${orders.length === 1 ? "" : "s"}` : ""}
          {page?.next_cursor ? ` (showing the oldest ${ACTIVE_LIMIT})` : ""}
        </p>
      </div>

      <Tabs
        label="Filter by stage"
        value={lane}
        onChange={setLane}
        options={[{ value: "all", label: "All active", count: orders.length }, ...LANES.filter((l) => l.id !== "done").map((l) => ({ value: l.id, label: l.label, count: counts[l.id] || 0 }))]}
      />
      {lane !== "all" && <p className="-mt-3 text-sm text-muted">{LANES.find((l) => l.id === lane)?.hint}</p>}

      {active.isPending ? (
        <Loading rows={3} label="Loading orders" />
      ) : active.isError && !page ? (
        <ErrorNote error={active.error} />
      ) : shown.length === 0 ? (
        <Empty>{q ? "No active orders match your search." : lane === "all" ? "No active orders right now. New paid orders appear here automatically." : "Nothing in this stage."}</Empty>
      ) : (
        <ul className="grid gap-3 md:grid-cols-2 xl:grid-cols-3" aria-label="Active orders">
          {shown.map((o) => (
            <li key={o.id}>
              <OrderCard order={o} refMs={ref} onOpen={() => setOpenId(o.id)} onAction={(t) => request(o, t)} busy={act.isPending && act.variables?.order.id === o.id} />
            </li>
          ))}
        </ul>
      )}

      <section aria-labelledby="history-title" className="grid gap-3">
        <h2 id="history-title" className="display text-xl">Completed and cancelled</h2>
        {history.isPending ? (
          <Loading rows={2} />
        ) : history.isError && !history.data ? (
          <ErrorNote error={history.error} />
        ) : pastOrders.length === 0 ? (
          <Empty>No completed or cancelled orders yet.</Empty>
        ) : (
          <div className="card overflow-x-auto">
            <table className="w-full min-w-[560px] text-left text-sm">
              <thead className="text-xs text-muted">
                <tr className="border-b border-line">
                  <th scope="col" className="px-4 py-2 font-medium">Order</th>
                  <th scope="col" className="px-4 py-2 font-medium">Status</th>
                  <th scope="col" className="px-4 py-2 font-medium">Placed</th>
                  <th scope="col" className="px-4 py-2 font-medium">Finished</th>
                  <th scope="col" className="px-4 py-2 text-right font-medium">Total</th>
                </tr>
              </thead>
              <tbody>
                {pastOrders.map((o) => (
                  <tr key={o.id} className="border-b border-line last:border-0">
                    <td className="px-4 py-2">
                      <button type="button" className="font-mono text-xs underline-offset-2 hover:underline" onClick={() => setOpenId(o.id)}>#{shortId(o.id)}</button>
                    </td>
                    <td className="px-4 py-2"><span className={`pill ${STATUS_TONE[o.status]}`}>{OPS_STATUS_LABEL[o.status]}</span></td>
                    <td className="px-4 py-2 text-muted">{fmtDateTime(o.created_at)}</td>
                    <td className="px-4 py-2 text-muted">{fmtDateTime(o.delivered_at || o.cancelled_at)}</td>
                    <td className="px-4 py-2 text-right tabular-nums">{formatTotal(o.total)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        {history.hasNextPage && (
          <button type="button" className="btn btn-ghost w-fit" onClick={() => history.fetchNextPage()} disabled={history.isFetchingNextPage}>
            {history.isFetchingNextPage ? "Loading…" : "Load older orders"}
          </button>
        )}
      </section>

      <Sheet open={!!openOrder} onOpenChange={(v) => !v && setOpenId(null)} title={openOrder ? `Order #${shortId(openOrder.id)}` : "Order"} description="Read from the server. Actions are checked again by the server.">
        {openOrder && <OrderDetail order={openOrder} refMs={ref} onAction={(t) => request(openOrder, t)} busy={act.isPending} />}
      </Sheet>

      <ConfirmDialog
        open={!!confirm}
        onOpenChange={(v) => !v && setConfirm(null)}
        title={`Cancel order #${shortId(confirm?.order.id)}?`}
        body={
          confirm?.order.payment_status === "PAID"
            ? "The customer is refunded automatically. If a rider was assigned, the assignment ends."
            : "The order will not be prepared."
        }
        confirmLabel="Cancel order"
        cancelLabel="Keep order"
        busy={act.isPending}
        onConfirm={() => act.mutate(confirm)}
      />
    </div>
  );
}

function Age({ label, iso, refMs }) {
  const s = secondsSince(iso, refMs);
  if (s == null) return null;
  return (
    <span className="inline-flex items-center gap-1">
      <Clock className="size-3.5" aria-hidden="true" /> {label} {fmtDuration(s)} ago
    </span>
  );
}

function RiderLine({ order, refMs }) {
  if (order.assignment?.active) {
    return (
      <p className="flex items-center gap-1.5 text-sm text-ink">
        <Bike className="size-4 text-basil-strong" aria-hidden="true" /> Rider {shortId(order.assignment.rider_id)} accepted {fmtClock(order.assignment.assigned_at)}
      </p>
    );
  }
  if (order.status === "READY") {
    if (order.pending_offer_expires_at) {
      const left = (Date.parse(order.pending_offer_expires_at) - refMs) / 1000;
      return <p className="text-sm text-muted">Offered to a rider{left > 0 ? `, answer due in ${fmtDuration(left)}` : ", offer expiring"}.</p>;
    }
    return <p className="text-sm text-muted">Finding a rider…</p>;
  }
  return null;
}

function OrderCard({ order: o, refMs, onOpen, onAction, busy }) {
  const lane = laneOf(o);
  const prep = prepState(o, refMs);
  const pay = PAYMENT_LABEL[o.payment_status] || { label: o.payment_status, tone: "pill-neutral" };
  const actions = actionsFor(o).filter((a) => a !== "CANCELLED");
  return (
    <article className="card grid gap-3 p-4" data-testid="kitchen-order" data-order-id={o.id} data-lane={lane} aria-label={`Order ${shortId(o.id)}`}>
      <header className="flex items-start justify-between gap-2">
        <div>
          <button type="button" className="font-semibold text-ink underline-offset-2 hover:underline" onClick={onOpen}>
            #{shortId(o.id)}
          </button>
          <p className="mt-0.5 flex flex-wrap gap-x-3 text-xs text-muted">
            <Age label="placed" iso={o.created_at} refMs={refMs} />
          </p>
        </div>
        <div className="flex flex-wrap justify-end gap-1">
          <span className={`pill ${STATUS_TONE[o.status]}`}>{OPS_STATUS_LABEL[o.status]}</span>
          <span className={`pill ${pay.tone}`} data-testid="kitchen-payment">{pay.label}</span>
        </div>
      </header>
      <ul className="text-sm text-text">
        {o.items.slice(0, 4).map((it, i) => (
          <li key={`${it.name}-${i}`}>{it.quantity} × {it.name}</li>
        ))}
        {o.items.length > 4 && <li className="text-muted">+{o.items.length - 4} more</li>}
        {o.items.length === 0 && <li className="text-muted">No item details</li>}
      </ul>
      {prep && (
        <p className={`flex items-center gap-1.5 text-sm ${prep.overdue ? "font-semibold text-tomato-strong" : "text-ink"}`} data-testid="prep-timer">
          <Timer className="size-4" aria-hidden="true" />
          {prep.overdue ? `Prep overdue by ${fmtDuration(-prep.left)}` : `Prep due in ${fmtDuration(prep.left)}`}
        </p>
      )}
      <RiderLine order={o} refMs={refMs} />
      {lane === "assigned" && <p className="text-xs text-muted">Waiting for the rider to confirm pickup in their app.</p>}
      <footer className="flex flex-wrap items-center justify-between gap-2 border-t border-line pt-3">
        <span className="font-semibold tabular-nums">{formatTotal(o.total)}</span>
        <div className="flex gap-2">
          <button type="button" className="btn btn-ghost btn-sm" onClick={onOpen}>Details</button>
          {actions.map((a) => (
            <button key={a} type="button" className={a === "ACCEPTED" ? "btn btn-primary btn-sm" : "btn btn-dark btn-sm"} onClick={() => onAction(a)} disabled={busy}>
              {ACTION_LABEL[a]}
            </button>
          ))}
        </div>
      </footer>
    </article>
  );
}

function OrderDetail({ order: o, refMs, onAction, busy }) {
  const pay = PAYMENT_LABEL[o.payment_status] || { label: o.payment_status, tone: "pill-neutral" };
  const times = [
    ["Placed", o.created_at],
    ["Paid", o.paid_at],
    ["Accepted", o.accepted_at],
    ["Ready", o.ready_at],
    ["Picked up", o.picked_up_at],
    ["Delivered", o.delivered_at],
    ["Cancelled", o.cancelled_at],
  ].filter(([, t]) => t);
  const actions = actionsFor(o);
  return (
    <div className="grid gap-4 text-sm">
      <div className="flex flex-wrap gap-2">
        <span className={`pill ${STATUS_TONE[o.status]}`}>{OPS_STATUS_LABEL[o.status]}</span>
        <span className={`pill ${pay.tone}`}>{pay.label}</span>
        <span className="pill pill-neutral">version {o.version}</span>
      </div>
      <section>
        <h3 className="eyebrow mb-2">Items</h3>
        <ul className="grid gap-1">
          {o.items.map((it, i) => (
            <li key={`${it.name}-${i}`} className="flex justify-between gap-2">
              <span>{it.quantity} × {it.name}</span>
              {it.price != null && <span className="tabular-nums text-muted">{formatTotal(it.price)}</span>}
            </li>
          ))}
        </ul>
        <p className="mt-2 flex justify-between border-t border-line pt-2 font-semibold"><span>Total</span><span className="tabular-nums">{formatTotal(o.total)}</span></p>
      </section>
      <section>
        <h3 className="eyebrow mb-2">Timeline</h3>
        <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1">
          {times.map(([k, t]) => (
            <div key={k} className="contents"><dt className="text-muted">{k}</dt><dd>{fmtDateTime(t)}</dd></div>
          ))}
          <dt className="text-muted">Promised by</dt>
          <dd>{fmtDateTime(o.promised_at)}</dd>
          {o.prep_due_at && (<><dt className="text-muted">Prep due</dt><dd>{fmtDateTime(o.prep_due_at)}</dd></>)}
        </dl>
        {o.cancel_reason && <p className="mt-2 text-muted">Cancel reason: {o.cancel_reason.toLowerCase().replace(/_/g, " ")}</p>}
      </section>
      <section>
        <h3 className="eyebrow mb-2">Rider</h3>
        <RiderLine order={o} refMs={refMs} />
        {!o.assignment && o.status !== "READY" && <p className="text-muted">No rider until the order is ready.</p>}
        {o.assignment && !o.assignment.active && <p className="text-muted">Delivered by rider {shortId(o.assignment.rider_id)}.</p>}
        <p className="mt-2 text-xs text-muted">Customer details and the drop-off address aren't shared with the kitchen.</p>
      </section>
      {actions.length > 0 && (
        <div className="flex flex-wrap gap-2 border-t border-line pt-4">
          {actions.map((a) => (
            <button key={a} type="button" className={a === "CANCELLED" ? "btn btn-danger btn-sm" : a === "ACCEPTED" ? "btn btn-primary btn-sm" : "btn btn-dark btn-sm"} onClick={() => onAction(a)} disabled={busy}>
              {ACTION_LABEL[a]}
            </button>
          ))}
        </div>
      )}
      {o.status === "PLACED" && o.payment_status !== "PAID" && <p className="text-xs text-muted">Accept unlocks once the server records the payment.</p>}
    </div>
  );
}
