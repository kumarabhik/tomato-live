// Demo city creation through the backend's EVAL_MODE actor hook
// (POST /api/eval/actors). Shared by the demo access page and the guided
// showcase. Every identity is a real backend-issued token; there is no
// client-side role switch.
import { createEvalActors } from "../../services/api.js";
import { buildDemo } from "./session.js";
import { RESTAURANTS } from "../customer/catalog.js";

export const CITIES = [
  { id: "blr", name: "Bengaluru", area: "Indiranagar", near: { lat: 12.9719, lng: 77.6412 } },
  { id: "bom", name: "Mumbai", area: "Bandra West", near: { lat: 19.0596, lng: 72.8295 } },
  { id: "del", name: "Delhi", area: "Hauz Khas", near: { lat: 28.5494, lng: 77.2001 } },
];

// One kitchen per demo restaurant, a few riders with two-order capacity, and
// two customers so ownership (one customer cannot see another's order) can be
// demonstrated.
export const COHORT = { riders: 4, restaurants: RESTAURANTS.length, customers: 2, rider_capacity: 2 };

export async function createDemoCity(cityId, cohort = COHORT) {
  const c = CITIES.find((x) => x.id === cityId) || CITIES[0];
  const res = await createEvalActors({ ...cohort, near: c.near });
  return buildDemo(res, c.near, `${c.area}, ${c.name}`);
}
