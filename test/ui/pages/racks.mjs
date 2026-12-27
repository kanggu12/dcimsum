// The list of racks, and a rack's page in use: what its plates say in each view, finding, a
// device beside it, what is picked, a move that is refused, each sheet and dialog, and the
// outlets of a PDU.
import { DatabaseSync } from "node:sqlite";

const at = {};

export async function seed({ api, ids }) {
  // A rack with a chassis of four nodes, two servers, a switch, and a PDU that feeds them.
  const rack = await api("POST", "/racks", { room_id: ids.hall, name: "Z01", x_mm: 600, y_mm: 9000, width_mm: 600, depth_mm: 1200, height_u: 24, status: "active", power_budget_w: 6000 });
  at.rack = rack.id;
  const device = (name, more) =>
    api("POST", "/devices", { name, kind: "server", status: "active", rack_id: rack.id, height_u: 1, face: "front", full_depth: true, ssh_port: 22, bmc_protocol: "none", bmc_tls: "pin", collect_enabled: false, tags: [], recorded_model: "EX-2200", ...more });
  const role = ids.roles.Compute;
  const all = [];
  for (let i = 1; i <= 4; i++) all.push(await device(`node-0${i}`, { position_u: 1, height_u: 2, bays: 4, bay: i, role_id: role, recorded_model: "EX-2200N4" }));
  all.push(await device("web-01", { position_u: 5, height_u: 2 }));
  all.push(await device("web-02", { position_u: 8, status: "failed" }));
  all.push(await device("leaf-z01", { position_u: 24, kind: "switch", full_depth: false, recorded_model: "EN-4800" }));
  const pdu = await device("pdu-z01", { kind: "pdu", position_u: null, height_u: 0, recorded_model: "EP-0U-24", pdu_volts: 230, pdu_amps: 16, pdu_phases: 1, pdu_outlets: 24 });
  at.pdu = pdu.id;
  for (const [i, d] of all.slice(0, 5).entries()) await api("POST", "/cables", { kind: "power", status: "connected", a: { device_id: d.id, port: "PSU1" }, b: { device_id: pdu.id, port: String(i + 1) } });
  // One that waits to be mounted.
  await device("spare-z01", { rack_id: null, position_u: null, height_u: 2 });
  // What their BMCs said last.
  const db = new DatabaseSync("/w/data/dcimsum.db");
  db.exec("PRAGMA busy_timeout = 10000");
  const fact = db.prepare("INSERT INTO facts (device_id, key, value, source, run_id, observed_at, changed_at) VALUES (?, ?, ?, 'redfish', 1, ?, ?)");
  const now = Date.now();
  [[310, 23], [520, 25], [480, 29], [610, 34], [840, 24], [null, 26]].forEach(([watts, inlet], i) => {
    fact.run(all[i].id, "bmc.power_state", JSON.stringify(watts ? "on" : "off"), now, now);
    if (watts) fact.run(all[i].id, "bmc.power_watts", String(watts), now, now);
    fact.run(all[i].id, "bmc.inlet_temp_c", String(inlet), now, now);
  });
  db.close();
}

export async function run({ page, base, width, ko, shot }) {
  const L = (en, k) => (ko ? k : en);
  const open = async (query = "") => {
    await page.goto(`${base}/racks/${at.rack}${query}`);
    await page.locator('[role=button]:is([title="web-01"], [data-tip="web-01"])').first().waitFor();
  };
  const close = async () => {
    await page.keyboard.press("Escape");
    await page.waitForTimeout(300);
    // A form with something typed in it asks first.
    const leave = page.getByRole("alertdialog").getByRole("button", { name: L("Leave", "나가기"), exact: true });
    if (await leave.isVisible()) await leave.click();
    await page.waitForTimeout(200);
  };
  await page.goto(base + "/racks");
  await page.locator("table tbody tr").first().waitFor();
  await shot("racks");
  await page.getByLabel(L("Find a rack by name, room or tag", "랙 이름, 서버룸, 태그 검색")).fill("no such rack");
  await page.getByText(L("No racks match.", "조건에 맞는 랙이 없습니다.")).waitFor();
  await shot("racks-none");
  for (const view of ["power", "temp", "role", "drift"]) {
    await open(`?view=${view}`);
    await shot(`rack-view-${view}`, true);
  }
  await open();
  await page.getByLabel(L("Find in this rack", "이 랙에서 검색")).fill("node");
  await shot("rack-find");
  await page.getByLabel(L("Find in this rack", "이 랙에서 검색")).fill("");
  await page.locator('[role=button]:is([title="web-01"], [data-tip="web-01"])').first().click();
  await page.getByRole("dialog").waitFor();
  await shot("rack-peek");
  await close();

  // Held over the chassis, then put down there: what is in the way is red, and the refusal at
  // the foot of the window offers to do it anyway.
  await page.locator('[role=button]:is([title="web-01"], [data-tip="web-01"])').first().focus();
  for (let i = 0; i < 4; i++) await page.keyboard.press("ArrowDown");
  await shot("rack-held");
  await page.keyboard.press("Enter");
  await page.locator("main [role=alert]").waitFor();
  await shot("rack-refused");
  await page.locator("main [role=alert]").getByRole("button", { name: L("Close", "닫기") }).click();

  await page.locator("aside").getByLabel(L("Select node-01", "node-01 선택")).check();
  // In a low window the list beside the drawing begins with as many as the window has room for.
  const all = page.locator("aside").getByRole("button", { name: L(/^Show all/, /모두 보기$/) });
  if (await all.isVisible()) await all.click();
  await page.locator("aside").getByLabel(L("Select node-02", "node-02 선택")).check();
  await shot("rack-picked");
  await page.getByRole("button", { name: L("Change", "정보 변경"), exact: true }).click();
  await page.getByRole("alertdialog").waitFor();
  await shot("rack-tags");
  await close();
  await page.getByRole("button", { name: L("Move", "이동"), exact: true }).click();
  await page.getByRole("dialog").waitFor();
  await shot("rack-send");
  await close();
  await page.getByRole("button", { name: L("Clear", "지우기") }).click();

  await page.locator("main").getByRole("button", { name: L("Add device", "장비 추가") }).first().click();
  await page.getByRole("dialog").waitFor();
  await page.getByRole("radio", { name: L("Device not in a rack", "미배치 장비") }).click();
  await page.getByRole("dialog").getByLabel("spare-z01").check();
  await shot("rack-mount");
  // What is picked would be lost with the change of way, which is asked about.
  await page.getByRole("dialog").getByLabel("spare-z01").uncheck();
  await page.getByRole("radio", { name: L("Several devices", "여러 대") }).click();
  await page.getByRole("dialog").getByLabel(L("Start name", "첫 장비 별명")).fill("cn-07");
  await shot("rack-many");
  await close();

  const choose = async (en, k) => {
    await page.getByRole("button", { name: L("More", "더 보기"), exact: true }).click();
    if (en) await page.getByRole("menuitem", { name: L(en, k) }).click();
  };
  await choose();
  await shot("rack-more");
  await close();
  await choose("Copy this rack", "랙 복사");
  await page.getByRole("alertdialog").getByRole("switch").click();
  await shot("rack-copy");
  await close();
  await choose("QR code for this page", "이 화면의 QR 코드");
  await shot("rack-qr");
  await close();

  await page.goto(`${base}/devices/${at.pdu}`);
  await page.getByRole("heading", { name: L("Outlets", "아울렛") }).waitFor();
  await shot("pdu", true);
}
