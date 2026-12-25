import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";

vi.mock("../../services/api.js", () => ({ askOpsCopilot: vi.fn() }));
import { askOpsCopilot } from "../../services/api.js";
import { OPS_SUGGESTED, OpsCopilot } from "./OpsCopilot.jsx";

const base = {
  as_of: "2026-12-25T10:00:00Z", window: "1h", cohort_id: null, intent: "ORDERS_WAITING",
  answer: "2 READY orders have no rider.",
  facts: [{ fact: "ready_unassigned", value: 2, source: "get_dispatch_summary", observed_at: null }],
  unknowns: ["rider presence (Redis unavailable)"],
  recommendations: ["Advisory: check rider supply in the affected cohort."],
  unverifiable_claims: [],
  tool_calls: [{ name: "get_dispatch_summary", caller: "model", ok: true }],
};

afterEach(() => { cleanup(); vi.clearAllMocks(); });

describe("OpsCopilot", () => {
  it("offers the five operations questions and sends window and cohort", async () => {
    askOpsCopilot.mockResolvedValue({ ...base, mode: "provider", provider: "groq", model: "openai/gpt-oss-20b", fallback_reason: null });
    render(<OpsCopilot token="t" window="15m" cohort="c1" />);
    for (const q of OPS_SUGGESTED) expect(screen.getByRole("button", { name: q })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Why are orders waiting?" }));
    expect(screen.getByTestId("copilot-loading")).toBeTruthy();
    const a = await screen.findByTestId("copilot-answer");
    expect(askOpsCopilot).toHaveBeenCalledWith("t", { question: "Why are orders waiting?", window: "15m", cohort: "c1" }, expect.anything());
    expect(a.dataset.mode).toBe("provider");
    expect(a.textContent).toContain("GroqCloud-assisted answer");
    expect(a.textContent).toContain("operations tools");
    expect(screen.getByTestId("copilot-facts").textContent).toContain("ready unassigned");
    expect(screen.getByTestId("copilot-facts").textContent).toContain("get_dispatch_summary");
    expect(screen.getByTestId("copilot-unknowns").textContent).toContain("Redis unavailable");
    expect(screen.getByTestId("copilot-recs").textContent).toContain("Advisory:");
  });

  it("labels a provider failure as a fallback, never as a GroqCloud answer", async () => {
    askOpsCopilot.mockResolvedValue({ ...base, mode: "deterministic_fallback", provider: "groq", model: "openai/gpt-oss-20b", fallback_reason: "MALFORMED_OUTPUT" });
    render(<OpsCopilot token="t" window="1h" />);
    fireEvent.click(screen.getByRole("button", { name: "Summarize dispatch health." }));
    const a = await screen.findByTestId("copilot-answer");
    expect(a.textContent).toContain("Fallback answer");
    expect(a.textContent).toContain("malformed output");
    expect(a.textContent).not.toContain("GroqCloud-assisted");
    expect(a.dataset.provider).toBe("");
  });

  it("labels the rules-only mode", async () => {
    askOpsCopilot.mockResolvedValue({ ...base, mode: "deterministic", provider: null, model: null, fallback_reason: null });
    render(<OpsCopilot token="t" window="1h" />);
    fireEvent.click(screen.getByRole("button", { name: "Explain current delay reasons." }));
    expect((await screen.findByTestId("copilot-answer")).textContent).toContain("Rules-based answer");
  });

  it("says the copilot is off when the server answers 404 (flag off or evaluator mode)", async () => {
    askOpsCopilot.mockRejectedValue(Object.assign(new Error("not found"), { status: 404, code: "NOT_FOUND" }));
    render(<OpsCopilot token="t" window="1h" />);
    fireEvent.click(screen.getByRole("button", { name: "Are workers experiencing failures?" }));
    expect((await screen.findByTestId("copilot-disabled")).textContent).toContain("isn't enabled");
    expect(screen.queryByRole("button", { name: "Are workers experiencing failures?" })).toBeNull();
  });

  it("shows server errors without inventing an answer", async () => {
    askOpsCopilot.mockRejectedValue(Object.assign(new Error("x"), { status: 403, code: "FORBIDDEN" }));
    render(<OpsCopilot token="t" window="1h" />);
    fireEvent.click(screen.getByRole("button", { name: "Which regions have a rider shortage?" }));
    expect((await screen.findByRole("alert")).textContent).toContain("not allowed");
    expect(screen.queryByTestId("copilot-answer")).toBeNull();
  });

  it("rejects over-long questions before sending", async () => {
    render(<OpsCopilot token="t" window="1h" />);
    fireEvent.change(screen.getByLabelText("Operations question"), { target: { value: "a".repeat(501) } });
    expect(screen.getByRole("button", { name: "Ask the copilot" }).disabled).toBe(true);
    await waitFor(() => expect(askOpsCopilot).not.toHaveBeenCalled());
  });
});
