// The firmware versions of the models: the list with its strips, a version with the devices that have it, and the form
// of a baseline. The devices are their own, in no rack, so that the racks of the other pictures stay as they are.
import { DatabaseSync } from "node:sqlite";

const at = {};

// How the parts of a kind are spread over their versions, as [version, how many devices].
const spread = {
  bios: [["2.2.7", 1], ["2.8.2", 3], ["2.10.2", 14], ["2.14.1", 6]],
  bmc: [["7.00.60.00", 2], ["7.10.30.00", 22]],
  nic: [["28.36.1010", 5], ["28.39.1002", 19]],
  gpu: [["96.00.61.00.01", 4], ["96.00.89.00.01", 12]],
  raid: [["52.16.1-4405", 9], ["52.21.0-4606", 3], ["52.26.0-5179", 12]],
  disk: [["GDC5302Q", 1], ["GDC5502Q", 2], ["GDC5602Q", 7], ["GDC5702Q", 4], ["GDC5902Q", 3], ["GDC6102Q", 1], ["GDC7202Q", 5], ["GDC7302Q", 1]],
};
const model = {
  nic: ["NVIDIA", "ConnectX-7"],
  gpu: ["NVIDIA", "H100 80GB HBM3"],
  raid: ["", "PERC H755 Front"],
  disk: ["", "SAMSUNG MZ7L33T8HBLT-00A07"],
};

export async function seed({ api }) {
  const device = (name, more) => api("POST", "/devices", { name, kind: "server", status: "active", height_u: 2, face: "front", full_depth: true, ssh_port: 22, bmc_protocol: "none", bmc_tls: "pin", collect_enabled: false, tags: [], ...more });
  const servers = [];
  for (let i = 1; i <= 24; i++) servers.push(await device(`fw-node${String(i).padStart(2, "0")}`, { recorded_manufacturer: "Dell", recorded_model: "PowerEdge R760" }));
  const leaves = [];
  for (let i = 1; i <= 6; i++) leaves.push(await device(`fw-leaf${i}`, { kind: "switch", height_u: 1, recorded_manufacturer: "Cisco", recorded_model: "Nexus 93180YC-FX" }));
  const old = await device("fw-old1", {});
  at.server = servers[1].id;
  const db = new DatabaseSync("/w/data/dcimsum.db");
  db.exec("PRAGMA busy_timeout = 10000");
  db.exec("BEGIN IMMEDIATE");
  const add = db.prepare("INSERT INTO device_firmware (device_id, part, slot, source, manufacturer, model, version, mixed) VALUES (?, ?, ?, ?, ?, ?, ?, ?)");
  const slots = { nic: "mlx5_0", gpu: "0", raid: "/c0", disk: "sda" };
  for (const [part, versions] of Object.entries(spread)) {
    const [maker, name] = model[part] ?? ["Dell", "PowerEdge R760"];
    versions
      .flatMap(([v, n]) => Array.from({ length: n }, () => v))
      .forEach((v, i) => {
        add.run(servers[i].id, part, slots[part] ?? "", part === "bmc" ? "bmc" : "ssh", maker, name, v, part === "disk" && i === 1 ? 1 : 0);
        // One machine has disks of two versions.
        if (part === "disk" && i === 1) add.run(servers[i].id, part, "sdb", "ssh", maker, name, "GDC7202Q", 1);
      });
  }
  leaves.forEach((d, i) => add.run(d.id, "system", "", "snmp", "Cisco", "Nexus 93180YC-FX", i < 2 ? "9.3(8)" : "10.2(5)M", 0));
  add.run(old.id, "bios", "", "ssh", "", "", "1.3.6", 0);
  // What the machine itself said, for its own page.
  const run = Number(db.prepare("INSERT INTO runs (device_id, source, started_at, finished_at, outcome, error_class, error_detail, sudo_used, duration_ms) VALUES (?, 'ssh', ?, ?, 'ok', '', '', 1, 2600)").run(at.server, Date.now() - 60_000, Date.now() - 57_400).lastInsertRowid);
  const fact = db.prepare("INSERT INTO facts (device_id, key, value, source, run_id, observed_at, changed_at) VALUES (?, ?, ?, 'ssh', ?, ?, ?)");
  const disk = (name, revision, serial) => ({ name, vendor: "ATA", model: "SAMSUNG MZ7L33T8HBLT-00A07", serial, revision, size_bytes: 3840755982336, rotational: false, transport: "sata" });
  const facts = {
    "system.manufacturer": "Dell Inc.",
    "system.product": "PowerEdge R760",
    "bios.vendor": "Dell Inc.",
    "bios.version": "2.8.2",
    "storage.disks": [disk("sda", "GDC5502Q", "S6KENE0T100001"), disk("sdb", "GDC7202Q", "S6KENE0T100002")],
  };
  for (const [k, v] of Object.entries(facts)) fact.run(at.server, k, JSON.stringify(v), run, Date.now() - 57_400, Date.now() - 57_400);
  db.exec("COMMIT");
  db.close();
  const want = (part, manufacturer, name, firmware, more = {}) => api("POST", "/firmware/wants", { part, manufacturer, model: name, firmware, rule: "least", ...more });
  await want("bios", "Dell", "PowerEdge R760", "2.10.2", { note: "Memory errors are corrected from this version on.", url: "https://example.com/r760/bios" });
  await want("bmc", "Dell", "PowerEdge R760", "7.10.30.00");
  await want("disk", ...model.disk, "GDC7202Q");
  // One that nothing has yet.
  await want("system", "Cisco", "Nexus 93180YC-FX", "10.3(4a)M", { rule: "exact" });
}

export async function run({ page, base, width, ko, shot }) {
  const L = (en, k) => (ko ? k : en);
  const sheet = page.locator("aside[role=dialog]");
  const gone = () => sheet.waitFor({ state: "detached" });
  await page.goto(`${base}/models/firmware`);
  await page.locator("table tbody tr td").first().waitFor();
  await page.mouse.move(1, 1);
  await shot("firmware-list");

  // A version that is not the baseline, and the devices that have it.
  const row = page.locator("table tbody tr", { hasText: "SAMSUNG" });
  await row.getByRole("button", { name: /^GDC5602Q/ }).locator("visible=true").click();
  await sheet.getByRole("button", { name: L("Make GDC5602Q the baseline", "GDC5602Q 버전을 기준으로") }).waitFor();
  await sheet.locator("tbody td a").first().waitFor();
  await page.mouse.move(1, 1);
  await shot("firmware-version");
  await page.keyboard.press("Escape");
  await gone();

  // The baseline of a model, with a note and a link.
  await page.goto(`${base}/models/firmware?q=r760&kind=bios`);
  await page.locator("table tbody tr").getByRole("button", { name: L("Change the baseline of PowerEdge R760", "PowerEdge R760 기준 변경") }).locator("visible=true").click();
  await sheet.locator(".write-page").waitFor();
  await page.mouse.move(1, 1);
  await shot("firmware-baseline");
  await page.keyboard.press("Escape");
  await gone();

  // Marked at the parts of a device.
  await page.goto(`${base}/devices/${at.server}/hardware`);
  await page.getByRole("link", { name: L(/^baseline 2\.10\.2/, /^기준 2\.10\.2/) }).waitFor();
  await shot("firmware-device");
  if (width >= 744) return;
  // A filter that finds nothing.
  await page.goto(`${base}/models/firmware?q=nothing`);
  await page.getByText(L("No models match these filters.", "조건에 맞는 모델이 없습니다.")).waitFor();
  await shot("firmware-none");
}
