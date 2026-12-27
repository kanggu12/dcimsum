// Pages opened from an address: a page past the end of the list, ids that are not there or are
// not ids at all, and the list's search after the menu link. The job list a page at a time and
// its links, a head button that is there only once its list is read, and the links to the
// access pages, which only an admin can change.
import { DatabaseSync } from "node:sqlite";
import { device, place, sleep, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  await place(api);
  for (const n of ["web-01", "web-02", "db-01"]) await api.post("/devices", device(n));
  const { page } = await t.open("admin", "/");
  await page.locator("main h1").first().waitFor();

  // An offset past the last device (an old link, a deleted page) shows the last page.
  await t.step("offset past the end", async () => {
    await page.goto(t.base + "/devices?offset=100");
    await page.getByRole("heading", { name: "Devices" }).waitFor();
    await sleep(800);
    const rows = await page.locator("tbody tr").count();
    const empty = await page.getByText("No devices yet.").isVisible().catch(() => false);
    await t.check("devices: an offset past the end shows the last page", rows === 3 && !empty, `${rows} rows, "No devices yet." shown=${empty}`);
  });

  // Every page of one thing says the same when its id is not there.
  await t.step("ids", async () => {
    for (const path of ["/devices/9999", "/devices/abc", "/devices/abc/hardware", "/racks/abc", "/plan/abc", "/jobs/abc", "/ip/abc", "/racks/0"]) {
      await page.goto(t.base + path);
      await waitFor(async () => (await page.locator("main").innerText()).includes("Not found."));
      const text = (await page.locator("main").innerText()).replace(/\n/g, " | ");
      await t.check(`${path} says it is not there`, text.includes("Not found.") && page.url().endsWith(path), `${page.url().replace(t.base, "")}: "${text.slice(0, 80)}"`);
    }
  });

  // The menu's link to the list after a search: the list and its search field both start empty.
  await t.step("search field after the menu link", async () => {
    await page.goto(t.base + "/devices?q=web");
    await page.getByRole("heading", { name: "Devices" }).waitFor();
    await page.locator("header").getByRole("link", { name: "Devices" }).click();
    await sleep(600);
    const typed = await page.getByRole("textbox", { name: "Filter by name, address, serial, MAC, tag" }).inputValue();
    const rows = await page.locator("tbody tr").count();
    await t.check("devices: the menu link empties the search field with the list", typed === "" && rows === 3, `field "${typed}", ${rows} rows`);
  });

  // A name typed to confirm a delete matches with a space after it, as a pasted one often has; the
  // stored name has none.
  await t.step("confirm by name", async () => {
    const d = await api.post("/devices", device("ends-in-space "));
    await t.check("a name is stored without the spaces around it", d.name === "ends-in-space", `"${d.name}"`);
    await page.goto(`${t.base}/devices/${d.id}`);
    await page.getByRole("button", { name: "More", exact: true }).click();
    await page.getByRole("menuitem", { name: "Delete" }).click();
    const dlg = page.getByRole("alertdialog");
    await dlg.locator("input").fill("ends-in-space ");
    await t.check("confirm: the name with a space after it turns the delete button on", await dlg.getByRole("button", { name: "Delete" }).isEnabled());
    await page.keyboard.press("Escape");
  });

  // Exactly two pages of jobs, written as finished collections would leave them.
  await t.step("jobs", async () => {
    const me = (await api.get("/auth/me")).user;
    const db = new DatabaseSync(`/w/data/${t.area}/dcimsum.db`);
    db.exec("PRAGMA busy_timeout = 10000");
    db.exec("BEGIN IMMEDIATE");
    const ins = db.prepare("INSERT INTO jobs (kind, state, created_by, actor, created_at, started_at, finished_at, total, done, failed, params, summary) VALUES ('collect', 'done', ?, ?, ?, ?, ?, 1, 1, 0, '{}', '{}')");
    const now = Date.now();
    for (let i = 0; i < 200; i++) {
      const when = now - (200 - i) * 60_000;
      ins.run(me.id, me.username, when, when, when + 1000);
    }
    db.exec("COMMIT");
    db.close();
    await page.goto(t.base + "/jobs");
    await page.locator("main table").waitFor();
    const rows = page.locator("main tbody tr:not(.row-group)");
    const older = page.getByRole("button", { name: "Next page" });
    const seen = new Set();
    let pages = 0;
    for (; pages < 10; pages++) {
      await waitFor(async () => !(await page.locator("main tbody.opacity-60").count()), 5000);
      const range = await page.locator(".pager-range").innerText();
      for (const x of await rows.locator(".mono").allInnerTexts()) seen.add(x);
      if (await older.isDisabled()) break;
      await older.click();
      await waitFor(async () => (await page.locator(".pager-range").innerText()) !== range, 5000);
    }
    await t.check("jobs: the last full page has none after it, and each job is on one of them", pages === 3 && seen.size === 200, `${pages + 1} pages, ${seen.size} jobs`);
  });

  // The job's name is a link in a row that opens the job too: one entry in the history.
  await t.step("job link", async () => {
    await page.goto(t.base + "/jobs");
    await page.locator("main table").waitFor();
    const rows = page.locator("main tbody tr");
    const h0 = await page.evaluate(() => history.length);
    await rows.nth(3).locator("a").click();
    await page.waitForURL(/\/jobs\/\d+$/);
    await sleep(300);
    const h1 = await page.evaluate(() => history.length);
    await t.check("jobs: opening a job by its link adds one entry to the history", h1 - h0 === 1, `history ${h0} -> ${h1}`);
  });

  // With no credential yet the empty list has the one button to add one; the head's is not
  // shown while the list is still on its way and then taken away.
  await t.step("access head button", async () => {
    const { page: p } = await t.open("admin", "/");
    await p.locator("main h1").first().waitFor();
    await p.route("**/api/v1/credentials", async (route) => {
      await sleep(1500);
      await route.continue();
    });
    await p.goto(t.base + "/access/credentials");
    await p.getByRole("heading", { name: "Access" }).waitFor();
    await sleep(300);
    const loading = await p.getByRole("button", { name: "Add credential" }).count();
    await sleep(2000);
    const loaded = await p.getByRole("button", { name: "Add credential" }).count();
    await t.check("access: the head's add button is not shown while the list is read", loading === 0 && loaded === 1, `while reading ${loading}, after ${loaded}`);
  });

  // The access pages are only changed by an admin: an operator is not sent there to put
  // collection right, before the first collection or after a refused sign-in.
  await t.step("access links", async () => {
    await user(api, "otto", "operator");
    const seen = { admin: {}, otto: {} };
    const count = async (who, path, at) => {
      const { page: p } = await t.open(who, path);
      await p.locator("main h1").first().waitFor();
      await sleep(800);
      seen[who][at] = await p.getByRole("link", { name: "Set up access" }).count();
      await p.context().close();
    };
    for (const who of ["admin", "otto"]) await count(who, "/", "overview");
    // A device whose last SSH sign-in was refused, as a collection leaves it.
    const d = await api.post("/devices", device("refused-01", { host_ip: "192.0.2.21" }));
    const me = (await api.get("/auth/me")).user;
    const db = new DatabaseSync(`/w/data/${t.area}/dcimsum.db`);
    db.exec("PRAGMA busy_timeout = 10000");
    const now = Date.now();
    const job = Number(
      db
        .prepare("INSERT INTO jobs (kind, state, created_by, actor, created_at, started_at, finished_at, total, done, failed, params, summary) VALUES ('collect', 'done', ?, ?, ?, ?, ?, 1, 1, 1, '{}', '{}')")
        .run(me.id, me.username, now, now, now + 1000).lastInsertRowid,
    );
    db.prepare("INSERT INTO runs (device_id, source, job_id, started_at, finished_at, outcome, error_class, error_detail, sudo_used, duration_ms) VALUES (?, 'ssh', ?, ?, ?, 'failed', 'auth', 'ssh: unable to authenticate', 0, 300)").run(d.id, job, now, now + 300);
    db.close();
    for (const who of ["admin", "otto"]) await count(who, `/devices/${d.id}`, "device");
    await t.check(
      "access: the link to set up access is an admin's, on the overview and beside a refused sign-in",
      seen.admin.overview > 0 && seen.admin.device > 0 && seen.otto.overview === 0 && seen.otto.device === 0,
      JSON.stringify(seen),
    );
  });
}
