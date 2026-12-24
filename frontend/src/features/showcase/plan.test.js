import { describe, expect, it } from "vitest";
import { planLabel } from "./plan.js";

describe("planLabel", () => {
  it("separates ordinary, exact and VROOM plans", () => {
    expect(planLabel({ planner: "baseline_fifo", outcome: "BASELINE" }).kind).toBe("fifo");
    expect(planLabel({ planner: "exact", outcome: "APPLIED" }).text).toBe("Route-optimised by the exact planner");
    expect(planLabel({ planner: "vroom", outcome: "APPLIED" }).text).toBe("Route-optimised by VROOM");
  });
  it("never credits VROOM for a fallback", () => {
    const l = planLabel({ planner: "vroom", outcome: "APPLIED", metrics: { fallback: "timeout" } });
    expect(l.kind).toBe("exact");
    expect(l.text).toMatch(/exact planner used/);
  });
  it("reports discarded proposals as FIFO", () => {
    const l = planLabel({ planner: "baseline_fifo", outcome: "STALE_FIFO", metrics: { proposed_engine: "vroom" } });
    expect(l.kind).toBe("fifo");
    expect(l.detail).toMatch(/vroom proposal/);
  });
  it("handles a missing plan", () => {
    expect(planLabel(undefined).kind).toBe("unknown");
  });
});
