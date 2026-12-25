// Operations copilot (COPILOT-06/07), on POST /api/admin/copilot/ask. The
// server answers from fixed read-only tools (overview, queue, delay, rider
// supply, surge, process counters). This panel shows exactly what it
// returned: the mode label (reusing the support chat's describeMode, so a
// fallback is never labelled a model answer), facts with source and time,
// values the server could not measure, and advisory recommendations. It has
// no buttons that change dispatch, payments, assignments or surge.
import { useRef, useState } from "react";
import { Sparkles, Send } from "lucide-react";
import { askOpsCopilot } from "../../services/api.js";
import { errorText } from "../../services/errors.js";
import { fmtClock } from "../../components/ui.jsx";
import { describeMode } from "../support/SupportChat.jsx";

export const OPS_SUGGESTED = [
  "Why are orders waiting?",
  "Summarize dispatch health.",
  "Which regions have a rider shortage?",
  "Are workers experiencing failures?",
  "Explain current delay reasons.",
];
const MAX = 500;
const TIMEOUT_MS = 20000;

const fmtValue = (v) => (v == null ? "—" : typeof v === "object" ? JSON.stringify(v) : String(v));
const label = (s) => String(s).toLowerCase().replace(/_/g, " ");

export function OpsCopilot({ token, window, cohort }) {
  const [text, setText] = useState("");
  const [state, setState] = useState({ phase: "idle" }); // idle | loading | answer | error | disabled
  const ctl = useRef(null);

  async function ask(question) {
    const q = question.trim();
    if (!q || state.phase === "loading" || [...q].length > MAX) return;
    ctl.current?.abort();
    const c = new AbortController();
    ctl.current = c;
    const timer = setTimeout(() => c.abort(), TIMEOUT_MS);
    setState({ phase: "loading", question: q });
    try {
      const a = await askOpsCopilot(token, { question: q, window, cohort }, c.signal);
      setState({ phase: "answer", question: q, answer: a });
    } catch (e) {
      if (e?.status === 404) setState({ phase: "disabled" });
      else setState({ phase: "error", question: q, text: e?.name === "AbortError" ? `No answer within ${TIMEOUT_MS / 1000} s. Nothing was changed; you can ask again.` : errorText(e) });
    } finally {
      clearTimeout(timer);
    }
  }

  const busy = state.phase === "loading";
  const over = [...text].length > MAX;
  return (
    <section aria-labelledby="copilot-title" className="card grid gap-3 p-5" data-testid="ops-copilot">
      <h2 id="copilot-title" className="flex items-center gap-2 font-semibold"><Sparkles className="size-4" aria-hidden="true" /> Operations copilot</h2>
      <p className="text-xs text-muted">Read-only. Answers come from this server's measurements for the selected window{cohort ? " and cohort" : ""}. Recommendations are advisory; the copilot can't change dispatch, payments, assignments or surge.</p>
      {state.phase === "disabled" ? (
        <p role="status" className="text-sm text-muted" data-testid="copilot-disabled">The operations copilot isn't enabled on this server.</p>
      ) : (
        <>
          <div className="flex flex-wrap gap-2" aria-label="Suggested questions">
            {OPS_SUGGESTED.map((s) => <button key={s} type="button" className="chip" onClick={() => ask(s)} disabled={busy}>{s}</button>)}
          </div>
          <form className="flex gap-2" onSubmit={(e) => { e.preventDefault(); ask(text); setText(""); }}>
            <label className="sr-only" htmlFor="copilot-q">Operations question</label>
            <input id="copilot-q" className="input" value={text} onChange={(e) => setText(e.target.value)} placeholder="Ask about dispatch, riders, queues or delays" aria-invalid={over} />
            <button type="submit" className="btn btn-dark" disabled={busy || !text.trim() || over} aria-label="Ask the copilot"><Send className="size-4" aria-hidden="true" /></button>
          </form>
          {over && <p className="text-right text-xs text-tomato-strong">Too long: {[...text].length} of {MAX} characters</p>}
          <div aria-live="polite" aria-busy={busy}>
            {busy && <p role="status" className="text-sm text-muted" data-testid="copilot-loading">Reading measurements for “{state.question}”…</p>}
            {state.phase === "error" && <p role="alert" className="rounded-xl border border-tomato/40 bg-tomato-soft px-3 py-2 text-sm">{state.text}</p>}
            {state.phase === "answer" && <CopilotAnswer q={state.question} a={state.answer} />}
          </div>
        </>
      )}
    </section>
  );
}

function CopilotAnswer({ q, a }) {
  const mode = describeMode(a);
  const note = mode.note.replace(/order lookups/g, "operations tools").replace(/the order data/g, "its measurements").replace(/its records/g, "its measurements");
  return (
    <div className="grid gap-2 rounded-2xl border border-line bg-surface-2 p-3 text-sm" data-testid="copilot-answer" data-mode={a.mode} data-provider={a.mode === "provider" ? a.provider || "" : ""}>
      <p className="text-xs text-muted">Q: {q}</p>
      <div className="flex flex-wrap items-center gap-2">
        <span className={`pill ${mode.tone}`}>{mode.label}</span>
        <span className="text-xs text-muted">as of {fmtClock(a.as_of)} · window {a.window}{a.cohort_id ? " · cohort filter" : ""}</span>
      </div>
      <p className="whitespace-pre-line text-ink">{a.answer}</p>
      {a.unverifiable_claims?.length > 0 && <p className="text-xs text-muted">Your question asserted: {a.unverifiable_claims.map(label).join(", ")}. The copilot doesn't confirm these from one metric.</p>}
      {a.unknowns?.length > 0 && (
        <div data-testid="copilot-unknowns"><p className="text-xs font-medium">Not measured</p><ul className="text-xs text-muted">{a.unknowns.map((u) => <li key={u}>• {u}</li>)}</ul></div>
      )}
      {a.recommendations?.length > 0 && (
        <div data-testid="copilot-recs"><p className="text-xs font-medium">Advisory recommendations</p><ul className="text-xs">{a.recommendations.map((r) => <li key={r}>• {r}</li>)}</ul></div>
      )}
      {note && <p className="text-xs text-muted">{note}</p>}
      {(a.facts?.length > 0 || a.tool_calls?.length > 0) && (
        <details className="text-xs">
          <summary className="cursor-pointer text-muted">Metrics this answer is based on</summary>
          {a.facts?.length > 0 && (
            <dl className="mt-2 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1" data-testid="copilot-facts">
              {a.facts.map((f, i) => <div key={i} className="contents"><dt className="text-muted">{label(f.fact)}</dt><dd className="break-words tabular-nums">{fmtValue(f.value)} <span className="text-muted">({f.source}{f.observed_at ? `, ${fmtClock(f.observed_at)}` : ""})</span></dd></div>)}
            </dl>
          )}
          {a.tool_calls?.length > 0 && <ul className="mt-2 grid gap-0.5" aria-label="Tools the server ran">{a.tool_calls.map((t, i) => <li key={i}>{t.name}: requested by {t.caller}, {t.ok ? "ok" : "failed"}</li>)}</ul>}
        </details>
      )}
    </div>
  );
}
