// Order details, payment and live tracking. The REST order (GET) gives the
// full record; the live stream gives monotone status/ETA/rider updates. When
// the stream reports a newer version, the REST record is re-read, so the two
// never disagree for long and the newer version always wins on screen.
import { useEffect, useState } from "react";
import { Link, useLocation, useParams } from "react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { ArrowLeft, Check, CreditCard, X } from "lucide-react";
import { getOrder, payWithDemoService, setOrderStatus } from "../../services/api.js";
import { useSession } from "../auth/session.js";
import { bySlug } from "./catalog.js";
import { orderSlug } from "./history.js";
import { useOrderTracking } from "../tracking/useOrderTracking.js";
import { TrackingMap } from "../tracking/TrackingMap.jsx";
import { LivePanel, UpdateLog } from "../tracking/LivePanel.jsx";
import { STEPS, STATUS_LABEL, stepIndex } from "../tracking/trackingState.js";
import { ConfirmDialog, DemoFlag, ErrorNote, fmtClock, fmtDateTime } from "../../components/ui.jsx";
import { errorText } from "../../services/errors.js";
import { formatTotal } from "../../utils/money.js";
import { useTheme } from "../../hooks/useTheme.js";
import { SupportChat } from "../support/SupportChat.jsx";

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const CANCELLABLE = new Set(["PLACED", "ACCEPTED", "READY"]);
const STEP_TIME = { PLACED: "created_at", ACCEPTED: "accepted_at", READY: "ready_at", PICKED_UP: "picked_up_at", DELIVERED: "delivered_at" };

export const PAYMENT = {
  PENDING: { label: "Awaiting payment", tone: "pill-saffron" },
  PAID: { label: "Paid", tone: "pill-basil" },
  REFUND_PENDING: { label: "Refund in progress", tone: "pill-sky" },
  REFUNDED: { label: "Refunded", tone: "pill-neutral" },
};

// liveView merges the REST order with the stream's view: whichever carries the
// higher public version decides status, payment and assignment.
export function liveView(order, track) {
  if (!order) return null;
  const t = track.order;
  if (t && track.version > order.version) {
    return { status: t.status, payment_status: t.payment_status, version: track.version, assignmentActive: !!t.assignment?.active };
  }
  return { status: order.status, payment_status: order.payment_status, version: order.version, assignmentActive: !!order.assignment?.active };
}

function Timeline({ order, status }) {
  const cur = stepIndex(status);
  return (
    <ol className="grid gap-0" aria-label="Order progress">
      {STEPS.map((st, i) => {
        const done = cur >= 0 && i < cur;
        const now = i === cur;
        const at = order[STEP_TIME[st]];
        return (
          <li key={st} className="relative flex gap-3 pb-5 last:pb-0" aria-current={now ? "step" : undefined}>
            {i < STEPS.length - 1 && <span aria-hidden="true" className={`absolute left-[11px] top-6 h-[calc(100%-1.25rem)] w-0.5 ${done ? "bg-basil" : "bg-line"}`} />}
            <span
              aria-hidden="true"
              className={`relative z-10 grid size-6 shrink-0 place-items-center rounded-full border-2 ${
                done ? "border-basil bg-basil text-white" : now ? "border-tomato bg-tomato-soft" : "border-line-strong bg-surface"
              }`}
            >
              {done ? <Check className="size-3.5" /> : now ? <span className="size-2 rounded-full bg-tomato" /> : null}
            </span>
            <div className="-mt-0.5">
              <p className={`text-sm ${now ? "font-semibold text-ink" : done ? "text-ink" : "text-muted"}`}>{STATUS_LABEL[st]}</p>
              {at && <p className="text-xs text-muted">{fmtClock(at)}</p>}
            </div>
          </li>
        );
      })}
    </ol>
  );
}

export function OrderPage({ operator = false }) {
  const { id } = useParams();
  const location = useLocation();
  const session = useSession((s) => s.session);
  const qc = useQueryClient();
  const { resolved } = useTheme();
  const [confirmCancel, setConfirmCancel] = useState(false);
  const [awaitPayUntil, setAwaitPayUntil] = useState(0);
  const valid = UUID.test(id || "");

  const q = useQuery({
    queryKey: ["order", id, session?.actorId],
    queryFn: ({ signal }) => getOrder(session.token, id, signal),
    enabled: valid && !!session,
    refetchInterval: (query) => {
      const o = query.state.data;
      return o && o.payment_status === "PENDING" && Date.now() < awaitPayUntil ? 1500 : false;
    },
  });
  const order = q.data;
  const { state: track, conn } = useOrderTracking(id, order, !!order);
  const view = liveView(order, track);

  // A newer public version on the stream → re-read the full record.
  useEffect(() => {
    if (order && track.version > order.version) qc.invalidateQueries({ queryKey: ["order", id] });
  }, [track.version, order, id, qc]);

  const pay = useMutation({
    mutationFn: () => payWithDemoService(session.token, id),
    onSuccess: (ack) => {
      if (ack.outcome === "LATE_PAYMENT_CANCELLED") toast.warning("The order was already cancelled, so this payment will be refunded automatically.");
      else if (ack.outcome === "EXTRA_PAYMENT") toast.info("This order was already paid, so the extra payment will be refunded automatically.");
      else toast.info(ack.duplicate ? "Payment already received. Checking its status…" : "Payment sent. Waiting for the server to confirm…");
      setAwaitPayUntil(Date.now() + 30000);
      qc.invalidateQueries({ queryKey: ["order", id] });
    },
  });

  const cancel = useMutation({
    mutationFn: () => setOrderStatus(session.token, id, "CANCELLED"),
    onSuccess: (o) => {
      qc.setQueryData(["order", id, session.actorId], o);
      setConfirmCancel(false);
      toast.success(o.payment_status === "REFUND_PENDING" ? "Order cancelled. Your refund is on its way." : "Order cancelled.");
    },
    onError: () => setConfirmCancel(false),
  });

  if (!valid) return <Missing operator={operator} text="That isn't a valid order link." />;
  if (q.isPending) return <OrderSkeleton />;
  if (q.error) {
    return q.error.status === 404 ? <Missing operator={operator} text={errorText(q.error)} /> : <ErrorNote error={q.error} />;
  }

  const r = bySlug(orderSlug(session.actorId, id)) || (order.restaurant_name ? { name: order.restaurant_name } : null);
  const pm = PAYMENT[view.payment_status] || { label: view.payment_status, tone: "pill-neutral" };
  const rider = track.location ? { lat: track.location.lat, lng: track.location.lng, stale: track.location.stale } : null;
  const canCancel = CANCELLABLE.has(view.status) && (session.role === "customer" || session.role === "admin");
  const canPay = !operator && session.role === "customer" && view.payment_status === "PENDING" && view.status !== "CANCELLED";
  const awaitingConfirm = canPay && Date.now() < awaitPayUntil;

  return (
    <div className="grid gap-6">
      <Link to={operator ? "/ops/orders" : "/customer/orders"} className="inline-flex w-fit items-center gap-1 text-sm text-muted hover:text-ink">
        <ArrowLeft className="size-4" aria-hidden="true" /> {operator ? "All orders" : "Your orders"}
      </Link>

      {location.state?.placed && view.payment_status === "PENDING" && view.status !== "CANCELLED" && (
        <p role="status" className="rounded-xl border border-basil/40 bg-basil-soft px-4 py-3 text-sm text-ink rise">
          {location.state.replayed
            ? "We found the order from your earlier checkout attempt. No duplicate was created."
            : "Order placed. Pay below to send it to the kitchen."}
        </p>
      )}

      <header className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <p className="eyebrow">{r ? r.name : "Order"} · #{order.id.slice(0, 8)}</p>
          <h1 className="display mt-1 text-3xl sm:text-4xl" data-testid="order-status" data-status={view.status}>
            {STATUS_LABEL[view.status] || view.status}
          </h1>
          <p className="mt-1 text-sm text-muted">
            Placed {fmtDateTime(order.created_at)} · version {view.version}
          </p>
        </div>
        <span className={`pill ${pm.tone}`} data-testid="payment-status" data-status={view.payment_status}>{pm.label}</span>
      </header>

      {view.status === "CANCELLED" && (
        <p className="rounded-xl border border-line bg-surface-2 px-4 py-3 text-sm text-ink">
          This order was cancelled{order.cancel_reason ? ` (${order.cancel_reason.toLowerCase().replace(/_/g, " ")})` : ""}.
          {view.payment_status === "REFUND_PENDING" && " Your refund is being processed."}
          {view.payment_status === "REFUNDED" && " Your payment has been refunded."}
        </p>
      )}

      {canPay && (
        <section aria-labelledby="pay-title" className="card flex flex-wrap items-center justify-between gap-4 border-saffron/50 p-5">
          <div>
            <h2 id="pay-title" className="flex items-center gap-2 font-semibold">
              <CreditCard className="size-4" aria-hidden="true" /> Pay {formatTotal(order.total)}
            </h2>
            <p className="mt-1 flex flex-wrap items-center gap-2 text-sm text-muted">
              <DemoFlag>Demo payment</DemoFlag> The server signs a test payment event. No real money moves.
            </p>
            {awaitingConfirm && <p className="mt-2 text-sm text-ink" role="status">Waiting for the server to confirm the payment…</p>}
            <ErrorNote error={pay.error} className="mt-3" />
          </div>
          <button type="button" className="btn btn-primary" onClick={() => pay.mutate()} disabled={pay.isPending || awaitingConfirm}>
            {pay.isPending ? "Sending payment…" : awaitingConfirm ? "Confirming…" : "Pay now"}
          </button>
        </section>
      )}

      {/* Phones: arrival first, then map, progress, items, log. Desktop: map
          and log on the left, live details on the right. */}
      <div className="grid gap-6 lg:grid-cols-[1fr_380px] lg:items-start">
        <div className="contents lg:grid lg:gap-6">
          <div className="order-2 lg:order-none">
            <TrackingMap pickup={order.pickup} dropoff={order.dropoff} rider={rider} status={view.status} theme={resolved} />
          </div>
          <div className="order-6 lg:order-none">
            <UpdateLog state={track} />
          </div>
        </div>
        <div className="contents lg:grid lg:gap-6">
          <div className="order-1 lg:order-none">
            <LivePanel state={track} conn={conn} />
          </div>
          <section aria-labelledby="progress-title" className="card order-3 p-5 lg:order-none">
            <h2 id="progress-title" className="eyebrow mb-4">Progress</h2>
            {view.status === "CANCELLED" ? (
              <p className="flex items-center gap-2 text-sm text-ink"><X className="size-4 text-tomato-strong" aria-hidden="true" /> Cancelled {fmtClock(order.cancelled_at)}</p>
            ) : (
              <Timeline order={order} status={view.status} />
            )}
            {(view.assignmentActive || view.status === "READY") && (
              <p className="mt-4 text-sm text-muted">{view.assignmentActive ? "A rider has been assigned." : "Finding a rider…"}</p>
            )}
          </section>
          <section aria-labelledby="items-title" className="card order-4 p-5 lg:order-none">
            <h2 id="items-title" className="eyebrow mb-3">Items</h2>
            {order.items?.length ? (
              <ul className="grid gap-1.5 text-sm">
                {order.items.map((it, i) => (
                  <li key={`${it.name}-${i}`} className="flex justify-between gap-3">
                    <span>{it.quantity} × {it.name}</span>
                    {it.price != null && <span className="tabular-nums text-muted">{formatTotal(it.price)}</span>}
                  </li>
                ))}
              </ul>
            ) : (
              <p className="text-sm text-muted">No item details on this order.</p>
            )}
            <div className="mt-3 flex justify-between border-t border-line pt-3 font-semibold">
              <span>Total</span>
              <span className="tabular-nums" data-testid="order-total">{formatTotal(order.total)}</span>
            </div>
          </section>
          <div className="order-5 lg:order-none">
            <SupportChat token={session.token} orderId={order.id} />
          </div>
          {canCancel && (
            <div className="order-5 lg:order-none">
              <ErrorNote error={cancel.error} className="mb-3" />
              <button type="button" className="btn btn-danger w-full" onClick={() => setConfirmCancel(true)}>Cancel order</button>
            </div>
          )}
        </div>
      </div>

      <ConfirmDialog
        open={confirmCancel}
        onOpenChange={setConfirmCancel}
        title="Cancel this order?"
        body={
          view.payment_status === "PAID"
            ? "The kitchen will stop preparing it, and your payment will be refunded automatically."
            : "The kitchen will not prepare it."
        }
        confirmLabel="Cancel order"
        cancelLabel="Keep order"
        busy={cancel.isPending}
        onConfirm={() => cancel.mutate()}
      />
    </div>
  );
}

function Missing({ text, operator }) {
  return (
    <section className="mx-auto max-w-lg py-16 text-center" data-testid="order-missing">
      <p className="eyebrow">Order unavailable</p>
      <h1 className="display mt-2 text-3xl">We can't show this order</h1>
      <p className="mt-3 text-muted">{text}</p>
      <Link to={operator ? "/ops/orders" : "/customer/orders"} className="btn btn-primary mt-6">{operator ? "All orders" : "Your orders"}</Link>
    </section>
  );
}

function OrderSkeleton() {
  return (
    <div className="grid gap-6" aria-busy="true" aria-label="Loading order">
      <div className="skeleton h-10 w-64" />
      <div className="grid gap-6 lg:grid-cols-[1fr_380px]">
        <div className="skeleton h-[320px]" />
        <div className="skeleton h-[320px]" />
      </div>
    </div>
  );
}
