/// <reference types="vitest/config" />
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// The Go server answers /api; `npm run dev` proxies to it.
const apiTarget = process.env.PLAYGROUND_API ?? "http://127.0.0.1:8090";

export default defineConfig({
  plugins: [react()],
  build: {
    outDir: "dist",
    emptyOutDir: true,
    // The server's Content-Security-Policy is default-src 'self', which
    // blocks data: URLs, so every asset must be a separate file.
    assetsInlineLimit: 0,
    // The Explorer is split into its own chunk; the ELK layout worker is a
    // separate file well over the default warning size.
    chunkSizeWarningLimit: 1700,
    // Every bundled package's license, shipped with the UI and the binary.
    license: { fileName: "third-party-licenses.md" },
  },
  server: {
    proxy: { "/api": { target: apiTarget } },
  },
  test: {
    environment: "jsdom",
    globals: true,
    setupFiles: ["./src/test/setup.ts"],
    css: { modules: { classNameStrategy: "non-scoped" } },
  },
});
