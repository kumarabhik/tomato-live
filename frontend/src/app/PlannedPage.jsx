// Honest placeholder for role workspaces scheduled for frontend batch F2.
// It lists what the backend already supports for the role, and links nothing
// that does not work.
import { PageHeader } from "../components/ui.jsx";

const COPY = {
  restaurant: {
    title: "Kitchen workspace",
    supported: [
      "Accept a paid order, mark it ready, or cancel it (POST /api/orders/{id}/status)",
      "Read an order you received (GET /api/orders/{id})",
    ],
    gap: "The backend has no endpoint that lists a restaurant's incoming orders, so the F2 kitchen board will need an agreed list endpoint or a live order feed.",
  },
  rider: {
    title: "Rider workspace",
    supported: [
      "Start or end a shift session and send location pings",
      "See, accept or decline delivery offers",
      "Mark an assigned order picked up and delivered",
    ],
    gap: null,
  },
};

export function PlannedPage({ role }) {
  const c = COPY[role];
  return (
    <section className="mx-auto grid max-w-2xl gap-6">
      <PageHeader eyebrow="Planned for frontend batch F2" title={c.title} />
      <p className="text-muted">
        You're signed in with a real {role} token. This workspace isn't built yet. These backend actions are ready for it:
      </p>
      <ul className="card grid gap-2 p-5 text-sm">
        {c.supported.map((s) => (
          <li key={s} className="flex gap-2">
            <span aria-hidden="true" className="mt-2 size-1.5 shrink-0 rounded-full bg-tomato" />
            {s}
          </li>
        ))}
      </ul>
      {c.gap && <p className="rounded-xl border border-line bg-surface-2 p-4 text-sm text-muted">{c.gap}</p>}
    </section>
  );
}
