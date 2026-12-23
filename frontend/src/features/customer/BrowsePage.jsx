import { useMemo, useState } from "react";
import { Link } from "react-router";
import { Search, Leaf } from "lucide-react";
import { CUISINES, RESTAURANTS, restaurantActor } from "./catalog.js";
import { useCustomer } from "./useCustomer.js";
import { DemoCatalogNote } from "./DemoCatalogNote.jsx";
import { formatCents } from "../../utils/money.js";

export function filterRestaurants(list, { q, cuisine, vegOnly }) {
  const needle = q.trim().toLowerCase();
  return list.filter((r) => {
    if (cuisine && r.cuisine !== cuisine) return false;
    if (vegOnly && !r.menu.some((m) => m.veg)) return false;
    if (!needle) return true;
    return [r.name, r.cuisine, r.blurb, ...r.menu.map((m) => m.name)].some((t) => t.toLowerCase().includes(needle));
  });
}

export function BrowsePage() {
  const { demo, session } = useCustomer();
  const [q, setQ] = useState("");
  const [cuisine, setCuisine] = useState(null);
  const [vegOnly, setVegOnly] = useState(false);
  const list = useMemo(() => filterRestaurants(RESTAURANTS, { q, cuisine, vegOnly }), [q, cuisine, vegOnly]);

  return (
    <div className="grid gap-8">
      <header className="grid gap-3">
        <p className="eyebrow">{demo?.city ? `Delivering to ${session?.label} · ${demo.city}` : "Restaurants"}</p>
        <h1 className="display text-3xl sm:text-5xl">What are you hungry for?</h1>
        <DemoCatalogNote />
      </header>

      <div className="grid gap-3">
        <label className="relative block max-w-xl">
          <span className="sr-only">Search restaurants and dishes</span>
          <Search className="pointer-events-none absolute left-3.5 top-1/2 size-4 -translate-y-1/2 text-muted" aria-hidden="true" />
          <input className="input pl-10" type="search" placeholder="Search kitchens or dishes" value={q} onChange={(e) => setQ(e.target.value)} />
        </label>
        <div className="flex flex-wrap gap-2" role="group" aria-label="Filter by cuisine">
          <button type="button" className="chip" aria-pressed={cuisine === null} onClick={() => setCuisine(null)}>All</button>
          {CUISINES.map((c) => (
            <button key={c} type="button" className="chip" aria-pressed={cuisine === c} onClick={() => setCuisine(cuisine === c ? null : c)}>
              {c}
            </button>
          ))}
          <button type="button" className="chip" aria-pressed={vegOnly} onClick={() => setVegOnly(!vegOnly)}>
            <Leaf className="size-4" aria-hidden="true" /> Has vegetarian
          </button>
        </div>
      </div>

      {list.length === 0 ? (
        <p className="card p-8 text-center text-muted">No kitchens match. Try another search or clear the filters.</p>
      ) : (
        <ul className="grid gap-5 sm:grid-cols-2 lg:grid-cols-3">
          {list.map((r) => {
            const actor = restaurantActor(demo, r.slug);
            const from = Math.min(...r.menu.map((m) => m.priceCents));
            const body = (
              <>
                <img src={r.photo} alt={r.photoAlt} className="aspect-[4/3] w-full object-cover transition-transform duration-300 group-hover:scale-[1.02]" loading="lazy" width="1200" height="900" />
                <div className="grid gap-1 p-4">
                  <div className="flex items-baseline justify-between gap-2">
                    <h2 className="text-lg font-semibold">{r.name}</h2>
                    <span className="pill pill-neutral">{r.cuisine}</span>
                  </div>
                  <p className="text-sm text-muted">{r.blurb}</p>
                  <p className="mt-1 text-sm text-ink">Dishes from {formatCents(from)}</p>
                </div>
              </>
            );
            return (
              <li key={r.slug}>
                {actor ? (
                  <Link to={`/customer/r/${r.slug}`} className="card group block overflow-hidden hover:shadow-pop">
                    {body}
                  </Link>
                ) : (
                  <div className="card block overflow-hidden opacity-60" aria-disabled="true">
                    {body}
                    <p className="px-4 pb-4 text-xs text-muted">Not part of your demo city, so it isn't taking orders.</p>
                  </div>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}
