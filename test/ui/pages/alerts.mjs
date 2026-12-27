// The alerts pages and the quiet times: the channels with a sheet of each kind, the log with one
// message open, and where a quiet time shows. They need issues and messages of hours, so they
// are photographed on a server of their own with the example data. It sends nothing: the
// messages are written into its log as if they had been sent.
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";
import { DatabaseSync } from "node:sqlite";

const base = "http://127.0.0.1:8742";
const at = {};
// The channels of the example by their names.
const named = {};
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
  const rooms = (await json("/rooms")).items;
  at.device = issues[0].device_id;
  at.rack = issues.find((i) => i.rack_id).rack_id;

  // The example has a channel of each kind. Beside them one that does not work, one with many conditions and one that
  // is off.
  const channel = async (body) => (await (await send("POST", "/alert-channels", { enabled: true, tell_ended: true, language: "en", mail_security: "starttls", ...body })).json()).id;
  Object.assign(named, Object.fromEntries((await json("/alert-channels")).items.map((c) => [c.name, c.id])));
  const [slack, teams, mail] = [named["Operations"], named["Power and cooling"], named["Data center team"]];
  const hook = await channel({ name: "Ticket system", kind: "webhook", address: "https://tickets.example.com/hooks/made-up", secret: "made-up-secret", codes: ["drive", "array", "psu"] });
  await channel({
    name: "GPU team", kind: "slack", address: "https://hooks.slack.example/services/T000/B001/made-up", groups: ["access", "hardware"], codes: ["gpu_temp"], tell_acked: true, repeat_hours: 4, pass_to: named["On call"], pass_after_minutes: 30,
    only: { names: ["gpu*"], kinds: ["server"] }, except: { tags: ["test"] }, hours: { days: [1, 2, 3, 4, 5], from: "09:00", to: "18:00", outside: "critical" },
  });
  await channel({ name: "Old pager", kind: "webhook", enabled: false, address: "https://pager.example.com/in/made-up" });

  // What they sent over the last hours.
  const db = new DatabaseSync("/w/alerts/dcimsum.db");
  db.exec("PRAGMA busy_timeout = 10000");
  const fault = (i) => ({ id: i.id, device_id: i.device_id, device: i.device_name, room: i.room_name, rack: i.rack_name, code: i.code, level: i.level, subject: i.subject, value: i.value ?? null, unit: i.unit, detail: i.detail, opened_at: i.opened_at, ended_at: null });
  // What is wrong with dcimsum itself and with a room, and a channel that does not work.
  const own = db.prepare("INSERT INTO issues (room_id, code, subject, level, value, limit_value, unit, detail, opened_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)");
  own.run(null, "backup.failed", "", "warning", null, null, "", "no space left on device", Date.now() - 5 * 3600_000);
  own.run(null, "secret.old", "bmc-admin", "warning", 412, 365, "days", "", Date.now() - 47 * 24 * 3600_000);
  own.run(rooms[0].id, "power.over", "PP-A1 / A1-02", "critical", 3890, 3680, "watts", "circuit", Date.now() - 20 * 60_000);
  db.prepare("UPDATE alert_channels SET failed_at = ? WHERE id = ?").run(Date.now() - 7 * 3600_000, hook);
  const put = db.prepare("INSERT INTO alert_sends (channel_id, kind, key, title, opened, ended, content, state, attempts, next_at, tried_at, done_at, status, error, detail, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)");
  const now = Date.now();
  let n = 0;
  const say = (channel, minutes, title, list, how) => {
    const made = now - minutes * 60_000;
    const key = String(++n).padStart(32, "0");
    if (list.length > 1) at.key = key;
    const content = { event: how.test ? "test" : "issues", site: "Example", url: "", at: new Date(made).toISOString(), opened_count: list.length, ended_count: 0, opened: list.map(fault), ended: [] };
    const state = how.state ?? "sent";
    put.run(channel, content.event, key, title, list.length, 0, JSON.stringify(content), state, how.tries ?? 1, state === "waiting" ? now + 12 * 60_000 : null, made + 2000, state === "waiting" ? null : made + 2000, how.status ?? null, how.error ?? "", how.detail ?? "", how.test ? "admin" : "", made);
  };
  const some = (a, b) => issues.slice(a, b);
  say(slack, 700, "1 new issue: " + some(8, 9)[0].device_name, some(8, 9), { status: 200 });
  say(mail, 690, `${some(5, 9).length} new issues`, some(5, 9), {});
  say(hook, 420, "1 new issue: " + some(4, 5)[0].device_name, some(4, 5), { state: "failed", tries: 1, status: 404, error: "status", detail: "no such hook" });
  say(slack, 300, `${some(1, 4).length} new issues`, some(1, 4), { status: 200, tries: 3 });
  say(teams, 45, "Test alert", [], { test: true, status: 202 });
  at.many = `${issues.length} new issues on`;
  say(slack, 30, `${issues.length} new issues on ${new Set(issues.map((i) => i.device_id)).size} devices`, issues, { status: 200 });
  say(mail, 8, "2 new issues", some(0, 2), { state: "waiting", tries: 4, error: "unreachable", detail: "dial tcp: connection refused" });
  db.close();

  // A quiet time of a rack now, and one of everything to come.
  const hours = (h) => new Date(now + h * 3600_000).toISOString();
  await send("POST", "/quiet-times", { rack_id: at.rack, ends_at: hours(2), reason: "Power feed B is being replaced" });
  await send("POST", "/quiet-times", { starts_at: hours(40), ends_at: hours(46), reason: "Yearly test of the generators" });
  await send("POST", "/quiet-times", { device_ids: issues.filter((i) => i.device_id).slice(0, 5).map((i) => i.device_id), starts_at: hours(60), ends_at: hours(61), weekdays: [2, 4], reason: "Reboots after patching" });
  await send("PUT", `/limits/rooms/${rooms[0].id}`, { limits: { inlet_warning_c: 28, inlet_critical_c: 35 } });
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
    await page.locator(ready).locator("visible=true").first().waitFor();
  };
  const take = (name, full) => shot(name, full, page);
  const sheet = page.getByRole("dialog");

  // The front page says that a channel does not work, and what is wrong with dcimsum itself.
  await go("/", "main section");
  await take("alerts-overview", true);
  await go("/alerts");
  await take("alerts-channels");
  await page.locator("main tbody tr", { hasText: "Ticket system" }).click();
  await sheet.waitFor();
  await take("alerts-webhook");
  await page.keyboard.press("Escape");
  await page.locator("main tbody tr", { hasText: "Data center team" }).click();
  await sheet.waitFor();
  await take("alerts-mail");
  await page.keyboard.press("Escape");
  // The conditions of a channel as they read, and opened.
  await page.locator("main tbody tr", { hasText: "GPU team" }).click();
  await sheet.waitFor();
  await sheet.getByText(L(/would have sent/, /보냈을/)).first().waitFor();
  await take("alerts-conditions");
  for (const line of [L("What", "무엇을"), L("Where", "어디의"), L("When", "언제")]) await sheet.getByRole("button", { name: new RegExp(`^${line}:`) }).click();
  await take("alerts-conditions-open");
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: L("Add channel", "채널 추가") }).click();
  await sheet.waitFor();
  await sheet.getByText(L(/would have sent/, /보냈을/)).first().waitFor();
  await take("alerts-new");
  await page.keyboard.press("Escape");
  // What each service that is signed in to asks for. Those of the example say themselves what there is to choose.
  for (const [name, file] of [["Hardware tickets", "jira"], ["Facilities desk", "servicenow"], ["Night watch", "telegram"], ["On call", "pagerduty"], ["Duty phone", "ntfy"], ["GPU users", "discord"]]) {
    await page.locator("main tbody tr").filter({ has: page.getByText(name, { exact: true }) }).click();
    await sheet.waitFor();
    if (file === "jira" || file === "servicenow") await sheet.getByText(L("Signed in as dcimsum", "dcimsum 계정으로 로그인됨")).waitFor();
    await sheet.getByText(L(/would have/, /것입니다/)).first().waitFor();
    await take(`alerts-${file}`);
    if (file === "jira") {
      await sheet.getByRole("button", { name: L("More fields", "추가 필드") }).scrollIntoViewIfNeeded();
      await take("alerts-jira-ticket");
    }
    await page.keyboard.press("Escape");
    await sheet.waitFor({ state: "detached" });
  }
  // A new one, of whichever kind.
  await page.getByRole("button", { name: L("Add channel", "채널 추가") }).click();
  await sheet.waitFor();
  await sheet.getByLabel(L("Type", "종류"), { exact: true }).click();
  await take("alerts-kinds");
  await page.getByRole("option", { name: "Jira" }).click();
  await sheet.getByText(L(/would have/, /것입니다/)).first().waitFor();
  await take("alerts-new-jira");
  await go("/alerts/log");
  await take("alerts-log");
  await go(`/alerts/log?channel=${named["Hardware tickets"]}`);
  await page.locator("main tbody tr:not(.row-group)").first().click();
  await sheet.locator("li").first().waitFor();
  await take("alerts-message-ticket");
  await go("/alerts/log");
  await page.locator("main tbody tr", { hasText: at.many }).first().click();
  await sheet.locator("li").first().waitFor();
  await take("alerts-message");

  // Where the link of an alert leads: its issues, and the question who knows of them.
  await go(`/issues?told=${at.key}&ack=1`);
  await page.getByRole("alertdialog").waitFor();
  await take("alerts-ack");
  await page.keyboard.press("Escape");
  await take("alerts-told");
  await go("/settings/health", "dialog, aside[role=dialog]");
  await sheet.getByText(L("Places with their own limits", "따로 정한 한도")).scrollIntoViewIfNeeded();
  await take("alerts-limits-places");
  await sheet.getByRole("button", { name: L("Edit", "편집") }).first().click();
  await sheet.getByText(L("Disk usage", "디스크 사용률")).first().waitFor();
  await take("alerts-limits");
  await go("/issues");
  await take("alerts-issues");
  await page.getByRole("button", { name: L("Maintenance window", "점검 시간"), exact: true }).click();
  await sheet.locator("li").first().waitFor();
  await take("alerts-quiet");
  if (wide) {
    await sheet.getByRole("radio", { name: L("Set a time", "시각 지정") }).first().click();
    await sheet.getByRole("radio", { name: L("Devices", "장비") }).click();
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
  // A work order with its ticket, and one that can get one.
  await go("/work");
  await take("alerts-work-list");
  await page.locator("main tbody tr a", { hasText: "Install gpu09" }).click();
  await page.locator("main h1", { hasText: "Install gpu09" }).waitFor();
  await take("alerts-work");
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
