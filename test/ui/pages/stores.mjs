// The secret stores and the credentials in them, on a server of its own that reads them from a small Vault
// here (test/ui/vault.mjs).
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";
import { vault } from "../vault.mjs";

const base = "http://127.0.0.1:8772";
let cookie = null;

const until = async (what, done) => {
  for (let i = 0; i < 200; i++) {
    const v = await done();
    if (v) return v;
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new Error(`${what} did not happen`);
};

export async function seed() {
  const proc = spawn("./dcimsum", ["serve", "--data", "/w/stores", "--listen", "127.0.0.1:8772", "--log-level", "warn"], { cwd: "/w", stdio: "ignore", env: { ...process.env, DCIMSUM_ALLOW_THIS_HOST: "1" } });
  // It ends with the walk, and does not keep the walk from ending.
  proc.unref();
  process.on("exit", () => proc.kill());
  await until("the start of the server", () => fetch(base + "/api/v1/info").then((r) => r.ok, () => false));
  let signed = {};
  const send = async (method, path, body) => {
    const r = await fetch(base + "/api/v1" + path, { method, headers: { "Content-Type": "application/json", ...signed }, body: body && JSON.stringify(body) });
    if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${await r.text()}`);
    return r;
  };
  const admin = await send("POST", "/setup/admin", { code: readFileSync("/w/stores/setup-code", "utf8").trim(), username: "admin", display_name: "Admin", password: "correct horse battery", locale: "en" });
  const [name, value] = admin.headers.getSetCookie()[0].split(";")[0].split("=");
  cookie = { name, value, url: base };
  signed = { Cookie: `${name}=${value}`, "X-CSRF-Token": (await admin.json()).csrf };
  await send("PUT", "/setup/install", { name: "Example", timezone: "Asia/Seoul" });
  await send("POST", "/setup/finish", { start: "empty" });

  const v = await vault();
  const store = await (await send("POST", "/secret-stores", { name: "Vault", url: v.url, auth: "token", secret: v.token })).json();
  await send("POST", "/secret-stores", { name: "OpenBao Busan", url: "http://127.0.0.1:1", auth: "approle", role_id: "3f1c9a52-77f2-4c1a-9c55-000000000000", secret: "made-up" });
  const cred = async (c) => (await (await send("POST", "/credentials", c)).json()).id;
  const bmc = await cred({ name: "BMCs", kind: "bmc", username: "admin", store_id: store.id, store_path: "secret/dc/bmc", store_field: "password" });
  const key = await cred({ name: "root on compute nodes", kind: "ssh_key", username: "root", sudo: "none", store_id: store.id, store_path: "secret/dc/root", store_field: "private_key", store_passphrase_field: "passphrase" });
  await cred({ name: "Switches", kind: "snmp_v2c", secret: "made-up-community" });
  await send("POST", "/credential-rules", { purpose: "bmc", match: "all", credential_id: bmc });
  await send("POST", "/credential-rules", { purpose: "ssh", match: "name_glob", value: "cn*", credential_id: key });
  for (let i = 1; i <= 40; i++) await send("POST", "/devices", { name: `cn${String(i).padStart(3, "0")}`, kind: "server", host_ip: `198.51.100.${i}`, bmc_address: `192.0.2.${i}` });
  // A cluster whose token is in it, for its form and for what the store has.
  await send("POST", "/clusters", { name: "monitoring", kind: "prometheus", enabled: true, issues: true, url: "http://127.0.0.1:1", secret: "store://Vault/secret/dc/bmc#password" });
  for (const s of (await (await send("GET", "/secret-stores")).json()).items) await send("POST", `/secret-stores/${s.id}/read`);
}

export async function run({ page: other, theme, locale, ko, shot }) {
  const L = (en, k) => (ko ? k : en);
  const ctx = await other.context().browser().newContext({ viewport: other.viewportSize(), locale: ko ? "ko-KR" : "en-US", colorScheme: theme, timezoneId: "Asia/Seoul" });
  await ctx.addCookies([cookie]);
  const page = await ctx.newPage();
  const me = await (await page.request.get(base + "/api/v1/auth/me")).json();
  await page.request.put(base + "/api/v1/auth/prefs", {
    headers: { "X-CSRF-Token": me.csrf, "Content-Type": "application/json", "If-Match": `"${me.user.version}"` },
    data: { display_name: me.user.display_name, locale, theme },
  });
  const take = (name, full) => shot(name, full, page);
  const sheet = page.locator("aside[role=dialog]");
  await page.goto(base + "/access/stores");
  await page.getByText("OpenBao Busan").waitFor();
  await take("stores", true);
  await page.getByText("OpenBao Busan").click();
  await sheet.waitFor();
  await take("stores-edit");
  await page.goto(base + "/access/stores");
  await page.getByText("Vault", { exact: true }).click();
  await sheet.getByText("monitoring").waitFor();
  await sheet.locator("section").last().scrollIntoViewIfNeeded();
  await take("stores-in-it");
  await page.goto(base + "/clusters");
  await page.getByRole("button", { name: L("Edit monitoring", "monitoring 편집") }).click();
  await sheet.getByLabel(L("Path of the secret", "비밀 경로")).waitFor();
  await take("stores-cluster");
  await page.goto(base + "/access/stores");
  await page.getByRole("button", { name: L("Add secret store", "비밀 저장소 추가") }).click();
  await sheet.waitFor();
  await take("stores-new");
  await page.goto(base + "/access/credentials");
  await page.getByText("BMCs").first().waitFor();
  await take("stores-credentials", true);
  await page.getByText("root on compute nodes").first().click();
  await sheet.getByRole("button", { name: L("Check", "확인"), exact: true }).click();
  await sheet.getByText(L("The secret is there.", "비밀을 읽었습니다.")).waitFor();
  await take("stores-credential");
  await sheet.locator("section").last().scrollIntoViewIfNeeded();
  await sheet.getByText("cn012").waitFor();
  await take("stores-credential-end");
  // With none yet.
  await page.route("**/api/v1/secret-stores", (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto(base + "/access/stores");
  await page.getByText(L("No secret stores yet.", "등록된 비밀 저장소가 없습니다.")).waitFor();
  await take("stores-none", true);
  await ctx.close();
}
