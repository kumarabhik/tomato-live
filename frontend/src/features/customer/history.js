// Kitchen photo lookup for orders placed from THIS browser: the order list
// itself comes from GET /api/orders; this only remembers which demo catalog
// kitchen (slug) an order id came from, so its photo can be shown.
const KEY = "tl-orders:";
const MAX = 50;

export function rememberOrder(customerId, entry, storage = localStorage) {
  const list = listOrders(customerId, storage).filter((e) => e.id !== entry.id);
  list.unshift({ id: entry.id, slug: entry.slug || null, placedAt: entry.placedAt || new Date().toISOString() });
  storage.setItem(KEY + customerId, JSON.stringify(list.slice(0, MAX)));
}

export function listOrders(customerId, storage = localStorage) {
  try {
    const v = JSON.parse(storage.getItem(KEY + customerId) || "[]");
    return Array.isArray(v) ? v.filter((e) => e && typeof e.id === "string") : [];
  } catch {
    return [];
  }
}

export function orderSlug(customerId, orderId, storage = localStorage) {
  return listOrders(customerId, storage).find((e) => e.id === orderId)?.slug || null;
}
