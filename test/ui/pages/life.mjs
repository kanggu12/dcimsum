// How long devices are looked after: the spare parts of a room, the dialog that takes some out, where
// they went at the part and at the device, and a search that finds one by its number; the devices whose warranty ends soon with the months they end in, a device's warranty, contract
// and model's support on its page, and the dialog that keeps a model's days. The devices are their
// own, in no rack, so that the racks of the other pictures stay as they are.
const at = {};

// after is the day n days after a day, both written 2027-03-31.
const after = (day, n) => {
  const d = new Date(`${day}T00:00:00Z`);
  d.setUTCDate(d.getUTCDate() + n);
  return d.toISOString().slice(0, 10);
};

export async function seed({ api, ids }) {
  const today = (await api("GET", "/warranties")).today;
  const device = (name, model, life) =>
    api("POST", "/devices", { name, kind: "storage", status: "active", height_u: 4, face: "front", full_depth: true, ssh_port: 22, bmc_protocol: "none", bmc_tls: "pin", collect_enabled: false, tags: [],
      recorded_manufacturer: "Example Storage", recorded_model: model, ...life });
  const parts = { support_contract: "Example Storage parts and labour", support_number: "ESS-22-0131" };
  const st = [];
  for (let i = 1; i <= 3; i++) st.push(await device(`st0${i}`, "EX-S60", { bought_on: "2022-01-31", warranty_ends: after(today, 41), ...parts }));
  await device("st04", "EX-S60", { bought_on: "2021-03-15", warranty_ends: after(today, -30), ...parts });
  await device("st05", "EX-S60", { bought_on: "2022-06-30", warranty_ends: after(today, 130), ...parts });
  await device("st06", "EX-S60", { bought_on: "2022-06-30", warranty_ends: after(today, 250), ...parts });
  await device("st07", "EX-S40", { bought_on: "2019-05-20", warranty_ends: after(today, -400) });
  await api("POST", "/device-models", { manufacturer: "Example Storage", model: "EX-S60", end_of_sale: after(today, -80), end_of_support: after(today, 1000) });
  await api("POST", "/device-models", { manufacturer: "Example Storage", model: "EX-S40", end_of_sale: "2023-12-31", end_of_support: after(today, -170) });
  const spare = (name, manufacturer, part_number, quantity, minimum, location) => api("POST", "/spares", { room_id: ids.hall, name, manufacturer, part_number, quantity, minimum, location, description: "" });
  const psu = await spare("Power supply 1600 W", "Example Systems", "EPS-1600T", 7, 2, "Cabinet 1, shelf 2");
  await api("POST", `/spares/${psu.id}/take`, { count: 1, device_id: st[0].id, note: "PSU 1 had no output" });
  await api("POST", `/spares/${psu.id}/take`, { count: 3, device_id: null, note: "Sent to the second hall for its two new racks" });
  await api("POST", `/spares/${psu.id}/put`, { count: 1, device_id: st[0].id, note: "The old one works after all" });
  await spare("Memory 64 GB DDR5", "Example Systems", "EM-64D5R", 12, 8, "Cabinet 1, shelf 1");
  at.low = (await spare("NVMe drive 3.84 TB", "Example Storage", "EN-3T84U2", 1, 4, "Cabinet 2")).id;
  await spare("QSFP28 100G SR4", "Example Optics", "EO-100SR4", 10, 6, "Cabinet 2, box 3");
  await spare("Fan module", "Example Systems", "EF-80", 2, 0, "");
  // The month st01-st03's warranties end in: a column of the chart leads to it.
  Object.assign(at, { st01: st[0].id, month: after(today, 41).slice(0, 7) });
}

export async function run({ page, base, width, ko, shot }) {
  const L = (en, k) => (ko ? k : en);
  await page.goto(`${base}/spares`);
  await page.locator("table tbody tr td").first().waitFor();
  await page.mouse.move(1, 1);
  await shot("life-spares");
  const row = page.locator("table tbody tr", { hasText: "NVMe drive 3.84 TB" });
  await row.getByRole("button", { name: L("Put back", "넣기") }).click();
  await page.getByRole("alertdialog").waitFor();
  await shot("life-put");
  await page.keyboard.press("Escape");
  // Where the parts went, at the foot of the part's sheet and in the device's history.
  await page.locator("table tbody tr", { hasText: "Power supply 1600 W" }).click();
  await page.locator("aside[role=dialog]").getByText(L("Taken out and put back", "입출고 이력")).scrollIntoViewIfNeeded();
  await shot("life-moves");
  await page.keyboard.press("Escape");
  await page.locator("aside[role=dialog]").waitFor({ state: "detached" });
  await page.keyboard.press("/");
  await page.keyboard.type("ep");
  await page.locator("[data-found=spare]").first().waitFor();
  await shot("life-search");
  await page.keyboard.press("Escape");
  await page.goto(`${base}/devices/${at.st01}/history`);
  await page.locator("main section", { hasText: "Power supply 1600 W" }).first().waitFor();
  await page.mouse.move(1, 1);
  await shot("life-history", true);

  await page.goto(`${base}/devices?warranty_within=90&sort=warranty`);
  await page.locator("table tbody tr td").first().waitFor();
  await page.getByRole("list", { name: L("Warranties ending by month", "월별 보증 만료") }).waitFor();
  await page.mouse.move(1, 1);
  await shot("life-warranties");

  // A month of the chart, as its column leads to it, the filter naming the month. Then the first
  // column with devices has the ring of the keys and the next the pointer, both on the same chart.
  await page.goto(`${base}/devices?warranty_month=${at.month}&sort=warranty`);
  await page.locator("table tbody tr td").first().waitFor();
  const chart = page.getByRole("list", { name: L("Warranties ending by month", "월별 보증 만료") });
  await chart.waitFor();
  await page.mouse.move(1, 1);
  await shot("life-month");
  // Tab and back, so that the ring is the keys' one.
  await chart.getByRole("link").first().focus();
  await page.keyboard.press("Tab");
  await page.keyboard.press("Shift+Tab");
  await chart.getByRole("link").nth(1).hover();
  await shot("life-month-keys");
  await page.mouse.move(1, 1);

  await page.goto(`${base}/devices/${at.st01}`);
  await page.locator("#life").waitFor();
  await page.locator("#life").scrollIntoViewIfNeeded();
  await shot("life-device", width < 1000);
  await page.locator("#life").getByRole("button", { name: ko ? /판매와 지원 종료일 편집$/ : /^Edit when .+ is sold and supported$/ }).click();
  await page.getByRole("alertdialog").waitFor();
  await shot("life-model");
  await page.keyboard.press("Escape");
}
