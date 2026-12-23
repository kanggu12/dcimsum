import { fileURLToPath } from "node:url";
import { defineConfig, runnerImport, type Plugin } from "vite";
import react from "@vitejs/plugin-react";
import tailwind from "@tailwindcss/vite";

// words gives each language a module of its own, virtual:words/en and virtual:words/ko, with the words of all
// areas: in the sources both stand side by side, and a page needs one of them.
function words(): Plugin {
  const areas = fileURLToPath(new URL("./src/i18n/areas/index.ts", import.meta.url));
  return {
    name: "words",
    resolveId: (id) => (id.startsWith("virtual:words/") ? "\0" + id : undefined),
    async load(id) {
      if (!id.startsWith("\0virtual:words/")) return;
      const locale = id.slice(-2) as "en" | "ko";
      const { module, dependencies } = await runnerImport<typeof import("./src/i18n/areas")>(areas);
      for (const d of dependencies) this.addWatchFile(fileURLToPath(new URL(d, new URL("./", import.meta.url))));
      return `export default ${JSON.stringify(Object.assign({}, ...module.areas.map((a) => a[locale])))}`;
    },
    // Where each is, for theme.js to ask for the one that is read beside the app's script, not after it.
    transformIndexHtml: {
      order: "post",
      handler(html, { bundle }) {
        const at = (l: string) => Object.values(bundle ?? {}).find((c) => c.type === "chunk" && c.moduleIds.includes("\0virtual:words/" + l))?.fileName;
        return bundle ? html.replace("<script src", `<script data-en="./${at("en")}" data-ko="./${at("ko")}" src`) : html;
      },
    },
  };
}

// first names the file of what the app's own script imports outright, as against what is asked for later.
let start: Set<string> | undefined;
function first(id: string, ctx: { getModuleInfo: (id: string) => { importedIds: string[] } | null }) {
  if (!start) {
    start = new Set([fileURLToPath(new URL("./src/main.tsx", import.meta.url))]);
    for (const m of start) for (const i of ctx.getModuleInfo(m)?.importedIds ?? []) start.add(i);
  }
  return start.has(id) ? "app" : null;
}

// The pages are served by the dcimsum binary, which embeds this build. In development the
// dev server passes API calls to a dcimsum running on its usual port.
export default defineConfig({
  plugins: [react(), tailwind(), words()],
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
    // What the first page takes is one file: split by which later pages share what, it was 74, some of an icon
    // each, and a browser asks for six at a time over plain HTTP: on a slow line most of the wait was for turns.
    rolldownOptions: { output: { codeSplitting: { groups: [{ name: first }] } } },
    assetsInlineLimit: (file) => (/\.(woff2?|ttf|otf)$/.test(file) ? false : undefined),
  },
  // @ts-expect-error -- vitest reads this; vite's own type does not know it.
  test: { setupFiles: ["./src/i18n/both.ts"] },
  server: {
    proxy: { "/api": "http://127.0.0.1:8740" },
  },
});
