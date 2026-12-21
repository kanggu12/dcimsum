// A small openDCIM for the flows and the pictures: it answers what internal/importer/opendcim.go asks for
// with what a real openDCIM 26.01 answered (internal/importer/testdata/opendcim, copied beside this file),
// to one user signed in by the web server, as openDCIM's default has it. A wrong password gets the web
// server's refusal as it was recorded.
import { readFileSync } from "node:fs";
import { createServer } from "node:http";

export const opendcimUser = "reader";
export const opendcimPassword = "reader-2601";

export async function opendcim(port = 0) {
  const here = (name) => new URL(`./${name}`, import.meta.url);
  const answers = JSON.parse(readFileSync(here("opendcim-answers.json"), "utf8"));
  const refusals = JSON.parse(readFileSync(here("opendcim-refusals.json"), "utf8"));
  const asked = [];
  // The path and the query with its names in order, as Go's url.Values.Encode writes it.
  const key = (u) => {
    const url = new URL(u, "http://opendcim");
    url.searchParams.sort();
    const q = url.searchParams.toString();
    return q ? `${url.pathname}?${q}` : url.pathname;
  };
  const refuse = (res, r) => {
    res.writeHead(r.status, { "Content-Type": r.content_type, ...(r.status === 401 ? { "WWW-Authenticate": 'Basic realm="openDCIM"' } : {}) });
    res.end(r.body);
  };
  const server = createServer((req, res) => {
    asked.push(req.url);
    const auth = req.headers.authorization ?? "";
    if (!auth.startsWith("Basic ")) return refuse(res, refusals.no_password);
    const [user, password] = Buffer.from(auth.slice(6), "base64").toString().split(":");
    if (user !== opendcimUser || password !== opendcimPassword) return refuse(res, refusals.wrong_password);
    const body = answers[key(req.url)];
    if (body === undefined) return refuse(res, refusals.no_such_path);
    res.writeHead(200, { "Content-Type": "application/json" });
    res.end(JSON.stringify(body));
  });
  await new Promise((ok) => server.listen(port, "127.0.0.1", ok));
  // It does not keep the walk of the pictures from ending, which leaves it running.
  server.unref();
  return { url: `http://127.0.0.1:${server.address().port}`, asked, close: () => server.close() };
}
