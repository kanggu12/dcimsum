import { expect, test } from "vitest";
import { hows, namedOf, networksOf, onlyHere, serverOf, startGateway, wayOf } from "./gateway";

const at = { server: "https://dcimsum.example.com", token: "T0KEN", version: "v0.10.0" };

test("each way has the token and the server, and that of a release its version", () => {
  for (const how of hows) {
    expect(startGateway(how, at)).toContain("T0KEN");
    expect(startGateway(how, at)).toContain("--server https://dcimsum.example.com");
    expect(startGateway(how, at)).not.toContain("--insecure");
  }
  expect(startGateway("docker", at)).toContain("ghcr.io/kanggu12/dcimsum:0.10.0 \\\n  gateway --server");
  expect(startGateway("service", at)).toContain("/download/v0.10.0/dcimsum-0.10.0-linux-installer.sh");
});

test("a service is one command, by the whole path of the program", () => {
  // While sudo waits for a password it reads the lines after it; and the sudo of Red Hat does not look in /usr/local/bin.
  const lines = startGateway("service", at).split("\n");
  for (const line of lines.slice(0, -1)) expect(line).toMatch(/ \\$/);
  expect(startGateway("service", at)).toContain("sudo /usr/local/bin/dcimsum gateway install --server");
  expect(lines.at(-1)).toBe("  rm gateway.token");
});

test("a new token for one that is there takes its container away first", () => {
  expect(startGateway("docker", at)).not.toContain("docker rm");
  expect(startGateway("docker", { ...at, again: true })).toMatch(/^docker rm -f dcimsum-gateway\ndocker run -d /);
});

test("the networks that were typed are named, and nothing else gets into the line", () => {
  expect(networksOf(" 10.40.0.0/16, 203.0.113.7  fd00:40::/32 private")).toEqual(["10.40.0.0/16", "203.0.113.7", "fd00:40::/32", "private"]);
  expect(networksOf("")).toEqual([]);
  for (const bad of ["plant", "10.40.0.0/16;reboot", "10.40/16", "$(id)", "10.87.0.0/99", "300.1.1.1/8", "fd00::/129", "fd00:::1", "PRIVATE"]) expect(networksOf(bad), bad).toBe(null);
  expect(startGateway("hand", { ...at, networks: ["10.40.0.0/16", "private"] })).toMatch(/--allow 10\.40\.0\.0\/16 --allow private \\\n\s+--token-file/);
  expect(namedOf(["10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7"])).toBe("");
  expect(namedOf(["10.40.0.0/16", "10.41.0.0/16"])).toBe("10.40.0.0/16, 10.41.0.0/16");
});

test("an address of the server is one, and one that only this machine reaches is known", () => {
  expect(serverOf(" https://dcimsum.example.com/ ")).toBe("https://dcimsum.example.com");
  expect(serverOf("http://[fd00::5]:8740/dcim")).toBe("http://[fd00::5]:8740/dcim");
  for (const bad of ["", "dcimsum.example.com", "https://x;reboot", "https://a b", "https://$(id)"]) expect(serverOf(bad), bad).toBe(null);
  expect(["http://localhost:8740", "http://127.0.0.1", "http://[::1]:8740"].every(onlyHere)).toBe(true);
  expect(["http://10.0.0.5:8740", "https://localhost.example.com"].some(onlyHere)).toBe(false);
  expect(startGateway("hand", { ...at, server: "http://[fd00::5]:8740" })).toContain("--server 'http://[fd00::5]:8740' --insecure");
});

test("a server without TLS is meant, and a build without a release takes the newest", () => {
  const lab = { ...at, server: "http://10.0.0.5:8740", version: "dev" };
  for (const how of hows) expect(startGateway(how, lab)).toContain("--server http://10.0.0.5:8740 --insecure");
  expect(startGateway("docker", lab)).toContain("dcimsum:latest");
});

test("a way names its gateway", () => {
  expect(wayOf({ via: "gateway#3>10.0.0.1:22", gateway: "Plant $1" })).toBe("Plant $1>10.0.0.1:22");
  expect(wayOf({ via: "10.0.0.1:22", gateway: "" })).toBe("10.0.0.1:22");
});
