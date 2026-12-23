// Pick a drop-off point by clicking the map. Falls back to numeric inputs if
// the map cannot load. The chosen point is sent as `dropoff`; the server
// validates it.
import { useEffect, useRef, useState } from "react";
import { loadMapLibre } from "../../services/maplibre.js";
import { STYLE_URL } from "../tracking/TrackingMap.jsx";

export function DropoffPicker({ center, value, onChange, theme = "light" }) {
  const box = useRef(null);
  const marker = useRef(null);
  const mapRef = useRef(null);
  const [failed, setFailed] = useState(false);
  const onChangeRef = useRef(onChange);
  onChangeRef.current = onChange;

  useEffect(() => {
    if (!box.current) return undefined;
    let map;
    let cancelled = false;
    loadMapLibre()
      .then((ml) => {
        if (cancelled) return;
        try {
          map = new ml.Map({
            container: box.current,
            style: STYLE_URL[theme] || STYLE_URL.light,
            center: [center.lng, center.lat],
            zoom: 14,
            attributionControl: { compact: true },
          });
        } catch {
          setFailed(true);
          return;
        }
        mapRef.current = { map, ml };
        map.on("click", (e) => {
          const p = { lat: Number(e.lngLat.lat.toFixed(6)), lng: Number(e.lngLat.lng.toFixed(6)) };
          onChangeRef.current(p);
        });
      })
      .catch((e) => {
        console.warn("map unavailable:", e?.message || e);
        setFailed(true);
      });
    return () => {
      cancelled = true;
      marker.current = null;
      map?.remove();
      mapRef.current = null;
    };
  }, [theme]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    const m = mapRef.current;
    if (!m || !value) return;
    if (!marker.current) {
      const el = document.createElement("div");
      el.className = "tl-marker tl-marker-dropoff";
      el.setAttribute("role", "img");
      el.setAttribute("aria-label", "Chosen drop-off");
      marker.current = new m.ml.Marker({ element: el }).setLngLat([value.lng, value.lat]).addTo(m.map);
    } else {
      marker.current.setLngLat([value.lng, value.lat]);
    }
  }, [value]);

  if (failed) {
    return (
      <div className="grid gap-3 sm:grid-cols-2">
        <p className="text-sm text-muted sm:col-span-2">The map couldn't load. Enter the drop-off coordinates instead.</p>
        {["lat", "lng"].map((k) => (
          <label key={k} className="field">
            <span>{k === "lat" ? "Latitude" : "Longitude"}</span>
            <input
              className="input"
              inputMode="decimal"
              value={value?.[k] ?? ""}
              onChange={(e) => {
                const n = Number(e.target.value);
                if (Number.isFinite(n)) onChange({ ...(value || center), [k]: n });
              }}
            />
          </label>
        ))}
      </div>
    );
  }

  return (
    <div className="grid gap-2">
      <div ref={box} className="h-64 w-full overflow-hidden rounded-2xl border border-line" role="region" aria-label="Drop-off map. Click to place the drop-off point." />
      <p className="text-xs text-muted" aria-live="polite">
        {value ? `Drop-off set to ${value.lat.toFixed(5)}, ${value.lng.toFixed(5)}.` : "Click the map to set where the rider should deliver."}
      </p>
    </div>
  );
}
