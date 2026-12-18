// Pages opened from an address: a page past the end of the list, ids that are not there or are
// not ids at all, and the list's search after the menu link. The job list a page at a time and
// its links, and a head button that is there only once its list is read.
import { DatabaseSync } from "node:sqlite";
import { device, place, sleep, waitFor } from "./lib.mjs";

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
      await sleep(900);
      const text = (await page.locator("main").innerText()).replace(/\n/g, " | ");
      await t.check(`${path} says it is not there`, text.includes("It is not there.") && page.url().endsWith(path), `${page.url().replace(t.base, "")}: "${text.slice(0, 80)}"`);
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

  // A name typed to confirm a delete matches the name as it is, spaces and all.
  await t.step("confirm by name", async () => {
    const d = await api.post("/devices", device("ends-in-space "));
    await page.goto(`${t.base}/devices/${d.id}`);
    await page.getByRole("button", { name: "Delete" }).click();
    const dlg = page.getByRole("alertdialog");
    await dlg.locator("input").fill("ends-in-space ");
    await t.check("confirm: the exact name with its space turns the delete button on", await dlg.getByRole("button", { name: "Delete" }).isEnabled());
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
    const rows = page.locator("main tbody tr");
    const older = page.getByRole("button", { name: "Show older" });
    await older.click();
    await waitFor(async () => (await rows.count()) === 200, 5000);
    await sleep(300);
    const left = await older.count();
    await t.check("jobs: after the last full page there is no 'Show older'", (await rows.count()) === 200 && left === 0, `${await rows.count()} rows, 'Show older' shown=${left > 0}`);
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
}
