// Cohort filter (evaluator cohorts). Kept in the URL query (?cohort=<uuid>)
// so a view can be shared; it is an id, not a credential. The server checks
// it: only operators may filter by cohort.
import { useState } from "react";
import { useSearchParams } from "react-router";
import { UUID } from "./useOpsData.js";

export function useCohort() {
  const [params, setParams] = useSearchParams();
  const c = params.get("cohort");
  const value = c && UUID.test(c) ? c.toLowerCase() : null;
  const set = (v) => {
    const next = new URLSearchParams(params);
    if (v) next.set("cohort", v);
    else next.delete("cohort");
    setParams(next, { replace: true });
  };
  return [value, set];
}

export function CohortFilter({ value, onChange }) {
  const [text, setText] = useState(value || "");
  const bad = text.trim() !== "" && !UUID.test(text.trim());
  return (
    <form
      className="flex flex-wrap items-end gap-2"
      onSubmit={(e) => {
        e.preventDefault();
        if (!bad) onChange(text.trim().toLowerCase() || null);
      }}
    >
      <label className="field">
        <span className="!text-xs !font-medium !text-muted">Cohort (optional)</span>
        <input className="input !min-h-9 w-[19rem] max-w-full font-mono text-xs" placeholder="all cohorts" value={text} onChange={(e) => setText(e.target.value)} aria-invalid={bad} spellCheck="false" autoComplete="off" />
      </label>
      <button type="submit" className="btn btn-ghost btn-sm" disabled={bad}>Apply</button>
      {value && <button type="button" className="btn btn-ghost btn-sm" onClick={() => { setText(""); onChange(null); }}>Clear</button>}
      {bad && <p className="w-full text-xs text-tomato-strong">A cohort id is a UUID.</p>}
    </form>
  );
}
