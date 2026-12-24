// How an assignment entered the rider's route, from the server's own record
// (GET /api/riders/{id}/overview -> assignments[].plan, ADR D38). The labels
// keep three different things apart:
//   - an ordinary capacity-two assignment appended first-in-first-out
//     (planner baseline_fifo / outcome BASELINE),
//   - a route-aware proposal applied by the exact Go planner,
//   - a proposal applied by the self-hosted VROOM engine.
// A VROOM request that fell back to the exact planner says so. Nothing is
// inferred beyond the fields the server returned.
export function planLabel(plan) {
  if (!plan) return { kind: "unknown", text: "No plan record", detail: "The server returned no plan information." };
  const fb = plan.metrics?.fallback;
  if (plan.planner === "baseline_fifo") {
    if (plan.outcome === "STALE_FIFO" || plan.outcome === "INVALID_FIFO") {
      return {
        kind: "fifo",
        text: "Appended in order (proposal discarded)",
        detail: `A ${plan.metrics?.proposed_engine || "route"} proposal existed but was ${plan.outcome === "STALE_FIFO" ? "stale" : "invalid"} at acceptance, so the stops were appended first-in-first-out.`,
      };
    }
    return { kind: "fifo", text: "Ordinary assignment", detail: "No route proposal: the stops were appended first-in-first-out (the evaluator baseline)." };
  }
  if (plan.planner === "vroom") {
    if (fb) return { kind: "exact", text: "VROOM requested, exact planner used", detail: `VROOM fell back (${fb}); the exact Go planner produced the sequence.` };
    return { kind: "vroom", text: `Route-optimised by VROOM${plan.outcome === "APPLIED" ? "" : ` (${plan.outcome.toLowerCase()})`}`, detail: "The self-hosted VROOM engine produced this stop sequence." };
  }
  if (plan.planner === "exact") {
    return { kind: "exact", text: `Route-optimised by the exact planner${plan.outcome === "APPLIED" ? "" : ` (${plan.outcome.toLowerCase()})`}`, detail: "The in-process exact planner enumerated the feasible stop orders." };
  }
  return { kind: "unknown", text: plan.planner, detail: `Outcome ${plan.outcome}.` };
}
