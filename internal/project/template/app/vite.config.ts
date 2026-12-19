import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";
import vicentSource from "./vicent/source-plugin.js";
import vicentTokens from "./vicent/tokens-plugin.js";

// Vicent starts the dev server with PORT set, and shows it through its preview.
export default defineConfig({
  plugins: [vicentTokens(), vicentSource(), react(), tailwindcss()],
  server: {
    host: "127.0.0.1",
    port: Number(process.env.PORT) || 5173,
    strictPort: true,
  },
});
