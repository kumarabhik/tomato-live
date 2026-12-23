// Lazy MapLibre loader. maplibre-gl v6 is ESM-only (no default export) and
// runs its tile parsing in a separate, self-contained module worker that it
// looks up next to its own file. A bundler moves that file, so the worker is
// emitted as a Vite asset and its URL is set explicitly; without this the map
// stays blank ("Worker failed to load").
let pending = null;

export function loadMapLibre() {
  if (!pending) {
    pending = Promise.all([import("maplibre-gl"), import("maplibre-gl/dist/maplibre-gl-worker.mjs?url")]).then(([ml, worker]) => {
      ml.setWorkerUrl(worker.default);
      return ml;
    });
    pending.catch(() => {
      pending = null; // allow a retry on the next mount
    });
  }
  return pending;
}
