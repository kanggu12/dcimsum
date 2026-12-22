// A small Vault for the flows and the pictures: it answers the few things that internal/secretstore asks
// for, as a real one does (internal/secretstore/real_test.go asks real ones), to one token.
import { createServer } from "node:http";

export async function vault() {
  // What is at each place of the mount secret/, and the token it takes.
  const at = {
    token: "s.made-up-token-of-a-reader",
    secrets: {
      "dc/bmc": { data: { username: "admin", password: "made-up-9" }, version: 3, changed: "2026-11-02T01:10:00Z" },
      "dc/root": { data: { private_key: "x", passphrase: "y" }, version: 1, changed: "2025-03-14T01:10:00Z" },
    },
  };
  const server = createServer((req, res) => {
    const say = (status, body) => res.writeHead(status, { "Content-Type": "application/json" }).end(JSON.stringify(body));
    if (req.headers["x-vault-token"] !== at.token) return say(403, { errors: ["2 errors occurred:\n\t* permission denied\n\t* invalid token\n\n"] });
    const path = new URL(req.url, "http://x").pathname.replace("/v1/", "");
    if (path === "auth/token/lookup-self") return say(200, { data: { ttl: 0, renewable: false } });
    if (path.startsWith("sys/internal/ui/mounts/secret/")) return say(200, { data: { path: "secret/", type: "kv", options: { version: "2" } } });
    const s = at.secrets[path.replace("secret/data/", "")];
    if (!path.startsWith("secret/data/") || !s) return say(404, { errors: [] });
    return say(200, { data: { data: s.data, metadata: { version: s.version, created_time: s.changed } } });
  });
  await new Promise((r) => server.listen(0, "127.0.0.1", r));
  // It does not keep the tests from ending.
  server.unref();
  return Object.assign(at, { url: `http://127.0.0.1:${server.address().port}`, close: () => server.close() });
}
