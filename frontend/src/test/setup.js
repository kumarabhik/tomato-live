import "@testing-library/jest-dom/vitest";
import { afterEach } from "vitest";
import { cleanup } from "@testing-library/react";

afterEach(() => {
  cleanup();
  globalThis.sessionStorage?.clear();
  globalThis.localStorage?.clear();
});

// jsdom has no canvas: report "no WebGL" quietly so maps render their fallback.
if (globalThis.HTMLCanvasElement) {
  HTMLCanvasElement.prototype.getContext = () => null;
}
