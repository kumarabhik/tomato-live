// H3 cell geometry for the surge heatmap. The server sends cell ids; the
// boundary is computed with h3-js (Apache-2.0), the same H3 library family
// the backend uses. Invalid ids are skipped and counted, never guessed.
import { cellToBoundary, isValidCell } from "h3-js";

// Ordinal blue ramp for levels 0..3 (dataviz reference steps 250/400/550/700;
// the lightest still clears 2:1 on the light surface).
export const LEVEL_COLOR = ["#84b9f3", "#338ced", "#1b64be", "#0e3d7e"];
export const LEVEL_LABEL = ["Level 0 (balanced)", "Level 1", "Level 2", "Level 3 (highest)"];

export function zonePolygons(zones = []) {
  const polygons = [];
  let invalid = 0;
  for (const z of zones) {
    if (!z.cell || !isValidCell(z.cell)) {
      invalid += 1;
      continue;
    }
    const ring = cellToBoundary(z.cell, true); // [lng, lat] pairs
    if (ring.length && (ring[0][0] !== ring[ring.length - 1][0] || ring[0][1] !== ring[ring.length - 1][1])) ring.push(ring[0]);
    const level = Math.max(0, Math.min(3, z.level | 0));
    polygons.push({ id: `${z.scope}:${z.cell}`, ring, color: LEVEL_COLOR[level], opacity: z.zero_supply ? 0.7 : 0.45, zone: z });
  }
  return { polygons, invalid };
}
