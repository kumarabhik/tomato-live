// Shown when the showcase needs a demo city and none exists in this tab.
// Creates one through the backend's EVAL_MODE actor hook; when the hook is
// off (404) it says so and points to the operator workflow instead.
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { MapPin } from "lucide-react";
import { useSession } from "../auth/session.js";
import { CITIES, createDemoCity } from "../auth/demoCity.js";
import { ErrorNote } from "../../components/ui.jsx";

export function DemoCityGate({ children }) {
  const demo = useSession((s) => s.demo);
  const setDemo = useSession((s) => s.setDemo);
  const [city, setCity] = useState(CITIES[0].id);
  const m = useMutation({ mutationFn: () => createDemoCity(city), onSuccess: setDemo });
  if (demo) return children;
  const off = m.error?.status === 404;
  return (
    <section className="card grid gap-4 p-6" aria-labelledby="gate-title" data-testid="demo-city-gate">
      <h2 id="gate-title" className="text-lg font-semibold">First, open a demo city</h2>
      <p className="max-w-2xl text-sm text-muted">
        The showcase acts as real demo accounts that the backend creates through its evaluator hook: 2 customers, 5 kitchens and 4 riders
        (capacity 2), isolated from every other demo. Their tokens stay in this browser tab.
      </p>
      <div className="flex flex-wrap gap-2" role="group" aria-label="Neighbourhood">
        {CITIES.map((c) => (
          <button key={c.id} type="button" className="chip" aria-pressed={city === c.id} onClick={() => setCity(c.id)}>
            <MapPin className="size-4" aria-hidden="true" /> {c.area}, {c.name}
          </button>
        ))}
      </div>
      {off ? (
        <p role="alert" className="rounded-xl border border-line bg-surface-2 p-4 text-sm text-ink">
          Demo accounts are turned off on this server (the evaluator hook isn't enabled), so the live showcase can't run here. The engineering
          evidence and research pages still work, and an operator can run the journey with the workflow in docs/SUBMISSION_CHECKLIST.md.
        </p>
      ) : (
        <ErrorNote error={m.error} />
      )}
      <div>
        <button type="button" className="btn btn-primary" onClick={() => m.mutate()} disabled={m.isPending || off}>
          {m.isPending ? "Creating accounts…" : "Create demo city"}
        </button>
      </div>
    </section>
  );
}
