// What racks and devices weigh, wherever it is shown: the head and the list of a rack over its
// limit, the plates by weight, the dialog for devices without one, the sheets that put a device
// into such a rack, the list of racks, and the plan and its 3D view painted by it.
const at = {};

export async function seed({ api, ids }) {
  // A row of its own, so that the pictures of the other areas stay as they are.
  const rack = (name, i, max_weight_kg) => api("POST", "/racks", { room_id: ids.hall, name, row_label: "W", x_mm: 1200 + i * 600, y_mm: 6600, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active", max_weight_kg });
  const over = await rack("W01", 0, 600);
  const some = await rack("W02", 1, 900);
  await rack("W03", 2, 900);
  const near = await rack("W04", 3, 620);
  const device = (name, r, u, more) =>
    api("POST", "/devices", { name, kind: "server", status: "active", rack_id: r.id, position_u: u, height_u: 4, face: "front", full_depth: true, ssh_port: 22, bmc_protocol: "none", bmc_tls: "pin", collect_enabled: false, tags: [], recorded_manufacturer: "Example Storage", recorded_model: "EX-S60", weight_kg: 104.5, role_id: ids.roles.Storage, ...more });
  for (let i = 0; i < 6; i++) await device(`vault-${i + 1}`, over, 1 + i * 4);
  for (let i = 0; i < 5; i++) await device(`shelf-${i + 1}`, near, 1 + i * 4, { weight_kg: 118.25 });
  for (let i = 0; i < 8; i++) await device(`mix-${i + 1}`, some, 1 + i * 2, { height_u: 2, recorded_manufacturer: "Example Systems", recorded_model: i < 5 ? "EX-2200" : i < 7 ? "EX-2400" : "", weight_kg: i < 3 ? 28.6 : null, role_id: ids.roles.Compute });
  Object.assign(at, { over: over.id, some: some.id });
}

export async function run({ page, base, ids, width, ko, shot }) {
  const L = (en, k) => (ko ? k : en);
  const open = async (id, query = "") => {
    await page.goto(`${base}/racks/${id}${query}`);
    await page.locator("aside li").first().waitFor();
  };
  await open(at.over);
  await page.mouse.move(1, 1);
  await shot("weight-over");
  await page.getByRole("button", { name: L("Add device", "장비 추가"), exact: true }).first().click();
  const sheet = page.getByRole("dialog");
  await sheet.getByLabel(L("Weight", "무게")).fill("28.6");
  await sheet.getByText(L("W01 would hold", "W01 랙의 장비 무게가")).scrollIntoViewIfNeeded();
  await shot("weight-add");
  await sheet.getByRole("radio", { name: L("Several devices", "여러 대") }).click();
  const leave = page.getByRole("alertdialog").getByRole("button", { name: L("Leave", "나가기"), exact: true });
  await leave.waitFor({ timeout: 2000 }).then(() => leave.click()).catch(() => {});
  await sheet.getByLabel(L("Weight", "무게")).fill("30");
  await shot("weight-several");
  await open(at.some, "?view=weight");
  await shot("weight-some", true);
  await page.locator("[data-unweighed] button").click();
  await page.getByRole("alertdialog").waitFor();
  await shot("weight-enter");
  await page.goto(base + "/racks?sort=-weight");
  await page.locator("table tbody tr").first().waitFor();
  await shot("weight-racks");
  await page.goto(base + "/");
  await page.getByText(L("Racks over their weight limit", "최대 하중을 초과한 랙")).waitFor();
  await shot("weight-overview", true);
  await page.goto(`${base}/plan/${ids.hall}`);
  await page.locator(`[data-key="rack:${at.over}"]`).waitFor();
  if (width >= 1000) {
    const by = page.getByRole("button", { name: L("Color by", "색상 기준") });
    await by.click();
    await page.getByRole("option", { name: L("Weight", "무게"), exact: true }).click();
    await page.locator(`[data-key="rack:${at.over}"]`).hover();
    await page.locator("[data-hover-card]").waitFor();
    await shot("weight-plan");
    await page.mouse.move(5, 5);
    await page.getByRole("button", { name: "3D", exact: true }).click();
    // Its names come when the view stands still, and not all of them where it is small.
    await page.locator("[role=img][data-drawing] [data-key]").first().waitFor();
    await shot("weight-plan-3d");
    await page.getByRole("button", { name: "2D", exact: true }).click();
    await by.click();
    await page.getByRole("option", { name: L("Health", "진단"), exact: true }).click();
  }
}
