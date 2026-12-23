// Component-test harness: renders the real route table in a memory router
// with a scripted fetch. These are UI tests with fixtures; live backend
// integration is covered separately by the Playwright suite (tests/e2e).
import { render } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { vi } from "vitest";
import { routes } from "../app/routes.jsx";
import { AppProviders, makeQueryClient } from "../app/providers.jsx";
import { useSession } from "../features/auth/session.js";
import { useCart } from "../features/customer/cart.js";

export function json(status, body, headers = {}) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json", ...headers } });
}

// fakeBackend(handlers): handlers is a list of [method, pathRegex, fn(req)]
// where fn returns a Response. Unmatched requests fail the test loudly.
export function fakeBackend(handlers) {
  const calls = [];
  const f = vi.fn(async (url, init = {}) => {
    const method = (init.method || "GET").toUpperCase();
    const path = String(url);
    const body = init.body ? JSON.parse(init.body) : undefined;
    const call = { method, path, headers: init.headers || {}, body };
    calls.push(call);
    for (const [m, re, fn] of handlers) {
      if (m === method && re.test(path)) return fn(call);
    }
    throw new Error(`unexpected ${method} ${path}`);
  });
  vi.stubGlobal("fetch", f);
  return { calls, fetch: f };
}

export function renderApp(path, state) {
  const router = createMemoryRouter(routes, { initialEntries: [state ? { pathname: path, state } : path] });
  const client = makeQueryClient();
  const utils = render(
    <AppProviders client={client}>
      <RouterProvider router={router} />
    </AppProviders>,
  );
  return { ...utils, router };
}

export const IDS = {
  customer: "c0000000-0000-4000-8000-000000000001",
  customer2: "c0000000-0000-4000-8000-000000000002",
  restaurants: [1, 2, 3, 4, 5].map((i) => `r0000000-0000-4000-8000-00000000000${i}`),
  rider: "d0000000-0000-4000-8000-000000000001",
  order: "0a000000-0000-4000-8000-000000000001",
};

export function demoState() {
  return {
    createdAt: "2026-12-23T10:00:00Z",
    near: { lat: 12.9719, lng: 77.6412 },
    city: "Indiranagar, Bengaluru",
    identities: [
      { role: "customer", id: IDS.customer, token: "tok-c1", label: "Demo customer 1" },
      { role: "customer", id: IDS.customer2, token: "tok-c2", label: "Demo customer 2" },
      ...IDS.restaurants.map((id, i) => ({ role: "restaurant", id, token: `tok-r${i}`, label: `Demo kitchen ${i + 1}` })),
      { role: "rider", id: IDS.rider, token: "tok-d1", label: "Demo rider 1", capacity: 2 },
    ],
  };
}

export function signIn(role = "customer", { expiresAt = "2999-01-01T00:00:00Z", actorId, token } = {}) {
  const demo = demoState();
  const ident = demo.identities.find((i) => i.role === role);
  useSession.setState({
    demo,
    notice: null,
    session: {
      token: token || ident?.token || "tok-admin",
      actorId: actorId || ident?.id || "a0000000-0000-4000-8000-000000000001",
      role,
      expiresAt,
      source: role === "admin" ? "password" : "demo",
      label: ident?.label || "ops",
    },
  });
}

export function resetStores() {
  useSession.setState({ session: null, demo: null, notice: null });
  useCart.setState({ owner: null, slug: null, lines: [] });
}

export function order(over = {}) {
  return {
    id: IDS.order,
    status: "PLACED",
    total: 699,
    payment_status: "PENDING",
    assignment: null,
    version: 1,
    customer_id: IDS.customer,
    restaurant_id: IDS.restaurants[0],
    pickup: { lat: 12.9719, lng: 77.6412 },
    dropoff: { lat: 12.975, lng: 77.645 },
    dropoff_source: "customer_seed",
    items: [{ name: "Margherita", quantity: 2, price: 349.5 }],
    promised_at: "2026-12-23T10:40:00Z",
    created_at: "2026-12-23T10:00:00Z",
    ...over,
  };
}

// A tracking response that stays open (no frames) unless frames are given.
export function sseResponse(text = "") {
  const enc = new TextEncoder();
  const body = new ReadableStream({
    start(c) {
      if (text) c.enqueue(enc.encode(text));
    },
  });
  return new Response(body, { status: 200, headers: { "Content-Type": "text/event-stream" } });
}
