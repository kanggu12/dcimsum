// Puts the demo's site together: the pages as they are built for the server (web/dist), the part that stands in for
// the network (page.ts, worker.ts), the server itself, and the answers that it gives now, recorded for the first
// seconds of a visit. scripts/demo.sh runs it, in a container.
//
//   node demo/site.mjs SERVER_FOLDER OUT_FOLDER
//
// BASE is the path the site is under.
import { createHash } from "node:crypto";
import { cpSync, mkdirSync, readFileSync, readdirSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { build } from "vite";
import { record } from "./record.mjs";
import { serve } from "./serve.mjs";

const [server, out] = process.argv.slice(2);
const base = process.env.BASE ?? "/dcimsum";
const web = fileURLToPath(new URL("..", import.meta.url));

rmSync(out, { recursive: true, force: true });
cpSync(join(web, "dist"), out, { recursive: true });
cpSync(join(web, "../docs/THIRD_PARTY_NOTICES.md"), join(out, "licenses.txt"));
cpSync(join(web, "../docs/assets/card.png"), join(out, "card.png"));
const index = readFileSync(join(web, "dist/index.html"), "utf8");
rmSync(join(out, "index.html"));

// The two scripts, each in one file: a worker that is no module runs in every browser the pages run in.
const work = join(out, "demo");
mkdirSync(join(work, "answers"), { recursive: true });
for (const name of ["page", "worker"]) {
  await build({
    configFile: false, root: web, logLevel: "warn",
    build: { outDir: work, emptyOutDir: false, target: "es2022", copyPublicDir: false, lib: { entry: join(web, `demo/${name}.ts`), formats: ["iife"], name, fileName: () => `${name}.js` } },
  });
}
for (const f of ["server.wasm.xz", "example.db.xz", "wasm_exec.js"]) cpSync(join(server, f), join(work, f));
const page = readFileSync(join(work, "page.js"), "utf8");
const script = (recorded) => `(() => { const RECORDED = ${JSON.stringify(recorded)};\n${page}\n})();\n`;

// The policy is the server's own, but for what a page cannot say of itself.
const policy = /"Content-Security-Policy", "([^"]+)"/.exec(readFileSync(join(web, "../internal/webui/webui.go"), "utf8"))[1].replace(/; frame-ancestors [^;]+/, "");
// What a chat or a forum shows of a link to it. The picture is asked for from there, so its address is a whole one.
const about = "A console for server rooms, in one file. An example data center to look around in, in the browser, with nothing to install.";
const card = Object.entries({
  "og:type": "website", "og:site_name": "dcimsum", "og:title": "dcimsum", "og:description": about, "og:url": `https://kanggu12.github.io${base}/`,
  "og:image": `https://kanggu12.github.io${base}/card.png`, "og:image:width": "1280", "og:image:height": "640",
  "og:image:alt": "A server room in 3D with its racks colored by health and its lengths written on the floor, beside the name dcimsum",
}).map(([property, content]) => `\n    <meta property="${property}" content="${content}" />`).join("");

// The answers that a page begins with are asked for beside the app's script, not after it has run.
const html = (folder, answers = []) =>
  index
    .replaceAll('="./', `="${base}/`)
    .replaceAll('href="/favicon', `href="${base}/favicon`)
    .replace('data-base=""', `data-base="${base}"`)
    .replace(
      /(<meta charset="utf-8" ?\/?>)/,
      `$1\n    <meta http-equiv="Content-Security-Policy" content="${policy}" />\n    <meta name="referrer" content="same-origin" />\n    <meta name="description" content="${about}" />${card}\n    <meta name="twitter:card" content="summary_large_image" />\n    <script src="${base}/${folder}/page.js"></script>` +
        answers.map((f) => `\n    <link rel="preload" as="fetch" crossorigin href="${base}/${folder}/answers/${f}" />`).join(""),
    );

// First without any answers, to record them.
writeFileSync(join(work, "page.js"), script({ at: 0, asked: [], slow: [], sent: [], reads: [] }));
for (const f of ["index.html", "404.html"]) writeFileSync(join(out, f), html("demo"));
const pages = await serve(out, base);
const { answers, visited, at, slow, sent, reads } = await record(pages.address, readFileSync(join(web, "src/components/Header.tsx"), "utf8"));
pages.close();

const files = new Map();
const order = [...answers.keys()].sort();
const asked = order.map((path, i) => {
  const { type, body } = answers.get(path);
  const json = type.startsWith("application/json");
  files.set(path, json ? `${i}.json` : String(i));
  writeFileSync(join(work, "answers", files.get(path)), body);
  return json ? path : [path, type];
});
writeFileSync(join(work, "page.js"), script({ at, asked, slow: slow.map((path) => order.indexOf(path)), sent, reads }));
// All of it is under a name of its own for each build: what a browser kept of an earlier one goes with nothing here.
const hash = createHash("sha256");
for (const f of readdirSync(work, { recursive: true }).sort()) if (!["answers"].includes(f)) hash.update(f).update(readFileSync(join(work, f)));
const folder = `demo-${hash.digest("hex").slice(0, 10)}`;
renameSync(work, join(out, folder));
// A page has a file of its own where Pages looks for it, so that a link to it is answered with a 200. Any other
// address of the app gets 404.html, which is the same app.
for (const [path, first] of visited) {
  // A view of a page is of the file of that.
  if (path.includes("?")) continue;
  const file = join(out, path === "/" ? "index.html" : `${path.slice(1)}.html`);
  mkdirSync(dirname(file), { recursive: true });
  writeFileSync(file, html(folder, first.map((p) => files.get(p)).filter(Boolean)));
}
writeFileSync(join(out, "404.html"), html(folder));
console.log(`site: ${visited.size} pages and ${answers.size} answers in ${folder}; pages send ${sent.join(", ")}`);
