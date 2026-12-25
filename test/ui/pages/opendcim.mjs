// Importing from openDCIM: the sheet new, with a refused password, signed in, the check with its
// problem, the check with the problem left out and the notes open, a finished import, and the sheet of
// one that is kept. On a server of its own that reads a small openDCIM here (test/ui/opendcim.mjs) with
// what a real openDCIM 26.01 answered.
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";
import { opendcim, opendcimPassword, opendcimUser } from "../opendcim.mjs";

const base = "http://127.0.0.1:8764";
const at = {};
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
  const proc = spawn("./dcimsum", ["serve", "--data", "/w/opendcim", "--listen", "127.0.0.1:8764", "--log-level", "warn", "--no-collect"], { cwd: "/w", stdio: "ignore", env: { ...process.env, DCIMSUM_ALLOW_THIS_HOST: "1" } });
  // It ends with the walk, and does not keep the walk from ending.
  proc.unref();
  process.on("exit", () => proc.kill());
  await until("the start of the server", () => fetch(base + "/api/v1/info").then((r) => r.ok, () => false));
  let signed = {};
  const send = async (method, path, body) => {
    const r = await fetch(base + "/api/v1" + path, { method, headers: { "Content-Type": "application/json", ...signed }, body: body && JSON.stringify(body) });
    if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${await r.text()}`);
    return r.status === 204 ? null : r;
  };
  const admin = await send("POST", "/setup/admin", { code: readFileSync("/w/opendcim/setup-code", "utf8").trim(), username: "admin", display_name: "Admin", password: "correct horse battery", locale: "en" });
  const [name, value] = admin.headers.getSetCookie()[0].split(";")[0].split("=");
  cookie = { name, value, url: base };
  signed = { Cookie: `${name}=${value}`, "X-CSRF-Token": (await admin.json()).csrf };
  await send("PUT", "/setup/install", { name: "Example", timezone: "Asia/Seoul" });
  await send("POST", "/setup/finish", { start: "empty" });
  const od = await opendcim();
  at.url = od.url;
}

export async function run({ page: other, theme, locale, ko, shot }) {
  const L = (en, k) => (ko ? k : en);
  const ctx = await other.context().browser().newContext({ viewport: other.viewportSize(), locale: ko ? "ko-KR" : "en-US", colorScheme: theme, timezoneId: "Asia/Seoul" });
  await ctx.addCookies([cookie]);
  const page = await ctx.newPage();
  const me = await (await page.request.get(base + "/api/v1/auth/me")).json();
  const headers = { "X-CSRF-Token": me.csrf, "Content-Type": "application/json" };
  await page.request.put(base + "/api/v1/auth/prefs", { headers: { ...headers, "If-Match": `"${me.user.version}"` }, data: { display_name: me.user.display_name, locale, theme } });
  // Each language and theme starts with none kept, as a first import does.
  for (const o of (await (await page.request.get(base + "/api/v1/opendcims")).json()).items) await page.request.delete(`${base}/api/v1/opendcims/${o.id}`, { headers: { ...headers, "If-Match": `"${o.version}"` } });
  const take = (name, full) => shot(name, full, page);
  const sheet = page.locator("aside[role=dialog]");
  const open = async () => {
    await page.goto(base + "/import");
    await page.getByRole("button", { name: L("Import from openDCIM", "openDCIM에서 가져오기") }).click();
    await sheet.waitFor();
    // The fields come once the kept ones are known.
    await sheet.getByLabel(L("Name", "이름"), { exact: true }).waitFor();
  };
  const secret = () => sheet.getByLabel(L("Password", "비밀번호"), { exact: true });

  await page.goto(base + "/import");
  await page.getByRole("button", { name: L("Import from openDCIM", "openDCIM에서 가져오기") }).waitFor();
  await take("opendcim-tile", true);
  await open();
  await take("opendcim-new");
  await sheet.getByLabel(L("openDCIM address", "openDCIM 주소"), { exact: true }).fill(at.url);
  await sheet.getByLabel(L("User", "사용자"), { exact: true }).fill(opendcimUser);
  await secret().fill("not it");
  await sheet.getByRole("button", { name: L("Test connection", "연결 테스트") }).click();
  await sheet.locator("[aria-invalid=true]").waitFor();
  await take("opendcim-refused");
  await secret().fill(opendcimPassword);
  await sheet.getByRole("button", { name: L("Test connection", "연결 테스트") }).click();
  await sheet.locator("[role=status]").waitFor();
  await take("opendcim-tried");
  await sheet.getByRole("button", { name: L("Load", "불러오기"), exact: true }).click();
  await sheet.locator("table").first().waitFor({ timeout: 30000 });
  await take("opendcim-check");
  await sheet.getByText(L("Skip what cannot be imported, and import the rest", "가져올 수 없는 항목은 제외하고 가져오기")).click();
  await sheet.getByRole("button", { name: L("Review again", "다시 검토"), exact: true }).click();
  const go = sheet.getByRole("button", { name: L("Import", "가져오기"), exact: true });
  await until("a check without problems", () => go.isEnabled());
  await sheet.locator("details summary").last().click();
  await sheet.locator("details summary").first().click();
  await take("opendcim-check-skip");
  // The finished import is what the check would do: done for real, the next language would find it
  // all there already and show nothing created.
  await page.route("**/api/v1/opendcims/*/import", async (r) => {
    const body = { ...r.request().postDataJSON(), dry_run: true };
    const res = await r.fetch({ postData: JSON.stringify(body) });
    const json = await res.json();
    await r.fulfill({ response: res, json: { ...json, result: { ...json.result, applied: true } } });
  });
  await go.click();
  await sheet.getByRole("button", { name: L("Done", "완료") }).waitFor();
  await take("opendcim-done");
  await page.unroute("**/api/v1/opendcims/*/import");
  await sheet.getByRole("button", { name: L("Done", "완료") }).click();
  await sheet.waitFor({ state: "detached" });
  await open();
  await take("opendcim-stored");
  await sheet.getByRole("button", { name: L("Delete", "삭제") }).click();
  await page.getByRole("alertdialog").waitFor();
  await take("opendcim-remove");
  await ctx.close();
}
