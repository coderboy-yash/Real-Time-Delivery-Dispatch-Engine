import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

// OrderNow's website. /api goes to OrderNow's own backend (server.mjs),
// which is the only thing that talks to Dispatch Engine.
export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: { host: "localhost", port: 5176, strictPort: true, proxy: { "/api": { target: "http://127.0.0.1:8096" } } },
});
