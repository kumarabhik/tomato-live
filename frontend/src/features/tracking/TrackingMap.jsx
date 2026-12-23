// Order map: MapLibre GL with OpenFreeMap vector tiles (free, no key; map data
// © OpenStreetMap contributors, ODbL). Shows the kitchen, the drop-off and,
// when the server provides a fenced position, the rider. The backend exposes
// no route geometry, so the only line drawn is a dashed straight connection
// that is labelled as illustrative. If WebGL or the tiles fail, a text
// fallback shows the same facts.
import { useEffect, useRef, useState } from "react";
import { loadMapLibre } from "../../services/maplibre.js";
import { MapPinned } from "lucide-react";

export const STYLE_URL = {
  light: "https://tiles.openfreemap.org/styles/positron",
  dark: "https://tiles.openfreemap.org/styles/dark",
};

const ICONS = {
  pickup: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 10h18l-2-6H5z"/><path d="M5 10v10h14V10"/><path d="M10 20v-5h4v5"/></svg>',
  dropoff: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 11 12 3l9 8"/><path d="M5 10v10h14V10"/></svg>',
  rider: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><circle cx="5.5" cy="17.5" r="3.5"/><circle cx="18.5" cy="17.5" r="3.5"/><path d="M15 6h2l3 11.5M5.5 17.5 9 9h6l-3 8.5"/></svg>',
};

function markerEl(kind, label) {
  const el = document.createElement("div");
  el.className = `tl-marker tl-marker-${kind}`;
  el.setAttribute("role", "img");
  el.setAttribute("aria-label", label);
  el.innerHTML = ICONS[kind]; // static SVG constants only, never user data
  return el;
}

function webglAvailable() {
  try {
    const c = document.createElement("canvas");
    return !!(c.getContext("webgl2") || c.getContext("webgl"));
  } catch {
    return false;
  }
}

// connectionLine: which straight segment to draw, given the order phase.
export function connectionLine({ pickup, dropoff, rider, status }) {
  if (rider && status === "PICKED_UP" && dropoff) return [rider, dropoff];
  if (rider && pickup && status !== "PICKED_UP") return [rider, pickup];
  if (pickup && dropoff) return [pickup, dropoff];
  return null;
}

export function TrackingMap({ pickup, dropoff, rider, status, theme = "light" }) {
  const box = useRef(null);
  const mapRef = useRef(null);
  const markers = useRef({});
  const [failed, setFailed] = useState(() => typeof window !== "undefined" && !webglAvailable());
  const [ready, setReady] = useState(false);
  const fitted = useRef(""); // which marker kinds the viewport was fitted to
  const pointsRef = useRef([]); // latest points, for refitting on resize
  const userMoved = useRef(false); // stop auto-framing once the user pans/zooms

  // Create the map once per theme (style switch = fresh map, simplest and safe).
  useEffect(() => {
    if (failed || !box.current) return undefined;
    let cancelled = false;
    let map;
    let failTimer = null;
    let styleLoaded = false;
    loadMapLibre()
      .then((maplibregl) => {
        if (cancelled) return;
        const center = pickup || dropoff || { lat: 12.97, lng: 77.59 };
        map = new maplibregl.Map({
          container: box.current,
          style: STYLE_URL[theme] || STYLE_URL.light,
          center: [center.lng, center.lat],
          zoom: 13.5,
          attributionControl: { compact: true },
          cooperativeGestures: true,
        });
        map.addControl(new maplibregl.NavigationControl({ showCompass: false }), "top-right");
        map._tl = maplibregl;
        mapRef.current = map;
        // Only a style that never loads makes the map unusable; individual
        // tile errors later are tolerated (MapLibre retries/skips them).
        failTimer = setTimeout(() => {
          if (!cancelled && !styleLoaded) {
            console.warn("map unavailable: style did not load in time");
            setFailed(true);
          }
        }, 15000);
        // Keep everything in frame when the container changes size (rotation,
        // responsive layout), unless the user has taken control of the view.
        const markMoved = (e) => {
          if (e.originalEvent) userMoved.current = true;
        };
        map.on("dragstart", markMoved);
        map.on("zoomstart", markMoved);
        map.on("resize", () => {
          const pts = pointsRef.current;
          if (userMoved.current || !pts.length) return;
          const b = new maplibregl.LngLatBounds();
          pts.forEach((p) => b.extend([p.lng, p.lat]));
          map.fitBounds(b, { padding: { top: 64, bottom: 64, left: 48, right: 56 }, maxZoom: 15.5, duration: 0 });
        });
        map.on("load", () => {
          styleLoaded = true;
          clearTimeout(failTimer);
          map.addSource("tl-line", { type: "geojson", data: { type: "FeatureCollection", features: [] } });
          map.addLayer({
            id: "tl-line",
            type: "line",
            source: "tl-line",
            paint: { "line-color": theme === "dark" ? "#ff7a7e" : "#c9343a", "line-width": 3, "line-dasharray": [1.2, 1.6], "line-opacity": 0.85 },
          });
          setReady(true);
        });
        map.on("error", (e) => {
          // A failure to fetch the style itself means no usable map.
          const msg = String(e?.error?.message || "");
          if (!cancelled && !styleLoaded && /style|Failed to fetch|NetworkError/i.test(msg)) {
            console.warn("map unavailable:", msg);
            setFailed(true);
          }
        });
      })
      .catch((e) => {
        console.warn("map unavailable:", e?.message || e);
        setFailed(true);
      });
    return () => {
      cancelled = true;
      clearTimeout(failTimer);
      setReady(false);
      fitted.current = "";
      userMoved.current = false;
      markers.current = {};
      map?.remove();
      mapRef.current = null;
    };
  }, [theme, failed]); // eslint-disable-line react-hooks/exhaustive-deps

  // Sync markers, line and viewport with the latest facts.
  useEffect(() => {
    const map = mapRef.current;
    if (!map || !ready) return;
    const ml = map._tl;
    const want = {
      pickup: pickup && { p: pickup, label: "Kitchen" },
      dropoff: dropoff && { p: dropoff, label: "Drop-off" },
      rider: rider && { p: rider, label: rider.stale ? "Rider (last known position, stale)" : "Rider" },
    };
    for (const kind of Object.keys(want)) {
      const w = want[kind];
      const have = markers.current[kind];
      if (!w) {
        have?.remove();
        delete markers.current[kind];
        continue;
      }
      if (!have) {
        markers.current[kind] = new ml.Marker({ element: markerEl(kind, w.label) }).setLngLat([w.p.lng, w.p.lat]).addTo(map);
      } else {
        have.setLngLat([w.p.lng, w.p.lat]);
        have.getElement().setAttribute("aria-label", w.label);
      }
      if (kind === "rider") markers.current.rider.getElement().classList.toggle("is-stale", !!rider.stale);
    }
    const seg = connectionLine({ pickup, dropoff, rider, status });
    map.getSource("tl-line")?.setData({
      type: "FeatureCollection",
      features: seg ? [{ type: "Feature", properties: {}, geometry: { type: "LineString", coordinates: seg.map((p) => [p.lng, p.lat]) } }] : [],
    });
    const pts = [pickup, dropoff, rider].filter(Boolean);
    pointsRef.current = pts;
    const kinds = [pickup && "p", dropoff && "d", rider && "r"].filter(Boolean).join("");
    if (pts.length && fitted.current !== kinds) {
      const b = new ml.LngLatBounds();
      pts.forEach((p) => b.extend([p.lng, p.lat]));
      map.fitBounds(b, { padding: { top: 64, bottom: 64, left: 48, right: 56 }, maxZoom: 15.5, duration: 0 });
      fitted.current = kinds;
    }
  }, [pickup, dropoff, rider, status, ready]);

  if (failed) {
    return (
      <div className="grid min-h-[260px] place-items-center rounded-2xl border border-line bg-surface-2 p-6 text-center" data-testid="map-fallback">
        <div className="grid justify-items-center gap-2 text-sm">
          <MapPinned className="size-6 text-muted" aria-hidden="true" />
          <p className="font-medium text-ink">The map can't be shown in this browser right now.</p>
          <p className="text-muted">
            Kitchen {pickup ? `${pickup.lat.toFixed(4)}, ${pickup.lng.toFixed(4)}` : "unknown"} · Drop-off{" "}
            {dropoff ? `${dropoff.lat.toFixed(4)}, ${dropoff.lng.toFixed(4)}` : "unknown"}
            {rider ? ` · Rider ${rider.lat.toFixed(4)}, ${rider.lng.toFixed(4)}${rider.stale ? " (stale)" : ""}` : ""}
          </p>
        </div>
      </div>
    );
  }

  return (
    <figure className="relative overflow-hidden rounded-2xl border border-line">
      <div ref={box} className="h-[320px] w-full sm:h-[380px]" aria-label="Order map" role="region" />
      <figcaption className="pointer-events-none absolute left-2 top-2 max-w-[calc(100%-4rem)] rounded-md bg-surface/90 px-2 py-1 text-[11px] leading-snug text-muted shadow-card">
        Dashed line: straight-line connection for illustration, not a road route.
      </figcaption>
    </figure>
  );
}
