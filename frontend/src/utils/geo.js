// Straight-line (great-circle) distance in metres. Used only where the UI
// says "straight-line"; road distances come from the server's route engine.
export function haversineM(a, b) {
  if (!a || !b) return null;
  const R = 6371008.8;
  const toRad = (d) => (d * Math.PI) / 180;
  const dLat = toRad(b.lat - a.lat);
  const dLng = toRad(b.lng - a.lng);
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(toRad(a.lat)) * Math.cos(toRad(b.lat)) * Math.sin(dLng / 2) ** 2;
  return 2 * R * Math.asin(Math.min(1, Math.sqrt(h)));
}

export function fmtDistance(m) {
  if (m == null || !Number.isFinite(m)) return "—";
  return m < 1000 ? `${Math.round(m)} m` : `${(m / 1000).toFixed(m < 10000 ? 1 : 0)} km`;
}

// stepToward moves `meters` from p toward q along a straight line (local
// equirectangular approximation, fine for a few hundred metres).
export function stepToward(p, q, meters) {
  const d = haversineM(p, q);
  if (!d || d <= meters) return { point: { lat: q.lat, lng: q.lng }, arrived: true };
  const f = meters / d;
  return { point: { lat: p.lat + (q.lat - p.lat) * f, lng: p.lng + (q.lng - p.lng) * f }, arrived: false };
}

// advanceAlong walks `meters` along a polyline of {lat,lng} points starting at
// index 0 and returns the new position and the remaining polyline.
export function advanceAlong(path, meters) {
  if (!path.length) return { point: null, rest: [] };
  let pos = path[0];
  let budget = meters;
  let i = 1;
  while (i < path.length) {
    const seg = haversineM(pos, path[i]);
    if (seg > budget) {
      const { point } = stepToward(pos, path[i], budget);
      return { point, rest: [point, ...path.slice(i)] };
    }
    budget -= seg;
    pos = path[i];
    i += 1;
  }
  return { point: pos, rest: [pos] };
}
