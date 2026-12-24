// The guided end-to-end journey (F3-03). Every step acts as ONE real demo
// actor with that actor's own backend-issued token, calls the real API, and
// is marked done only when the SERVER confirms the new state (a response
// field, a re-read, or a live stream frame). Nothing is simulated except the
// rider's movement, which is labelled and sends real authorized pings.
import * as api from "../../services/api.js";
import { RESTAURANTS } from "../customer/catalog.js";
import { toWire } from "../../utils/money.js";
import { waitUntil } from "./poll.js";
import { planLabel } from "./plan.js";

export const ACTOR = {
  customer: "Demo customer 1",
  restaurant: "Demo kitchen 1",
  rider: "Offered rider",
  system: "Backend worker",
};

// The first catalogue kitchen is bound to the first demo restaurant actor.
export function tourOrderBody(restaurantId) {
  const dish = RESTAURANTS[0].menu[0];
  return {
    restaurant_id: restaurantId,
    total: toWire(dish.priceCents),
    items: [{ name: dish.name, quantity: 1, price: toWire(dish.priceCents) }],
  };
}

export function demoCast(demo) {
  const ids = demo?.identities || [];
  return {
    customer: ids.find((i) => i.role === "customer"),
    kitchen: ids.find((i) => i.role === "restaurant"),
    riders: ids.filter((i) => i.role === "rider"),
  };
}

async function findOffer(ctx, signal) {
  return waitUntil(async () => {
    for (const r of ctx.cast.riders) {
      const ov = await api.riderOverview(r.token, r.id);
      const offer = (ov.offers || []).find((o) => o.order_id === ctx.order.id);
      if (offer) return { rider: r, offer, overview: ov };
    }
    return null;
  }, { what: "a dispatch offer", timeoutMs: 90_000, everyMs: 1000, signal });
}

function ownSlotFree(ov, orderId) {
  return !(ov.slots || []).some((s) => s.order_id === orderId);
}

export const STEPS = [
  {
    id: "order", actor: "customer", title: "Customer places an order",
    explain: "POST /api/orders with an Idempotency-Key, as Demo customer 1. The total is the exact sum of the line items.",
    async run(ctx) {
      const key = `tour_${crypto.randomUUID()}`;
      const { order, replayed } = await api.createOrder(ctx.cast.customer.token, tourOrderBody(ctx.cast.kitchen.id), key);
      ctx.order = order;
      return { facts: [["Order", `#${order.id.slice(0, 8)}`], ["Status", order.status], ["Total", String(order.total)], ["Payment", order.payment_status], ["Replayed", replayed ? "yes" : "no"]] };
    },
  },
  {
    id: "pay", actor: "customer", title: "Mock payment succeeds",
    explain: "The server signs a mock payment event for the customer's own order and processes it like the webhook. The step waits until GET /api/orders/{id} says PAID.",
    async run(ctx, signal) {
      const ack = await api.payWithDemoService(ctx.cast.customer.token, ctx.order.id);
      const o = await waitUntil(async () => {
        const x = await api.getOrder(ctx.cast.customer.token, ctx.order.id);
        return x.payment_status === "PAID" ? x : null;
      }, { what: "payment_status PAID", timeoutMs: 20_000, everyMs: 700, signal });
      ctx.order = o;
      return { facts: [["Webhook outcome", ack.outcome], ["Event", ack.event_id], ["Payment (server)", o.payment_status], ["Version", String(o.version)]] };
    },
  },
  {
    id: "accept", actor: "restaurant", title: "Restaurant accepts the paid order",
    explain: "POST /api/orders/{id}/status ACCEPTED as Demo kitchen 1. An unpaid order would be refused with PAYMENT_REQUIRED.",
    async run(ctx) {
      const o = await api.setOrderStatus(ctx.cast.kitchen.token, ctx.order.id, "ACCEPTED");
      ctx.order = o;
      return { facts: [["Status (server)", o.status], ["Prep due", o.prep_due_at ? new Date(o.prep_due_at).toLocaleTimeString() : "—"], ["Version", String(o.version)]] };
    },
  },
  {
    id: "ready", actor: "restaurant", title: "Restaurant marks the food READY",
    explain: "POST /api/orders/{id}/status READY. Dispatch is not done inside this request: the server commits a durable dispatch job.",
    async run(ctx) {
      const o = await api.setOrderStatus(ctx.cast.kitchen.token, ctx.order.id, "READY");
      ctx.order = o;
      return { facts: [["Status (server)", o.status], ["Assignment", o.assignment ? "present" : "none yet"], ["Version", String(o.version)]] };
    },
  },
  {
    id: "offer", actor: "system", title: "Async dispatch creates a rider offer",
    explain: "The worker leases the dispatch job and reserves a slot on an eligible rider. Each rider's own overview (GET /api/riders/{id}/overview, with that rider's token) is checked until one shows the offer.",
    async run(ctx, signal) {
      const t0 = Date.now();
      const { rider, offer } = await findOffer(ctx, signal);
      ctx.rider = rider;
      ctx.offer = offer;
      return { facts: [["Offered to", rider.label], ["Offer", `#${offer.offer_id.slice(0, 8)}`], ["Answer within", `${Math.max(0, Math.round(offer.expires_in_seconds))} s (database deadline)`], ["Seen after", `${((Date.now() - t0) / 1000).toFixed(1)} s of polling`]] };
    },
  },
  {
    id: "claim", actor: "rider", title: "Rider accepts within the deadline",
    explain: "POST /api/riders/{id}/offers/{offerId}/accept as the offered rider. The database clock decides: an accept at or after the deadline is OFFER_EXPIRED.",
    async run(ctx) {
      const o = await api.acceptOffer(ctx.rider.token, ctx.rider.id, ctx.offer.offer_id);
      const ov = await api.riderOverview(ctx.rider.token, ctx.rider.id);
      const a = (ov.assignments || []).find((x) => x.order_id === ctx.order.id);
      if (!a) throw new Error("The server did not list the assignment after acceptance.");
      ctx.order = o;
      ctx.assignment = a;
      ctx.capacity = ov.capacity;
      ctx.freeAfterAccept = ov.free_slots;
      ctx.startPos = ov.presence?.position || o.pickup;
      return { facts: [["Order status", o.status], ["Assignment", `#${a.assignment_id.slice(0, 8)}`], ["Slots", `${ov.capacity - ov.free_slots} of ${ov.capacity} taken`], ["Route plan", planLabel(a.plan).text]] };
    },
  },
  {
    id: "move", actor: "rider", title: "Rider movement updates the customer map",
    explain: "A labelled simulator opens a location session for the rider and sends one real ping per second toward the server's next stop. The step waits for the customer's live stream to carry a rider position.",
    async run(ctx, signal) {
      await ctx.startDriver();
      const loc = await waitUntil(() => ctx.track().location, { what: "a rider position on the customer's stream", timeoutMs: 45_000, everyMs: 500, signal });
      return { facts: [["Position (stream)", `${loc.lat.toFixed(5)}, ${loc.lng.toFixed(5)}`], ["Observed", new Date(loc.observed_at).toLocaleTimeString()], ["Fresh", loc.stale ? "no (stale)" : "yes"]] };
    },
  },
  {
    id: "eta", actor: "customer", title: "Customer receives an updated ETA over SSE",
    explain: "The customer's authenticated stream (GET /api/orders/{id}/track) delivers eta_update frames computed by the server from the rider's route plan.",
    async run(ctx, signal) {
      const eta = await waitUntil(() => {
        const e = ctx.track().eta;
        return e && e.basis !== "ROUGH_PRE_DISPATCH" ? e : null;
      }, { what: "a route-based eta_update", timeoutMs: 45_000, everyMs: 500, signal });
      return { facts: [["ETA", `${Math.max(1, Math.round(eta.eta_seconds / 60))} min`], ["Basis", eta.basis || "—"], ["Stops before", String(eta.stops_before ?? "—")], ["At risk", eta.at_risk ? "yes" : "no"]] };
    },
  },
  {
    id: "pickup", actor: "rider", title: "Rider confirms pickup",
    explain: "When the simulator reaches the kitchen, the rider confirms PICKED_UP, fenced by assignment_id. The slot stays taken after pickup.",
    async run(ctx, signal) {
      await waitUntil(() => {
        const d = ctx.drive();
        return d.arrived && d.next?.type === "PICKUP" && d.next.order_id === ctx.order.id;
      }, { what: "the rider to reach the kitchen", timeoutMs: 180_000, everyMs: 500, signal });
      const o = await api.setRiderOrderStatus(ctx.rider.token, ctx.order.id, "PICKED_UP", ctx.assignment.assignment_id);
      ctx.planChanged();
      const ov = await api.riderOverview(ctx.rider.token, ctx.rider.id);
      ctx.order = o;
      return { facts: [["Status (server)", o.status], ["Slots after pickup", `${ov.capacity - ov.free_slots} of ${ov.capacity} taken`], ["Slot still held", ownSlotFree(ov, o.id) ? "no" : "yes"]] };
    },
  },
  {
    id: "deliver", actor: "rider", title: "Rider confirms delivery",
    explain: "At the drop-off the rider confirms DELIVERED with the same assignment fence.",
    async run(ctx, signal) {
      await waitUntil(() => {
        const d = ctx.drive();
        return d.arrived && d.next?.type === "DROPOFF" && d.next.order_id === ctx.order.id;
      }, { what: "the rider to reach the drop-off", timeoutMs: 240_000, everyMs: 500, signal });
      const o = await api.setRiderOrderStatus(ctx.rider.token, ctx.order.id, "DELIVERED", ctx.assignment.assignment_id);
      ctx.planChanged();
      ctx.stopDriver();
      ctx.order = o;
      return { facts: [["Status (server)", o.status], ["Delivered", o.delivered_at ? new Date(o.delivered_at).toLocaleTimeString() : "—"]] };
    },
  },
  {
    id: "release", actor: "rider", title: "Capacity is released",
    explain: "The rider's overview is re-read: the order's slot is free again and no stop for it remains in the route plan.",
    async run(ctx, signal) {
      const ov = await waitUntil(async () => {
        const x = await api.riderOverview(ctx.rider.token, ctx.rider.id);
        const stops = (x.route?.stops || []).filter((s) => s.order_id === ctx.order.id);
        return ownSlotFree(x, ctx.order.id) && stops.length === 0 ? x : null;
      }, { what: "the slot to be released", timeoutMs: 20_000, everyMs: 700, signal });
      return { facts: [["Free slots", `${ov.free_slots} of ${ov.capacity}`], ["Before delivery", `${ctx.freeAfterAccept} of ${ctx.capacity}`], ["Stops left for this order", "0"]] };
    },
  },
  {
    id: "done", actor: "customer", title: "Order shows DELIVERED",
    explain: "The customer re-reads the order with their own token, and the live stream closes as finished.",
    async run(ctx, signal) {
      const o = await api.getOrder(ctx.cast.customer.token, ctx.order.id);
      if (o.status !== "DELIVERED") throw new Error(`The server reports ${o.status}.`);
      await waitUntil(() => ctx.conn().phase === "finished", { what: "the stream to finish", timeoutMs: 20_000, everyMs: 500, signal });
      ctx.order = o;
      return { facts: [["Status (server)", o.status], ["Payment", o.payment_status], ["Stream", "finished"]] };
    },
  },
];
