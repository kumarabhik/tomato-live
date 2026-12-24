import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { fakeBackend, renderApp, signIn, resetStores, json, IDS, order, sseResponse } from "../test/harness.jsx";
import { useSession } from "../features/auth/session.js";
import { useCart } from "../features/customer/cart.js";
import { buildOrderBody } from "../features/customer/CheckoutPage.jsx";
import { filterRestaurants } from "../features/customer/BrowsePage.jsx";
import { RESTAURANTS } from "../features/customer/catalog.js";
import { liveView } from "../features/customer/OrderPage.jsx";
import { initialState, apply } from "../features/tracking/trackingState.js";

beforeEach(() => resetStores());
afterEach(() => vi.unstubAllGlobals());

describe("routing and auth guards", () => {
  it("sends signed-out users to sign in", async () => {
    renderApp("/customer");
    expect(await screen.findByRole("heading", { name: "Sign in" })).toBeInTheDocument();
  });

  it("refuses a role's area to another role without calling the backend", async () => {
    const be = fakeBackend([]);
    signIn("rider");
    renderApp("/customer/orders");
    expect(await screen.findByRole("heading", { name: /for Customer accounts/ })).toBeInTheDocument();
    expect(be.calls).toHaveLength(0);
  });

  it("drops an expired session and explains why", async () => {
    signIn("customer", { expiresAt: "2000-01-01T00:00:00Z" });
    renderApp("/customer");
    expect(await screen.findByText(/session expired/i)).toBeInTheDocument();
    expect(useSession.getState().session).toBeNull();
  });

  it("logs an operator in with the real login endpoint and routes by the server's role", async () => {
    const be = fakeBackend([
      ["POST", /^\/api\/auth\/login$/, () => json(200, { token: "t.a.b", token_type: "Bearer", expires_at: "2999-01-01T00:00:00Z", actor_id: "a1", role: "admin" })],
    ]);
    renderApp("/login");
    const user = userEvent.setup();
    await user.type(screen.getByLabelText("Username"), "ops");
    await user.type(screen.getByLabelText("Password"), "pw");
    await user.click(screen.getByRole("button", { name: "Sign in" }));
    expect(await screen.findByRole("heading", { name: "Control tower" })).toBeInTheDocument();
    expect(be.calls[0].body).toEqual({ username: "ops", password: "pw" });
    expect(useSession.getState().session.role).toBe("admin");
  });

  it("shows the server's credential error", async () => {
    fakeBackend([["POST", /login/, () => json(401, { error: { code: "INVALID_CREDENTIALS", message: "bad" } })]]);
    renderApp("/login");
    const user = userEvent.setup();
    await user.type(screen.getByLabelText("Username"), "ops");
    await user.type(screen.getByLabelText("Password"), "nope");
    await user.click(screen.getByRole("button", { name: "Sign in" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(/don't match/);
    expect(useSession.getState().session).toBeNull();
  });

  it("a 401 on any call ends the session", async () => {
    signIn("customer");
    fakeBackend([
      ["GET", /\/api\/orders\/[^/]+$/, () => json(401, { error: { code: "UNAUTHENTICATED", message: "expired" } })],
    ]);
    renderApp(`/customer/orders/${IDS.order}`);
    expect(await screen.findByRole("heading", { name: "Sign in" })).toBeInTheDocument();
    expect(useSession.getState().notice).toBe("unauthorized");
  });
});

describe("demo access", () => {
  it("creates a cohort through the evaluator hook and signs in with a returned token", async () => {
    const be = fakeBackend([
      ["POST", /^\/api\/eval\/actors$/, () => json(201, {
        riders: [{ id: IDS.rider, token: "tok-d1", capacity: 2 }],
        restaurants: IDS.restaurants.map((id, i) => ({ id, token: `tok-r${i}` })),
        customers: [{ id: IDS.customer, token: "tok-c1" }, { id: IDS.customer2, token: "tok-c2" }],
      })],
    ]);
    renderApp("/demo");
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Create demo city" }));
    await user.click(await screen.findByRole("button", { name: "Continue as Demo customer 1" }));
    expect(await screen.findByRole("heading", { name: /hungry/ })).toBeInTheDocument();
    expect(be.calls[0].body).toMatchObject({ riders: 4, restaurants: 5, customers: 2, rider_capacity: 2, near: { lat: 12.9719, lng: 77.6412 } });
    expect(useSession.getState().session).toMatchObject({ role: "customer", actorId: IDS.customer, token: "tok-c1", source: "demo" });
  });

  it("says demo access is off when the hook is disabled (404)", async () => {
    fakeBackend([["POST", /eval/, () => json(404, { error: { code: "NOT_FOUND", message: "not found" } })]]);
    renderApp("/demo");
    await userEvent.setup().click(screen.getByRole("button", { name: "Create demo city" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(/turned off/);
    expect(screen.getByRole("button", { name: "Create demo city" })).toBeDisabled();
  });
});

describe("browse, cart and checkout", () => {
  it("filters by search, cuisine and vegetarian", () => {
    expect(filterRestaurants(RESTAURANTS, { q: "gyoza", cuisine: null, vegOnly: false }).map((r) => r.slug)).toEqual(["noodle-lantern"]);
    expect(filterRestaurants(RESTAURANTS, { q: "", cuisine: "Pizza", vegOnly: false })).toHaveLength(1);
    expect(filterRestaurants(RESTAURANTS, { q: "zzz", cuisine: null, vegOnly: false })).toHaveLength(0);
  });

  it("builds an exact order body from integer cents", () => {
    const body = buildOrderBody("r1", [{ name: "A", priceCents: 1010, qty: 3 }, { name: "B", priceCents: 1999, qty: 1 }], null);
    expect(body).toEqual({ restaurant_id: "r1", total: 50.29, items: [{ name: "A", quantity: 3, price: 10.1 }, { name: "B", quantity: 1, price: 19.99 }] });
    expect(buildOrderBody("r1", [], { lat: 1, lng: 2 }).dropoff).toEqual({ lat: 1, lng: 2 });
  });

  it("adds dishes, places an order, and retries with the SAME idempotency key after a failure", async () => {
    signIn("customer");
    let n = 0;
    const be = fakeBackend([
      ["POST", /^\/api\/orders$/, () => {
        n += 1;
        if (n === 1) throw new TypeError("Failed to fetch"); // network drop
        return json(201, order({ total: 699 }), { "Idempotent-Replayed": "true" });
      }],
      ["GET", /\/api\/orders\/[^/]+$/, () => json(200, order())],
      ["GET", /\/track$/, () => sseResponse()],
    ]);
    renderApp("/customer/r/forno-verde");
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Add Margherita to basket" }));
    await user.click(screen.getByRole("button", { name: "Add Margherita to basket" }));
    expect(useCart.getState().lines).toEqual([{ id: "fv-margherita", name: "Margherita", priceCents: 34900, qty: 2 }]);

    await user.click(screen.getAllByRole("link", { name: /checkout|basket/i })[0]);
    expect(await screen.findByTestId("checkout-total")).toHaveTextContent("698.00");
    await user.click(screen.getByRole("button", { name: "Place order" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(/could not be reached/);
    await user.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText(/No duplicate was created/)).toBeInTheDocument();

    const posts = be.calls.filter((c) => c.method === "POST" && c.path === "/api/orders");
    expect(posts).toHaveLength(2);
    expect(posts[0].headers["Idempotency-Key"]).toBe(posts[1].headers["Idempotency-Key"]);
    expect(posts[0].body).toEqual({ restaurant_id: IDS.restaurants[0], total: 698, items: [{ name: "Margherita", quantity: 2, price: 349 }] });
    expect(useCart.getState().lines).toEqual([]);
  });

  it("asks before replacing a basket from another kitchen", async () => {
    signIn("customer");
    useCart.setState({ owner: IDS.customer, slug: "green-ledger", lines: [{ id: "gl-lemonade", name: "Mint lemonade", priceCents: 9900, qty: 1 }] });
    renderApp("/customer/r/forno-verde");
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Add Margherita to basket" }));
    const dlg = await screen.findByRole("dialog");
    expect(dlg).toHaveTextContent(/Green Ledger/);
    await user.click(within(dlg).getByRole("button", { name: "Not now" }));
    expect(useCart.getState().slug).toBe("green-ledger");
  });
});

describe("order page", () => {
  it("shows PAID only after the backend says so", async () => {
    signIn("customer");
    let paid = false;
    const be = fakeBackend([
      ["GET", /\/api\/orders\/[^/]+$/, () => json(200, order(paid ? { payment_status: "PAID", version: 2, paid_at: "2026-12-23T10:01:00Z" } : {}))],
      ["GET", /\/track$/, () => sseResponse()],
      // Server demo route off (plain 404) -> the development signer is used.
      ["POST", /^\/api\/demo\/orders\/[^/]+\/pay$/, () => json(404, { error: { code: "NOT_FOUND", message: "No such resource." } })],
      ["POST", /^\/demo\/payments$/, () => json(200, { received: true, event_id: "evt_demo", outcome: "APPLIED", duplicate: false })],
    ]);
    renderApp(`/customer/orders/${IDS.order}`);
    expect(await screen.findByTestId("payment-status")).toHaveAttribute("data-status", "PENDING");
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Pay now" }));
    // The webhook ack alone does not flip the UI.
    await waitFor(() => expect(be.calls.some((c) => c.path === "/demo/payments")).toBe(true));
    expect(screen.getByTestId("payment-status")).toHaveAttribute("data-status", "PENDING");
    paid = true;
    await waitFor(() => expect(screen.getByTestId("payment-status")).toHaveAttribute("data-status", "PAID"), { timeout: 4000 });
    expect(be.calls.find((c) => c.path === "/demo/payments").headers.Authorization).toBe("Bearer tok-c1");
  });

  it("pays through the backend demo route when the server offers it", async () => {
    signIn("customer");
    const be = fakeBackend([
      ["GET", /\/api\/orders\/[^/]+$/, () => json(200, order({}))],
      ["GET", /\/track$/, () => sseResponse()],
      ["POST", /^\/api\/demo\/orders\/[^/]+\/pay$/, () => json(200, { received: true, event_id: "evt_demo", outcome: "APPLIED", duplicate: false, mock: true })],
    ]);
    renderApp(`/customer/orders/${IDS.order}`);
    const user = userEvent.setup();
    await user.click(await screen.findByRole("button", { name: "Pay now" }));
    await waitFor(() => expect(be.calls.some((c) => c.path.startsWith("/api/demo/orders/"))).toBe(true));
    const call = be.calls.find((c) => c.path.startsWith("/api/demo/orders/"));
    expect(call.path).toBe(`/api/demo/orders/${IDS.order}/pay`);
    expect(call.body).toBeUndefined(); // no browser-supplied amount
    expect(call.headers.Authorization).toBe("Bearer tok-c1");
    expect(be.calls.some((c) => c.path === "/demo/payments")).toBe(false);
    expect(screen.getByTestId("payment-status")).toHaveAttribute("data-status", "PENDING");
  });

  it("does not fall back to the signer when the server refuses for another reason", async () => {
    signIn("customer");
    const be = fakeBackend([
      ["GET", /\/api\/orders\/[^/]+$/, () => json(200, order({}))],
      ["GET", /\/track$/, () => sseResponse()],
      ["POST", /^\/api\/demo\/orders\/[^/]+\/pay$/, () => json(429, { error: { code: "RATE_LIMITED", message: "slow down" } })],
    ]);
    renderApp(`/customer/orders/${IDS.order}`);
    const user = userEvent.setup();
    await user.click(await screen.findByRole("button", { name: "Pay now" }));
    await waitFor(() => expect(be.calls.some((c) => c.path.startsWith("/api/demo/orders/"))).toBe(true));
    expect(be.calls.some((c) => c.path === "/demo/payments")).toBe(false);
  });

  it("renders another customer's order as unavailable (backend 404)", async () => {
    signIn("customer");
    fakeBackend([["GET", /\/api\/orders\/[^/]+$/, () => json(404, { error: { code: "NOT_FOUND", message: "not found" } })]]);
    renderApp(`/customer/orders/${IDS.order}`);
    expect(await screen.findByTestId("order-missing")).toBeInTheDocument();
  });

  it("applies live frames: status, ETA and connection state", async () => {
    signIn("customer");
    const frames =
      `id: 3\nevent: order_status\ndata: ${JSON.stringify({ order_id: IDS.order, status: "READY", version: 3, payment_status: "PAID", assignment: null })}\n\n` +
      `event: eta_update\ndata: ${JSON.stringify({ order_id: IDS.order, eta_seconds: 900, eta_range_seconds: [720, 1080], eta_method: "x", confidence: "low" })}\n\n`;
    const be = fakeBackend([
      ["GET", /\/api\/orders\/[^/]+$/, () => json(200, order({ status: "ACCEPTED", payment_status: "PAID", version: 2 }))],
      ["GET", /\/track$/, () => sseResponse(frames)],
    ]);
    renderApp(`/customer/orders/${IDS.order}`);
    await waitFor(() => expect(screen.getByTestId("order-status")).toHaveAttribute("data-status", "READY"));
    expect(screen.getByTestId("eta")).toHaveAttribute("data-kind", "estimated");
    expect(screen.getByTestId("eta")).toHaveTextContent("15 min");
    expect(screen.getByTestId("conn")).toHaveAttribute("data-phase", "live");
    const track = be.calls.find((c) => c.path.endsWith("/track"));
    expect(track.path).not.toMatch(/tok/);
    expect(track.headers.Authorization).toBe("Bearer tok-c1");
    expect(track.headers["Last-Event-ID"]).toBe("2");
  });

  it("cancels through the backend after confirmation", async () => {
    signIn("customer");
    const be = fakeBackend([
      ["GET", /\/api\/orders\/[^/]+$/, () => json(200, order({ payment_status: "PAID", version: 2 }))],
      ["GET", /\/track$/, () => sseResponse()],
      ["POST", /\/status$/, () => json(200, order({ status: "CANCELLED", payment_status: "REFUND_PENDING", version: 3, cancelled_at: "2026-12-23T10:02:00Z" }))],
    ]);
    renderApp(`/customer/orders/${IDS.order}`);
    const user = userEvent.setup();
    await user.click(await screen.findByRole("button", { name: "Cancel order" }));
    const dlg = await screen.findByRole("dialog");
    expect(dlg).toHaveTextContent(/refunded automatically/);
    await user.click(within(dlg).getByRole("button", { name: "Cancel order" }));
    await waitFor(() => expect(screen.getByTestId("order-status")).toHaveAttribute("data-status", "CANCELLED"));
    expect(screen.getByTestId("payment-status")).toHaveAttribute("data-status", "REFUND_PENDING");
    expect(be.calls.find((c) => c.method === "POST").body).toEqual({ status: "CANCELLED" });
  });

  it("liveView prefers the higher version", () => {
    const o = order({ version: 2, status: "ACCEPTED" });
    let t = apply(initialState(), { id: "1", event: "order_status", data: JSON.stringify({ status: "PLACED", version: 1 }) }, new Date());
    expect(liveView(o, t).status).toBe("ACCEPTED");
    t = apply(t, { id: "3", event: "order_status", data: JSON.stringify({ status: "READY", version: 3 }) }, new Date());
    expect(liveView(o, t).status).toBe("READY");
  });
});
