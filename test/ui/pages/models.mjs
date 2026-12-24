// The models devices are of: the list, a model's sheet with what the library has beside what is entered, its
// ports, what is known put into the devices, and the device form that takes a model after a few letters.
// The devices are their own, in no rack, so that the racks of the other pictures stay as they are.
import { DatabaseSync } from "node:sqlite";

const at = {};

export async function seed({ api }) {
  const device = (name, more) => api("POST", "/devices", { name, kind: "server", status: "active", height_u: 1, face: "front", full_depth: true, ssh_port: 22, bmc_protocol: "none", bmc_tls: "pin", collect_enabled: false, tags: [], ...more });
  const of = (recorded_manufacturer, recorded_model) => ({ recorded_manufacturer, recorded_model });
  for (let i = 1; i <= 9; i++) await device(`m-app${i}`, { ...of("Dell", "PowerEdge R760"), height_u: i < 8 ? 2 : 1, ...(i < 4 ? { weight_kg: 25.1 } : i === 4 ? { weight_kg: 31.4 } : {}) });
  for (let i = 1; i <= 4; i++) await device(`m-db${i}`, { ...of("HPE", "ProLiant DL380 Gen11"), height_u: 2 });
  for (let i = 1; i <= 2; i++) await device(`m-leaf${i}`, { ...of("Cisco", "Nexus 93180YC-FX"), kind: "switch", weight_kg: 7.9, power_inlets: 2 });
  await device("m-pdu1", { ...of("APC", "AP8941"), kind: "pdu", height_u: 0, pdu_outlets: 24 });
  await device("m-old1", of("Dell", "R640"));
  await api("POST", "/device-models", { manufacturer: "HPE", model: "ProLiant DL380 Gen11", weight_kg: 24.7, max_watts: 1000, end_of_sale: "2027-06-30", end_of_support: "2032-06-30" });
  await api("POST", "/device-models", { manufacturer: "Example Networks", model: "EN-32Q", kind: "switch", height_u: 1, weight_kg: 11.2, max_watts: 780, power_inlets: 2, end_of_support: "2025-12-31",
    ports: [{ group: "network", names: "Ethernet1/[1-32]", type: "100gbase-x-qsfp28" }, { group: "network", names: "mgmt0", type: "1000base-t" }, { group: "console", names: "Console", type: "rj-45" }] });
  const found = async (name) => (await api("GET", `/devices?q=${name}&limit=1`)).items[0].id;
  at.leaf = await found("m-leaf1");
  await api("POST", "/cables", { kind: "dac", status: "connected", a: { device_id: await found("m-app1"), port: "Gig-E 1" }, b: { device_id: at.leaf, port: "Ethernet1/3" } });
  // The most that some of them drew in the last days, as the hours of their readings leave it.
  const db = new DatabaseSync("/w/data/dcimsum.db");
  db.exec("PRAGMA busy_timeout = 10000");
  const peak = db.prepare("INSERT INTO device_peaks (device_id, watts, hour) VALUES (?, ?, ?)");
  for (const [name, watts] of [["m-app1", 486], ["m-app2", 523.4], ["m-db1", 642], ["m-db2", 588], ["m-leaf1", 331]]) peak.run(await found(name), watts, Math.floor(Date.now() / 3_600_000) - 5);
  db.close();
}

export async function run({ page, base, width, ko, shot }) {
  const L = (en, k) => (ko ? k : en);
  const sheet = page.locator("aside[role=dialog]");
  const gone = () => sheet.waitFor({ state: "detached" });
  await page.goto(`${base}/models`);
  await page.locator("table tbody tr td").first().waitFor();
  await page.mouse.move(1, 1);
  await shot("models-list");

  // One the library has, with what it has beside the empty fields.
  await page.locator("table tbody tr", { hasText: "PowerEdge R760" }).first().click();
  await sheet.getByText(L("Library: 2U", "라이브러리: 2U")).waitFor();
  await shot("models-sheet");
  await sheet.getByRole("button", { name: L("Enter other ports", "포트 직접 입력") }).scrollIntoViewIfNeeded();
  await shot("models-sheet-ports");
  await page.keyboard.press("Escape");
  await gone();

  // One with ports of its own.
  await page.locator("table tbody tr", { hasText: "EN-32Q" }).first().click();
  await sheet.getByRole("button", { name: L("Add ports", "포트 추가") }).scrollIntoViewIfNeeded();
  await page.mouse.move(2, 2);
  await shot("models-own-ports");
  await page.keyboard.press("Escape");
  await gone();

  // One whose name the library does not have, with what it may be.
  await page.locator("table tbody tr", { hasText: "R640" }).first().click();
  await sheet.getByText(L("It may be one of these:", "다음 모델일 수 있습니다.")).scrollIntoViewIfNeeded();
  await shot("models-likely");
  await page.keyboard.press("Escape");
  await gone();

  // Its devices lack a weight, and one has another: who would change is listed before anything does.
  await page.goto(`${base}/models?q=R760&fill=${encodeURIComponent("Dell\nPowerEdge R760")}`);
  await sheet.locator("table tbody tr a").first().waitFor();
  await sheet.getByRole("checkbox").nth(1).check();
  await sheet.getByRole("checkbox").nth(2).check();
  await sheet.getByText(L("Height", "높이"), { exact: true }).first().waitFor();
  await page.mouse.move(1, 1);
  await shot("models-fill");
  await page.keyboard.press("Escape");
  await gone();

  await page.getByRole("button", { name: L("Export", "내보내기") }).click();
  await sheet.waitFor();
  await shot("models-file");
  await page.keyboard.press("Escape");
  await gone();

  // The ports of a switch that nothing is read from are those of its model, each the way to its cable.
  await page.goto(`${base}/devices/${at.leaf}/network`);
  const port = page.locator('tr[data-port="Ethernet1/2"]');
  await port.waitFor();
  await port.hover();
  await shot("models-ports");

  // A new device: a few letters of its model, and what that brings.
  await page.goto(`${base}/devices?add=1`);
  const model = sheet.getByLabel(L("Model", "모델"), { exact: true });
  await model.waitFor();
  await sheet.getByLabel(L("Name", "별명"), { exact: true }).fill("m-app10");
  await model.fill("dl3");
  await page.getByRole("option").filter({ hasText: L("Library", "라이브러리") }).first().waitFor();
  await shot("models-pick");
  await model.fill("r660xs");
  await page.getByRole("option", { name: /R660xs/ }).first().click();
  await sheet.getByText(L("Filled in from the library", "라이브러리에서 채움")).waitFor();
  await shot("models-picked");
  if (width < 1000) return;
  await page.keyboard.press("Escape");
}
