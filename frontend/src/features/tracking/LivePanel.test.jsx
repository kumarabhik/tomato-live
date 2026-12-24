import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";
import { LivePanel } from "./LivePanel.jsx";
import { initialState, seed } from "./trackingState.js";

const order = (status, assignment = null) => ({ id: "o1", status, version: 3, total: "10.00", assignment });

describe("LivePanel rider position note", () => {
  it("says tracking ended once the order is delivered, not that a rider will appear", () => {
    const state = seed(initialState(), order("DELIVERED"));
    render(<LivePanel state={state} conn={{ phase: "finished" }} />);
    const note = screen.getByTestId("rider-pos");
    expect(note.textContent).toContain("Rider tracking ended with the order.");
    expect(note.textContent).not.toContain("appears once a rider is assigned");
  });

  it("still explains the wait before a rider is assigned", () => {
    const state = seed(initialState(), order("PAID"));
    render(<LivePanel state={state} conn={{ phase: "live" }} />);
    expect(screen.getByTestId("rider-pos").textContent).toContain("appears once a rider is assigned");
  });
});
