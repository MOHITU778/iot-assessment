import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// In dev, proxy API + SSE to a locally running backend so the browser sees a
// single origin (same as production behind nginx) and no CORS is needed.
// No manualChunks: splitting react/react-dom/scheduler across hand-made chunks
// can break module init order at runtime. The heavy chart is lazy-loaded instead.
export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: {
      "/api": { target: process.env.BACKEND_URL ?? "http://localhost:8080", changeOrigin: true },
    },
  },
});
