import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    proxy: {
      "/api": {
        target: process.env.CAREERPILOT_API_URL ?? "http://127.0.0.1:8081",
        // Preserve the browser-facing host for the Go API's origin check.
        changeOrigin: false,
      },
    },
  },
});
