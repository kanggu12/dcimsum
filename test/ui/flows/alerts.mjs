// Alerts from end to end: a channel is added in the pages, a test reaches a receiver in this
// container, an issue is told there once, and a quiet time is added, seen and ended. Nothing
// leaves the container: the receiver is on its loopback, which the server is told to allow.
import { createHmac } from "node:crypto";
import { createServer } from "node:http";
import { DatabaseSync } from "node:sqlite";
import { device, place, sleep, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  // The receiver: it keeps what came and answers as it is told to.
  const got = [];
  let answer = 200;
  const receiver = createServer((req, res) => {
    let body = "";
    req.on("data", (b) => (body += b));
    req.on("end", () => {
      got.push({ path: req.url, headers: req.headers, body });
      res.writeHead(answer).end(answer === 200 ? "ok" : "no such hook");
    });
  });
  await new Promise((r) => receiver.listen(0, "127.0.0.1", r));
  const hook = `http://127.0.0.1:${receiver.address().port}/in/made-up-hook-path`;
  // This one sends, unlike the servers of the other files; its devices have no address, so it
  // still collects from nothing.
  await t.server.stop();
  await t.server.start({ collect: true, env: { DCIMSUM_ALLOW_THIS_HOST: "1" } });

  const { rack } = await place(api);
  const d = await api.post("/devices", device("cn01", { rack_id: rack.id, position_u: 10 }));
  await user(api, "olive", "operator");
  await user(api, "vera", "viewer");
  const sheet = (page) => page.locator("aside[role=dialog]");
  const said = (page, text) => page.getByText(text).first().waitFor({ timeout: 8000 }).then(() => true, () => false);

  const { page } = await t.open("admin", "/alerts");
  await t.step("add a channel", async () => {
    await page.getByText("No alert channels yet.").waitFor();
    await page.getByRole("button", { name: "Add channel" }).click();
    await sheet(page).waitFor();
    await sheet(page).getByLabel("Name").fill("Night shift");
    // The list of kinds opens at its top, with the first of them picked.
    await sheet(page).getByLabel("Type", { exact: true }).click();
    const first = page.getByRole("option").first();
    await t.check("channels: the kinds are listed from the first on", (await first.innerText()).trim() === "Slack" && (await first.getAttribute("aria-selected")) === "true" && (await first.isVisible()));
    await page.getByRole("option", { name: "Webhook" }).click();
    // The address that hands out a cloud machine's credentials is refused under its field.
    await sheet(page).getByLabel("Address").fill("http://169.254.169.254/latest");
    await sheet(page).getByRole("button", { name: "Create" }).click();
    await t.check("channels: an address inside a cloud machine is refused, said under its field", await said(sheet(page), "This address cannot be used."));
    await sheet(page).getByLabel("Address").fill(hook);
    await sheet(page).getByLabel("Signing secret").fill("made-up-signing-secret");
    await sheet(page).getByRole("button", { name: "Create" }).click();
    await page.locator("main tbody tr", { hasText: "Night shift" }).waitFor();
    const { items } = await api.get("/alert-channels");
    const kept = JSON.stringify(items);
    await t.check("channels: one is added, and its address and secret do not come back", items.length === 1 && items[0].has_secret && !kept.includes("made-up-hook-path") && !kept.includes("signing-secret"), items[0]?.address_hint);
    const audit = JSON.stringify(await api.get("/audit?entity=alert_channel"));
    await t.check("channels: the audit log has neither of them", audit.includes("Night shift") && !audit.includes("made-up-hook-path") && !audit.includes("signing-secret"));
  });

  await t.step("conditions", async () => {
    await page.locator("main tbody tr", { hasText: "Night shift" }).click();
    const s = sheet(page);
    await s.getByRole("button", { name: /^What:/ }).click();
    await s.getByRole("radio", { name: "All but some" }).click();
    const held = await s.getByRole("button", { name: "Save", exact: true }).isDisabled();
    await s.getByRole("checkbox", { name: "Warranty and due dates" }).check();
    await s.getByRole("button", { name: /^Where:/ }).click();
    await s.getByRole("button", { name: "Add condition" }).click();
    await s.getByRole("button", { name: /^Where: Server room/ }).last().click();
    await page.getByRole("option", { name: "Name", exact: true }).click();
    await s.getByPlaceholder("gpu*").fill("cn*");
    await s.getByPlaceholder("gpu*").press("Enter");
    const words = await s.getByRole("button", { name: /^(What|Where):/ }).allInnerTexts();
    await s.getByText("Nothing would have been sent.").waitFor();
    await s.getByRole("button", { name: "Save", exact: true }).click();
    await s.waitFor({ state: "detached" });
    const c = (await api.get("/alert-channels")).items[0];
    await t.check("conditions: half of one is not saved, and what is saved is what the lines say", held && words.some((w) => w.includes("without Warranty and due dates")) && words.some((w) => w.includes("Name: cn*")) && c.except.groups[0] === "warranty" && c.only.names[0] === "cn*", JSON.stringify(words));
  });

  await t.step("send a test", async () => {
    const row = page.locator("main tbody tr", { hasText: "Night shift" });
    await row.getByRole("button", { name: "Send test" }).click();
    const ok = await said(page, "Test alert sent to Night shift.");
    const m = got.at(-1);
    const signed = m && "sha256=" + createHmac("sha256", "made-up-signing-secret").update(`${m.headers["x-dcimsum-timestamp"]}.${m.body}`).digest("hex");
    await t.check("test: it reaches the receiver, signed, and the page says so", ok && got.length === 1 && m.headers["x-dcimsum-signature"] === signed, `${got.length} came`);
    answer = 403;
    await row.getByRole("button", { name: "Send test" }).click();
    const bad = await said(page, "The test alert to Night shift failed: Rejected by the server (403)");
    const head = await said(page, "1 channel failing");
    await t.check("test: one that is refused says why, and the channel shows it", bad && head);
    answer = 200;
  });

  await t.step("an issue is told once", async () => {
    got.length = 0;
    // A fault as collection finds it, open long enough to be told.
    const db = new DatabaseSync(`/w/data/${t.area}/dcimsum.db`);
    db.exec("PRAGMA busy_timeout = 10000");
    db.prepare("INSERT INTO issues (device_id, code, subject, level, detail, opened_at) VALUES (?, 'psu', 'PSU 2', 'critical', '', ?)").run(d.id, Date.now() - 10 * 60_000);
    db.close();
    await waitFor(() => got.length > 0, 60_000);
    const first = got[0];
    const body = first ? JSON.parse(first.body) : {};
    await t.check("issue: the receiver is told which device and what", body.opened?.[0]?.device === "cn01" && body.opened?.[0]?.code === "psu", body.title);
    // Two more looks of the engine: it is told of once.
    await sleep(22_000);
    await t.check("issue: it is told of once", got.length === 1, `${got.length} alerts`);
    await page.getByRole("link", { name: "History" }).click();
    const row = page.locator("main tbody tr", { hasText: body.title ?? "cn01" });
    await row.first().click();
    await sheet(page).locator("li", { hasText: "Power supply fault" }).waitFor();
    await sheet(page).getByRole("button", { name: "Resend" }).click();
    await said(page, "Resending to Night shift.");
    await waitFor(() => got.length > 1, 15_000);
    await t.check("log: a message sent again goes with a key of its own", got.length === 2 && got[1].headers["idempotency-key"] !== first.headers["idempotency-key"], `${got.length} alerts`);
  });

  await t.step("the link in an alert", async () => {
    const { key } = (await api.get("/alert-sends")).items.find((s) => s.kind === "issues");
    const { page } = await t.open("olive", `/issues?told=${key}&ack=1`);
    const ask = page.getByRole("alertdialog");
    await ask.waitFor();
    const before = (await api.get("/issues?acked=yes")).total;
    await ask.locator("textarea").fill("On my way");
    await ask.getByRole("button", { name: "Acknowledge" }).click();
    await waitFor(async () => (await api.get("/issues?acked=yes")).total > 0, 8000);
    const { items } = await api.get(`/issues?told=${key}`);
    await t.check("link: opening it changes nothing, and one press says who knows of what the alert told of", before === 0 && items.length === 1 && items[0].acked_by === "olive" && items[0].ack_note === "On my way");
    await api.post(`/issues/${items[0].id}/ack`, { acked: false });
  });

  await t.step("quiet time of a device", async () => {
    const { page } = await t.open("olive", `/devices/${d.id}`);
    await page.getByRole("button", { name: "More", exact: true }).click();
    await page.getByRole("menuitem", { name: "Maintenance window" }).click();
    await sheet(page).getByText("No maintenance windows.").waitFor();
    await sheet(page).getByRole("radio", { name: "1 h" }).click();
    await sheet(page).getByLabel("Reason").fill("New power supply");
    await sheet(page).getByRole("button", { name: "Add", exact: true }).click();
    const mark = page.getByRole("button", { name: /^In maintenance until/ });
    await mark.waitFor();
    await page.goto(`${t.base}/issues`);
    const row = page.locator("main tbody tr", { hasText: "cn01" });
    await row.waitFor();
    await t.check("quiet: the device says until when, and its issue stays in the list with the mark", /In maintenance until/.test(await row.innerText()));
    await page.goto(`${t.base}/devices/${d.id}`);
    await mark.click();
    await sheet(page).getByText("New power supply").waitFor();
    await sheet(page).getByRole("button", { name: "End now" }).click();
    await said(page, "The maintenance window has ended.");
    await mark.waitFor({ state: "detached" });
    const left = await api.get("/quiet-times");
    await t.check("quiet: ended, the mark goes and nothing is left", left.items.length === 0);
  });

  await t.step("quiet time of a rack, set by its clock", async () => {
    const { page } = await t.open("olive", "/issues");
    await page.getByRole("button", { name: "Maintenance window" }).click();
    await sheet(page).getByRole("radio", { name: "Racks" }).click();
    await sheet(page).getByRole("button", { name: "Racks", exact: true }).last().click();
    await page.getByRole("option", { name: /RK1/ }).click();
    await page.keyboard.press("Escape");
    await sheet(page).getByRole("radio", { name: "Set a time" }).first().click();
    const add = sheet(page).getByRole("button", { name: "Add", exact: true });
    await sheet(page).getByLabel("Start").last().fill("soon");
    await sheet(page).getByLabel("Reason").click();
    const wrong = await said(sheet(page), /^Enter a time such as 18:00 or/);
    const off = await add.isDisabled();
    await sheet(page).getByLabel("Start").last().fill("2090-01-02 10:00");
    await add.click();
    await sheet(page).waitFor({ state: "detached" });
    const { items } = await api.get("/quiet-times");
    await t.check("quiet: what is not a time is said, and a time is kept as typed in the installation's zone", wrong && off && items[0]?.scope === "rack" && items[0]?.starts_at.startsWith("2090-01-02T10:00") && items[0]?.ends_at.startsWith("2090-01-02T12:00"), `${items[0]?.starts_at} to ${items[0]?.ends_at}`);
  });

  await t.step("who may what", async () => {
    const { page } = await t.open("vera", "/issues");
    await page.getByRole("button", { name: "Maintenance window" }).click();
    await sheet(page).getByText("RK1").waitFor();
    await t.check("viewer: sees the quiet times and can change none", (await sheet(page).getByRole("button", { name: /^(Add|Cancel|End now)$/ }).count()) === 0);
    const { page: p2 } = await t.open("olive", "/alerts");
    await p2.locator("main h1").first().waitFor();
    await p2.locator("main tbody tr", { hasText: "Night shift" }).click();
    await sheet(p2).getByText("All issues").waitFor();
    const read = await p2.locator("body").innerText();
    await t.check("operator: reads what a channel tells of, not where it goes, and changes nothing", (await p2.getByRole("button", { name: /Add channel|Send test|^Save$/ }).count()) === 0 && !read.includes("127.0.0.1"));
  });

  await t.step("the maintenance windows in a calendar", async () => {
    // Anyone who signs in makes an address of their own, a viewer too.
    const { page } = await t.open("vera", "/issues");
    const ask = page.getByRole("alertdialog");
    const open = async () => {
      await page.getByRole("button", { name: "Maintenance window" }).click();
      await sheet(page).getByRole("heading", { name: "In your calendar" }).waitFor();
    };
    // What a calendar program gets, which is signed in as nobody and is not the page.
    const read = async (url) => {
      const r = await fetch(url);
      return { status: r.status, type: r.headers.get("content-type"), text: (await r.text()).replaceAll("\r\n ", "") };
    };
    const shown = () => ask.getByRole("textbox", { name: "Calendar address" }).inputValue();
    await open();
    await sheet(page).getByRole("button", { name: "Create address" }).click();
    const one = await shown();
    await ask.getByRole("button", { name: "Copy" }).click();
    const copied = await ask.getByRole("button", { name: "Copied", exact: true }).waitFor({ timeout: 4000 }).then(() => true, () => false);
    const a = await read(one);
    await t.check("calendar: the address is shown to be copied, and a program reads the window with it", copied && one.startsWith(`${t.base}/api/v1/calendar/`) && a.status === 200 && a.type.startsWith("text/calendar") && a.text.includes("SUMMARY:Maintenance: rack RK1") && a.text.includes("DTSTART:20900102T100000Z"), `${copied ? "copied" : "not copied"}, ${a.status} ${a.type} ${/SUMMARY:.*/.exec(a.text)?.[0]} ${/DTSTART:.*/.exec(a.text)?.[0]}`);
    // A slipped Escape does not throw it away.
    await page.keyboard.press("Escape");
    await t.check("calendar: Escape leaves the address in sight", (await shown()) === one);
    await ask.getByRole("button", { name: "I have copied it" }).click();
    await ask.waitFor({ state: "detached" });
    // The program above has read it already, which the page may know by now.
    await t.check("calendar: after that the page says when it was made and shows no address", (await said(sheet(page), /^Created .*(not read yet|last read .*)$/)) && !(await page.content()).includes(one.split("/")[6]));
    // The sheet opened again says that a program has read it.
    await page.keyboard.press("Escape");
    await sheet(page).waitFor({ state: "detached" });
    await open();
    await t.check("calendar: that a program read it shows when the sheet is opened again", await said(sheet(page), /last read/));

    await sheet(page).getByRole("button", { name: "Replace" }).click();
    await ask.getByRole("button", { name: "Replace" }).click();
    await ask.getByRole("textbox", { name: "Calendar address" }).waitFor();
    const two = await shown();
    const [old, now] = [await read(one), await read(two)];
    await t.check("calendar: a new address takes the place of the one before", two !== one && old.status === 404 && now.status === 200, `${old.status} and ${now.status}`);
    await ask.getByRole("button", { name: "I have copied it" }).click();

    await sheet(page).getByRole("button", { name: "Turn off" }).click();
    await ask.getByRole("button", { name: "Turn off" }).click();
    await sheet(page).getByRole("button", { name: "Create address" }).waitFor();
    const off = await read(two);
    await t.check("calendar: turned off, it opens nothing", off.status === 404, off.status);
    const audit = JSON.stringify(await api.get("/audit?entity=calendar"));
    await t.check("calendar: the audit log has what was done and none of the addresses", ["calendar.create", "calendar.replace", "calendar.delete"].every((a) => audit.includes(a)) && ![one, two].some((u) => audit.includes(u.split("/")[6])));
    await t.check("calendar: no script errors", page.errors.length === 0, page.errors.join("; "));
  });

  await t.step("narrow windows", async () => {
    const { page } = await t.open("admin", "/alerts", { ctx: { viewport: { width: 1280, height: 800 } } });
    await page.locator("main tbody tr").first().waitFor();
    const bar = await page.evaluate(() => {
      const links = [...document.querySelectorAll("header nav > a, header nav > button, header nav > div > button")].filter((e) => e.offsetParent);
      return { n: links.length, tops: new Set(links.map((e) => Math.round(e.getBoundingClientRect().top))).size, over: document.documentElement.scrollWidth - innerWidth };
    });
    await t.check("1280: the menu is one line", bar.n >= 8 && bar.tops === 1 && bar.over <= 0, JSON.stringify(bar));
    for (const path of ["/alerts", "/alerts/log", "/issues", `/devices/${d.id}`]) {
      const { page } = await t.open("admin", path, { ctx: { viewport: { width: 390, height: 780 } } });
      await page.locator("main h1").first().waitFor();
      await sleep(600);
      const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
      await t.check(`390: ${path.replace(/\d+$/, "N")} fits the window`, over <= 0, `${over} px over`);
    }
  });
  await t.check("pages: no script errors", page.errors.length === 0, page.errors.join("; "));
  receiver.close();
}
