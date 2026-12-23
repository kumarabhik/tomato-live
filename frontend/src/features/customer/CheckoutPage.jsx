import { useState } from "react";
import { Link, useNavigate } from "react-router";
import { useMutation } from "@tanstack/react-query";
import { ShieldCheck } from "lucide-react";
import { createOrder } from "../../services/api.js";
import { useCart, cartTotal } from "./cart.js";
import { bySlug, restaurantActor } from "./catalog.js";
import { useCustomer } from "./useCustomer.js";
import { rememberOrder } from "./history.js";
import { QtyStepper } from "./CartSummary.jsx";
import { DropoffPicker } from "./DropoffPicker.jsx";
import { ErrorNote, PageHeader } from "../../components/ui.jsx";
import { formatCents, toWire } from "../../utils/money.js";
import { checkoutKey, clearCheckoutKey } from "../../utils/idempotency.js";
import { useTheme } from "../../hooks/useTheme.js";

// buildOrderBody: the exact request sent to POST /api/orders. The total is the
// exact sum of unit price × quantity (integer cents), so it is valid in both
// EVAL_MODE and normal mode. Omitting dropoff lets the server use the
// customer's saved (seeded) location.
export function buildOrderBody(restaurantId, lines, dropoff) {
  const body = {
    restaurant_id: restaurantId,
    total: toWire(lines.reduce((a, l) => a + l.priceCents * l.qty, 0)),
    items: lines.map((l) => ({ name: l.name, quantity: l.qty, price: toWire(l.priceCents) })),
  };
  if (dropoff) body.dropoff = { lat: dropoff.lat, lng: dropoff.lng };
  return body;
}

export function CheckoutPage() {
  const { session, demo } = useCustomer();
  const lines = useCart((s) => s.lines);
  const slug = useCart((s) => s.slug);
  const setQty = useCart((s) => s.setQty);
  const clear = useCart((s) => s.clear);
  const total = useCart(cartTotal);
  const navigate = useNavigate();
  const { resolved } = useTheme();
  const [mode, setMode] = useState("saved");
  const [pin, setPin] = useState(null);
  const r = bySlug(slug);
  const actor = restaurantActor(demo, slug);

  const m = useMutation({
    mutationFn: () => {
      const body = buildOrderBody(actor.id, lines, mode === "pin" ? pin : null);
      // Same basket → same key, so a retry after a timeout or error replays
      // the original order instead of creating another.
      const key = checkoutKey(session.actorId, body);
      return createOrder(session.token, body, key);
    },
    onSuccess: ({ order, replayed }) => {
      rememberOrder(session.actorId, { id: order.id, slug, placedAt: order.created_at });
      clearCheckoutKey(session.actorId);
      clear();
      navigate(`/customer/orders/${order.id}`, { state: { placed: true, replayed } });
    },
  });

  if (lines.length === 0) {
    return (
      <section className="mx-auto grid max-w-lg gap-4 py-10 text-center">
        <h1 className="display text-3xl">Your basket is empty</h1>
        <p className="text-muted">Pick a kitchen and add a few dishes first.</p>
        <Link to="/customer" className="btn btn-primary mx-auto">Browse kitchens</Link>
      </section>
    );
  }

  const canPlace = !!actor && (mode === "saved" || !!pin) && !m.isPending;

  return (
    <div className="grid gap-8">
      <PageHeader eyebrow="Checkout" title={r ? `Your order from ${r.name}` : "Your order"} />
      <div className="grid gap-6 lg:grid-cols-[1fr_360px]">
        <div className="grid gap-6">
          <section aria-labelledby="items-title" className="card p-5">
            <h2 id="items-title" className="text-lg font-semibold">Items</h2>
            <ul className="mt-4 grid gap-4">
              {lines.map((l) => (
                <li key={l.id} className="grid grid-cols-[1fr_auto] items-center gap-x-4 gap-y-2 sm:grid-cols-[1fr_auto_6rem]">
                  <div>
                    <p className="font-medium text-ink">{l.name}</p>
                    <p className="text-sm text-muted">{formatCents(l.priceCents)} each</p>
                  </div>
                  <span className="text-right font-semibold tabular-nums sm:order-3">{formatCents(l.priceCents * l.qty)}</span>
                  <div className="sm:order-2">
                    <QtyStepper line={l} onChange={(q) => setQty(l.id, q)} disabled={m.isPending} />
                  </div>
                </li>
              ))}
            </ul>
          </section>

          <section aria-labelledby="dropoff-title" className="card grid gap-4 p-5">
            <h2 id="dropoff-title" className="text-lg font-semibold">Deliver to</h2>
            <div className="grid gap-2" role="radiogroup" aria-labelledby="dropoff-title">
              <label className="flex cursor-pointer items-start gap-3 rounded-xl border border-line p-3 has-[:checked]:border-ink">
                <input type="radio" name="dropoff" className="mt-1 accent-[var(--tomato)]" checked={mode === "saved"} onChange={() => setMode("saved")} />
                <span>
                  <span className="block font-medium text-ink">My saved address</span>
                  <span className="block text-sm text-muted">The address on your demo account, held by the server.</span>
                </span>
              </label>
              <label className="flex cursor-pointer items-start gap-3 rounded-xl border border-line p-3 has-[:checked]:border-ink">
                <input type="radio" name="dropoff" className="mt-1 accent-[var(--tomato)]" checked={mode === "pin"} onChange={() => setMode("pin")} />
                <span>
                  <span className="block font-medium text-ink">Choose on the map</span>
                  <span className="block text-sm text-muted">Drop a pin where the rider should deliver.</span>
                </span>
              </label>
            </div>
            {mode === "pin" && <DropoffPicker center={demo?.near || { lat: 12.9719, lng: 77.6412 }} value={pin} onChange={setPin} theme={resolved} />}
          </section>
        </div>

        <aside className="lg:sticky lg:top-24 lg:self-start">
          <div className="card grid gap-4 p-5">
            <div className="flex items-center justify-between">
              <span className="text-muted">Total</span>
              <span className="display text-3xl tabular-nums" data-testid="checkout-total">{formatCents(total)}</span>
            </div>
            <p className="text-sm text-muted">You'll pay on the next screen. The order goes to the kitchen once payment is confirmed.</p>
            <ErrorNote error={m.error} />
            {m.error && m.error.code !== "IDEMPOTENCY_KEY_CONFLICT" && (
              <p className="text-xs text-muted">Trying again is safe. It reuses this checkout's key, so it won't create a second order.</p>
            )}
            <button type="button" className="btn btn-primary" disabled={!canPlace} onClick={() => m.mutate()}>
              {m.isPending ? "Placing order…" : m.error ? "Try again" : "Place order"}
            </button>
            <p className="flex items-center gap-2 text-xs text-muted">
              <ShieldCheck className="size-4 shrink-0" aria-hidden="true" /> One order per checkout, however many times you press the button.
            </p>
          </div>
        </aside>
      </div>
    </div>
  );
}
