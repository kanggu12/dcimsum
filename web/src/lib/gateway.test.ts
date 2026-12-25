import { expect, test } from "vitest";
import { hows, startGateway, wayOf } from "./gateway";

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

test("a server without TLS is meant, and a build without a release takes the newest", () => {
  const lab = { ...at, server: "http://10.0.0.5:8740", version: "dev" };
  for (const how of hows) expect(startGateway(how, lab)).toContain("--server http://10.0.0.5:8740 --insecure");
  expect(startGateway("docker", lab)).toContain("dcimsum:latest");
});

test("a way names its gateway", () => {
  expect(wayOf({ via: "gateway#3>10.0.0.1:22", gateway: "Plant $1" })).toBe("Plant $1>10.0.0.1:22");
  expect(wayOf({ via: "10.0.0.1:22", gateway: "" })).toBe("10.0.0.1:22");
});
