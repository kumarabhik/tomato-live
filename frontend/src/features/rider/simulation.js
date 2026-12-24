// Simulation path planning (pure). The simulator moves a rider toward the
// next stop of the SERVER's route plan, following the server's road geometry
// when it starts at the rider's position, otherwise a straight line. It halts
// at the stop: pickup and delivery are always confirmed by the rider.
import { advanceAlong, haversineM } from "../../utils/geo.js";

export const ARRIVE_M = 20;

function nearestIndex(coords, p) {
  let best = 0;
  let bd = Infinity;
  coords.forEach((c, i) => {
    const d = haversineM(c, p);
    if (d < bd) {
      bd = d;
      best = i;
    }
  });
  return { index: best, dist: bd };
}

// simPath returns the polyline from pos to the next stop ([] when idle).
export function simPath(pos, route) {
  const next = route?.route?.stops?.[0];
  if (!pos || !next) return [];
  const target = { lat: next.lat, lng: next.lng };
  const g = route.geometry;
  if (g?.source === "osrm" && g.origin === "rider_position" && g.coordinates?.length >= 2) {
    const coords = g.coordinates.map(([lng, lat]) => ({ lat, lng }));
    const from = nearestIndex(coords, pos);
    const to = nearestIndex(coords, target);
    if (from.dist < 150 && to.index >= from.index) {
      return [pos, ...coords.slice(from.index + 1, to.index + 1), target];
    }
  }
  return [pos, target];
}

// simStep advances `meters` along the path; arrived when within ARRIVE_M of
// the target (then snapped onto it).
export function simStep(pos, route, meters) {
  const path = simPath(pos, route);
  if (path.length < 2) return { point: pos, arrived: false, idle: true };
  const target = path[path.length - 1];
  if (haversineM(pos, target) <= ARRIVE_M) return { point: target, arrived: true, idle: false };
  const { point } = advanceAlong(path, meters);
  const arrived = haversineM(point, target) <= ARRIVE_M;
  return { point: arrived ? target : point, arrived, idle: false };
}
