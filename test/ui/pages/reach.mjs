// Devices whose connection an operator changed, so that collection sends them nothing until an
// admin confirms it: the list filtered to them, the confirmation of a selection, a device's
// page as an admin and as the operator sees it, a confirmation refused because the device
// changed again, and the runs the schedule had refused. The operator re-addressed three GPU
// nodes after moving them to a new host network, and gave a compute node's BMC a new address
// after its board was swapped. Addresses are in the documentation ranges.
import { DatabaseSync } from "node:sqlite";
import { request } from "playwright";

// The operator who made the changes. The admin pages make the same account when they run, with
// the same password; this file makes it when they do not.
const operator = { username: "riley", display_name: "Riley Operator", password: "made-up-password-3", role: "operator" };

// The fields of a device that PUT takes, copied from what GET gives.
const inputFields = [
  "name", "kind", "status", "role_id", "rack_id", "position_u", "height_u", "face", "full_depth", "bays", "bay", "host_ip", "ssh_port",
  "access_path_id", "bmc_address", "bmc_protocol", "bmc_tls", "bmc_access_path_id", "snmp_enabled", "snmp_address", "recorded_hostname", "recorded_manufacturer",
  "recorded_model", "recorded_serial", "asset_tag", "description", "tags", "collect_enabled", "collect_interval_min",
];

const MIN = 60_000;
const HOUR = 60 * MIN;
const DAY = 24 * HOUR;

// What seed made, for run.
const at = { devices: [] };

export async function seed({ api, ids, base }) {
  const users = await api("GET", "/users");
  if (!users.items.some((u) => u.username === operator.username)) await api("POST", "/users", operator);

  // Active servers that are collected, in the fifth and sixth racks, which the other pictures do
  // not single out.
  const all = (await api("GET", "/devices?limit=5000&sort=name")).items;
  const servers = (rack) => all.filter((d) => d.rack_id === rack && d.kind === "server" && d.status === "active" && d.collect_enabled).sort((a, b) => a.position_u - b.position_u);
  const moved = servers(ids.racks[4]).slice(0, 3);
  const swapped = servers(ids.racks[5])[0];
  if (moved.length < 3 || !swapped) throw new Error("not enough active servers in racks A05 and A06");

  // The operator signs in and makes the changes, as they would from the device form. The
  // session is kept for the pictures of what the operator sees.
  const rc = await request.newContext({ baseURL: base });
  const login = await rc.post("/api/v1/auth/login", { data: { username: operator.username, password: operator.password } });
  if (!login.ok()) throw new Error(`the operator could not sign in: ${login.status()} ${await login.text()}`);
  const { csrf } = await login.json();
  const put = async (d, changes) => {
    const cur = await (await rc.get(`/api/v1/devices/${d.id}`)).json();
    const body = Object.fromEntries(inputFields.map((k) => [k, cur[k]]));
    const r = await rc.put(`/api/v1/devices/${d.id}`, { headers: { "X-CSRF-Token": csrf, "If-Match": `"${cur.version}"` }, data: { ...body, ...changes } });
    if (!r.ok()) throw new Error(`PUT /devices/${d.id} as the operator: ${r.status()} ${await r.text()}`);
    return r.json();
  };
  for (const [i, d] of moved.entries()) {
    at.devices.push(await put(d, { host_ip: `198.51.100.${231 + i}`, description: "Moved to the new host network in row A." }));
  }
  at.devices.push(await put(swapped, { bmc_address: "192.0.2.231", description: "System board swapped; the new BMC took another address." }));
  await rc.storageState({ path: "/w/operator.json" });
  await rc.dispose();
  for (const d of at.devices) if (!d.reach_unconfirmed || d.reach_changed_by !== operator.username) throw new Error(`${d.name} does not wait for a confirmation`);

  // What collection saw: every six hours over a day, from the old addresses, the same each
  // time. Then, seconds after the changes, the operator pressed "collect now" on the four, and
  // the server refused each run without sending the device anything.
  const me = (await api("GET", "/users")).items.find((u) => u.username === operator.username);
  const now = Date.now();
  const db = new DatabaseSync("/w/data/dcimsum.db");
  db.exec("PRAGMA busy_timeout = 10000");
  db.exec("BEGIN IMMEDIATE");
  const q = (sql) => db.prepare(sql);
  const job = q("INSERT INTO jobs (kind, state, created_by, actor, created_at, started_at, finished_at, total, done, failed, params, summary) VALUES ('collect', 'done', ?, ?, ?, ?, ?, ?, ?, ?, ?, '{}')");
  const run = q("INSERT INTO runs (device_id, source, job_id, started_at, finished_at, outcome, error_class, error_detail, sudo_used, duration_ms) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)");
  const fact = q("INSERT INTO facts (device_id, key, value, source, run_id, observed_at, changed_at) VALUES (?, ?, ?, ?, ?, ?, ?)");
  const change = q("INSERT INTO fact_changes (device_id, key, old_value, new_value, run_id, at) VALUES (?, ?, NULL, ?, ?, ?)");
  const pressed = now + 3000;
  const ids4 = at.devices.map((d) => d.id);
  const refused = Number(job.run(me.id, me.username, pressed, pressed, pressed + 40, ids4.length, ids4.length, ids4.length, JSON.stringify({ devices: ids4 })).lastInsertRowid);
  at.job = refused;
  for (const [i, d] of at.devices.entries()) {
    const gpu = d.recorded_manufacturer === "Supermicro";
    // The values match the record, so that the pictures show no difference that is not the point.
    const ssh = {
      "os.hostname": d.name,
      "os.fqdn": `${d.name}.hall-a.example.net`,
      "os.name": gpu ? "Ubuntu 24.04.1 LTS" : "Rocky Linux 9.4 (Blue Onyx)",
      "system.manufacturer": d.recorded_manufacturer,
      "system.product": d.recorded_model,
      "system.serial": d.recorded_serial,
      "cpu.model": gpu ? "Intel(R) Xeon(R) Platinum 8480+" : "Intel(R) Xeon(R) Gold 6430",
      "memory.total_bytes": gpu ? 2199023255552 : 549755813888,
    };
    const bmc = {
      "bmc.power_state": "on",
      "bmc.power_watts": gpu ? 2710 + i * 45 : 486,
      "bmc.inlet_temp_c": 22.5 + i * 0.5,
      "bmc.health": "ok",
      // The BMC as it answered last: the swapped board's old one still had the old address.
      "bmc.ip": moved.some((m) => m.id === d.id) ? d.bmc_address : swapped.bmc_address,
    };
    let first = 0;
    let last;
    for (const h of [26, 20, 14, 8]) {
      const start = now - h * HOUR + (d.id % 7) * 1000;
      const a = Number(run.run(d.id, "ssh", null, start, start + 3400, "ok", "", "", 1, 3400).lastInsertRowid);
      const b = Number(run.run(d.id, "redfish", null, start + 4000, start + 6600, "ok", "", "", 0, 2600).lastInsertRowid);
      first ||= start;
      if (h === 26) {
        for (const [k, v] of Object.entries(ssh)) change.run(d.id, k, JSON.stringify(v), a, start + 3400);
        for (const k of ["bmc.health", "bmc.ip"]) change.run(d.id, k, JSON.stringify(bmc[k]), b, start + 6600);
      }
      last = { ssh: a, bmc: b, at: start };
    }
    for (const [k, v] of Object.entries(ssh)) fact.run(d.id, k, JSON.stringify(v), "ssh", last.ssh, last.at + 3400, first + 3400);
    for (const [k, v] of Object.entries(bmc)) fact.run(d.id, k, JSON.stringify(v), "bmc", last.bmc, last.at + 6600, first + 6600);
    const why = `${operator.username} changed how ${d.name} is reached or which credential it gets, and no admin has confirmed it yet; no credential is sent to it until one does`;
    run.run(d.id, "ssh", refused, pressed + i * 10, pressed + i * 10, "failed", "reach_unconfirmed", why, 0, 0);
    run.run(d.id, "redfish", refused, pressed + i * 10, pressed + i * 10, "failed", "reach_unconfirmed", why, 0, 0);
  }
  db.exec("COMMIT");
  db.close();
}

export async function run({ page, base, theme, locale, ko, shot }) {
  const L = (en, k) => (ko ? k : en);
  const dialog = page.getByRole("alertdialog");
  const device = at.devices[0];

  // The list of the devices that wait, and the confirmation of all of them from the bar.
  await page.goto(base + "/devices?unconfirmed=1");
  await page.locator("table tbody tr").first().waitFor();
  await shot("reach-list");
  await page.getByRole("checkbox", { name: L("Select all on this page", "이 페이지의 장비 모두 선택") }).check();
  await page.getByRole("button", { name: L("Confirm connection", "연결 확인"), exact: true }).click();
  await dialog.waitFor();
  await shot("reach-confirm");
  await dialog.getByRole("button", { name: L("Cancel", "취소") }).click();

  // A device's page as the admin sees it: the note with the button.
  await page.goto(base + `/devices/${device.id}`);
  await page.locator("main table").first().waitFor();
  await page.getByRole("button", { name: L("Confirm connection", "연결 확인"), exact: true }).waitFor();
  await shot("reach-device", true);

  // The operator changed the address once more after the admin looked: the server refuses the
  // confirmation and sends the device as it is now. Answered here, so that nothing is confirmed.
  const confirm = (url) => url.pathname === "/api/v1/devices/reach/confirm";
  const now = await (await page.request.get(base + `/api/v1/devices/${device.id}`)).json();
  const current = { ...now, version: now.version + 1, host_ip: "198.51.100.239" };
  await page.route(confirm, (r) =>
    r.fulfill({
      status: 409,
      contentType: "application/problem+json",
      json: { status: 409, title: "Conflict", code: "version_conflict", detail: "Someone else changed some of these devices in the meantime. Nothing was confirmed.", current: [{ entity: "device", id: device.id, current }] },
    }),
  );
  await page.getByRole("button", { name: L("Confirm connection", "연결 확인"), exact: true }).click();
  await dialog.getByRole("button", { name: L("Confirm connection", "연결 확인"), exact: true }).click();
  await dialog.getByRole("alert").waitFor();
  await shot("reach-conflict");
  await dialog.getByRole("button", { name: L("Cancel", "취소") }).click();
  await page.unroute(confirm);

  // The runs the server refused, on the device and in the job that asked for them.
  await page.goto(base + `/devices/${device.id}/history`);
  await page.locator("main table").first().waitFor();
  await shot("reach-history", true);
  await page.goto(base + `/jobs/${at.job}`);
  await page.locator("main table").first().waitFor();
  await shot("reach-job");

  // The same page as the operator sees it: the note, and no button.
  const ctx = await page.context().browser().newContext({
    viewport: page.viewportSize(),
    locale: locale === "ko" ? "ko-KR" : "en-US",
    colorScheme: theme,
    timezoneId: "Asia/Seoul",
    storageState: "/w/operator.json",
  });
  const op = await ctx.newPage();
  await op.goto(base + `/devices/${device.id}`);
  await op.locator("main table").first().waitFor();
  await op.getByText(L("changed the connection settings", "사용자가 연결 정보를 변경했습니다")).waitFor();
  if (await op.getByRole("button", { name: L("Confirm connection", "연결 확인"), exact: true }).count()) throw new Error("the operator is offered the confirmation");
  // The picture is of the operator's page, not of the admin's.
  await shot("reach-device-operator", true, op);
  await ctx.close();
}
