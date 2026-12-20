import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwind from "@tailwindcss/vite";

// The pages are served by the dcimsum binary, which embeds this build. In development the
// dev server passes API calls to a dcimsum running on its usual port.
export default defineConfig({
  plugins: [react(), tailwind()],
  // Files are named from where they are and not from the top: the server may be under a path of
  // its own, which it writes into index.html when it starts (internal/webui).
  base: "./",
  build: {
    // A server room may only have an old browser on a jump host; the targets are what the
    // fonts and CSS need anyway.
    target: "es2022",
    // Source maps stay out of the binary: they would double its size for nobody.
    sourcemap: false,
    // The first one has the words of both languages; it is read once and kept by the browser.
    chunkSizeWarningLimit: 1100,
    // Fonts stay files: the server's Content-Security-Policy says font-src 'self', which refuses
    // the data: URLs Vite would make of the smallest subsets.
    assetsInlineLimit: (file) => (/\.(woff2?|ttf|otf)$/.test(file) ? false : undefined),
  },
  server: {
    proxy: { "/api": "http://127.0.0.1:8740" },
  },
});
