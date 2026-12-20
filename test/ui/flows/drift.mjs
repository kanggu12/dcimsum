// Taking what collection saw into the record, while the lines selected change under the page:
// a line settled elsewhere, one of a device's two lines settled elsewhere, and a line settled
// while the page heard nothing of it, so that the server refuses the take. What was seen is
// written into the data folder as a collection would leave it; a save of each device then works
// its drift out from that.
import { DatabaseSync } from "node:sqlite";
import { device, sleep, waitFor } from "./lib.mjs";

// The fields of a device that PUT takes, copied from what GET gives.
const inputFields = [
  "name", "kind", "status", "role_id", "rack_id", "position_u", "height_u", "face", "full_depth", "bays", "bay", "host_ip", "ssh_port",
  "access_path_id", "bmc_address", "bmc_protocol", "bmc_tls", "bmc_access_path_id", "snmp_enabled", "snmp_address", "recorded_hostname", "recorded_manufacturer",
  "recorded_model", "recorded_serial", "asset_tag", "description", "tags", "collect_enabled", "collect_interval_min",
];

export default async function (t) {
  const { api } = t;
  const mk = (n) => api.post("/devices", device(n, { recorded_serial: `REC-${n}`, recorded_hostname: n }));
  const d2 = await mk("dr-02");
  const d3 = await mk("dr-03");
  const d5 = await mk("dr-05");
  const d6 = await mk("dr-06");
  // One finished collection, which saw another serial on each and another host name on two.
  const db = new DatabaseSync(`/w/data/${t.area}/dcimsum.db`);
  db.exec("PRAGMA busy_timeout = 10000");
  db.exec("BEGIN IMMEDIATE");
  const me = (await api.get("/auth/me")).user;
  const now = Date.now();
  const job = Number(
    db
      .prepare("INSERT INTO jobs (kind, state, created_by, actor, created_at, started_at, finished_at, total, done, failed, params, summary) VALUES ('collect', 'done', ?, ?, ?, ?, ?, 4, 4, 0, '{}', '{}')")
      .run(me.id, me.username, now, now, now + 1000).lastInsertRowid,
  );
  const runQ = db.prepare("INSERT INTO runs (device_id, source, job_id, started_at, finished_at, outcome, error_class, error_detail, sudo_used, duration_ms) VALUES (?, 'ssh', ?, ?, ?, 'ok', '', '', 1, 100)");
  const fact = db.prepare("INSERT INTO facts (device_id, key, value, source, run_id, observed_at, changed_at) VALUES (?, ?, ?, 'ssh', ?, ?, ?)");
  for (const [d, serial, host] of [
    [d2, "SEEN-2", null],
    [d3, "SEEN-3", null],
    [d5, "SEEN-5", "dr-05-new"],
    [d6, "SEEN-6", "dr-06-new"],
  ]) {
    const r = Number(runQ.run(d.id, job, now, now + 100).lastInsertRowid);
    fact.run(d.id, "system.serial", JSON.stringify(serial), r, now, now);
    if (host) fact.run(d.id, "os.hostname", JSON.stringify(host), r, now, now);
  }
  db.exec("COMMIT");
  db.close();
  // put saves a device as it is with some fields changed, the way another person's save would.
  const put = async (d, changes) => {
    const cur = await api.get(`/devices/${d.id}`);
    return api.put(`/devices/${d.id}`, { ...Object.fromEntries(inputFields.map((k) => [k, cur[k]])), ...changes }, cur.version);
  };
  for (const d of [d2, d3, d5, d6]) await put(d, { description: "x" });

  // open is the drift page; the bar of the selection, the toasts and a line by its text.
  const open = async (opts) => {
    const { page } = await t.open("admin", "/drift", opts);
    await page.locator("main table").waitFor();
    await sleep(400);
    return {
      page,
      bar: page.locator(".glass-strong"),
      toast: page.locator("[role=status] .toast"),
      row: (text) => page.locator("main tbody tr", { hasText: text }),
    };
  };
  const text = async (loc) => ((await loc.count()) ? (await loc.innerText()).replace(/\n/g, " ") : "(none)");
  const toastText = (toast) => waitFor(async () => (await toast.count()) && (await toast.innerText()), 5000);

  await t.step("a selected line settled elsewhere", async () => {
    const { page, bar, toast, row } = await open();
    await row("SEEN-2").getByRole("checkbox").check();
    await row("SEEN-3").getByRole("checkbox").check();
    // dr-02's record now says what was seen: its line leaves the page by the event of that save.
    await put(d2, { recorded_serial: "SEEN-2" });
    await waitFor(async () => (await row("SEEN-2").count()) === 0, 8000);
    await sleep(300);
    const after = await text(bar);
    await t.check("drift: a selected line that leaves the page leaves the selection", /\b1 selected/.test(after), `bar "${after}"`);
    let sent = null;
    page.on("request", (r) => {
      if (r.url().endsWith("/api/v1/drift/accept")) sent = r.postDataJSON();
    });
    await bar.getByRole("button", { name: "Update the record" }).click();
    const note = await toastText(toast);
    const d3now = await api.get(`/devices/${d3.id}`);
    await t.check(
      "drift: the note counts the values taken",
      d3now.recorded_serial === "SEEN-3" && note === "Updated 1 value with the collected one.",
      `toast "${note}", sent ${JSON.stringify(sent)}, dr-03 serial "${d3now.recorded_serial}"`,
    );
  });

  await t.step("one of a device's two lines settled elsewhere", async () => {
    const { bar, toast, row } = await open();
    await row("dr-05").first().getByRole("checkbox").check();
    const before = await text(bar);
    await put(d5, { recorded_hostname: "dr-05-new" });
    await waitFor(async () => (await row("dr-05-new").count()) === 0, 8000);
    await sleep(300);
    const after = await text(bar);
    await bar.getByRole("button", { name: "Update the record" }).click();
    const note = await toastText(toast);
    const d = await api.get(`/devices/${d5.id}`);
    await t.check(
      "drift: with one of a device's two selected lines settled elsewhere, the other is taken",
      /\b2 selected/.test(before) && /\b1 selected/.test(after) && d.recorded_serial === "SEEN-5" && note === "Updated 1 value with the collected one.",
      `bar "${before}" then "${after}", toast "${note}", serial "${d.recorded_serial}"`,
    );
  });

  // The page hears no events here: the take is refused, the page reads the list again, and the
  // line that is gone leaves the selection, so that taking the rest works on the next press.
  await t.step("a take refused for a line settled unheard", async () => {
    const { page, bar, toast, row } = await open();
    // The page's line to the server opens and stays quiet: the app is not offline, it only
    // hears of no change.
    await page.addInitScript(() => {
      window.EventSource = class {
        constructor() {
          setTimeout(() => this.onopen?.(), 0);
        }
        close() {}
      };
    });
    await page.reload();
    await page.locator("main table").waitFor();
    await sleep(400);
    await row("dr-06").first().getByRole("checkbox").check();
    await put(d6, { recorded_hostname: "dr-06-new" });
    await sleep(600);
    await bar.getByRole("button", { name: "Update the record" }).click();
    const refused = await toastText(toast);
    await waitFor(async () => (await row("dr-06-new").count()) === 0, 5000);
    await sleep(300);
    const after = await text(bar);
    await t.check("drift: after a refused take, the line that is gone leaves the selection", /\b1 selected/.test(after), `toast "${refused}", bar "${after}"`);
    if (await bar.count()) await bar.getByRole("button", { name: "Update the record" }).click();
    await waitFor(async () => (await api.get(`/devices/${d6.id}`)).recorded_serial === "SEEN-6", 5000);
    const d = await api.get(`/devices/${d6.id}`);
    await t.check("drift: the rest of the selection is taken on the next press", d.recorded_serial === "SEEN-6", `serial "${d.recorded_serial}"`);
  });
}
