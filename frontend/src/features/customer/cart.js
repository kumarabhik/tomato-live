// Cart: one restaurant at a time (an order has one restaurant_id). Kept in
// sessionStorage with the session so it never outlives the tab. Amounts are
// integer cents. Zustand is used because the cart is read by the header,
// the menu and checkout at once.
import { create } from "zustand";
import { persist, createJSONStorage } from "zustand/middleware";
import { sumCents } from "../../utils/money.js";

export const MAX_QTY = 20;

export const useCart = create(
  persist(
    (set, get) => ({
      owner: null, // customer actor id the cart belongs to
      slug: null,
      lines: [],   // [{id, name, priceCents, qty}]

      ensureOwner(customerId) {
        if (get().owner !== customerId) set({ owner: customerId, slug: null, lines: [] });
      },

      // add returns false (and changes nothing) if the cart holds another restaurant.
      add(slug, item) {
        const s = get();
        if (s.slug && s.slug !== slug && s.lines.length > 0) return false;
        const lines = [...s.lines];
        const i = lines.findIndex((l) => l.id === item.id);
        if (i >= 0) lines[i] = { ...lines[i], qty: Math.min(MAX_QTY, lines[i].qty + 1) };
        else lines.push({ id: item.id, name: item.name, priceCents: item.priceCents, qty: 1 });
        set({ slug, lines });
        return true;
      },

      setQty(id, qty) {
        const lines = get()
          .lines.map((l) => (l.id === id ? { ...l, qty: Math.max(0, Math.min(MAX_QTY, qty)) } : l))
          .filter((l) => l.qty > 0);
        set({ lines, slug: lines.length ? get().slug : null });
      },

      replaceWith(slug, item) {
        set({ slug, lines: [{ id: item.id, name: item.name, priceCents: item.priceCents, qty: 1 }] });
      },

      clear() {
        set({ slug: null, lines: [] });
      },
    }),
    { name: "tl-cart", storage: createJSONStorage(() => sessionStorage) },
  ),
);

export const cartCount = (s) => s.lines.reduce((a, l) => a + l.qty, 0);
export const cartTotal = (s) => sumCents(s.lines);
