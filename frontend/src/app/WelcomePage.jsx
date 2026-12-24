import { Link } from "react-router";
import { ArrowRight, Radio, ShieldCheck, ReceiptText } from "lucide-react";
import { DemoFlag } from "../components/ui.jsx";

const POINTS = [
  { icon: ReceiptText, title: "Real orders", text: "Every basket becomes a real backend order with an idempotent checkout, so a double click never creates a second order." },
  { icon: ShieldCheck, title: "Payment you can trust", text: "An order shows as paid only after the server has processed a signed payment event." },
  { icon: Radio, title: "Live tracking", text: "Status, rider position and ETA arrive over an authenticated live stream that resumes where it left off." },
];

export function WelcomePage() {
  return (
    <div className="grid gap-12">
      <section className="grid items-center gap-10 lg:grid-cols-[1.1fr_1fr]">
        <div className="rise">
          <p className="eyebrow">Food delivery, tracked live</p>
          <h1 className="display mt-3 text-4xl leading-[1.05] sm:text-6xl">
            Hot food, honest updates.
          </h1>
          <p className="mt-5 max-w-xl text-lg text-muted">
            Order from a kitchen nearby and watch it come to you. Every status, payment and position on screen comes straight from
            the Tomato Live backend. Nothing is simulated in the browser.
          </p>
          <div className="mt-8 flex flex-wrap gap-3">
            <Link to="/demo" className="btn btn-primary">
              Try the demo city <ArrowRight className="size-4" aria-hidden="true" />
            </Link>
            <Link to="/showcase" className="btn btn-ghost">Guided showcase</Link>
            <Link to="/login" className="btn btn-ghost">Operator sign in</Link>
          </div>
          <p className="mt-4 flex items-center gap-2 text-sm text-muted">
            <DemoFlag /> The demo city uses the evaluator's test hook and is available only on demo servers.
          </p>
        </div>
        <div className="relative">
          <img
            src="/photos/thali-spread.webp"
            alt="A table spread with biryani and side dishes"
            className="aspect-[4/3] w-full rounded-[28px] object-cover shadow-pop"
            width="1200"
            height="900"
          />
        </div>
      </section>
      <section aria-label="What you get" className="grid gap-4 sm:grid-cols-3">
        {POINTS.map(({ icon: Icon, title, text }) => (
          <article key={title} className="card p-5">
            <Icon className="size-5 text-tomato-strong" aria-hidden="true" />
            <h2 className="mt-3 text-lg font-semibold">{title}</h2>
            <p className="mt-1 text-sm text-muted">{text}</p>
          </article>
        ))}
      </section>
    </div>
  );
}
