// The racks of a row beside each other on the rack's page: the row as it opens, one carried to
// the rack beside it with what is in the way, the same from behind, a search that goes to the rack
// it finds, and a row of racks of different heights with one over its weight limit.
const at = {};

export async function seed({ api, ids }) {
  // A row of its own, so that the pictures of the other areas stay as they are.
  const rack = (name, i, more) => api("POST", "/racks", { room_id: ids.hall, name, row_label: "X", x_mm: 5400 + i * 600, y_mm: 6600, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active", ...more });
  const first = await rack("X01", 0, { max_weight_kg: 400 });
  const low = await rack("X02", 1, { height_u: 24 });
  const third = await rack("X03", 2);
  const device = (name, r, u, more) =>
    api("POST", "/devices", { name, kind: "server", status: "active", rack_id: r.id, position_u: u, height_u: 2, face: "front", full_depth: true, ssh_port: 22, bmc_protocol: "none", bmc_tls: "pin", collect_enabled: false, tags: [], recorded_manufacturer: "Example Systems", recorded_model: "EX-2200", weight_kg: 28.6, role_id: ids.roles.Compute, ...more });
  for (let i = 0; i < 12; i++) await device(`row-cn${String(i + 1).padStart(2, "0")}`, first, 1 + i * 2);
  for (let i = 0; i < 4; i++) await device(`row-st${i + 1}`, low, 1 + i * 4, { height_u: 4, weight_kg: 104.5, recorded_model: "EX-S60", role_id: ids.roles.Storage });
  for (let i = 0; i < 4; i++) await device(`row-node${i + 1}`, third, 10, { bays: 4, bay: i + 1, weight_kg: 12 });
  await device("row-tor", third, 42, { kind: "switch", height_u: 1, face: "rear", full_depth: false, weight_kg: null });
  Object.assign(at, { first: first.id, low: low.id, third: third.id });
}

export async function run({ page, base, ids, width, ko, shot }) {
  const L = (en, k) => (ko ? k : en);
  const open = async (id, query) => {
    await page.goto(`${base}/racks/${id}${query}`);
    await page.locator(`[data-rack="${id}"] [data-plate]`).first().waitFor();
  };
  await open(at.first, "?row=front");
  await shot("row");
  // Carried to the rack beside it, over a device there.
  const plate = page.locator(`[data-rack="${at.first}"] [role=button]`, { hasText: "row-cn12" }).first();
  const from = await plate.boundingBox();
  const to = await page.locator(`[data-rack="${at.low}"]`).boundingBox();
  if (width >= 700) {
    await page.mouse.move(from.x + 60, from.y + 8);
    await page.mouse.down();
    await page.mouse.move(to.x + 80, from.y + 40, { steps: 4 });
    await page.mouse.move(to.x + 80, from.y + 190, { steps: 4 });
    await shot("row-carry");
    await page.mouse.up();
    await page.getByRole("alert").first().waitFor();
    await shot("row-refused");
    await page.getByRole("button", { name: L("Close", "닫기") }).first().click();
  }
  await open(at.third, "?row=rear&view=weight");
  await shot("row-rear");
  await open(ids.racks[3], "?row=front&view=issues");
  await shot("row-long");
  await page.getByLabel(L("Find in this row", "이 열에서 검색")).fill("cn08");
  await page.waitForTimeout(400);
  await shot("row-find");
}
