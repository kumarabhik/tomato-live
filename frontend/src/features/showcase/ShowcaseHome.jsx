// Showcase overview: the four ways to see Tomato Live working, each honest
// about what it is (live demo against the real API, or recorded evidence).
import { Link } from "react-router";
import { ArrowRight, FlaskConical, Gauge, Route, ListChecks } from "lucide-react";
import { PageHeader } from "../../components/ui.jsx";
import { ShowcaseNav } from "./ShowcaseNav.jsx";

const CARDS = [
  { to: "/showcase/journey", icon: Route, title: "Guided journey", tag: "Live · real API", text: "One order from checkout to delivery in twelve server-confirmed steps: payment, kitchen, async dispatch, offer, rider movement on the customer's map, ETA over SSE, pickup, delivery and released capacity." },
  { to: "/showcase/scenarios", icon: ListChecks, title: "Feature scenarios", tag: "Live · real API", text: "Idempotent checkout, payment replay, offer expiry and re-offer, full capacity and retention after pickup, the two-order route plan, rate limits, SSE recovery, grounded support and the H3 heatmap." },
  { to: "/showcase/engineering", icon: Gauge, title: "Engineering evidence", tag: "Recorded", text: "Architecture, concurrency and recovery tests, race and mutation results, load tests, surge A/B, exact planner versus VROOM and the batching benchmark, each with its source and limits." },
  { to: "/showcase/research", icon: FlaskConical, title: "Research and open source", tag: "Recorded", text: "What runs (OSRM, VROOM, redis_rate, H3, OpenTelemetry, Prometheus, the GroqCloud API and the Anthropic SDK as optional support models), what was only adapted or read (Traccar, Fleetbase, FoodMatch, MDRP), and the LaDe ML experiment that was not deployed." },
];

export function ShowcaseHome() {
  return (
    <section className="grid gap-6">
      <PageHeader eyebrow="Showcase" title="See it work, then see the evidence" />
      <ShowcaseNav />
      <p className="max-w-3xl text-muted">
        The live pages act as real demo accounts that this server creates through its evaluator hook; nothing on them is scripted or faked. The
        recorded pages show test and benchmark results exactly as committed, labelled with what kind of evidence they are.
      </p>
      <ul className="grid gap-4 md:grid-cols-2">
        {CARDS.map((c) => (
          <li key={c.to}>
            <Link to={c.to} className="card group grid h-full content-start gap-3 p-5 transition-shadow hover:shadow-[var(--shadow-lg)]">
              <span className="flex items-center gap-2">
                <c.icon className="size-5 text-tomato-strong" aria-hidden="true" />
                <span className="text-lg font-semibold">{c.title}</span>
                <span className="pill pill-neutral ml-auto">{c.tag}</span>
              </span>
              <span className="text-sm text-muted">{c.text}</span>
              <span className="flex items-center gap-1 text-sm font-medium text-ink">Open <ArrowRight className="size-4 transition-transform group-hover:translate-x-0.5 motion-reduce:transition-none" aria-hidden="true" /></span>
            </Link>
          </li>
        ))}
      </ul>
    </section>
  );
}
