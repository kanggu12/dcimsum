import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwind from "@tailwindcss/vite";

// The pages are served by the dcimsum binary, which embeds this build. In development the
// dev server passes API calls to a dcimsum running on its usual port.
export default defineConfig({
  plugins: [react(), tailwind()],
  build: {
    // A server room may only have an old browser on a jump host; the targets are what the
    // fonts and CSS need anyway.
    target: "es2022",
    // Source maps stay out of the binary: they would double its size for nobody.
    sourcemap: false,
    chunkSizeWarningLimit: 900,
  },
  server: {
    proxy: { "/api": "http://127.0.0.1:8740" },
  },
});
