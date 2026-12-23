import { Link } from "react-router";
import { Minus, Plus, ShoppingBag } from "lucide-react";
import { useCart, cartTotal, cartCount, MAX_QTY } from "./cart.js";
import { bySlug } from "./catalog.js";
import { formatCents } from "../../utils/money.js";

export function QtyStepper({ line, onChange, disabled }) {
  return (
    <div className="inline-flex items-center rounded-full border border-line-strong" role="group" aria-label={`Quantity of ${line.name}`}>
      <button type="button" className="btn btn-icon !min-h-9 !w-9 border-0" onClick={() => onChange(line.qty - 1)} disabled={disabled} aria-label={`Remove one ${line.name}`}>
        <Minus className="size-3.5" aria-hidden="true" />
      </button>
      <span className="w-7 text-center text-sm font-semibold tabular-nums" aria-live="polite">{line.qty}</span>
      <button type="button" className="btn btn-icon !min-h-9 !w-9 border-0" onClick={() => onChange(line.qty + 1)} disabled={disabled || line.qty >= MAX_QTY} aria-label={`Add one ${line.name}`}>
        <Plus className="size-3.5" aria-hidden="true" />
      </button>
    </div>
  );
}

export function CartSummary() {
  const lines = useCart((s) => s.lines);
  const slug = useCart((s) => s.slug);
  const setQty = useCart((s) => s.setQty);
  const total = useCart(cartTotal);
  const count = useCart(cartCount);
  const r = bySlug(slug);

  return (
    <aside aria-labelledby="basket-title" className="card grid gap-4 p-5">
      <h2 id="basket-title" className="flex items-center gap-2 text-lg font-semibold">
        <ShoppingBag className="size-5" aria-hidden="true" /> Your basket
      </h2>
      {lines.length === 0 ? (
        <p className="text-sm text-muted">Your basket is empty. Add dishes from the menu.</p>
      ) : (
        <>
          {r && <p className="text-sm text-muted">From {r.name}</p>}
          <ul className="grid gap-3">
            {lines.map((l) => (
              <li key={l.id} className="flex items-center justify-between gap-3">
                <div className="min-w-0">
                  <p className="truncate text-sm font-medium text-ink">{l.name}</p>
                  <p className="text-xs text-muted">{formatCents(l.priceCents * l.qty)}</p>
                </div>
                <QtyStepper line={l} onChange={(q) => setQty(l.id, q)} />
              </li>
            ))}
          </ul>
          <div className="flex items-center justify-between border-t border-line pt-3">
            <span className="text-sm text-muted">Total ({count} item{count === 1 ? "" : "s"})</span>
            <span className="text-lg font-semibold tabular-nums text-ink">{formatCents(total)}</span>
          </div>
          <Link to="/customer/checkout" className="btn btn-primary">Go to checkout</Link>
        </>
      )}
    </aside>
  );
}
