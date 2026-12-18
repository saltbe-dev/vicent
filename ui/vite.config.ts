import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

// For UI work: run `vicent up`, then `pnpm dev`; the API goes to the daemon.
const daemon = process.env.VICENT_DEV_DAEMON ?? "http://127.0.0.1:7633";

export default defineConfig({
  plugins: [react(), tailwindcss()],
  build: {
    outDir: "../internal/web/ui",
    emptyOutDir: false,
  },
  server: {
    proxy: {
      "/api": {
        target: daemon,
        changeOrigin: true,
        // The daemon accepts changes only from its own origin.
        headers: { origin: daemon },
      },
    },
  },
});
