// Patch panels and labels: a server's port whose cable runs through two panels to a switch, the way
// of it in its sheet, the pairs of a panel, and the page of labels with cables and a rack chosen, a template of them and
// the form of a label printer.
// The panels are in no rack, so that the racks of the other pictures stay as they are; the server
// and the switch at the ends are of the first two racks, at ports the other pictures do not use.
const at = {};

export async function seed({ api, ids }) {
  const panel = (name) =>
    api("POST", "/devices", { name, kind: "patch_panel", status: "active", height_u: 1, face: "front", full_depth: false, ssh_port: 22, bmc_protocol: "none", bmc_tls: "pin", collect_enabled: false, tags: [], panel_ports: 24 });
  const a = await panel("pp-hall-a");
  const b = await panel("pp-hall-b");
  const first = async (rack, kind) => (await api("GET", `/devices?rack=${rack}&kind=${kind}&limit=4`)).items;
  const servers = await first(ids.racks[0], "server");
  const [tor] = await first(ids.racks[1] ?? ids.racks[0], "switch");
  const cable = (x, xp, y, yp, label, length_m) => api("POST", "/cables", { kind: "fiber", status: "connected", length_m, label, color: "", description: "", a: { device_id: x.id, port: xp }, b: { device_id: y.id, port: yp } });
  const one = await cable(servers[0], "ens2f1", a, "F1", "P-0001", 3);
  const trunk = await cable(a, "R1", b, "R1", "T-AB-01", 24);
  const last = await cable(b, "F1", tor, "Ethernet54", "P-0002", 2);
  // More pairs of the first panel in use, one of them going nowhere yet.
  for (let i = 1; i < 4; i++) await cable(servers[i], "ens2f1", a, `F${i + 1}`, `P-000${i + 2}`, 3);
  await cable(a, "R2", b, "R2", "T-AB-02", 24);
  Object.assign(at, { server: servers[0].id, panel: a.id, cables: [one.id, trunk.id, last.id], rack: ids.racks[0] });
}

export async function run({ page, base, width, ko, shot }) {
  const L = (en, k) => (ko ? k : en);
  await page.goto(`${base}/devices/${at.server}/network`);
  const row = page.locator("table tbody tr", { hasText: "ens2f1" }).first();
  await row.waitFor();
  await row.scrollIntoViewIfNeeded();
  await page.mouse.move(1, 1);
  await shot("patch-port", width < 1000);
  await row.getByRole("button", { name: L("Trace the cable", "경로 따라가기") }).click();
  await page.getByRole("dialog").locator("[data-stop]").nth(3).waitFor();
  await shot("patch-trace");
  await page.keyboard.press("Escape");

  await page.goto(`${base}/devices/${at.panel}`);
  await page.locator("tr[data-pair]").first().waitFor();
  await page.mouse.move(1, 1);
  await shot("patch-panel", true);

  await page.goto(`${base}/devices/${at.panel}/network`);
  await page.locator("tr[data-pair]").first().waitFor();
  await page.mouse.move(1, 1);
  await shot("patch-pairs");

  await page.goto(`${base}/labels?tab=cable&cable=${at.cables.join(",")}&rack=${at.rack}`);
  await page.locator("[data-label] img").nth(6).waitFor();
  await page.locator("table tbody tr td").first().waitFor();
  // The pictures of the labels are drawn before the shot.
  await page.waitForFunction(() => [...document.querySelectorAll("[data-label] img")].every((i) => i.complete));
  await page.mouse.move(1, 1);
  await shot("patch-labels", true);

  // A template with something of everything in it.
  await page.goto(`${base}/labels?tab=device&device=${at.server}`);
  await page.locator("[data-label] img").first().waitFor();
  const card = page.locator('.label-card[data-template="device-full"]');
  // In a narrow window it is not in the first row, which is all that there is of them at first.
  const all = page.getByRole("button", { name: L(/^Show all/, /모두 보기$/) });
  if (!(await card.isVisible()) && (await all.isVisible())) await all.click();
  await card.getByRole("button").last().click();
  await page.getByRole("menuitem").first().click();
  const sheet = page.getByRole("dialog").last();
  await sheet.locator(".label-drawn img").waitFor();
  await page.mouse.move(1, 1);
  await shot("patch-labels-design");
  await sheet.getByRole("combobox", { name: L("Line 2", "2번째 줄"), exact: true }).fill("{model} {");
  await page.getByRole("option").first().waitFor();
  await shot("patch-labels-fields");
  await page.goto(`${base}/labels?tab=device&device=${at.server}`);
  await page.getByLabel(L("Print to", "출력"), { exact: true }).click();
  await page.getByRole("option", { name: L("Add a label printer", "라벨 프린터 추가") }).click();
  await sheet.getByLabel(L("Printer name", "프린터 이름")).waitFor();
  await page.mouse.move(1, 1);
  await shot("patch-labels-printer");
}
