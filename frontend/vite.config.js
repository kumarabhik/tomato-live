import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { demoPaymentPlugin } from "./server/demoPayment.js";

// The browser talks to one origin. /api, /health and /openapi.json are
// proxied to the backend, so no CORS is needed and the SSE stream
// passes through unbuffered. TOMATO_BACKEND selects the backend; the default
// is the local compose stack.
const backend = process.env.TOMATO_BACKEND || "http://127.0.0.1:8080";
const proxy = {
  "/api": { target: backend, changeOrigin: false },
  "/health": { target: backend },
  "/openapi.json": { target: backend },
  "^/docs$": { target: backend },
};

export default defineConfig({
  plugins: [react(), tailwindcss(), demoPaymentPlugin()],
  server: { port: 5173, strictPort: true, host: "127.0.0.1", proxy },
  preview: { port: 4173, strictPort: true, host: "127.0.0.1", proxy },
  build: { sourcemap: true, chunkSizeWarningLimit: 1200 },
  test: {
    environment: "jsdom",
    setupFiles: ["./src/test/setup.js"],
    include: ["src/**/*.test.{js,jsx}", "server/**/*.test.js"],
    css: false,
  },
});
