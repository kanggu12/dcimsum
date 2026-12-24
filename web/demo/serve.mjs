// Serves a folder the way GitHub Pages does: below a path, /racks from racks.html, 404.html with a 404 for what is
// not there, text packed with gzip and no headers of one's own. For recording the demo and for its tests.
import { createReadStream, existsSync, statSync } from "node:fs";
import { createServer } from "node:http";
import { extname, join, normalize } from "node:path";
import { createGzip } from "node:zlib";

const types = {
  ".html": "text/html; charset=utf-8", ".js": "application/javascript; charset=utf-8", ".css": "text/css; charset=utf-8", ".json": "application/json; charset=utf-8",
  ".svg": "image/svg+xml", ".png": "image/png", ".txt": "text/plain; charset=utf-8", ".woff2": "font/woff2",
};

// serve gives the server and what it answered so far, by path: {status, bytes}.
export async function serve(folder, base, port = 0) {
  const sent = [];
  const file = (p) => (existsSync(p) && statSync(p).isFile() ? p : undefined);
  const server = createServer((req, res) => {
    const path = decodeURIComponent(new URL(req.url, "http://pages").pathname);
    const under = path === base || path.startsWith(base + "/") ? normalize(path.slice(base.length) || "/") : undefined;
    const at = under && join(folder, under);
    const slash = path.endsWith("/");
    const found = at && (slash ? file(join(at, "index.html")) : (file(at) ?? file(at + ".html")));
    // A folder with a page of its own is asked for with a slash after it, and so is the site.
    if (at && !slash && !found && file(join(at, "index.html"))) return res.writeHead(301, { Location: path + "/" }).end();
    const what = found ?? join(folder, "404.html");
    const type = types[extname(what)] ?? "application/octet-stream";
    const headers = { "Content-Type": type, "Cache-Control": "max-age=600", ETag: `"${statSync(what).size}-${statSync(what).mtimeMs}"` };
    const packs = type !== "application/octet-stream" && !type.startsWith("image/png") && !type.startsWith("font/") && /gzip/.test(req.headers["accept-encoding"] ?? "");
    if (packs) headers["Content-Encoding"] = "gzip";
    else headers["Content-Length"] = statSync(what).size;
    const note = { path, status: found ? 200 : 404, bytes: 0 };
    sent.push(note);
    res.writeHead(note.status, headers);
    const body = packs ? createReadStream(what).pipe(createGzip({ level: 6 })) : createReadStream(what);
    body.on("data", (b) => (note.bytes += b.length));
    body.pipe(res);
  });
  await new Promise((ok) => server.listen(port, "127.0.0.1", ok));
  return { address: `http://127.0.0.1:${server.address().port}${base}`, sent, close: () => server.close() };
}
