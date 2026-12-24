// F2 browser journeys: every role works in its own UI against the real
// backend (API, worker, PostgreSQL, Redis; OSRM and VROOM in the flags-on
// profile). No status change is made through the API in these tests.
//   1. customer orders and pays -> kitchen accepts and marks ready -> rider
//      accepts the offer -> simulated movement sends real pings -> customer
//      sees it over SSE -> rider confirms pickup and delivery -> delivered.
//   2. two orders batched onto one capacity-2 rider, using the server's route
//      plan and slot data: pickup keeps both slots, each delivery frees one.
import { test, expect } from "@playwright/test";
import { backend, createDemoCity, demoFromPage, ids, orderFromUI, openAs, riderWithOffer, createCohort, features } from "./helpers.js";

// Centre of the synthetic OSRM grid (deploy/osrm/make_grid.py).
const GRID = { lat: 12.9716, lng: 77.5946 };

async function pay(page) {
  await page.getByRole("button", { name: "Pay now" }).click();
  await expect(page.getByTestId("payment-status")).toHaveAttribute("data-status", "PAID");
}

async function startSimulation(rp) {
  const share = rp.getByTestId("location-share");
  await share.getByRole("radio", { name: /Simulation/ }).check();
  await share.getByRole("button", { name: "Start sharing" }).click();
  await expect(share).toHaveAttribute("data-status", "sharing");
  await share.getByRole("button", { name: /Demo ×4/ }).click();
  await expect.poll(async () => Number((await rp.getByTestId("pings-accepted").textContent()).split("/")[0])).toBeGreaterThan(0);
}

// confirmNextStop waits until the simulator has reached the first stop of the
// server's plan, then confirms it with that stop's own button.
async function confirmNextStop(rp, expectType) {
  const first = rp.getByTestId("route-stop").first();
  await expect(first).toHaveAttribute("data-type", expectType);
  await expect(first.getByText("The simulator reached this stop.")).toBeVisible({ timeout: 150_000 });
  const orderId = await first.getAttribute("data-order-id");
  await first.getByRole("button", { name: expectType === "PICKUP" ? "Confirm pickup" : "Confirm delivery" }).click();
  // Wait for the server's plan to drop that stop.
  await expect(rp.locator(`[data-testid=route-stop][data-type=${expectType}][data-order-id="${orderId}"]`)).toHaveCount(0, { timeout: 20_000 });
  return orderId;
}

test("one order through customer, kitchen and rider workspaces with live tracking", async ({ page, browser }) => {
  test.setTimeout(420_000);
  const api = await backend();
  await createDemoCity(page);
  await page.getByRole("button", { name: "Continue as Demo customer 1" }).click();
  const demo = await demoFromPage(page);
  const orderId = await orderFromUI(page, { restaurant: "Forno Verde", dishes: ["Margherita"] });
  await pay(page);
  await expect(page.getByTestId("conn")).toHaveAttribute("data-phase", "live");

  // Kitchen: the paid order is in "New"; accept, then mark ready.
  const kp = await openAs(browser, demo, ids(demo, "restaurant")[0], "/kitchen");
  const card = kp.locator(`[data-testid=kitchen-order][data-order-id="${orderId}"]`);
  await expect(card).toHaveAttribute("data-lane", "new");
  await card.getByRole("button", { name: "Accept order" }).click();
  await expect(card).toHaveAttribute("data-lane", "preparing");
  await expect(card.getByTestId("prep-timer")).toBeVisible();
  await expect(page.getByTestId("order-status")).toHaveAttribute("data-status", "ACCEPTED");
  await card.getByRole("button", { name: "Mark ready" }).click();
  await expect(card).toHaveAttribute("data-lane", /waiting|assigned/);
  await expect(kp.getByRole("button", { name: /pick ?up|delivered/i })).toHaveCount(0); // never a kitchen control

  // Rider: open the workspace of whichever rider dispatch offered it to.
  let rp;
  for (let attempt = 0; attempt < 3 && !rp; attempt += 1) {
    const rider = await riderWithOffer(api, ids(demo, "rider"), orderId);
    const p = await openAs(browser, demo, rider, "/rider");
    const offer = p.locator(`[data-testid=offer][data-order-id="${orderId}"]`);
    try {
      await offer.getByRole("button", { name: /Accept/ }).click({ timeout: 15_000 });
      await expect(p.locator(`[data-testid=route-stop][data-order-id="${orderId}"]`).first()).toBeVisible();
      rp = p;
    } catch {
      await p.context().close(); // offer expired or moved on: dispatch re-offers
    }
  }
  expect(rp, "a rider accepted through the UI").toBeTruthy();
  await expect(card).toHaveAttribute("data-lane", "assigned");
  await expect(page.getByText("A rider has been assigned.")).toBeVisible();
  const cap = rp.getByTestId("rider-capacity");
  const capacity = Number(await cap.getAttribute("data-capacity"));
  await expect(cap).toHaveAttribute("data-free", String(capacity - 1));

  // Simulated movement: real authorized pings; the customer sees them live.
  await startSimulation(rp);
  await expect(page.getByTestId("rider-pos")).toContainText(/Rider position updated/, { timeout: 30_000 });

  await confirmNextStop(rp, "PICKUP");
  await expect(page.getByTestId("order-status")).toHaveAttribute("data-status", "PICKED_UP");
  await expect(cap).toHaveAttribute("data-free", String(capacity - 1)); // pickup keeps the slot
  await expect(card).toHaveAttribute("data-lane", "out");

  await confirmNextStop(rp, "DROPOFF");
  await expect(page.getByTestId("order-status")).toHaveAttribute("data-status", "DELIVERED");
  await expect(page.getByTestId("conn")).toHaveAttribute("data-phase", "finished");
  await expect(cap).toHaveAttribute("data-free", String(capacity)); // delivery frees it

  // Kitchen history and customer history both list it from GET /api/orders.
  await expect(kp.getByRole("table").getByRole("button", { name: `#${orderId.slice(0, 8)}` })).toBeVisible({ timeout: 35_000 });
  await page.goto("/customer/orders");
  await expect(page.locator(`[data-testid=my-order][data-order-id="${orderId}"]`)).toContainText("Delivered");
  await api.dispose();
});

test("two orders batched onto one capacity-2 rider with the server's route plan", async ({ browser }) => {
  test.setTimeout(480_000);
  const api = await backend();
  const flags = await features(api);
  const demo = await createCohort(api, { riders: 1, restaurants: 5, customers: 2, capacity: 2, near: GRID, city: "Synthetic OSRM grid" });
  const [c1, c2] = ids(demo, "customer");
  const kitchen = ids(demo, "restaurant")[0];
  const rider = ids(demo, "rider")[0];

  // The rider starts sharing (simulated) before any order is ready.
  const rp = await openAs(browser, demo, rider, "/rider");
  await startSimulation(rp);
  await expect(rp.getByTestId("rider-presence")).toHaveAttribute("data-state", "ONLINE");

  const orders = [];
  const customerPages = [];
  for (const c of [c1, c2]) {
    const p = await openAs(browser, demo, c, "/customer");
    orders.push(await orderFromUI(p, { restaurant: "Forno Verde", dishes: ["Margherita"] }));
    await pay(p);
    customerPages.push(p);
  }

  const kp = await openAs(browser, demo, kitchen, "/kitchen");
  for (const id of orders) {
    const card = kp.locator(`[data-testid=kitchen-order][data-order-id="${id}"]`);
    await card.getByRole("button", { name: "Accept order" }).click();
    await expect(card).toHaveAttribute("data-lane", "preparing");
  }
  for (const id of orders) {
    const card = kp.locator(`[data-testid=kitchen-order][data-order-id="${id}"]`);
    await card.getByRole("button", { name: "Mark ready" }).click();
    await expect(card).toHaveAttribute("data-lane", /waiting|assigned/);
  }

  // The only rider gets both offers (one per free slot) and accepts both.
  // An accepted card can linger until the next 2 s refresh, and a pending
  // second offer already reserves the other slot, so select by offer id and
  // wait for the assignment itself (slot ASSIGNED), not for free slots.
  const acceptedIds = [];
  while (acceptedIds.length < 2) {
    const fresh = acceptedIds.map((id) => `:not([data-offer-id="${id}"])`).join("");
    const offer = rp.locator(`[data-testid=offer]${fresh}`).first();
    await expect(offer).toBeVisible({ timeout: 60_000 });
    const id = await offer.getAttribute("data-offer-id");
    await offer.getByRole("button", { name: /Accept/ }).click();
    acceptedIds.push(id);
    await expect(rp.locator("[data-testid=slot][data-state=ASSIGNED]")).toHaveCount(acceptedIds.length, { timeout: 15_000 });
  }
  const cap = rp.getByTestId("rider-capacity");
  await expect(cap).toHaveAttribute("data-free", "0");
  await expect(rp.getByTestId("route-stops").getByTestId("route-stop")).toHaveCount(4);
  await rp.getByText("How these orders were planned").click();
  if (flags.feature_batching) {
    await expect(rp.getByText(/VROOM route optimizer|Exact route planner|Baseline order/).first()).toBeVisible();
  }
  if (flags.routing_provider === "osrm") {
    await expect(rp.getByText(/road route from the server's OSRM routing engine/)).toBeVisible({ timeout: 20_000 });
  } else {
    await expect(rp.getByText(/not a road route/)).toBeVisible();
  }

  // Walk the server's stop order: pickups keep both slots; each delivery frees one.
  const seen = [];
  for (let i = 0; i < 4; i += 1) {
    const type = await rp.getByTestId("route-stop").first().getAttribute("data-type");
    seen.push([type, await confirmNextStop(rp, type)]);
    const delivered = seen.filter(([t]) => t === "DROPOFF").length;
    await expect(cap).toHaveAttribute("data-free", String(delivered));
  }
  expect(seen.filter(([t]) => t === "PICKUP").map(([, id]) => id).sort()).toEqual([...orders].sort());
  for (const p of customerPages) await expect(p.getByTestId("order-status")).toHaveAttribute("data-status", "DELIVERED", { timeout: 30_000 });
  await api.dispose();
});
