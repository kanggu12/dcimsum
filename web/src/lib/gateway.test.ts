import { expect, test } from "vitest";
import { awayOf, hows, namedOf, networksOf, onlyHere, serverOf, startGateway, toLook, wayOf } from "./gateway";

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

test("what is said of a gateway that is away is what goes through it", () => {
  const g = (more: object) => ({ id: 1, name: "Busan", linked: false, lost_at: "", host: false, bmc: false, ...more });
  const d = (more: object) => ({ collect_enabled: true, host_ip: "10.40.0.1", snmp_enabled: false, snmp_address: null, bmc_address: "10.41.0.1", bmc_protocol: "auto", gateways: [], ...more }) as unknown as Parameters<typeof awayOf>[0];
  const of = (more: object) => awayOf(d(more)).map((x) => x.of);
  expect(of({ gateways: [g({ host: true, bmc: true })] })).toEqual(["all"]);
  // The management network behind one, and the machine itself reached straight: that is read on.
  expect(of({ gateways: [g({ bmc: true })] })).toEqual(["bmc"]);
  expect(of({ gateways: [g({ host: true })] })).toEqual(["host"]);
  expect(of({ gateways: [g({ host: true })], bmc_address: null })).toEqual(["all"]);
  // A way of a BMC that there is none of, one that is there, and a device that nothing is collected from.
  expect(of({ gateways: [g({ bmc: true })], bmc_protocol: "none" })).toEqual([]);
  expect(of({ gateways: [g({ host: true, linked: true })] })).toEqual([]);
  expect(of({ gateways: [g({ host: true })], collect_enabled: false })).toEqual([]);
  // A switch is read over SNMP alone, at an address of its own.
  expect(of({ gateways: [g({ host: true })], host_ip: null, snmp_enabled: true, snmp_address: "10.40.0.9", bmc_address: null })).toEqual(["all"]);
});

test("a search from a gateway is offered the networks that it goes to", () => {
  const recorded = [{ cidr: "192.0.2.0/24", name: "Management" }, { cidr: "10.77.4.0/24", name: "Racks" }, { cidr: "10.77.0.0/16", name: "All" }, { cidr: "fd00:77::/120", name: "Six" }, { cidr: "fd00:78::/120", name: "Elsewhere" }];
  const of = (...networks: string[]) => toLook(networks, recorded).map((n) => n.cidr + (n.name && ` ${n.name}`));
  // What was typed for the gateway, once, and none of the server's own site.
  expect(of("10.40.0.0/24")).toEqual(["10.40.0.0/24"]);
  expect(of("10.77.4.0/24", "10.40.0.7")).toEqual(["10.40.0.7", "10.77.4.0/24 Racks"]);
  // One too large for a press has those on record that are in it.
  expect(of("10.77.0.0/16", "fd00:77::/64")).toEqual(["10.77.4.0/24 Racks", "fd00:77::/120 Six"]);
  expect(of("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7")).toEqual(["10.77.4.0/24 Racks", "fd00:77::/120 Six", "fd00:78::/120 Elsewhere"]);
  expect(of()).toEqual([]);
});
