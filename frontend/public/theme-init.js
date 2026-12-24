// Apply the saved theme before first paint (no flash). Values: light | dark | system.
// A same-origin classic script (not inline) so the production CSP needs
// neither 'unsafe-inline' nor a hash (ADR D42). Loaded synchronously in <head>.
(function () {
  try {
    var t = localStorage.getItem("tl-theme") || "system";
    var dark = t === "dark" || (t === "system" && matchMedia("(prefers-color-scheme: dark)").matches);
    document.documentElement.classList.toggle("dark", dark);
  } catch (e) {}
})();
