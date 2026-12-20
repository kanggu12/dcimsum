// The alerts pages and the quiet times: the channels with a sheet of each kind, the log with one
// message open, and where a quiet time shows. They need issues and messages of hours, so they
// are photographed on a server of their own with the example data. It sends nothing: the
// messages are written into its log as if they had been sent.
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";
import { DatabaseSync } from "node:sqlite";

const base = "http://127.0.0.1:8742";
const at = {};
let cookie = null;

export async function seed() {
  const proc = spawn("./dcimsum", ["serve", "--data", "/w/alerts", "--listen", "127.0.0.1:8742", "--log-level", "warn", "--no-collect"], { cwd: "/w", stdio: "ignore" });
  // It ends with the walk, and does not keep the walk from ending.
  proc.unref();
  process.on("exit", () => proc.kill());
  for (let i = 0; ; i++) {
    const up = await fetch(base + "/api/v1/info").then((r) => r.ok, () => false);
    if (up) break;
    if (i > 100) throw new Error("the server with the example did not start");
    await new Promise((r) => setTimeout(r, 100));
  }
  let signed = {};
  const send = async (method, path, body) => {
    const r = await fetch(base + "/api/v1" + path, { method, headers: { "Content-Type": "application/json", ...signed }, body: body && JSON.stringify(body) });
    if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${await r.text()}`);
    return r;
  };
  const admin = await send("POST", "/setup/admin", { code: readFileSync("/w/alerts/setup-code", "utf8").trim(), username: "admin", display_name: "Admin", password: "correct horse battery", locale: "en" });
  const [name, value] = admin.headers.getSetCookie()[0].split(";")[0].split("=");
  cookie = { name, value, url: base };
  signed = { Cookie: `${name}=${value}`, "X-CSRF-Token": (await admin.json()).csrf };
  await send("PUT", "/setup/install", { name: "Example", timezone: "Asia/Seoul" });
  await send("POST", "/setup/finish", { start: "example" });
  const json = async (path) => (await send("GET", path)).json();
  const issues = (await json("/issues?limit=200")).items;
  at.device = issues[0].device_id;
  at.rack = issues.find((i) => i.rack_id).rack_id;

  // The channels, one of each kind.
  const channel = async (body) => (await (await send("POST", "/alert-channels", { enabled: true, tell_ended: true, language: "en", mail_security: "starttls", ...body })).json()).id;
  const slack = await channel({ name: "Night shift", kind: "slack", address: "https://hooks.slack.example/services/T000/B000/made-up" });
  const teams = await channel({ name: "Facilities", kind: "teams", address: "https://flows.example.com/workflows/made-up/triggers/manual/paths/invoke", level: "critical", after_minutes: 10 });
  const hook = await channel({ name: "Ticket system", kind: "webhook", address: "https://tickets.example.com/hooks/made-up", secret: "made-up-secret", codes: ["drive", "array", "psu"] });
  const mail = await channel({ name: "Data centre team", kind: "email", mail_host: "mail.example.com", mail_port: 587, mail_from: "dcimsum@example.com", mail_to: ["oncall@example.com", "hardware@example.com"], mail_user: "dcimsum", secret: "made-up-password", tell_ended: false });
  await channel({ name: "Old pager", kind: "webhook", enabled: false, address: "https://pager.example.com/in/made-up" });

  // What they sent over the last hours.
  const db = new DatabaseSync("/w/alerts/dcimsum.db");
  db.exec("PRAGMA busy_timeout = 10000");
  const fault = (i) => ({ id: i.id, device_id: i.device_id, device: i.device_name, room: i.room_name, rack: i.rack_name, code: i.code, level: i.level, subject: i.subject, value: i.value ?? null, unit: i.unit, detail: i.detail, opened_at: i.opened_at, ended_at: null });
  const put = db.prepare("INSERT INTO alert_sends (channel_id, kind, key, title, opened, ended, content, state, attempts, next_at, tried_at, done_at, status, error, detail, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)");
  const now = Date.now();
  let n = 0;
  const say = (channel, minutes, title, list, how) => {
    const made = now - minutes * 60_000;
    const content = { event: how.test ? "test" : "issues", site: "Example", url: "", at: new Date(made).toISOString(), opened_count: list.length, ended_count: 0, opened: list.map(fault), ended: [] };
    const state = how.state ?? "sent";
    put.run(channel, content.event, `00000000-0000-4000-8000-${String(++n).padStart(12, "0")}`, title, list.length, 0, JSON.stringify(content), state, how.tries ?? 1, state === "waiting" ? now + 12 * 60_000 : null, made + 2000, state === "waiting" ? null : made + 2000, how.status ?? null, how.error ?? "", how.detail ?? "", how.test ? "admin" : "", made);
  };
  const some = (a, b) => issues.slice(a, b);
  say(slack, 700, "1 new issue: " + some(8, 9)[0].device_name, some(8, 9), { status: 200 });
  say(mail, 690, `${some(5, 9).length} new issues`, some(5, 9), {});
  say(hook, 420, "1 new issue: " + some(4, 5)[0].device_name, some(4, 5), { state: "failed", tries: 1, status: 404, error: "status", detail: "no such hook" });
  say(slack, 300, `${some(1, 4).length} new issues`, some(1, 4), { status: 200, tries: 3 });
  say(teams, 45, "Test alert", [], { test: true, status: 202 });
  say(slack, 30, `${issues.length} new issues on ${new Set(issues.map((i) => i.device_id)).size} devices`, issues, { status: 200 });
  say(mail, 8, "2 new issues", some(0, 2), { state: "waiting", tries: 4, error: "unreachable", detail: "dial tcp: connection refused" });
  db.close();

  // A quiet time of a rack now, and one of everything to come.
  const hours = (h) => new Date(now + h * 3600_000).toISOString();
  await send("POST", "/quiet-times", { rack_id: at.rack, ends_at: hours(2), reason: "Power feed B is being replaced" });
  await send("POST", "/quiet-times", { starts_at: hours(40), ends_at: hours(46), reason: "Yearly test of the generators" });
}

export async function run({ page: other, width, theme, locale, ko, shot }) {
  const wide = width >= 1024;
  const L = (en, k) => (ko ? k : en);
  const ctx = await other.context().browser().newContext({ viewport: other.viewportSize(), locale: ko ? "ko-KR" : "en-US", colorScheme: theme, timezoneId: "Asia/Seoul" });
  await ctx.addCookies([cookie]);
  const page = await ctx.newPage();
  const me = await (await page.request.get(base + "/api/v1/auth/me")).json();
  await page.request.put(base + "/api/v1/auth/prefs", {
    headers: { "X-CSRF-Token": me.csrf, "Content-Type": "application/json", "If-Match": `"${me.user.version}"` },
    data: { display_name: me.user.display_name, locale, theme },
  });
  const go = async (path, ready = "main tbody tr") => {
    await page.goto(base + path);
    await page.locator("main h1").first().waitFor();
    await page.locator(ready).first().waitFor();
  };
  const take = (name, full) => shot(name, full, page);
  const sheet = page.getByRole("dialog");

  await go("/alerts");
  await take("alerts-channels");
  await page.locator("main tbody tr", { hasText: "Ticket system" }).click();
  await sheet.waitFor();
  await take("alerts-webhook");
  await page.keyboard.press("Escape");
  await page.locator("main tbody tr", { hasText: "Data centre team" }).click();
  await sheet.waitFor();
  await take("alerts-mail");
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: L("Add channel", "채널 추가") }).click();
  await sheet.waitFor();
  await take("alerts-new");
  await go("/alerts/log");
  await take("alerts-log");
  await page.locator("main tbody tr").nth(1).click();
  await sheet.locator("li").first().waitFor();
  await take("alerts-message");

  await go("/issues");
  await take("alerts-issues");
  await page.getByRole("button", { name: L("Maintenance window", "점검 시간"), exact: true }).click();
  await sheet.locator("li").first().waitFor();
  await take("alerts-quiet");
  if (wide) {
    await sheet.getByRole("radio", { name: L("Set a time", "시각 지정") }).first().click();
    await sheet.getByRole("radio", { name: L("Device", "장비") }).click();
    await take("alerts-quiet-set");
  }
  // The address of the calendar: before there is one, as it is shown once, and afterwards.
  await page.request.delete(base + "/api/v1/calendar", { headers: { "X-CSRF-Token": me.csrf } });
  await go("/issues");
  await page.getByRole("button", { name: L("Maintenance window", "점검 시간"), exact: true }).click();
  const make = sheet.getByRole("button", { name: L("Create address", "주소 만들기") });
  await make.scrollIntoViewIfNeeded();
  await take("alerts-calendar");
  await make.click();
  const reveal = page.getByRole("alertdialog");
  await reveal.locator("textarea").waitFor();
  await take("alerts-calendar-new");
  await reveal.getByRole("button", { name: L("I have copied it", "복사 완료") }).click();
  await reveal.waitFor({ state: "detached" });
  await take("alerts-calendar-on");
  await sheet.getByRole("button", { name: L("Replace", "새로 만들기") }).click();
  await reveal.waitFor();
  await take("alerts-calendar-replace");
  await go(`/racks/${at.rack}`, "main h1");
  await take("alerts-rack");
  await go(`/devices/${at.device}`, "main table");
  await take("alerts-device");
  // With no channel yet.
  await page.route(/\/api\/v1\/alert-channels$/, (r) => r.fulfill({ status: 200, contentType: "application/json", body: '{"items":[],"total":0}' }));
  await go("/alerts", "main .btn-primary");
  await take("alerts-none");
  await ctx.close();
}
