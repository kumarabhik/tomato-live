import { useState } from "react";
import { Link, useParams } from "react-router";
import { toast } from "sonner";
import { ArrowLeft, Leaf, Plus } from "lucide-react";
import { bySlug, restaurantActor } from "./catalog.js";
import { useCart, cartCount, cartTotal } from "./cart.js";
import { useCustomer } from "./useCustomer.js";
import { CartSummary } from "./CartSummary.jsx";
import { DemoCatalogNote } from "./DemoCatalogNote.jsx";
import { ConfirmDialog } from "../../components/ui.jsx";
import { formatCents } from "../../utils/money.js";
import { NotFoundPage } from "../../app/NotFoundPage.jsx";

export function RestaurantPage() {
  const { slug } = useParams();
  const { demo } = useCustomer();
  const r = bySlug(slug);
  const add = useCart((s) => s.add);
  const replaceWith = useCart((s) => s.replaceWith);
  const cartSlug = useCart((s) => s.slug);
  const count = useCart(cartCount);
  const total = useCart(cartTotal);
  const [pending, setPending] = useState(null);

  if (!r) return <NotFoundPage />;
  const actor = restaurantActor(demo, slug);
  const other = bySlug(cartSlug);

  function onAdd(item) {
    if (!add(slug, item)) {
      setPending(item);
      return;
    }
    toast.success(`${item.name} added`, { duration: 1500 });
  }

  return (
    <div className="grid gap-8">
      <Link to="/customer" className="inline-flex w-fit items-center gap-1 text-sm text-muted hover:text-ink">
        <ArrowLeft className="size-4" aria-hidden="true" /> All kitchens
      </Link>
      <header className="grid gap-5 md:grid-cols-[1fr_1.1fr] md:items-center">
        <img src={r.photo} alt={r.photoAlt} className="aspect-[16/10] w-full rounded-3xl object-cover shadow-card" width="1200" height="900" />
        <div className="grid gap-3">
          <span className="pill pill-neutral w-fit">{r.cuisine}</span>
          <h1 className="display text-4xl sm:text-5xl">{r.name}</h1>
          <p className="text-lg text-muted">{r.blurb}</p>
          <DemoCatalogNote />
          {!actor && <p role="alert" className="text-sm text-tomato-strong">This kitchen isn't part of your demo city, so it can't take orders.</p>}
        </div>
      </header>

      <div className="grid gap-8 lg:grid-cols-[1fr_340px]">
        <section aria-labelledby="menu-title">
          <h2 id="menu-title" className="display text-2xl">Menu</h2>
          <ul className="mt-4 grid gap-3">
            {r.menu.map((m) => (
              <li key={m.id} className="card flex items-center gap-4 p-4">
                {m.photo && <img src={m.photo} alt={m.photoAlt} className="size-20 shrink-0 rounded-xl object-cover sm:size-24" loading="lazy" width="96" height="96" />}
                <div className="min-w-0 flex-1">
                  <h3 className="flex items-center gap-2 font-semibold">
                    {m.name}
                    {m.veg && (
                      <span className="text-basil-strong" title="Vegetarian">
                        <Leaf className="size-4" aria-hidden="true" />
                        <span className="sr-only">Vegetarian</span>
                      </span>
                    )}
                  </h3>
                  <p className="mt-0.5 text-sm text-muted">{m.desc}</p>
                  <p className="mt-1 text-sm font-semibold tabular-nums text-ink">{formatCents(m.priceCents)}</p>
                </div>
                <button type="button" className="btn btn-ghost btn-sm shrink-0" onClick={() => onAdd(m)} disabled={!actor} aria-label={`Add ${m.name} to basket`}>
                  <Plus className="size-4" aria-hidden="true" /> Add
                </button>
              </li>
            ))}
          </ul>
        </section>
        <div className="hidden lg:block">
          <div className="sticky top-24">
            <CartSummary />
          </div>
        </div>
      </div>

      {count > 0 && (
        <div className="sticky bottom-3 z-20 lg:hidden">
          <Link to="/customer/checkout" className="btn btn-primary w-full justify-between shadow-pop">
            <span>View basket · {count} item{count === 1 ? "" : "s"}</span>
            <span className="tabular-nums">{formatCents(total)}</span>
          </Link>
        </div>
      )}

      <ConfirmDialog
        open={!!pending}
        onOpenChange={(o) => !o && setPending(null)}
        title="Start a new basket?"
        body={`Your basket has dishes from ${other?.name || "another kitchen"}. An order comes from one kitchen, so adding this will empty it.`}
        confirmLabel="Empty basket and add"
        tone="dark"
        onConfirm={() => {
          replaceWith(slug, pending);
          toast.success(`${pending.name} added`, { duration: 1500 });
          setPending(null);
        }}
      />
    </div>
  );
}
