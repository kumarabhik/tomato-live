// Advanced feature scenarios (F3-04): one card per scenario, one scenario at
// a time, each with a live transcript of the real requests and the server's
// answers, and a verdict derived only from those answers.
import { useRef, useState } from "react";
import { Link } from "react-router";
import { Check, CircleDashed, Info, Loader2, Play, Square, X, Ban } from "lucide-react";
import { useSession } from "../auth/session.js";
import { DemoFlag, ErrorNote, PageHeader } from "../../components/ui.jsx";
import { errorText } from "../../services/errors.js";
import { ShowcaseNav } from "./ShowcaseNav.jsx";
import { DemoCityGate } from "./DemoCityGate.jsx";
import { SCENARIOS, Unavailable, transcript } from "./scenarios.js";

const VERDICT = {
  pass: { icon: Check, text: "Server behaved as specified", tone: "pill-basil" },
  fail: { icon: X, text: "Did not behave as specified", tone: "pill-tomato" },
  observed: { icon: Info, text: "Observed (no pass/fail rule)", tone: "pill-sky" },
  unavailable: { icon: Ban, text: "Not available here", tone: "pill-neutral" },
  running: { icon: Loader2, text: "Running", tone: "pill-sky" },
  idle: { icon: CircleDashed, text: "Not run", tone: "pill-neutral" },
  error: { icon: X, text: "Could not complete", tone: "pill-tomato" },
};

export function ScenariosPage() {
  return (
    <section className="grid gap-6">
      <PageHeader eyebrow="Showcase · scenarios" title="Feature scenarios against the live backend">
        <DemoFlag>Evaluator demo · real API</DemoFlag>
      </PageHeader>
      <ShowcaseNav />
      <div className="grid max-w-3xl gap-2 text-muted">
        <p>
          Each scenario runs a short, fixed sequence of real requests as demo accounts and shows every answer. Only one runs at a time, and the
          request counts are small and fixed: nothing here can generate open-ended load.
        </p>
        <p className="text-sm">
          Recorded load tests, chaos runs and experiments are on <Link className="underline underline-offset-2" to="/showcase/engineering">Engineering evidence</Link>.
        </p>
      </div>
      <DemoCityGate>
        <ScenarioList />
      </DemoCityGate>
    </section>
  );
}

function ScenarioList() {
  const demo = useSession((s) => s.demo);
  const session = useSession((s) => s.session);
  const [active, setActive] = useState(null);
  const [results, setResults] = useState({});
  const abort = useRef(null);

  async function run(sc) {
    if (active) return;
    const ac = new AbortController();
    abort.current = ac;
    setActive(sc.id);
    const lines = [];
    const update = (patch) => setResults((r) => ({ ...r, [sc.id]: { ...r[sc.id], ...patch } }));
    update({ state: "running", lines: [], facts: null, error: null, note: null });
    const push = (l) => {
      lines.push(l);
      update({ lines: [...lines] });
    };
    try {
      const out = await sc.run({ demo, session, call: transcript(push), signal: ac.signal, note: (n) => update({ note: n }) });
      update({ state: out.verdict, facts: out.facts, note: null });
    } catch (e) {
      if (e instanceof Unavailable) update({ state: "unavailable", facts: [["Why", e.message]], note: null });
      else if (e?.name === "AbortError") update({ state: "idle", note: "Stopped." });
      else update({ state: "error", error: e, note: null });
    } finally {
      setActive(null);
    }
  }

  return (
    <ul className="grid gap-4">
      {SCENARIOS.map((sc) => (
        <ScenarioCard key={sc.id} sc={sc} res={results[sc.id]} busy={!!active} running={active === sc.id} onRun={() => run(sc)} onStop={() => abort.current?.abort()} />
      ))}
    </ul>
  );
}

function ScenarioCard({ sc, res, busy, running, onRun, onStop }) {
  const v = VERDICT[res?.state || "idle"];
  const V = v.icon;
  return (
    <li className="card grid gap-3 p-5" data-testid="scenario" data-scenario={sc.id} data-state={res?.state || "idle"}>
      <div className="flex flex-wrap items-start gap-x-3 gap-y-2">
        <div className="min-w-0 flex-1 basis-64">
          <h2 className="font-semibold">{sc.title}</h2>
          <p className="mt-1 text-sm text-muted">{sc.proves}</p>
          <p className="mt-1 text-xs text-muted">{sc.needs === "admin" ? "Needs an operator sign-in" : "Uses this tab's demo city"} · {sc.duration}</p>
        </div>
        <span className={`pill ${v.tone}`} role="status">
          <V className={`size-3.5 ${res?.state === "running" ? "animate-spin motion-reduce:animate-none" : ""}`} aria-hidden="true" /> {v.text}
        </span>
        {running ? (
          <button type="button" className="btn btn-ghost btn-sm" onClick={onStop}><Square className="size-4" aria-hidden="true" /> Stop</button>
        ) : (
          <button type="button" className="btn btn-dark btn-sm" onClick={onRun} disabled={busy} aria-label={`Run: ${sc.title}`}>
            <Play className="size-4" aria-hidden="true" /> Run
          </button>
        )}
      </div>
      {res?.note && <p className="text-sm text-ink" role="status">{res.note}</p>}
      {res?.facts && (
        <dl className="grid grid-cols-1 gap-x-4 gap-y-1 rounded-xl bg-surface-2 p-3 text-sm sm:grid-cols-[minmax(10rem,auto)_1fr]">
          {res.facts.map(([k, val]) => (
            <div key={k} className="contents">
              <dt className="text-muted">{k}</dt>
              <dd className="min-w-0 break-words font-medium text-ink">{val}</dd>
            </div>
          ))}
        </dl>
      )}
      <ErrorNote error={res?.error} />
      {res?.lines?.length > 0 && (
        <details className="text-sm" open={res.state === "running" || res.state === "error" || res.state === "fail"}>
          <summary className="cursor-pointer text-muted">Transcript ({res.lines.length} requests)</summary>
          <div className="mt-2 overflow-x-auto">
            <table className="w-full min-w-[520px] text-left text-sm">
              <thead className="text-xs text-muted">
                <tr><th scope="col" className="py-1 pr-3 font-medium">Actor</th><th scope="col" className="py-1 pr-3 font-medium">Request</th><th scope="col" className="py-1 pr-3 font-medium">Server answer</th><th scope="col" className="py-1 text-right font-medium">ms</th></tr>
              </thead>
              <tbody>
                {res.lines.map((l, i) => (
                  <tr key={i} className="border-t border-line">
                    <td className="py-1 pr-3 text-muted">{l.actor}</td>
                    <td className="py-1 pr-3">{l.label}</td>
                    <td className={`py-1 pr-3 font-mono text-xs ${l.ok ? "text-ink" : "text-tomato-strong"}`}>
                      {l.answer}{l.expected ? " (expected)" : ""}{!l.ok ? ` · ${errorText({ code: l.answer.split(" ").pop() })}` : ""}
                    </td>
                    <td className="py-1 text-right tabular-nums text-muted">{l.ms}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </details>
      )}
    </li>
  );
}
