// Tickets from end to end: a channel to a Jira is made in the pages, an issue comes, its ticket is opened from there
// and seen beside the issue, the ticket is worked on, the issue is over and the ticket is done. A work order gets one as
// well. The Jira is a pretended one in this container, which answers as the OpenAPI description of Jira Cloud's version
// 3 says; a Telegram beside it as the reference of its Bot API.
import { createServer } from "node:http";
import { DatabaseSync } from "node:sqlite";
import { device, place, sleep, user, waitFor } from "./lib.mjs";

const TOKEN = "made-up-api-token";
const STATES = { "To Do": ["10000", "new"], "In Progress": ["3", "indeterminate"], Done: ["10001", "done"] };

// jira is a Jira with one project whose tickets are kept here.
function jira() {
  const issues = [];
  const requests = [];
  // The tokens that it was asked with.
  const signed = new Set();
  // Those that take nothing more, by their keys.
  const archived = new Set();
  const shown = (i) => ({ id: i.id, key: i.key, fields: { status: { id: STATES[i.state][0], name: i.state, statusCategory: { key: STATES[i.state][1] } } } });
  const named = (...names) => names.map((name, n) => ({ id: String(n + 1), name }));
  const server = createServer((req, res) => {
    let text = "";
    req.on("data", (b) => (text += b));
    req.on("end", () => {
      const say = (status, v) => res.writeHead(status, { "Content-Type": "application/json" }).end(v === undefined ? "" : JSON.stringify(v));
      const url = new URL(req.url, "http://jira");
      const path = url.pathname.replace("/rest/api/3", "");
      requests.push(`${req.method} ${path}`);
      signed.add(Buffer.from((req.headers.authorization ?? "").replace("Basic ", ""), "base64").toString().split(":").pop());
      if (req.headers.authorization !== "Basic " + Buffer.from(`ops@example.com:${TOKEN}`).toString("base64")) return say(401, { errorMessages: ["You are not authenticated. Authentication required to perform this operation."], errors: {} });
      const body = text ? JSON.parse(text) : {};
      const at = /^\/issue\/([^/]+)(\/comment|\/transitions)?$/.exec(path);
      const issue = at && issues.find((i) => i.id === at[1] || i.key === at[1]);
      switch (`${req.method} ${path}`) {
        case "GET /myself":
          return say(200, { accountId: "5b10a2844c20165700ede21g", displayName: "dcimsum bot" });
        case "GET /project/search":
          return say(200, { isLast: true, values: [{ id: "10000", key: "OPS", name: "Operations" }, { id: "10001", key: "NET", name: "Network" }] });
        case "GET /priority/search":
          return say(200, { isLast: true, values: named("Highest", "High", "Medium", "Low") });
        case "GET /resolution":
          return say(200, named("Done", "Won't Do"));
        case "GET /issue/createmeta/OPS/issuetypes":
          return say(200, { issueTypes: [{ id: "1", name: "Task", subtask: false }, { id: "2", name: "Incident", subtask: false }], startAt: 0, total: 2 });
        case "GET /project/OPS/statuses":
          return say(200, ["Task", "Incident"].map((name) => ({ id: name, name, statuses: named(...Object.keys(STATES)) })));
        case "GET /user/assignable/search":
          return say(200, [{ accountId: "5b10ac8d82e05b22cc7d4ef5", displayName: "Alice Park" }].filter((p) => p.displayName.toLowerCase().includes((url.searchParams.get("query") ?? "").toLowerCase())));
        case "POST /issue": {
          const f = body.fields;
          if (f.project?.key !== "OPS" || !["Task", "Incident"].includes(f.issuetype?.name) || f.description?.type !== "doc") return say(400, { errorMessages: [], errors: { project: "valid project is required" } });
          const i = { id: String(20001 + issues.length), key: `OPS-${issues.length + 1}`, state: "To Do", fields: f, comments: [] };
          issues.push(i);
          return say(201, { id: i.id, key: i.key, self: `http://elsewhere.example/${i.id}` });
        }
        case "POST /issue/bulkfetch":
          return say(200, { issues: issues.filter((i) => body.issueIdsOrKeys.includes(i.id) || body.issueIdsOrKeys.includes(i.key)).map(shown), issueErrors: [] });
      }
      if (!issue) return say(404, { errorMessages: ["Issue does not exist or you do not have permission to see it."], errors: {} });
      switch (req.method + (at[2] ?? "")) {
        case "GET":
          return say(200, shown(issue));
        case "PUT":
          Object.assign(issue.fields, body.fields);
          return say(204);
        case "POST/comment":
          if (archived.has(issue.key)) return say(403, { errorMessages: ["This issue is archived and cannot be edited."], errors: {} });
          issue.comments.push(JSON.stringify(body.body));
          return say(201, { id: "1" });
        case "GET/transitions":
          return say(200, { transitions: Object.entries(STATES).filter(([name]) => name !== issue.state).map(([name, [id, key]]) => ({ id: `1${id}`, name, to: { id, name, statusCategory: { key } }, fields: {} })) });
        case "POST/transitions":
          issue.state = Object.keys(STATES).find((name) => `1${STATES[name][0]}` === body.transition.id) ?? issue.state;
          return say(204);
      }
      say(405, {});
    });
  });
  return { server, issues, requests, signed, archived };
}

export default async function (t) {
  const { api } = t;
  const fake = jira();
  await new Promise((r) => fake.server.listen(0, "127.0.0.1", r));
  const base = `http://127.0.0.1:${fake.server.address().port}`;
  const sent = [];
  const telegram = createServer((req, res) => {
    let text = "";
    req.on("data", (b) => (text += b));
    req.on("end", () => {
      const method = req.url.split("/").pop().split("?")[0];
      if (method === "sendMessage") sent.push(JSON.parse(text));
      const result = { getMe: { username: "dcimsum_bot" }, getUpdates: [{ update_id: 1, message: { chat: { id: -1001234567890, title: "Night watch" } } }], sendMessage: { message_id: 1 } }[method];
      res.writeHead(result ? 200 : 404, { "Content-Type": "application/json" }).end(JSON.stringify(result ? { ok: true, result } : { ok: false, error_code: 404, description: "Not Found" }));
    });
  });
  await new Promise((r) => telegram.listen(0, "127.0.0.1", r));
  // It sends, unlike the servers of most files; its devices have no address, so it still collects from nothing.
  await t.server.stop();
  await t.server.start({ collect: true, env: { DCIMSUM_ALLOW_THIS_HOST: "1" } });

  const { rack } = await place(api);
  const d = await api.post("/devices", device("cn01", { rack_id: rack.id, position_u: 10 }));
  await user(api, "olive", "operator");
  await user(api, "vera", "viewer");
  const write = (sql, ...args) => {
    const db = new DatabaseSync(`/w/data/${t.area}/dcimsum.db`);
    db.exec("PRAGMA busy_timeout = 10000");
    db.prepare(sql).run(...args);
    db.close();
  };
  const sheet = (page) => page.locator("aside[role=dialog]");
  const said = (page, text) => page.getByText(text).first().waitFor({ timeout: 8000 }).then(() => true, () => false);
  // pick chooses from one of the drop-downs of the sheet by its label.
  const pick = async (page, label, option) => {
    await sheet(page).getByLabel(label, { exact: true }).first().click();
    await page.getByRole("option", { name: option, exact: true }).click();
  };
  // What is there already is asked about. A machine with a full disk has an issue of dcimsum itself besides.
  const question = /^Also open (a ticket|tickets) for the /;
  // One that was wrong before there was a channel: it gets no ticket.
  write("INSERT INTO issues (device_id, code, subject, level, detail, opened_at) VALUES (?, 'drive', 'sdb', 'warning', 'smart', ?)", d.id, Date.now() - 3600_000);

  const { page } = await t.open("admin", "/alerts");
  await t.step("make a channel to a Jira", async () => {
    await page.getByRole("button", { name: "Add channel" }).click();
    const s = sheet(page);
    await s.waitFor();
    await s.getByLabel("Name").fill("Hardware tickets");
    await pick(page, "Type", "Jira");
    const locked = async () => (await s.getByLabel("When all issues are resolved").isDisabled()) && (await s.getByLabel("Project").isDisabled());
    await t.check("jira: before it is signed in, what there is to pick is locked and says why", (await locked()) && (await said(s, "These can be picked once it is signed in above.")));
    // An address as people type it, of a server that is not there.
    await s.getByLabel("Server address").fill("jira.nowhere.example");
    await s.getByLabel("Email of the account").fill("ops@example.com");
    await s.getByLabel("API token").fill("anything");
    await s.getByLabel("Name").click();
    await t.check("jira: an address without its scheme is completed, and that nobody answers there is said", (await s.getByLabel("Server address").inputValue()) === "https://jira.nowhere.example" && (await said(s, "Connection failed")) && !(await locked()));
    // One that the server refuses to ask at all is said under its field.
    await s.getByLabel("Server address").fill("http://169.254.169.254");
    await s.getByLabel("Name").click();
    await t.check("jira: an address that is not asked is said under its field", await said(s, "This address cannot be used."));
    await s.getByLabel("Server address").fill(base);
    await s.getByLabel("Email of the account").fill("ops@example.com");
    await s.getByLabel("API token").fill("wrong");
    await s.getByLabel("Name").click();
    // Not the refusal of the token that was there before, which the new address was asked with first.
    await waitFor(() => fake.signed.has("wrong"), 20_000);
    await sleep(500);
    const wrong = await said(s, "Sign-in refused (401)");
    const asked = fake.requests.length;
    await s.getByLabel("Name").fill("Hardware tickets");
    await sleep(800);
    await t.check("jira: a token that is refused is said, and not tried again by itself", wrong && fake.requests.length === asked, `${fake.requests.length - asked} more requests`);
    await s.getByLabel("API token").fill(TOKEN);
    await s.getByLabel("Name").click();
    await t.check("jira: it says who the token signs in as", await said(s, "Signed in as dcimsum bot"));
    await pick(page, "Project", "Operations (OPS)");
    await pick(page, "Work type", "Incident");
    await pick(page, "Priority of critical issues", "Highest");
    // Somebody who is not there: the list says so and stays a list, and opened again it has everybody.
    const who = s.getByRole("button", { name: /^Assignee/ });
    await who.click();
    await page.getByRole("listbox").getByRole("textbox").or(page.getByPlaceholder("Filter")).first().fill("nobody");
    await waitFor(() => fake.requests.filter((r) => r === "GET /user/assignable/search").length > 1, 8000);
    await sleep(600);
    const list = (await page.getByText("Nothing matches").isVisible()) && (await who.count()) === 1;
    await page.keyboard.press("Escape");
    await t.check("jira: looking for somebody who is not there leaves the field a list", list);
    await pick(page, /^Assignee/, "Alice Park");
    await pick(page, "When all issues are resolved", "Done");
    await t.check("jira: a ticket reads as it will, and the old issue is asked about", (await said(s, question)) && (await said(s, /^OPS, Incident/)));
    await s.getByRole("button", { name: "Test ticket" }).click();
    await t.check("jira: a test opens a ticket and closes it", (await said(page, "Test ticket OPS-1 opened.")) && fake.issues[0]?.state === "Done", fake.issues[0]?.state);
    await s.getByRole("button", { name: "Create" }).click();
    await s.waitFor({ state: "detached" });
    await page.locator("main tbody tr", { hasText: "Hardware tickets" }).waitFor();
    const c = (await api.get("/alert-channels")).items[0];
    await t.check("jira: it is stored as it was picked, without the token", c.ticket.project === "OPS" && c.ticket.type === "Incident" && c.ticket.priority_critical === "Highest" && c.ticket.assignee === "5b10ac8d82e05b22cc7d4ef5" && c.ticket.over_state === "Done" && c.has_secret && !JSON.stringify(c).includes(TOKEN), JSON.stringify(c.ticket));
  });

  let issue;
  await t.step("an issue comes, and its ticket is seen from it", async () => {
    write("INSERT INTO issues (device_id, code, subject, level, detail, opened_at) VALUES (?, 'psu', 'PSU 2', 'critical', '', ?)", d.id, Date.now() - 60_000);
    await waitFor(() => fake.issues.length > 1, 60_000);
    const k = fake.issues[1];
    await t.check("ticket: it says what is wrong and where, with the priority and the assignee", k?.fields.summary === "Critical: cn01 Power supply fault, PSU 2, R1 / RK1" && k.fields.priority?.name === "Highest" && k.fields.assignee?.id === "5b10ac8d82e05b22cc7d4ef5", JSON.stringify(k?.fields.summary));
    const { page } = await t.open("vera", "/issues");
    const row = page.locator("main tbody tr", { hasText: "PSU 2" });
    await row.getByRole("link", { name: "Open OPS-2" }).first().waitFor({ timeout: 15_000 });
    const link = row.getByRole("link", { name: "Open OPS-2" }).first();
    await t.check("issues: the key leads to the ticket, and its state stands beside it", (await link.getAttribute("href")) === `${base}/browse/OPS-2` && (await row.innerText()).includes("To Do"), await row.innerText());
    // Somebody takes it. The page hears of it without being loaded again, within the time between two readings.
    k.state = "In Progress";
    write("UPDATE tickets SET checked_at = NULL, check_at = 1");
    await t.check("issues: a state that changed over there is shown here", await row.getByText("In Progress").filter({ visible: true }).first().waitFor({ timeout: 40_000 }).then(() => true, () => false));
    issue = (await api.get("/issues")).items.find((i) => i.code === "psu");
    for (const [path, where] of [[`/devices/${d.id}`, "the device"], ["/", "the front page"], ["/devices", "the list of devices"]]) {
      await page.goto(t.base + path);
      await t.check(`${where}: shows the ticket of the issue`, await page.getByRole("link", { name: "Open OPS-2" }).first().waitFor({ timeout: 8000 }).then(() => true, () => false));
    }
    await t.check("ticket: the issue from before the channel has none", (await api.get("/issues")).items.find((i) => i.code === "drive").tickets.length === 0);
  });

  await t.step("it is over, and so is its ticket", async () => {
    // Over for longer than the ten minutes that are waited.
    write("UPDATE issues SET closed_at = ? WHERE id = ?", Date.now() - 11 * 60_000, issue.id);
    await waitFor(() => fake.issues[1].state === "Done", 200_000);
    await t.check("ticket: it is told that the issue is over, and is done", fake.issues[1].state === "Done" && fake.issues[1].comments.at(-1).includes("Resolved") && fake.issues.length === 2, `${fake.issues[1].state}, ${fake.issues.length} tickets`);
    await page.goto(`${t.base}/devices/${d.id}/history`);
    await t.check("history: the past issue has its ticket", await page.getByRole("link", { name: "Open OPS-2" }).first().waitFor({ timeout: 8000 }).then(() => true, () => false));
    await page.goto(`${t.base}/alerts/log`);
    await page.locator("main tbody tr", { hasText: "Resolved" }).first().click();
    await t.check("log: a message names its ticket", await sheet(page).getByRole("link", { name: "Open OPS-2" }).waitFor({ timeout: 8000 }).then(() => true, () => false));
  });

  await t.step("a work order and its ticket", async () => {
    const w = await api.post("/work-orders", { title: "Swap a power supply", state: "planned" });
    const { page } = await t.open("olive", `/work/${w.id}`);
    await page.getByRole("button", { name: "More", exact: true }).click();
    await page.getByRole("menuitem", { name: "Open a ticket in Hardware tickets" }).click();
    await t.check("work: one press opens a ticket for it", (await said(page, "Ticket OPS-3 opened.")) && fake.issues[2]?.fields.summary === "Swap a power supply");
    await page.getByRole("link", { name: "Open OPS-3" }).waitFor();
    await page.getByRole("button", { name: "More", exact: true }).click();
    await t.check("work: one that has a ticket is offered no other", (await page.getByRole("menuitem", { name: /Open a ticket/ }).count()) === 0);
    await page.keyboard.press("Escape");
    // One there is, by its key alone.
    await page.goto(`${t.base}/work`);
    await page.getByRole("button", { name: "New work order" }).click();
    await sheet(page).getByLabel("Title").fill("Look at cn01");
    await sheet(page).getByLabel(/^Ticket/).fill("ops-2");
    await sheet(page).getByRole("button", { name: "Create" }).click();
    await page.getByRole("link", { name: "Open OPS-2" }).waitFor();
    await t.check("work: a ticket there is, is linked by its key, with its state", await page.getByText("Done", { exact: true }).filter({ visible: true }).first().waitFor({ timeout: 40_000 }).then(() => true, () => false));
  });

  await t.step("a device is deleted, and its ticket is done", async () => {
    const e = await api.post("/devices", device("cn02", { rack_id: rack.id, position_u: 12 }));
    write("INSERT INTO issues (device_id, code, subject, level, detail, opened_at) VALUES (?, 'psu', 'PSU 1', 'critical', '', ?)", e.id, Date.now() - 60_000);
    // Two minutes at least after the last message.
    await waitFor(() => fake.issues.length > 3, 200_000);
    const { page } = await t.open("admin", `/devices/${e.id}`);
    await page.getByRole("link", { name: "Open OPS-4" }).first().waitFor();
    await page.getByRole("button", { name: "More", exact: true }).click();
    await page.getByRole("menuitem", { name: "Delete" }).click();
    const box = page.getByRole("alertdialog");
    await box.waitFor();
    if (await box.getByRole("textbox").count()) await box.getByRole("textbox").fill("cn02");
    await box.getByRole("button", { name: "Delete" }).click();
    await waitFor(() => fake.issues[3]?.state === "Done", 60_000);
    const k = fake.issues[3];
    await t.check("deleted: the ticket of a deleted device says so and is done", k?.state === "Done" && k.comments.length === 1 && k.comments[0].includes("Deleted in dcimsum"), `${k?.state} ${k?.comments}`);
  });

  await t.step("one ticket takes nothing more", async () => {
    const add = (part) => write("INSERT INTO issues (device_id, code, subject, level, detail, opened_at) VALUES (?, 'psu', ?, 'critical', '', ?)", d.id, part, Date.now() - 60_000);
    add("PSU 8");
    await waitFor(() => fake.issues.length > 4, 200_000);
    const key = fake.issues[4].key;
    fake.archived.add(key);
    write("UPDATE issues SET closed_at = ? WHERE subject = 'PSU 8'", Date.now() - 11 * 60_000);
    const channel = async () => (await api.get("/alert-channels")).items.find((c) => c.name === "Hardware tickets");
    await waitFor(async () => (await channel()).refused.length > 0, 200_000);
    const { page } = await t.open("admin", "/alerts");
    const row = page.locator("main tbody tr", { hasText: "Hardware tickets" });
    await t.check("refused: the list names the ticket and why, and the channel is not said to fail", await said(row, `${key} not updated: Not permitted (403)`) && (await page.getByText("1 channel failing").count()) === 0, await row.innerText());
    // What comes after it has its ticket as soon as any: two minutes lie between two messages.
    add("PSU 9");
    const from = Date.now();
    await waitFor(() => fake.issues.length > 5, 240_000);
    await t.check("refused: the ticket of the next issue does not wait for it", fake.issues.length === 6 && Date.now() - from < 200_000, `${Math.round((Date.now() - from) / 1000)} s`);
    await row.click();
    const s = sheet(page);
    await t.check("refused: the channel has the ticket with a link and what was said", (await s.getByRole("link", { name: `Open ${key}` }).getAttribute("href")) === `${base}/browse/${key}` && (await said(s, "These tickets take nothing from dcimsum.")));
    await page.keyboard.press("Escape");
    await page.goto(`${t.base}/alerts/log?state=failed`);
    // The rows are gray blocks first.
    const line = page.locator("main tbody tr:not(.row-group)").first();
    await t.check("refused: the log says at which ticket", await waitFor(async () => (await line.innerText()).includes(key)), await line.innerText());
    // Out of the way of what follows.
    write("DELETE FROM issues WHERE subject IN ('PSU 8', 'PSU 9')");
  });

  await t.step("the channel goes to another Jira", async () => {
    // That one has tickets by the same keys and numbers, and they are somebody else's.
    const other = jira();
    await new Promise((r) => other.server.listen(0, "127.0.0.1", r));
    for (let n = 1; n < 6; n++) other.issues.push({ id: String(20000 + n), key: `OPS-${n}`, state: "To Do", fields: { summary: "Payroll is late" }, comments: [] });
    const there = `http://127.0.0.1:${other.server.address().port}`;
    const left = (await api.get("/issues?state=all")).items.find((i) => i.tickets.some((k) => k.key === "OPS-2"));
    const { page } = await t.open("admin", "/alerts");
    await page.locator("main tbody tr", { hasText: "Hardware tickets" }).click();
    const s = sheet(page);
    await t.check("moved: what is there already is not asked about while it goes where it went", (await said(s, "Signed in as dcimsum bot")) && (await s.getByText("are no longer followed").count()) === 0);
    await s.getByLabel("Server address").fill(there);
    await s.getByLabel("API token").fill(TOKEN);
    await s.getByLabel("Name").click();
    await t.check("moved: it says what becomes of the tickets it opened, and asks about what is there", (await said(s, "The tickets it opened so far stay as they are and are no longer followed.")) && (await said(s, question)));
    await s.getByRole("button", { name: "Save", exact: true }).click();
    await s.waitFor({ state: "detached" });
    write("UPDATE tickets SET check_at = 1 WHERE channel_id IS NOT NULL");
    await sleep(20_000);
    const now = (await api.get("/issues?state=all")).items.find((i) => i.id === left.id).tickets[0];
    await t.check("moved: an issue keeps the ticket it had, where that is", now.key === "OPS-2" && now.url === `${base}/browse/OPS-2` && now.channel_id === null, JSON.stringify(now));
    await t.check("moved: nobody's tickets over there were touched", other.issues.length === 5 && other.issues.every((k) => k.state === "To Do" && k.comments.length === 0), JSON.stringify(other.issues.map((k) => k.state)));
    other.server.close();
  });

  await t.step("a Telegram bot finds its chat", async () => {
    await page.goto(`${t.base}/alerts`);
    await page.getByRole("button", { name: "Add channel" }).click();
    const s = sheet(page);
    await s.getByLabel("Name").fill("Night watch");
    await pick(page, "Type", "Telegram");
    await s.getByLabel("Bot token").fill("not a token");
    await s.getByLabel("Name").click();
    await t.check("telegram: a token that is none is said under its field", await waitFor(async () => (await s.locator("input[aria-invalid=true]").count()) === 1, 8000));
    // The address of a Bot API server of one's own is set through the API alone; the form keeps it.
    const id = (await api.post("/alert-channels", { name: "Night bot", kind: "telegram", enabled: true, tell_ended: true, server: `http://127.0.0.1:${telegram.address().port}`, secret: "123456789:made-up-token-of-a-telegram-bot", target: "-42" })).id;
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: "Discard" }).click().catch(() => {});
    await page.goto(`${t.base}/alerts`);
    await page.locator("main tbody tr", { hasText: "Night bot" }).click();
    await t.check("telegram: it says which bot it is", await said(s, "Signed in as @dcimsum_bot"));
    await pick(page, "Chat", "Night watch");
    await s.getByRole("button", { name: "Send test" }).click();
    await t.check("telegram: a test arrives in the chat that was picked", (await said(page, "Test alert sent.")) && sent.some((x) => x.chat_id === "-1001234567890" && x.text.includes("Test alert")), JSON.stringify(sent.slice(-2)));
    await s.getByRole("button", { name: "Save", exact: true }).click();
    await s.waitFor({ state: "detached" });
    const kept = await api.get(`/alert-channels/${id}`);
    await t.check("telegram: the chat is kept with its name, by which the list knows it", kept.target === "-1001234567890" && kept.target_name === "Night watch" && (await said(page.locator("main tbody tr", { hasText: "Night bot" }), /Night watch/)), JSON.stringify([kept.target, kept.target_name]));
  });

  await t.step("narrow windows", async () => {
    for (const path of ["/issues?state=all", "/alerts", "/work?show=all", `/devices/${d.id}`]) {
      const { page } = await t.open("admin", path, { ctx: { viewport: { width: 390, height: 780 } } });
      await page.locator("main h1").first().waitFor();
      await sleep(600);
      const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
      await t.check(`390: ${path.replace(/\d+$/, "N")} fits the window`, over <= 0, `${over} px over`);
    }
  });
  await t.check("pages: no script errors", page.errors.length === 0, page.errors.join("; "));
  fake.server.close();
  telegram.close();
}
