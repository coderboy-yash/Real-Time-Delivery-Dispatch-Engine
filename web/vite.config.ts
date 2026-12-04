import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

// The browser only ever talks to the Vite dev server (localhost:5173).
// /ws and /api are forwarded to the demo-api (127.0.0.1:8090), so there are no
// cross-origin issues and the demo-api never needs to be exposed.
export default defineConfig({
  plugins: [react(), tailwindcss()],
  // Two pages: the console (index.html) and the hosted customer tracking
  // page (track.html), which platforms embed with <dispatch-tracking>.
  build: {
    rollupOptions: {
      input: { console: "index.html", track: "track.html" },
    },
  },
  server: {
    host: "localhost",
    port: 5173,
    strictPort: true,
    proxy: {
      "/ws": { target: "ws://127.0.0.1:8090", ws: true },
      "/api": { target: "http://127.0.0.1:8090" },
      // Partner Console and Docs call the public Jobs API directly, the way
      // an integrating platform would.
      "/v1": { target: "http://127.0.0.1:8080" },
    },
  },
});
