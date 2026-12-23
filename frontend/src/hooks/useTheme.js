// Theme: "light" | "dark" | "system", stored in localStorage "tl-theme"
// (read before first paint by the inline script in index.html). One shared
// store, so the header toggle, the maps and anything else agree.
import { useEffect } from "react";
import { create } from "zustand";

const KEY = "tl-theme";

function systemDark() {
  return !!window.matchMedia?.("(prefers-color-scheme: dark)").matches;
}

function resolve(pref) {
  if (pref === "light" || pref === "dark") return pref;
  return systemDark() ? "dark" : "light";
}

function applyClass(resolved) {
  document.documentElement.classList.toggle("dark", resolved === "dark");
}

const initialPref = (typeof localStorage !== "undefined" && localStorage.getItem(KEY)) || "system";

export const useThemeStore = create((set, get) => ({
  pref: initialPref,
  resolved: resolve(initialPref),
  set(pref) {
    localStorage.setItem(KEY, pref);
    const resolved = resolve(pref);
    applyClass(resolved);
    set({ pref, resolved });
  },
  toggle() {
    get().set(get().resolved === "dark" ? "light" : "dark");
  },
  syncSystem() {
    if (get().pref !== "system") return;
    const resolved = resolve("system");
    applyClass(resolved);
    set({ resolved });
  },
}));

let listening = false;

export function useTheme() {
  const state = useThemeStore();
  useEffect(() => {
    if (listening || !window.matchMedia) return;
    listening = true;
    window.matchMedia("(prefers-color-scheme: dark)").addEventListener?.("change", () => useThemeStore.getState().syncSystem());
  }, []);
  return state;
}
