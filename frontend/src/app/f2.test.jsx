// F2 workspace tests with scripted backends (UI behaviour). The real-stack
// behaviour (role scoping, ownership, payment gating, capacity, routes) is
// covered by the Playwright suite against the live API and by the Go
// integration tests.
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { fakeBackend, renderApp, signIn, resetStores, json, IDS, order } from "../test/harness.jsx";
import { laneOf, actionsFor, matches, prepState } from "../features/kitchen/lanes.js";
import { simPath, simStep } from "../features/rider/simulation.js";
import { useLocationSession } from "../features/rider/locationSession.js";
import { errorText } from "../services/errors.js";
import { ApiError } from "../services/api.js";
import { zonePolygons } from "../features/ops/surgeCells.js";
import { haversineM } from "../utils/geo.js";

beforeEach(() => {
  resetStores();
  useLocationSession.getState().reset();
});
afterEach(() => vi.unstubAllGlobals());

const page = (orders, extra = {}) => ({ orders, next_cursor: null, limit: 100, as_of: "2026-12-23T10:05:00Z", ...extra });

describe("kitchen lanes and actions", () => {
  it("never offers PICKED_UP or DELIVERED, and gates accept on payment", () => {
    for (const status of ["PLACED", "ACCEPTED", "READY", "PICKED_UP", "DELIVERED", "CANCELLED"]) {
      for (const payment_status of ["PENDING", "PAID", "REFUND_PENDING", "REFUNDED"]) {
        const a = actionsFor({ status, payment_status });
        expect(a).not.toContain("PICKED_UP");
        expect(a).not.toContain("DELIVERED");
        if (a.includes("ACCEPTED")) expect(payment_status).toBe("PAID");
      }
    }
    expect(actionsFor({ status: "PLACED", payment_status: "PENDING" })).toEqual(["CANCELLED"]);
    expect(actionsFor({ status: "ACCEPTED", payment_status: "PAID" })).toEqual(["READY", "CANCELLED"]);
    expect(actionsFor({ status: "PICKED_UP", payment_status: "PAID" })).toEqual([]);
  });

  it("puts orders in lanes from server state only", () => {
    expect(laneOf({ status: "PLACED", payment_status: "PENDING" })).toBe("unpaid");
    expect(laneOf({ status: "PLACED", payment_status: "PAID" })).toBe("new");
    expect(laneOf({ status: "READY", assignment: null })).toBe("waiting");
    expect(laneOf({ status: "READY", assignment: { active: true } })).toBe("assigned");
    expect(laneOf({ status: "PICKED_UP" })).toBe("out");
    expect(laneOf({ status: "CANCELLED" })).toBe("done");
  });

  it("searches by id prefix and item, and times prep against prep_due_at", () => {
    const o = order({ items: [{ name: "Paneer tikka", quantity: 1 }] });
    expect(matches(o, "#0a00")).toBe(true);
    expect(matches(o, "paneer")).toBe(true);
    expect(matches(o, "dosa")).toBe(false);
    const p = prepState({ status: "ACCEPTED", prep_due_at: "2026-12-23T10:10:00Z" }, Date.parse("2026-12-23T10:12:00Z"));
    expect(p).toEqual({ left: -120, overdue: true });
  });

  it("renders the queue and accepts a paid order through the status route", async () => {
    signIn("restaurant");
    const paid = order({ payment_status: "PAID", restaurant_name: "Demo kitchen" });
    const be = fakeBackend([
      ["GET", /^\/api\/orders\?.*active=true/, () => json(200, page([paid]))],
      ["GET", /^\/api\/orders\?.*status=/, () => json(200, page([]))],
      ["POST", /\/api\/orders\/[^/]+\/status$/, (c) => json(200, { ...paid, status: c.body.status, version: 2 })],
    ]);
    renderApp("/kitchen");
    const card = await screen.findByRole("article", { name: /Order 0a000000/ });
    expect(within(card).queryByRole("button", { name: /pick/i })).toBeNull();
    await userEvent.setup().click(within(card).getByRole("button", { name: "Accept order" }));
    await waitFor(() => expect(be.calls.find((c) => c.method === "POST")?.body).toEqual({ status: "ACCEPTED" }));
  });

  it("shows no accept button for an unpaid order and explains why", async () => {
    signIn("restaurant");
    fakeBackend([
      ["GET", /^\/api\/orders\?.*active=true/, () => json(200, page([order()]))],
      ["GET", /^\/api\/orders\?.*status=/, () => json(200, page([]))],
    ]);
    renderApp("/kitchen");
    const card = await screen.findByRole("article", { name: /Order 0a000000/ });
    expect(within(card).queryByRole("button", { name: "Accept order" })).toBeNull();
    expect(within(card).getByTestId("kitchen-payment")).toHaveTextContent("Unpaid");
  });
});

describe("rider simulation and location protocol", () => {
  const route = (stops, geometry = { source: "none", coordinates: [] }) => ({ route: { route_version: 1, stops }, geometry });
  const A = { lat: 12.97, lng: 77.59 };
  const B = { lat: 12.975, lng: 77.59 };

  it("moves toward the next stop and halts there", () => {
    const r = route([{ position: 0, type: "PICKUP", order_id: "o", ...B }]);
    let s = simStep(A, r, 100);
    expect(haversineM(s.point, B)).toBeLessThan(haversineM(A, B));
    expect(s.arrived).toBe(false);
    for (let i = 0; i < 20 && !s.arrived; i += 1) s = simStep(s.point, r, 100);
    expect(s.arrived).toBe(true);
    expect(s.point).toEqual(B);
    expect(simStep(s.point, r, 100).point).toEqual(B); // stays until the rider confirms
  });

  it("follows road geometry only when it starts at the rider", () => {
    const geom = { source: "osrm", origin: "rider_position", coordinates: [[A.lng, A.lat], [77.592, 12.972], [B.lng, B.lat]] };
    expect(simPath(A, route([{ type: "PICKUP", order_id: "o", ...B }], geom))).toHaveLength(4);
    const fromStop = { ...geom, origin: "first_stop" };
    expect(simPath(A, route([{ type: "PICKUP", order_id: "o", ...B }], fromStop))).toEqual([A, B]);
    expect(simStep(A, route([]), 50).idle).toBe(true);
  });

  it("starts a session, sends increasing seq, and survives a stale sample", async () => {
    signIn("rider");
    let n = 0;
    const be = fakeBackend([
      ["POST", /\/session$/, () => json(200, { token: "sess-1", token_type: "Bearer", session_epoch: 7, expires_at: "2999-01-01T00:00:00Z" })],
      ["POST", /\/location$/, () => (++n === 2 ? json(409, { error: { code: "STALE_LOCATION_SAMPLE", message: "old" } }) : json(200, { accepted: true, server_time: "2026-12-23T10:00:00Z", position_quality: "good", session_aware: true }))],
    ]);
    const ls = useLocationSession.getState();
    expect(await ls.start("tok-d1", IDS.rider, "simulation")).toBe(true);
    await useLocationSession.getState().send("tok-d1", A);
    await useLocationSession.getState().send("tok-d1", A);
    await useLocationSession.getState().send("tok-d1", A);
    const pings = be.calls.filter((c) => c.path.endsWith("/location"));
    expect(pings.map((c) => c.body.seq)).toEqual([1, 2, 3]);
    expect(pings[0].headers.Authorization).toBe("Bearer sess-1");
    const st = useLocationSession.getState();
    expect(st).toMatchObject({ epoch: 7, sent: 2, rejected: 1, status: "sharing" });
  });

  it("rotates once on SESSION_RECOVERY_REQUIRED and stops (without signing out) on SESSION_SUPERSEDED", async () => {
    signIn("rider");
    let epoch = 0;
    let mode = "recover";
    fakeBackend([
      ["POST", /\/session$/, () => json(200, { token: `sess-${++epoch}`, session_epoch: epoch, expires_at: "2999-01-01T00:00:00Z" })],
      ["POST", /\/location$/, (c) => {
        if (mode === "recover" && c.headers.Authorization === "Bearer sess-1") return json(401, { error: { code: "SESSION_RECOVERY_REQUIRED", message: "lost" } });
        if (mode === "superseded") return json(401, { error: { code: "SESSION_SUPERSEDED", message: "newer" } });
        return json(200, { accepted: true, server_time: "2026-12-23T10:00:00Z", position_quality: "good", session_aware: true });
      }],
    ]);
    await useLocationSession.getState().start("tok-d1", IDS.rider, "device");
    expect(await useLocationSession.getState().send("tok-d1", A)).toBe(true);
    expect(useLocationSession.getState()).toMatchObject({ epoch: 2, seq: 1, status: "sharing" });
    mode = "superseded";
    expect(await useLocationSession.getState().send("tok-d1", A)).toBe(false);
    expect(useLocationSession.getState()).toMatchObject({ status: "stopped", source: "off" });
    expect(useLocationSession.getState().lastError.code).toBe("SESSION_SUPERSEDED");
    // The sign-in session is untouched: a location-session 401 is not a sign-out.
    const { useSession } = await import("../features/auth/session.js");
    expect(useSession.getState().session).not.toBeNull();
  });
});

describe("rider workspace", () => {
  const overview = (over = {}) => ({
    rider_id: IDS.rider,
    as_of: "2026-12-23T10:00:00Z",
    capacity: 2,
    free_slots: 1,
    presence: { state: "ONLINE", heartbeat_age_seconds: 3, good_fix_age_seconds: 3, position: { lat: 12.9716, lng: 77.5946 }, dispatchable: true, seed_only: false },
    session: { durable_epoch: 1, token_epoch: null, session_aware: false },
    slots: [{ slot_no: 1, state: "RESERVED", order_id: IDS.order, claim_id: "x" }, { slot_no: 2, state: "FREE", order_id: null, claim_id: null }],
    offers: [{ offer_id: "of000000-0000-4000-8000-000000000001", order_id: IDS.order, slot_no: 1, created_at: "2026-12-23T09:59:50Z", expires_at: "2026-12-23T10:00:20Z", expires_in_seconds: 20, restaurant_name: "Demo kitchen", pickup: { lat: 12.972, lng: 77.595 }, dropoff: { lat: 12.975, lng: 77.6 }, item_count: 2, order_status: "READY" }],
    assignments: [],
    route: { route_version: 0, stops: [] },
    ...over,
  });

  it("shows the server deadline and accepts the offer", async () => {
    signIn("rider");
    const be = fakeBackend([
      ["GET", /\/overview$/, () => json(200, overview())],
      ["POST", /\/accept$/, () => json(200, order({ status: "READY", assignment: { active: true } }))],
    ]);
    renderApp("/rider");
    const offer = await screen.findByTestId("offer");
    expect(within(offer).getByRole("timer")).toHaveTextContent(/\d+ s/);
    await userEvent.setup().click(within(offer).getByRole("button", { name: /Accept/ }));
    await waitFor(() => expect(be.calls.some((c) => c.method === "POST" && c.path.endsWith("/offers/of000000-0000-4000-8000-000000000001/accept"))).toBe(true));
  });

  it("disables accept once the server deadline has passed", async () => {
    signIn("rider");
    fakeBackend([["GET", /\/overview$/, () => json(200, overview({ offers: [{ ...overview().offers[0], expires_in_seconds: -1 }] }))]]);
    renderApp("/rider");
    const offer = await screen.findByTestId("offer");
    expect(within(offer).getByRole("timer")).toHaveTextContent("Expired");
    expect(within(offer).queryByRole("button", { name: /Accept/ })).toBeNull();
  });

  it("explains an expired accept from the server", async () => {
    signIn("rider");
    fakeBackend([
      ["GET", /\/overview$/, () => json(200, overview())],
      ["POST", /\/accept$/, () => json(409, { error: { code: "OFFER_EXPIRED", message: "expired" } })],
    ]);
    renderApp("/rider");
    const offer = await screen.findByTestId("offer");
    await userEvent.setup().click(within(offer).getByRole("button", { name: /Accept/ }));
    expect(await screen.findByText(/expired before it was accepted/)).toBeInTheDocument();
  });

  it("shows UNKNOWN presence as unknown, not offline", async () => {
    signIn("rider");
    fakeBackend([["GET", /\/overview$/, () => json(200, overview({ offers: [], presence: { state: "UNKNOWN", heartbeat_age_seconds: null, good_fix_age_seconds: null, position: null, dispatchable: false, not_dispatchable_reason: "UNKNOWN", seed_only: false } }))]]);
    renderApp("/rider");
    const card = await screen.findByTestId("rider-presence");
    expect(card).toHaveAttribute("data-state", "UNKNOWN");
    expect(within(card).getByText(/not the same as offline/)).toBeInTheDocument();
  });
});

describe("support chat", () => {
  const answer = (over) => ({ order_id: IDS.order, resolution: "GIVEN", status: "READY", version: 3, intent: "WHERE_IS_ORDER", eta: null, delay: null, delay_reasons: [], unverifiable_claims: [], as_of: "2026-12-23T10:00:00Z", answer: "Your order is ready and waiting for a rider.", evidence: [{ fact: "status", value: "READY", source: "orders", observed_at: null }], tool_calls: [], mode: "deterministic", provider: null, model: null, fallback_reason: null, ...over });

  it("labels a fallback answer and shows only server-reported tool calls", async () => {
    signIn("customer");
    const be = fakeBackend([
      ["GET", /\/api\/orders\/[^/]+$/, () => json(200, order({ status: "READY", payment_status: "PAID", version: 3 }))],
      ["GET", /\/track$/, () => new Response(new ReadableStream(), { status: 200, headers: { "Content-Type": "text/event-stream" } })],
      ["POST", /\/api\/support\/ask$/, () => json(200, answer({ mode: "deterministic_fallback", fallback_reason: "PROVIDER_TIMEOUT", tool_calls: [{ name: "get_order", caller: "server", outcome: "ok", duration_ms: 4 }] }))],
    ]);
    renderApp(`/customer/orders/${IDS.order}`);
    const chat = await screen.findByTestId("support-chat");
    await userEvent.setup().click(within(chat).getByRole("button", { name: "Where is my order?" }));
    const a = await within(chat).findByTestId("support-answer");
    expect(a).toHaveAttribute("data-mode", "deterministic_fallback");
    expect(a).toHaveTextContent("Fallback answer");
    expect(a).toHaveTextContent(/provider timeout/);
    expect(within(a).getAllByRole("listitem")).toHaveLength(1);
    expect(be.calls.find((c) => c.path === "/api/support/ask").body).toEqual({ question: "Where is my order?", order_id: IDS.order });
  });

  // AI-09: the label comes only from the server's mode and provider fields.
  const askWith = async (body, question = "Where is my order?") => {
    signIn("customer");
    let release;
    const gate = new Promise((r) => { release = r; });
    fakeBackend([
      ["GET", /\/api\/orders\/[^/]+$/, () => json(200, order({ status: "READY", payment_status: "PAID", version: 3 }))],
      ["GET", /\/track$/, () => new Response(new ReadableStream(), { status: 200, headers: { "Content-Type": "text/event-stream" } })],
      ["POST", /\/api\/support\/ask$/, async () => { await gate; return body; }],
    ]);
    renderApp(`/customer/orders/${IDS.order}`);
    const chat = await screen.findByTestId("support-chat");
    await userEvent.setup().click(within(chat).getByRole("button", { name: question }));
    return { chat, release };
  };

  it.each([
    ["GroqCloud", { mode: "provider", provider: "groq", model: "openai/gpt-oss-20b" }, "GroqCloud-assisted answer", /GroqCloud \(openai\/gpt-oss-20b\) chose which order lookups to run/],
    ["Anthropic", { mode: "provider", provider: "anthropic", model: "claude-opus-5-5" }, "Anthropic-assisted answer", /Anthropic \(claude-opus-5-5\) chose which order lookups/],
    ["unknown provider", { mode: "provider", provider: "other", model: null }, "AI-assisted answer", /other chose which order lookups/],
    ["rules", { mode: "deterministic" }, "Rules-based answer", /No AI model is configured/],
    ["Groq fallback", { mode: "deterministic_fallback", provider: "groq", fallback_reason: "TIMEOUT" }, "Fallback answer", /GroqCloud didn't give a usable reply \(timeout\).*No AI model shaped this answer/],
  ])("labels a %s answer from the server's fields", async (_, over, label, note) => {
    const { chat, release } = await askWith(json(200, answer(over)));
    const loading = await within(chat).findByRole("status");
    expect(loading).toHaveTextContent("Checking the order");
    expect(within(chat).getByRole("list", { name: "Conversation" })).toHaveAttribute("aria-busy", "true");
    expect(within(chat).getByRole("button", { name: "Where is my order?" })).toBeDisabled();
    release();
    const a = await within(chat).findByTestId("support-answer");
    expect(a).toHaveTextContent(label);
    expect(a).toHaveTextContent(note);
    expect(within(chat).queryByRole("status")).toBeNull();
    if (over.mode !== "provider") {
      expect(a).not.toHaveTextContent(/GroqCloud-assisted|Anthropic-assisted|AI-assisted/);
      expect(a).toHaveAttribute("data-provider", "");
    }
  });

  it("shows evidence and tool calls but never anything beyond the server's fields", async () => {
    const { chat, release } = await askWith(json(200, answer({ mode: "provider", provider: "groq", model: "openai/gpt-oss-20b", reasoning: "SECRET CHAIN OF THOUGHT", unverifiable_claims: ["DELIVERED"], evidence: [{ fact: "status", value: "READY", source: "get_order", observed_at: "2026-12-23T10:00:00Z" }], tool_calls: [{ name: "get_order", caller: "model", outcome: "ok", duration_ms: 3 }, { name: "respond", caller: "model", outcome: "ok", duration_ms: 0 }] })));
    release();
    const a = await within(chat).findByTestId("support-answer");
    expect(a).not.toHaveTextContent("SECRET CHAIN OF THOUGHT");
    expect(a).toHaveTextContent(/Your question mentioned: delivered\. The server doesn't confirm these unless its records show them/);
    expect(within(a).getByText("What this answer is based on")).toBeInTheDocument();
    expect(within(a).getByRole("list", { name: "Tool calls the server reported" }).children).toHaveLength(2);
    expect(a).toHaveTextContent("get_order — called by model, ok, 3 ms");
  });

  it("shows an unavailable state, not an answer, when support is disabled", async () => {
    const { chat, release } = await askWith(json(503, { error: { code: "UNAVAILABLE", message: "x" } }));
    release();
    expect(await within(chat).findByRole("alert")).toHaveTextContent("Support isn't available on this server right now.");
    expect(within(chat).queryByTestId("support-answer")).toBeNull();
  });

  it("offers the AI-09 suggested questions", async () => {
    const { chat, release } = await askWith(json(200, answer({})));
    release();
    for (const q of ["Where is my order?", "Why is my order late?", "Has my rider collected the order?", "What is the estimated arrival?"]) {
      expect(within(chat).getByRole("button", { name: q })).toBeInTheDocument();
    }
  });

  it("shows rate limiting with the server's retry delay", async () => {
    signIn("customer");
    fakeBackend([
      ["GET", /\/api\/orders\/[^/]+$/, () => json(200, order({ status: "READY", payment_status: "PAID" }))],
      ["GET", /\/track$/, () => new Response(new ReadableStream(), { status: 200, headers: { "Content-Type": "text/event-stream" } })],
      ["POST", /\/api\/support\/ask$/, () => json(429, { error: { code: "RATE_LIMITED", message: "slow", details: { category: "support", retry_after_seconds: 3 } } }, { "Retry-After": "3" })],
    ]);
    renderApp(`/customer/orders/${IDS.order}`);
    const chat = await screen.findByTestId("support-chat");
    await userEvent.setup().click(within(chat).getByRole("button", { name: "What is the estimated arrival?" }));
    expect(await within(chat).findByRole("alert")).toHaveTextContent("Try again in 3 s");
  });

  it("refuses an over-long question before sending it", async () => {
    signIn("customer");
    fakeBackend([
      ["GET", /\/api\/orders\/[^/]+$/, () => json(200, order())],
      ["GET", /\/track$/, () => new Response(new ReadableStream(), { status: 200, headers: { "Content-Type": "text/event-stream" } })],
    ]);
    renderApp(`/customer/orders/${IDS.order}`);
    const chat = await screen.findByTestId("support-chat");
    const input = within(chat).getByLabelText("Your question");
    await userEvent.setup().click(input);
    await userEvent.setup().paste("x".repeat(2001));
    expect(within(chat).getByRole("button", { name: "Send question" })).toBeDisabled();
    expect(within(chat).getByText(/Too long/)).toBeInTheDocument();
  });
});

describe("operations helpers", () => {
  it("draws valid H3 cells and counts invalid ids instead of guessing", () => {
    const { polygons, invalid } = zonePolygons([
      { scope: "global", cell: "8861892a2bfffff", level: 2, zero_supply: false, demand: 1, free_slots: 0, ratio: 1, smoothed_ratio: 1 },
      { scope: "global", cell: "not-a-cell", level: 1 },
    ]);
    expect(polygons).toHaveLength(1);
    expect(polygons[0].ring.length).toBeGreaterThanOrEqual(7);
    expect(polygons[0].ring[0]).toEqual(polygons[0].ring[polygons[0].ring.length - 1]);
    expect(invalid).toBe(1);
  });

  it("renders the disabled surge state honestly", async () => {
    signIn("admin");
    fakeBackend([
      ["GET", /^\/api\/admin\/surge$/, () => json(200, { enabled: false, assignment_policy: "nearest", resolution: 8, fresh: false, as_of: null, age_seconds: null, demand_orders_counted: 0, free_slots_counted: 0, skipped: {}, truncated: false, limits: {}, zones: [] })],
      ["GET", /^\/api\/admin\/overview/, () => json(503, { error: { code: "DEPENDENCY_UNAVAILABLE", message: "x" } })],
    ]);
    renderApp("/ops/surge");
    expect(await screen.findByTestId("surge-disabled")).toHaveTextContent("can't turn it on");
  });

  it("maps rate-limit and session errors to plain sentences", () => {
    expect(errorText(new ApiError(429, "RATE_LIMITED", "x", { details: { retry_after_seconds: 2 } }))).toBe("Too many requests. Try again in 2 s.");
    expect(errorText(new ApiError(401, "SESSION_SUPERSEDED", "x"))).toMatch(/newer location session/);
  });
});
