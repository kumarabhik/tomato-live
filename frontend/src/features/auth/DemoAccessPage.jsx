// Evaluator demo access. Uses the backend's own EVAL_MODE actor hook
// (POST /api/eval/actors) to create a fresh, isolated demo cohort and signs
// in with the REAL tokens it returns. When the server runs without EVAL_MODE
// the hook answers 404 and this page says demo access is unavailable.
import { useState } from "react";
import { useNavigate } from "react-router";
import { useMutation } from "@tanstack/react-query";
import { MapPin, Store, Bike, UserRound } from "lucide-react";
import { createEvalActors } from "../../services/api.js";
import { useSession, buildDemo, demoIdentities, ROLE_HOME, ROLE_LABEL } from "./session.js";
import { RESTAURANTS } from "../customer/catalog.js";
import { DemoFlag, ErrorNote, PageHeader, fmtDateTime } from "../../components/ui.jsx";

export const CITIES = [
  { id: "blr", name: "Bengaluru", area: "Indiranagar", near: { lat: 12.9719, lng: 77.6412 } },
  { id: "bom", name: "Mumbai", area: "Bandra West", near: { lat: 19.0596, lng: 72.8295 } },
  { id: "del", name: "Delhi", area: "Hauz Khas", near: { lat: 28.5494, lng: 77.2001 } },
];

// One kitchen per demo restaurant, a few riders with two-order capacity, and
// two customers so ownership (one customer cannot see another's order) can be
// demonstrated.
export const COHORT = { riders: 4, restaurants: RESTAURANTS.length, customers: 2, rider_capacity: 2 };

const ICON = { customer: UserRound, restaurant: Store, rider: Bike };

export function DemoAccessPage() {
  const demo = useSession((s) => s.demo);
  const setDemo = useSession((s) => s.setDemo);
  const signInAsDemo = useSession((s) => s.signInAsDemo);
  const navigate = useNavigate();
  const [city, setCity] = useState(CITIES[0].id);

  const m = useMutation({
    mutationFn: () => {
      const c = CITIES.find((x) => x.id === city);
      return createEvalActors({ ...COHORT, near: c.near }).then((res) => buildDemo(res, c.near, `${c.area}, ${c.name}`));
    },
    onSuccess: (d) => setDemo(d),
  });

  const disabled = m.error?.status === 404;

  function enter(identity) {
    signInAsDemo(identity);
    navigate(ROLE_HOME[identity.role]);
  }

  return (
    <section className="grid gap-8">
      <PageHeader eyebrow="Evaluator demo mode" title="Open a demo city">
        <DemoFlag>Test hook · not for production</DemoFlag>
      </PageHeader>
      <p className="max-w-2xl text-muted">
        This creates a fresh group of real customer, kitchen and rider accounts on the backend through its evaluator hook,
        with every kitchen at the chosen neighbourhood. Orders, payments, dispatch and tracking are all real. The tokens stay
        in this browser tab only.
      </p>

      <div className="card grid gap-5 p-6">
        <fieldset>
          <legend className="text-sm font-semibold text-ink">Neighbourhood</legend>
          <div className="mt-3 flex flex-wrap gap-2">
            {CITIES.map((c) => (
              <button key={c.id} type="button" className="chip" aria-pressed={city === c.id} onClick={() => setCity(c.id)}>
                <MapPin className="size-4" aria-hidden="true" /> {c.area}, {c.name}
              </button>
            ))}
          </div>
        </fieldset>
        <p className="text-sm text-muted">
          Creates {COHORT.customers} customers, {COHORT.restaurants} kitchens and {COHORT.riders} riders (each can carry {COHORT.rider_capacity} orders).
        </p>
        {disabled ? (
          <p role="alert" className="rounded-xl border border-line bg-surface-2 p-4 text-sm text-ink">
            Demo access is turned off on this server (the evaluator hook isn't enabled). Operators can still{" "}
            <a className="font-medium text-tomato-strong underline" href="/login">sign in</a>.
          </p>
        ) : (
          <ErrorNote error={m.error} />
        )}
        <div>
          <button type="button" className="btn btn-primary" onClick={() => m.mutate()} disabled={m.isPending || disabled}>
            {m.isPending ? "Creating accounts…" : demo ? "Create a new demo city" : "Create demo city"}
          </button>
        </div>
      </div>

      {demo && (
        <section aria-labelledby="ids-title" className="grid gap-4 rise">
          <div className="flex flex-wrap items-baseline justify-between gap-2">
            <h2 id="ids-title" className="display text-2xl">Your demo accounts</h2>
            <p className="text-sm text-muted">{demo.city} · created {fmtDateTime(demo.createdAt)}</p>
          </div>
          <div className="grid gap-3 sm:grid-cols-3">
            {["customer", "restaurant", "rider"].map((role) => {
              const Icon = ICON[role];
              const list = demoIdentities(demo, role);
              return (
                <article key={role} className="card p-5">
                  <h3 className="flex items-center gap-2 text-base font-semibold">
                    <Icon className="size-4 text-tomato-strong" aria-hidden="true" /> {ROLE_LABEL[role]} ({list.length})
                  </h3>
                  <ul className="mt-3 grid gap-2">
                    {list.map((i) => (
                      <li key={i.id}>
                        <button type="button" className={role === "customer" ? "btn btn-dark btn-sm w-full" : "btn btn-ghost btn-sm w-full"} onClick={() => enter(i)}>
                          Continue as {i.label}
                        </button>
                      </li>
                    ))}
                  </ul>
                </article>
              );
            })}
          </div>
        </section>
      )}
    </section>
  );
}
