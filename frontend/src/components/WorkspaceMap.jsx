// WorkspaceMap: one MapLibre map for the role workspaces (kitchen, rider,
// operations). Everything is drawn from GeoJSON sources so hundreds of points
// stay cheap:
//   points   [{id, lat, lng, color, label, ring?}]       circles, clickable
//   lines    [{id, coords: [[lng,lat],...], kind}]       kind "road" (solid: a
//            road route returned by the server's routing engine) or
//            "illustrative" (dashed straight connection, never a road)
//   polygons [{id, ring: [[lng,lat],...], color, opacity}]  e.g. H3 cells
// Maps are supplementary: every workspace also lists the same facts as text,
// and when WebGL or the tiles fail the `fallback` node is shown instead.
import { useEffect, useRef, useState } from "react";
import { MapPinned } from "lucide-react";
import { loadMapLibre } from "../services/maplibre.js";
import { STYLE_URL } from "../features/tracking/TrackingMap.jsx";

const EMPTY = { type: "FeatureCollection", features: [] };

function webglAvailable() {
  try {
    const c = document.createElement("canvas");
    return !!(c.getContext("webgl2") || c.getContext("webgl"));
  } catch {
    return false;
  }
}

function pointsFC(points, selectedId) {
  return {
    type: "FeatureCollection",
    features: points.map((p) => ({
      type: "Feature",
      id: undefined,
      properties: { id: p.id, color: p.color, label: p.label || "", selected: p.id === selectedId ? 1 : 0, size: p.size || 7, ring: p.ring || "#ffffff" },
      geometry: { type: "Point", coordinates: [p.lng, p.lat] },
    })),
  };
}

function linesFC(lines) {
  return {
    type: "FeatureCollection",
    features: lines
      .filter((l) => l.coords?.length >= 2)
      .map((l) => ({ type: "Feature", properties: { id: l.id, kind: l.kind, color: l.color || "" }, geometry: { type: "LineString", coordinates: l.coords } })),
  };
}

function polygonsFC(polygons, selectedId) {
  return {
    type: "FeatureCollection",
    features: polygons.map((g) => ({
      type: "Feature",
      properties: { id: g.id, color: g.color, opacity: g.opacity ?? 0.45, selected: g.id === selectedId ? 1 : 0 },
      geometry: { type: "Polygon", coordinates: [g.ring] },
    })),
  };
}

export function WorkspaceMap({
  points = [],
  lines = [],
  polygons = [],
  selectedId = null,
  onSelect,
  theme = "light",
  center,
  fitKey = "",
  className = "h-[320px] sm:h-[420px]",
  label = "Map",
  caption,
  fallback,
}) {
  const box = useRef(null);
  const mapRef = useRef(null);
  const [failed, setFailed] = useState(() => typeof window !== "undefined" && !webglAvailable());
  const [ready, setReady] = useState(false);
  const fitted = useRef(null);
  const onSelectRef = useRef(onSelect);
  onSelectRef.current = onSelect;

  useEffect(() => {
    if (failed || !box.current) return undefined;
    let cancelled = false;
    let map;
    let failTimer = null;
    let styleLoaded = false;
    loadMapLibre()
      .then((ml) => {
        if (cancelled) return;
        const c = center || points[0] || { lat: 12.9716, lng: 77.5946 };
        map = new ml.Map({
          container: box.current,
          style: STYLE_URL[theme] || STYLE_URL.light,
          center: [c.lng, c.lat],
          zoom: 13,
          attributionControl: { compact: true },
          cooperativeGestures: true,
        });
        map.addControl(new ml.NavigationControl({ showCompass: false }), "top-right");
        map._tl = ml;
        mapRef.current = map;
        failTimer = setTimeout(() => {
          if (!cancelled && !styleLoaded) setFailed(true);
        }, 15000);
        map.on("load", () => {
          styleLoaded = true;
          clearTimeout(failTimer);
          const dark = theme === "dark";
          map.addSource("ws-poly", { type: "geojson", data: EMPTY });
          map.addLayer({ id: "ws-poly-fill", type: "fill", source: "ws-poly", paint: { "fill-color": ["get", "color"], "fill-opacity": ["get", "opacity"] } });
          map.addLayer({
            id: "ws-poly-line",
            type: "line",
            source: "ws-poly",
            paint: { "line-color": ["case", ["==", ["get", "selected"], 1], dark ? "#f8fafc" : "#111827", ["get", "color"]], "line-width": ["case", ["==", ["get", "selected"], 1], 2.5, 0.8] },
          });
          map.addSource("ws-lines", { type: "geojson", data: EMPTY });
          map.addLayer({
            id: "ws-road",
            type: "line",
            source: "ws-lines",
            filter: ["==", ["get", "kind"], "road"],
            layout: { "line-join": "round", "line-cap": "round" },
            paint: { "line-color": dark ? "#60a5fa" : "#2563eb", "line-width": 4, "line-opacity": 0.9 },
          });
          map.addLayer({
            id: "ws-illustrative",
            type: "line",
            source: "ws-lines",
            filter: ["==", ["get", "kind"], "illustrative"],
            paint: { "line-color": dark ? "#ff7a7e" : "#c9343a", "line-width": 2.5, "line-dasharray": [1.2, 1.6], "line-opacity": 0.85 },
          });
          map.addSource("ws-points", { type: "geojson", data: EMPTY });
          map.addLayer({
            id: "ws-points",
            type: "circle",
            source: "ws-points",
            paint: {
              "circle-color": ["get", "color"],
              "circle-radius": ["case", ["==", ["get", "selected"], 1], ["+", ["get", "size"], 4], ["get", "size"]],
              "circle-stroke-color": ["case", ["==", ["get", "selected"], 1], dark ? "#f8fafc" : "#111827", ["get", "ring"]],
              "circle-stroke-width": ["case", ["==", ["get", "selected"], 1], 3, 2],
            },
          });
          for (const layer of ["ws-points", "ws-poly-fill"]) {
            map.on("click", layer, (e) => {
              const f = e.features?.[0];
              if (f) onSelectRef.current?.({ layer: layer === "ws-points" ? "point" : "polygon", id: f.properties.id });
            });
            map.on("mouseenter", layer, () => (map.getCanvas().style.cursor = "pointer"));
            map.on("mouseleave", layer, () => (map.getCanvas().style.cursor = ""));
          }
          setReady(true);
        });
        map.on("error", (e) => {
          const msg = String(e?.error?.message || "");
          if (!cancelled && !styleLoaded && /style|Failed to fetch|NetworkError/i.test(msg)) setFailed(true);
        });
      })
      .catch(() => setFailed(true));
    return () => {
      cancelled = true;
      clearTimeout(failTimer);
      setReady(false);
      fitted.current = null;
      map?.remove();
      mapRef.current = null;
    };
  }, [theme, failed]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    const map = mapRef.current;
    if (!map || !ready) return;
    map.getSource("ws-points")?.setData(pointsFC(points, selectedId));
    map.getSource("ws-lines")?.setData(linesFC(lines));
    map.getSource("ws-poly")?.setData(polygonsFC(polygons, selectedId));
    if (fitted.current !== fitKey) {
      const ml = map._tl;
      const b = new ml.LngLatBounds();
      let n = 0;
      points.forEach((p) => {
        b.extend([p.lng, p.lat]);
        n += 1;
      });
      lines.forEach((l) => l.coords?.forEach((c) => {
        b.extend(c);
        n += 1;
      }));
      polygons.forEach((g) => g.ring.forEach((c) => {
        b.extend(c);
        n += 1;
      }));
      if (n) {
        map.fitBounds(b, { padding: 48, maxZoom: 15.5, duration: 0 });
        fitted.current = fitKey;
      }
    }
  }, [points, lines, polygons, selectedId, ready, fitKey]);

  if (failed) {
    return (
      <div className={`grid place-items-center rounded-2xl border border-line bg-surface-2 p-6 text-center ${className}`} data-testid="map-fallback">
        <div className="grid justify-items-center gap-2 text-sm">
          <MapPinned className="size-6 text-muted" aria-hidden="true" />
          <p className="font-medium text-ink">The map can't be shown in this browser right now.</p>
          {fallback && <div className="text-muted">{fallback}</div>}
        </div>
      </div>
    );
  }

  return (
    <figure className="relative overflow-hidden rounded-2xl border border-line">
      <div ref={box} className={`w-full ${className}`} aria-label={label} role="region" />
      {caption && (
        <figcaption className="pointer-events-none absolute top-2 left-2 max-w-[calc(100%-3.75rem)] rounded-md bg-surface/90 px-2 py-1 text-[11px] leading-snug text-muted shadow-card">
          {caption}
        </figcaption>
      )}
    </figure>
  );
}
