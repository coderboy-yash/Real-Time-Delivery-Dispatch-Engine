import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

// ForkFleet's website. /api goes to ForkFleet's own backend (server.mjs),
// which is the only thing that talks to Dispatch Engine's API.
export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    host: "localhost",
    port: 5175,
    strictPort: true,
    proxy: { "/api": { target: "http://127.0.0.1:8095" } },
  },
});
