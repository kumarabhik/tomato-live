// Grounded support chat (F2-09) for one order, on POST /api/support/ask.
// The server answers from its own read-only tools (order, ETA, delay
// classification) and says how: "provider" (a model picked the tools and the
// intent; the server checked the result and wrote the answer),
// "deterministic_fallback" (the model failed; rules answered) or
// "deterministic" (no model configured). The label comes only from the
// server's mode and provider fields: a fallback after a GroqCloud failure is
// labelled a fallback, never a GroqCloud answer (AI-09). This component shows
// exactly what the server returned: its evidence and the tool calls it
// reports. It adds no answers, tool calls or facts of its own, and the server
// never returns model reasoning, so there is none to show.
import { useRef, useState } from "react";
import { MessageCircle, Send } from "lucide-react";
import { askSupport } from "../../services/api.js";
import { errorText } from "../../services/errors.js";
import { fmtClock } from "../../components/ui.jsx";

export const SUGGESTED = ["Where is my order?", "Why is my order late?", "Has my rider collected the order?", "What is the estimated arrival?"];
const MAX = 2000;
const TIMEOUT_MS = 20000;

// Display names for the provider ids the server reports (support.Provider.Name).
export const PROVIDER_NAMES = { groq: "GroqCloud", anthropic: "Anthropic" };
export const providerName = (id) => PROVIDER_NAMES[id] || (id ? String(id) : "The AI model");
const reasonText = (r) => (r || "unavailable").toLowerCase().replace(/_/g, " ");

// describeMode maps the server's answer to a label, pill tone and note.
export function describeMode(a) {
  if (a.mode === "provider") {
    const name = providerName(a.provider);
    return {
      label: a.provider && PROVIDER_NAMES[a.provider] ? `${name}-assisted answer` : "AI-assisted answer",
      tone: "pill-sky",
      note: `${name}${a.model ? ` (${a.model})` : ""} chose which order lookups to run and what the question asks. The server checked that against its records and wrote this answer from the order data.`,
    };
  }
  if (a.mode === "deterministic_fallback") {
    return {
      label: "Fallback answer",
      tone: "pill-saffron",
      note: `${providerName(a.provider)} didn't give a usable reply (${reasonText(a.fallback_reason)}), so the server's rules answered from the order data. No AI model shaped this answer.`,
    };
  }
  if (a.mode === "deterministic") {
    return { label: "Rules-based answer", tone: "pill-neutral", note: "No AI model is configured on this server. Its rules answered from the order data." };
  }
  return { label: String(a.mode || "Answer"), tone: "pill-neutral", note: "" };
}

function fmtValue(v) {
  if (v == null) return "—";
  if (typeof v === "object") return JSON.stringify(v);
  return String(v);
}

export function SupportChat({ token, orderId }) {
  const [text, setText] = useState("");
  const [msgs, setMsgs] = useState([]); // {id, role: "user"|"answer"|"error", text, answer?}
  const [busy, setBusy] = useState(false);
  const ctl = useRef(null);
  const listRef = useRef(null);

  async function ask(question) {
    const q = question.trim();
    if (!q || busy) return;
    if ([...q].length > MAX) return;
    const id = Date.now();
    setMsgs((m) => [...m, { id, role: "user", text: q }]);
    setText("");
    setBusy(true);
    const c = new AbortController();
    ctl.current = c;
    const timer = setTimeout(() => c.abort(), TIMEOUT_MS);
    try {
      const a = await askSupport(token, { orderId, question: q }, c.signal);
      setMsgs((m) => [...m, { id: id + 1, role: "answer", answer: a }]);
    } catch (e) {
      const msg = e?.name === "AbortError" ? `No answer within ${TIMEOUT_MS / 1000} s. Nothing was changed; you can ask again.` : e?.status === 503 || e?.status === 501 ? "Support isn't available on this server right now." : errorText(e);
      setMsgs((m) => [...m, { id: id + 1, role: "error", text: msg }]);
    } finally {
      clearTimeout(timer);
      setBusy(false);
      requestAnimationFrame(() => listRef.current?.lastElementChild?.scrollIntoView?.({ block: "nearest" }));
    }
  }

  const over = [...text].length > MAX;
  return (
    <section aria-labelledby="support-title" className="card grid gap-3 p-5" data-testid="support-chat">
      <h2 id="support-title" className="flex items-center gap-2 font-semibold"><MessageCircle className="size-4" aria-hidden="true" /> Ask about this order</h2>
      <p className="text-xs text-muted">Answers come only from this order's live server data. Support can't cancel, refund or change orders.</p>
      {msgs.length > 0 && (
        <ol ref={listRef} className="grid max-h-[420px] gap-3 overflow-y-auto" aria-live="polite" aria-busy={busy} aria-label="Conversation">
          {msgs.map((m) => (
            <li key={m.id} className={m.role === "user" ? "justify-self-end rounded-2xl bg-ink px-3 py-2 text-sm text-bg" : ""}>
              {m.role === "user" && m.text}
              {m.role === "error" && <p role="alert" className="rounded-xl border border-tomato/40 bg-tomato-soft px-3 py-2 text-sm">{m.text}</p>}
              {m.role === "answer" && <Answer a={m.answer} />}
            </li>
          ))}
          {busy && <li role="status" className="text-sm text-muted" data-testid="support-loading">Checking the order…</li>}
        </ol>
      )}
      <div className="flex flex-wrap gap-2" aria-label="Suggested questions">
        {SUGGESTED.map((s) => (
          <button key={s} type="button" className="chip" onClick={() => ask(s)} disabled={busy}>{s}</button>
        ))}
      </div>
      <form className="flex gap-2" onSubmit={(e) => { e.preventDefault(); ask(text); }}>
        <label className="sr-only" htmlFor="support-q">Your question</label>
        <input id="support-q" className="input" value={text} onChange={(e) => setText(e.target.value)} placeholder="Ask a question about this order" maxLength={MAX * 2} aria-invalid={over} aria-describedby="support-count" />
        <button type="submit" className="btn btn-dark" disabled={busy || !text.trim() || over} aria-label="Send question"><Send className="size-4" aria-hidden="true" /></button>
      </form>
      <p id="support-count" className={`text-right text-xs ${over ? "text-tomato-strong" : "text-muted"}`}>{over ? `Too long: ${[...text].length} of ${MAX} characters` : text ? `${[...text].length} / ${MAX}` : ""}</p>
    </section>
  );
}

function Answer({ a }) {
  const mode = describeMode(a);
  return (
    <div className="grid gap-2 rounded-2xl border border-line bg-surface-2 p-3 text-sm" data-testid="support-answer" data-mode={a.mode} data-provider={a.mode === "provider" ? a.provider || "" : ""}>
      <div className="flex flex-wrap items-center gap-2">
        <span className={`pill ${mode.tone}`}>{mode.label}</span>
        <span className="text-xs text-muted">as of {fmtClock(a.as_of)}</span>
      </div>
      <p className="whitespace-pre-line text-ink">{a.answer}</p>
      {a.unverifiable_claims?.length > 0 && (
        <p className="text-xs text-muted">Your question mentioned: {a.unverifiable_claims.map((c) => c.toLowerCase().replace(/_/g, " ")).join(", ")}. The server doesn't confirm these unless its records show them; where its records disagree, the answer says so.</p>
      )}
      {mode.note && <p className="text-xs text-muted">{mode.note}</p>}
      {(a.evidence?.length > 0 || a.tool_calls?.length > 0) && (
        <details className="text-xs">
          <summary className="cursor-pointer text-muted">What this answer is based on</summary>
          {a.evidence?.length > 0 && (
            <dl className="mt-2 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
              {a.evidence.map((e, i) => (
                <div key={i} className="contents"><dt className="text-muted">{e.fact}</dt><dd className="break-words">{fmtValue(e.value)} <span className="text-muted">({e.source}{e.observed_at ? `, ${fmtClock(e.observed_at)}` : ""})</span></dd></div>
              ))}
            </dl>
          )}
          {a.tool_calls?.length > 0 && (
            <ul className="mt-2 grid gap-0.5" aria-label="Tool calls the server reported">
              {a.tool_calls.map((t, i) => <li key={i}>{t.name} — called by {t.caller}, {t.outcome}, {t.duration_ms} ms</li>)}
            </ul>
          )}
        </details>
      )}
    </div>
  );
}
