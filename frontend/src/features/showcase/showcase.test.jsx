// F3 showcase tests with scripted backends (UI and logic). The live journey
// and scenarios against the real API are covered by tests/e2e/f3-showcase.spec.js.
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { fakeBackend, renderApp, signIn, resetStores, json, demoState } from "../../test/harness.jsx";
import { useSession } from "../auth/session.js";
import { ApiError } from "../../services/api.js";
import { waitUntil, WaitTimeout } from "./poll.js";
import { transcript, SCENARIOS } from "./scenarios.js";
import { createDriver } from "./driver.js";
import { tourOrderBody } from "./journey.js";
import { CLASSES, K6_STEPS, MUTATIONS } from "../evidence/evidence.js";

beforeEach(() => resetStores());
afterEach(() => vi.unstubAllGlobals());

describe("waitUntil", () => {
  it("returns the first truthy probe value", async () => {
    let n = 0;
    const v = await waitUntil(async () => (++n === 3 ? "ok" : null), { everyMs: 1 });
    expect(v).toBe("ok");
    expect(n).toBe(3);
  });
  it("times out instead of inventing a result", async () => {
    let t = 0;
    await expect(waitUntil(async () => null, { everyMs: 1, timeoutMs: 5, now: () => (t += 3) })).rejects.toBeInstanceOf(WaitTimeout);
  });
});

describe("transcript", () => {
  it("records answers and returns expected errors instead of throwing", async () => {
    const lines = [];
    const call = transcript((l) => lines.push(l), () => 0);
    await call("A", "ok", async () => 1);
    const e = await call("A", "expected", async () => { throw new ApiError(409, "OFFER_EXPIRED", "x"); }, { expect: ["OFFER_EXPIRED"] });
    expect(e).toBeInstanceOf(ApiError);
    await expect(call("A", "unexpected", async () => { throw new ApiError(500, "BOOM", "x"); })).rejects.toThrow();
    expect(lines.map((l) => [l.answer, l.ok])).toEqual([["OK", true], ["409 OFFER_EXPIRED", true], ["500 BOOM", false]]);
  });
});

describe("tour order body", () => {
  it("is an exact total of the line items for the bound kitchen", () => {
    const b = tourOrderBody("r1");
    expect(b.restaurant_id).toBe("r1");
    expect(b.total).toBe(b.items[0].price * b.items[0].quantity);
  });
});

describe("rider simulator", () => {
  it("opens a session, pings with increasing seq toward the server's next stop, and flags arrival", async () => {
    vi.useFakeTimers();
    const pings = [];
    const stop = { position: 1, type: "PICKUP", order_id: "o1", lat: 12.9725, lng: 77.6412 };
    const api = {
      startLocationSession: vi.fn(async () => ({ token: "sess", session_epoch: 7 })),
      riderRoute: vi.fn(async () => ({ route: { route_version: 1, stops: [stop] }, geometry: { source: "none" } })),
      sendLocation: vi.fn(async (tok, id, s) => { pings.push({ tok, id, ...s }); return {}; }),
    };
    const states = [];
    const d = createDriver({ rider: { id: "d1", token: "tok-d1" }, start: { lat: 12.9719, lng: 77.6412 }, onChange: (s) => states.push(s), api, tickMs: 1000 });
    d.setSpeed("x10");
    await d.begin();
    for (let i = 0; i < 4; i += 1) await vi.advanceTimersByTimeAsync(1000);
    d.stop();
    vi.useRealTimers();
    expect(api.startLocationSession).toHaveBeenCalledWith("tok-d1", "d1");
    expect(pings.every((p) => p.tok === "sess" && p.id === "d1")).toBe(true);
    expect(pings.map((p) => p.seq)).toEqual(pings.map((_, i) => i + 1));
    expect(states.some((s) => s.arrived && s.next?.type === "PICKUP")).toBe(true);
    expect(states.at(-1).running).toBe(false);
  });
});

describe("evidence data", () => {
  it("labels every class and keeps recorded numbers", () => {
    expect(Object.keys(CLASSES)).toEqual(["live", "historical", "synthetic", "independent", "research", "projection"]);
    expect(K6_STEPS).toHaveLength(10);
    expect(MUTATIONS.every((m) => /^\d+\/\d+$/.test(m.result))).toBe(true);
  });
});

describe("showcase pages", () => {
  it("overview links to every showcase page", async () => {
    renderApp("/showcase");
    const nav = await screen.findByRole("navigation", { name: "Showcase" });
    for (const name of ["Guided journey", "Scenarios", "Engineering evidence", "Research & OSS"]) {
      expect(within(nav).getByRole("link", { name })).toBeInTheDocument();
    }
  });

  it("journey asks for a demo city first and reports a disabled hook", async () => {
    fakeBackend([["POST", /\/api\/eval\/actors$/, () => json(404, { error: { code: "NOT_FOUND", message: "No such resource." } })]]);
    renderApp("/showcase/journey");
    const gate = await screen.findByTestId("demo-city-gate");
    await userEvent.setup().click(within(gate).getByRole("button", { name: "Create demo city" }));
    expect(await within(gate).findByRole("alert")).toHaveTextContent(/turned off on this server/);
  });

  it("journey lists the twelve steps with their actors once a city exists", async () => {
    useSession.setState({ demo: demoState(), session: null });
    renderApp("/showcase/journey");
    const steps = await screen.findAllByTestId("tour-step");
    expect(steps).toHaveLength(12);
    expect(steps[0]).toHaveAttribute("data-state", "pending");
    expect(within(steps[2]).getByText(/Acting as: Demo kitchen 1/)).toBeInTheDocument();
  });

  it("the heatmap scenario needs an operator and says so without calling the backend", async () => {
    signIn("customer");
    const be = fakeBackend([]);
    renderApp("/showcase/scenarios");
    const card = (await screen.findAllByTestId("scenario")).find((c) => c.getAttribute("data-scenario") === "surge");
    await userEvent.setup().click(within(card).getByRole("button", { name: /Run: H3/ }));
    await waitFor(() => expect(card).toHaveAttribute("data-state", "unavailable"));
    expect(card).toHaveTextContent(/operator/);
    expect(be.calls).toHaveLength(0);
  });

  it("the rate-limit scenario says the limiter did not engage when no 429 comes back", async () => {
    signIn("customer");
    const be = fakeBackend([["GET", /\/api\/riders\/[^/]+\/overview$/, () => json(200, { offers: [] })]]);
    renderApp("/showcase/scenarios");
    const card = (await screen.findAllByTestId("scenario")).find((c) => c.getAttribute("data-scenario") === "ratelimit");
    await userEvent.setup().click(within(card).getByRole("button", { name: /Run: Rate-limit/ }));
    await waitFor(() => expect(card).toHaveAttribute("data-state", "unavailable"));
    expect(card).toHaveTextContent(/No request was limited/);
    expect(be.calls.filter((c) => /overview$/.test(c.path))).toHaveLength(24);
  });

  it("the rate-limit scenario passes on 429 RATE_LIMITED and shows the retry delay", async () => {
    signIn("customer");
    let n = 0;
    fakeBackend([["GET", /\/api\/riders\/[^/]+\/overview$/, () => (++n <= 10 ? json(200, { offers: [] }) : json(429, { error: { code: "RATE_LIMITED", message: "Too many requests.", request_id: "r", details: { retry_after_seconds: 1 } } }))]]);
    renderApp("/showcase/scenarios");
    const card = (await screen.findAllByTestId("scenario")).find((c) => c.getAttribute("data-scenario") === "ratelimit");
    await userEvent.setup().click(within(card).getByRole("button", { name: /Run: Rate-limit/ }));
    await waitFor(() => expect(card).toHaveAttribute("data-state", "pass"));
    expect(card).toHaveTextContent(/429 RATE_LIMITED/);
    expect(card).toHaveTextContent(/1 s/);
  });

  it("evidence page labels classes and does not claim 50k orders/day", async () => {
    renderApp("/showcase/engineering");
    const h = await screen.findByRole("heading", { name: "What the numbers do not prove" });
    expect(h.closest("section").textContent).toMatch(/is not evidence of 50 000 orders\/day production capacity/);
    expect(screen.getAllByText("Untested projection").length).toBeGreaterThan(0);
  });

  it("ML section separates production ETA, published data, offline experiments and rejected models", async () => {
    renderApp("/showcase/engineering");
    const h = await screen.findByRole("heading", { name: /ML research: LaDe ETA experiments/ });
    const text = h.closest("section").textContent;
    expect(text).toMatch(/deterministic route-plan ETA/);
    expect(text).toMatch(/No ML model runs in Tomato Live/);
    expect(text).toMatch(/previously examined/);
    expect(text).toMatch(/Not adopted\./);
    expect(text).toMatch(/0\.8 %/);
    expect(text).toMatch(/6\.8 %/);
    expect(text).not.toMatch(/production accuracy improved/i);
  });

  it("every scenario declares what it proves and its cost", () => {
    for (const s of SCENARIOS) {
      expect(s.proves.length).toBeGreaterThan(40);
      expect(s.duration).toBeTruthy();
    }
  });
});
