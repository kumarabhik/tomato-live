// Checkout idempotency. One logical checkout = one Idempotency-Key. The key
// is stored with a fingerprint of the canonical request body: a retry of the
// same basket (double click, timeout, reload) reuses the key, so the backend
// replays the original 201 instead of creating a second order. A changed
// basket gets a fresh key. The key is dropped once the order is confirmed.
const PREFIX = "tl-checkout:";

export function canonicalBody(body) {
  return JSON.stringify({
    restaurant_id: body.restaurant_id,
    total: body.total,
    dropoff: body.dropoff ? { lat: body.dropoff.lat, lng: body.dropoff.lng } : null,
    items: (body.items || []).map((i) => ({ name: i.name, quantity: i.quantity, price: i.price })),
  });
}

function newKey() {
  return `chk_${crypto.randomUUID()}`;
}

export function checkoutKey(customerId, body, storage = sessionStorage) {
  const fp = canonicalBody(body);
  const slot = PREFIX + customerId;
  try {
    const prev = JSON.parse(storage.getItem(slot) || "null");
    if (prev && prev.fp === fp && typeof prev.key === "string") return prev.key;
  } catch {
    // corrupted entry: replace it
  }
  const key = newKey();
  storage.setItem(slot, JSON.stringify({ fp, key }));
  return key;
}

export function clearCheckoutKey(customerId, storage = sessionStorage) {
  storage.removeItem(PREFIX + customerId);
}
