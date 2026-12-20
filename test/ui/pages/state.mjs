// How collection went, as the pages tell it: the note at the end of a collection that failed,
// partly failed or waited for an admin; the states of jobs; why a way of collecting failed and
// the link that puts it right; the front page and the drift page before anything was
// collected; and the buttons that take what collection saw into the record. Six compute nodes
// of the fourth rack: one whose board was swapped and host renamed, one on two networks, one
// with no credential that fits, one that refuses the sign-in, one left off the schedule, and
// one whose connection an admin has not confirmed. Addresses are in the documentation ranges. The
// server here does not collect, so a collection started on a page is answered in the browser
// with a job written below.
import { DatabaseSync } from "node:sqlite";

// The fields of a device that PUT takes, copied from what GET gives.
const inputFields = [
  "name", "kind", "status", "role_id", "rack_id", "position_u", "height_u", "face", "full_depth", "bays", "bay", "host_ip", "ssh_port",
  "access_path_id", "bmc_address", "bmc_protocol", "bmc_tls", "bmc_access_path_id", "snmp_enabled", "snmp_address", "recorded_hostname", "recorded_manufacturer",
  "recorded_model", "recorded_serial", "asset_tag", "description", "tags", "collect_enabled", "collect_interval_min",
];

const MIN = 60_000;
const HOUR = 60 * MIN;

// What seed made, for run.
const at = {};

export async function seed({ api }) {
  const all = (await api("GET", "/devices?limit=5000")).items;
  const by = (name) => {
    const d = all.find((x) => x.name === name);
    if (!d) throw new Error(`no device ${name}`);
    return d;
  };
  const swapped = by("cn044");
  const twoNets = by("cn046");
  const noCred = by("cn047");
  const refused = by("cn048");
  const held = by("cn049");
  const off = by("cn045");
  if (off.collect_enabled) throw new Error("cn045 was meant to be off the schedule");
  Object.assign(at, { swapped: swapped.id, twoNets: twoNets.id, noCred: noCred.id, refused: refused.id, off: off.id });

  // One SSH credential and no rule yet, so that a device without one is offered the new rule
  // aimed at it, the credential already chosen.
  const creds = (await api("GET", "/credentials")).items;
  if (!creds.some((c) => c.kind === "ssh_password" || c.kind === "ssh_key")) await api("POST", "/credentials", { name: "lab-ssh", kind: "ssh_password", username: "lab", secret: "made-up-password-4", sudo: "none" });

  const me = (await api("GET", "/auth/me")).user;
  const now = Date.now();
  const db = new DatabaseSync("/w/data/dcimsum.db");
  db.exec("PRAGMA busy_timeout = 10000");
  db.exec("BEGIN IMMEDIATE");
  const q = (sql) => db.prepare(sql);
  const jobQ = q("INSERT INTO jobs (kind, state, created_by, actor, created_at, started_at, finished_at, total, done, failed, params, summary) VALUES ('collect', 'done', ?, ?, ?, ?, ?, ?, ?, ?, ?, '{}')");
  const runQ = q("INSERT INTO runs (device_id, source, job_id, started_at, finished_at, outcome, error_class, error_detail, sudo_used, duration_ms) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)");
  const fact = q("INSERT INTO facts (device_id, key, value, source, run_id, observed_at, changed_at) VALUES (?, ?, ?, ?, ?, ?, ?)");
  const address = q("INSERT INTO observed_addresses (device_id, interface, address, mac, source) VALUES (?, ?, ?, ?, ?)");
  const job = (when, devices, failed) => Number(jobQ.run(me.id, me.username, when, when, when + 48_000, devices.length, devices.length, failed, JSON.stringify({ devices: devices.map((d) => d.id) })).lastInsertRowid);
  const run = (d, source, job, when, outcome, cls = "", detail = "") => Number(runQ.run(d.id, source, job, when, when + 2600, outcome, cls, detail, source === "ssh" ? 1 : 0, 2600).lastInsertRowid);

  // What each way said, in the server's words.
  const why = {
    ssh: (d) => `${d.name} has no SSH credential: give it one, or add a rule that matches it`,
    bmc: (d) => `${d.name} has no BMC credential: give it one, or add a rule that matches it`,
    auth: "ssh: handshake failed: ssh: unable to authenticate, attempted methods [none password], no supported methods remain",
    held: (d) => `riley changed how ${d.name} is reached or which credential it gets, and no admin has confirmed it yet; no credential is sent to it until one does`,
  };

  // The schedule, six hours ago, over the six: the ones that work are read.
  const t0 = now - 6 * HOUR;
  const sched = job(t0, [swapped, twoNets, noCred, refused, held], 3);
  const seen = (d, facts, addrs, when, j) => {
    const r = run(d, "ssh", j, when, "ok");
    run(d, "redfish", j, when + 3000, "ok");
    for (const [k, v] of Object.entries(facts)) fact.run(d.id, k, JSON.stringify(v), "ssh", r, when + 2600, when + 2600);
    for (const [i, a] of addrs.entries()) address.run(d.id, `eno${i + 1}`, a, "", "ssh");
  };
  // cn044: the board was swapped and the host renamed; it answers on an address of its own
  // where the record has the one NAT gives it.
  seen(swapped, { "os.hostname": "cn044-new", "system.manufacturer": swapped.recorded_manufacturer, "system.product": swapped.recorded_model, "system.serial": "7Q2K9X4" }, ["198.51.100.144"], t0, sched);
  // cn046: on two networks, and its model is read as the vendor writes it.
  seen(twoNets, { "os.hostname": "cn046", "system.manufacturer": twoNets.recorded_manufacturer, "system.product": "PowerEdge R760xa", "system.serial": twoNets.recorded_serial }, ["198.51.100.146", "203.0.113.46"], t0 + 5000, sched);
  run(noCred, "ssh", sched, t0 + 9000, "failed", "not_configured", why.ssh(noCred));
  run(noCred, "redfish", sched, t0 + 9100, "failed", "not_configured", why.bmc(noCred));
  // cn048: the sign-in is refused; its BMC answers.
  run(refused, "ssh", sched, t0 + 12000, "failed", "auth", why.auth);
  run(refused, "redfish", sched, t0 + 13000, "ok");
  // cn049: an operator changed its address, and an admin has not confirmed it yet.
  q("UPDATE devices SET reach_unconfirmed = 1, reach_changed_by = 'riley' WHERE id = ?").run(held.id);
  run(held, "ssh", sched, t0 + 15000, "failed", "reach_unconfirmed", why.held(held));
  run(held, "redfish", sched, t0 + 15000, "failed", "reach_unconfirmed", why.held(held));

  // Collections started by hand, each the job a page below is answered with.
  const t1 = now - 20 * MIN;
  // Every device failed, each for a reason of its own.
  at.allFailed = job(t1, [noCred, refused], 2);
  run(noCred, "ssh", at.allFailed, t1, "failed", "not_configured", why.ssh(noCred));
  run(noCred, "redfish", at.allFailed, t1 + 100, "failed", "not_configured", why.bmc(noCred));
  run(refused, "ssh", at.allFailed, t1 + 4000, "failed", "auth", why.auth);
  run(refused, "redfish", at.allFailed, t1 + 4100, "ok");
  // Two worked, one failed, one an admin has not confirmed.
  const t2 = now - 15 * MIN;
  at.mixed = job(t2, [swapped, twoNets, refused, held], 2);
  run(swapped, "ssh", at.mixed, t2, "ok");
  run(twoNets, "ssh", at.mixed, t2 + 3000, "ok");
  run(refused, "ssh", at.mixed, t2 + 6000, "failed", "auth", why.auth);
  run(held, "ssh", at.mixed, t2 + 6500, "failed", "reach_unconfirmed", why.held(held));
  // Only the device that waits.
  const t3 = now - 10 * MIN;
  at.heldOnly = job(t3, [held], 1);
  run(held, "ssh", at.heldOnly, t3, "failed", "reach_unconfirmed", why.held(held));
  // One device, both ways without a credential.
  const t4 = now - 5 * MIN;
  at.oneFailed = job(t4, [noCred], 1);
  run(noCred, "ssh", at.oneFailed, t4, "failed", "not_configured", why.ssh(noCred));
  run(noCred, "redfish", at.oneFailed, t4 + 100, "failed", "not_configured", why.bmc(noCred));
  // One device, the BMC read and the sign-in refused.
  at.onePartial = job(t4 + 1000, [refused], 1);
  run(refused, "ssh", at.onePartial, t4 + 1000, "failed", "auth", why.auth);
  run(refused, "redfish", at.onePartial, t4 + 1100, "ok");
  db.exec("COMMIT");
  db.close();

  // Through the API, so that the server works out the drift from what was written above.
  const put = async (d, changes) => {
    const cur = await api("GET", `/devices/${d.id}`);
    const body = Object.fromEntries(inputFields.map((k) => [k, cur[k]]));
    await api("PUT", `/devices/${d.id}`, { ...body, ...changes }, { "If-Match": `"${cur.version}"` });
  };
  await put(swapped, { recorded_hostname: "cn044" });
  await put(twoNets, { recorded_hostname: "cn046" });
}

export async function run({ page, base, width, ko, shot }) {
  const L = (en, k) => (ko ? k : en);
  const go = async (path, wait) => {
    await page.goto(base + path);
    await page.locator(wait ?? "main h1").first().waitFor();
  };
  const toast = page.locator("[role=status] .toast");

  // The front page and the drift page as an installation has them before its first collection:
  // the counts of trouble are those of a server that has read nothing yet.
  const overview = (url) => url.pathname === "/api/v1/overview";
  const drift = (url) => url.pathname === "/api/v1/drift";
  await page.route(overview, async (r) => {
    const real = await (await r.fetch()).json();
    await r.fulfill({ json: { ...real, collected: 0, failing: 0, drift: 0, keys_changed: 0, reach_unconfirmed: 0 } });
  });
  await page.route(drift, (r) => r.fulfill({ json: { items: [], total: 0, all: { items: 0, devices: 0, kinds: {} } } }));
  await go("/");
  await page.getByText(L("No device has been collected yet", "수집한 장비가 없어")).waitFor();
  await shot("overview-unseen");
  await go("/drift");
  await page.getByText(L("No device has been collected yet", "수집한 장비가 없어")).waitFor();
  await shot("drift-unseen");
  await page.unroute(overview);
  await page.unroute(drift);

  // The front page as it is: what failed is apart from what waits, and the devices left off
  // the schedule are a grey line at the foot. The whole page: README.md shows this one at 1280.
  await go("/");
  await page.getByText(L("Devices with scheduled collection off", "정기 수집이 꺼진 장비")).waitFor();
  await shot("overview-attention", true);

  // Drift with the buttons that take what was seen into the record, then two devices' lines
  // selected and the bar that takes them.
  await go("/drift", "main table");
  await shot("drift-take", true);
  const boxes = page.getByRole("checkbox", { name: L("Select the values of", " 장비의 항목 선택") });
  await boxes.first().check();
  await shot("drift-selected");
  await boxes.first().uncheck();
  // Taking one line: what the page sends is checked here and answered in the browser, so that
  // the drift stays for the next width; the server's side has its own test.
  const accept = (url) => url.pathname === "/api/v1/drift/accept";
  let sent = null;
  await page.route(accept, async (r) => {
    sent = r.request().postDataJSON();
    const d = await (await page.request.get(`${base}/api/v1/devices/${at.swapped}`)).json();
    await r.fulfill({ json: { items: [d] } });
  });
  // cn044's serial line, by the serial collection saw: its own button, or on a phone (no button
  // on a line there) its box on the line above and the bar.
  const take = L("Update the record", "수집값으로 갱신");
  const serialLine = page.locator("main tbody tr", { hasText: "7Q2K9X4" });
  if (width >= 640) {
    await serialLine.getByRole("button", { name: take }).click();
  } else {
    await serialLine.locator("xpath=preceding-sibling::tr[1]").getByRole("checkbox").check();
    await page.locator(".glass-strong").getByRole("button", { name: take }).click();
  }
  await toast.filter({ hasText: L("Updated 1 value with the collected one.", "1개 항목을 수집값으로 갱신했습니다.") }).waitFor();
  const item = sent?.items?.[0];
  if (sent?.items?.length !== 1 || item.device_id !== at.swapped || !(item.version > 0) || JSON.stringify(item.seen) !== '{"serial":"7Q2K9X4"}') {
    throw new Error("taking the serial sent " + JSON.stringify(sent));
  }
  await page.mouse.move(1, 1);
  await shot("drift-taken");
  await page.unroute(accept);

  // The other two parts of the drift page, over more devices than are read here: the answers are
  // made of the real devices, with values made up. Their own flow test has real ones.
  const { items: devs } = await (await page.request.get(`${base}/api/v1/devices?kind=server&limit=1000&sort=name`)).json();
  const place = (d) => ({ id: d.id, name: d.name, status: d.status, room_name: d.room_name ?? "", rack_name: d.rack_name ?? "", position_u: d.position_u ?? null });
  const dup = (kind, value, ...on) => ({ kind, value, devices: on.map(([i, ...from]) => ({ ...place(devs[i]), from })) });
  const duplicates = [dup("serial", "7Q2K9X4", [3, "record", "ssh"], [17, "bmc"]), dup("serial", "S401822X9", [8, "record"], [9, "record", "ssh", "bmc"], [21, "ssh"]), dup("hostname", "cn013", [0, "record", "ssh"], [30, "ssh"])];
  const odd = (i, role, model, key, value, usual, same, of) => ({ device: place(devs[i]), role, model, key, value, usual, same, of });
  const outliers = [
    odd(4, "Compute", "PowerEdge R760", "kernel.release", "5.15.0-105-generic", "6.8.0-51-generic", 31, 33),
    odd(4, "Compute", "PowerEdge R760", "memory.total_bytes", 506 * 1e9, 540 * 1e9, 32, 33),
    odd(11, "Compute", "PowerEdge R760", "bios.version", "1.4.2", "2.1.5", 32, 33),
    odd(15, "Compute", "PowerEdge R760", "os.name", "Ubuntu 22.04.4 LTS", "Ubuntu 24.04.1 LTS", 32, 33),
    odd(33, "GPU", "PowerEdge XE9680", "gpu.driver_version", "550.90.07", "560.35.03", 7, 8),
  ];
  for (const [part, items] of Object.entries({ duplicates, outliers })) await page.route((url) => url.pathname === `/api/v1/drift/${part}`, (r) => r.fulfill({ json: { items, total: items.length } }));
  await go("/drift/duplicates", "main table");
  await shot("drift-duplicates");
  await go("/drift/outliers", "main table");
  await shot("drift-outliers");

  // Jobs: failed, partly failed, waiting for an admin; and the page of the mixed one.
  await go("/jobs", "main table");
  await shot("jobs-states");
  await go(`/jobs/${at.mixed}`, "main table");
  await shot("job-mixed", true);
  await go(`/jobs/${at.allFailed}`, "main table");
  await shot("job-failed", true);

  // Why a device is not collected, in words, with the link to the rule it lacks; the same on a
  // tab of its own; the rule that link opens; and a device left off the schedule. The access
  // pictures left rules that give every device an SSH and a BMC credential, and the page says
  // when one applies since the collections that had none: cn047 is shown as the server answers
  // for a device no rule reaches, with no SSH or BMC credential.
  const noCredCreds = new RegExp(`/api/v1/devices/${at.noCred}/credentials$`);
  await page.route(noCredCreds, async (r) => {
    const real = await (await r.fetch()).json();
    await r.fulfill({ json: { ...real, items: real.items.filter((c) => c.purpose !== "ssh" && c.purpose !== "bmc") } });
  });
  await go(`/devices/${at.noCred}`, "main table");
  await page.getByText(L("No SSH credential applies", "이 장비에 적용할 SSH 자격증명이 없습니다")).first().waitFor();
  await shot("device-why", true);
  await go(`/devices/${at.noCred}/hardware`);
  await page.getByText(L("No SSH credential applies", "이 장비에 적용할 SSH 자격증명이 없습니다")).first().waitFor();
  await shot("device-why-tab");
  await go(`/access/rules?new=1&device=${at.noCred}&purpose=ssh`);
  await page.locator("aside input.mono").first().waitFor();
  await shot("rule-aimed");
  await page.keyboard.press("Escape");
  await page.unroute(noCredCreds);
  await go(`/devices/${at.off}`, "main table");
  await shot("device-schedule-off");

  // The note at the end of a collection started on a device's page: every way failed, and a
  // way failed beside one that worked. The start is answered with a job written in seed.
  const start = (url) => url.pathname === "/api/v1/collect";
  for (const [device, job, text, name] of [
    [at.noCred, at.oneFailed, L("Collection failed", "수집에 실패했습니다"), "toast-failed"],
    [at.refused, at.onePartial, L("but the OS part failed", "OS 수집에는 실패했습니다"), "toast-partial"],
  ]) {
    await page.route(start, (r) => r.fulfill({ status: 202, json: { job_id: job } }));
    await go(`/devices/${device}`, "main table");
    await page.getByRole("button", { name: L("Collect now", "지금 수집") }).first().click();
    await toast.filter({ hasText: text }).waitFor();
    await page.mouse.move(1, 1);
    await shot(name);
    await page.unroute(start);
  }
  // Four devices from the list, told on the list: one failed, one an admin has not confirmed.
  if (width >= 1000) {
    await page.route(start, (r) => r.fulfill({ status: 202, json: { job_id: at.mixed } }));
    await go("/devices?q=cn04", "main table tbody tr");
    const rows = page.locator("main table tbody tr input[type=checkbox]");
    for (let i = 0; i < 4; i++) await rows.nth(i).check();
    await page.getByRole("button", { name: L("Collect now", "지금 수집") }).first().click();
    await toast.filter({ hasText: L("waiting for an admin to confirm", "연결 확인 대기 중입니다") }).waitFor();
    await page.mouse.move(1, 1);
    await shot("toast-mixed");
    await page.unroute(start);
  }
}
