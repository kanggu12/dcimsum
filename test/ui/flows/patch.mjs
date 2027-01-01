// Patch panels and labels, as a person uses them: the paired ports of a panel kept in its form, a
// cable followed from a server's port through two panels to the switch at the far end, from the
// network tab, the list of cables and the map, a way broken in the middle, the pairs of a panel,
// and labels of cables and a rack chosen from their lists and sent to the printer.
import { device, place, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { room, rack } = await place(api);
  const srv = await api.post("/devices", device("srv01", { rack_id: rack.id, position_u: 1, height_u: 2 }));
  const sw = await api.post("/devices", device("sw01", { kind: "switch", rack_id: rack.id, position_u: 40, height_u: 1 }));
  const panel = (name, u) => api.post("/devices", device(name, { kind: "patch_panel", rack_id: rack.id, position_u: u, height_u: 1, collect_enabled: false, panel_ports: 12 }));
  const ppA = await panel("pp-a", 20);
  const ppB = await panel("pp-b", 21);
  const cable = (a, ap, b, bp, label) => api.post("/cables", { kind: "fiber", status: "connected", length_m: 2, label, a: { device_id: a.id, port: ap }, b: { device_id: b.id, port: bp } });
  const first = await cable(srv, "eth0", ppA, "front 1", "P-001");
  const trunk = await cable(ppA, "R1", ppB, "R1", "T-AB-01");
  const last = await cable(ppB, "F1", sw, "Ethernet1", "P-002");
  await user(api, "vera", "viewer");

  await t.step("a panel's paired ports in its form", async () => {
    t.check("patch: a port written as front 1 is kept as F1", first.b.port === "F1", first.b.port);
    const { page } = await t.open("admin", `/devices/${ppA.id}`);
    await page.locator("main").getByRole("button", { name: "Edit", exact: true }).first().click();
    const sheet = page.getByRole("dialog");
    const field = sheet.getByLabel("Paired ports");
    await t.check("patch: the form of a patch panel has its paired ports", await waitFor(async () => (await field.inputValue()) === "12"));
    // Fewer pairs than the cables need are refused, with the field said.
    await field.fill("0");
    await sheet.getByRole("button", { name: "Save", exact: true }).click();
    await t.check("patch: a number out of range is said at the field", await waitFor(() => sheet.getByText("1 to 512, and enough for the ports its cables are in.").isVisible()));
    await field.fill("24");
    await sheet.getByRole("button", { name: "Save", exact: true }).click();
    await t.check("patch: the form keeps the pairs", await waitFor(async () => (await api.get(`/devices/${ppA.id}`)).panel_ports === 24));
  });

  await t.step("the way from the server's port", async () => {
    const { page } = await t.open("admin", `/devices/${srv.id}/network`);
    const row = page.locator("table tbody tr", { hasText: "eth0" }).first();
    await t.check("patch: the port says where the way comes out beyond the panels", await waitFor(async () => (await row.innerText()).includes("beyond the panels") && (await row.innerText()).includes("sw01")), await row.innerText().catch(() => ""));
    await row.getByRole("button", { name: "Trace the cable" }).click();
    const sheet = page.getByRole("dialog", { name: "Cable path" });
    const stops = sheet.locator("[data-stop]");
    const want = ["srv01 eth0", "pp-a F1", "pp-b R1", "sw01 Ethernet1"];
    await t.check("patch: the sheet has the ports of the way in order", await waitFor(async () => JSON.stringify(await stops.evaluateAll((l) => l.map((e) => e.dataset.stop))) === JSON.stringify(want)), JSON.stringify(await stops.evaluateAll((l) => l.map((e) => e.dataset.stop))));
    await t.check("patch: a panel shows both ports of its pair", await sheet.getByText("F1 / R1").isVisible());
    await t.check("patch: and how many cables and metres", await sheet.getByText("3 cables, 6 m in all").isVisible());
    // Its labels are a step away.
    await sheet.getByRole("link", { name: "Labels of these cables" }).click();
    await t.check("patch: the labels of its cables are chosen", await waitFor(() => page.url().includes(`cable=${first.id},${trunk.id},${last.id}`)), page.url());
    await t.check("patch: two labels a cable", await waitFor(async () => (await page.locator("[data-label]").count()) === 6));
  });

  await t.step("a way broken in the middle", async () => {
    await api.del(`/cables/${trunk.id}`, trunk.version);
    const { page } = await t.open("vera", `/cables?q=P-001`);
    const row = page.locator("table tbody tr", { hasText: "srv01" });
    await row.getByRole("button", { name: "Trace the cable" }).click();
    const sheet = page.getByRole("dialog", { name: "Cable path" });
    await t.check("patch: the way stops at the panel, and says why", await waitFor(() => sheet.getByText("No cable is plugged into R1, the other port of the pair.").isVisible()));
    await t.check("patch: with the one cable left", await sheet.getByText("1 cable, 2 m in all").isVisible());
    await page.keyboard.press("Escape");
    await t.check("patch: Escape closes the sheet", await waitFor(async () => (await sheet.count()) === 0));
    await api.post("/cables", { kind: "fiber", status: "connected", length_m: 2, label: "T-AB-01", a: { device_id: ppA.id, port: "R1" }, b: { device_id: ppB.id, port: "R1" } });
  });

  await t.step("the pairs of a panel", async () => {
    const { page } = await t.open("vera", `/devices/${ppA.id}/network`);
    const pairs = page.getByRole("table", { name: "Paired ports" });
    const one = pairs.locator('tr[data-pair="1"]');
    await t.check("patch: the panel has its ports as pairs, front beside rear", await waitFor(async () => (await pairs.locator("tbody tr").count()) === 24 && (await one.innerText()).includes("srv01") && (await one.innerText()).includes("pp-b")), await one.innerText().catch(() => ""));
    await t.check("patch: a viewer is offered no cable to record", (await pairs.getByRole("button", { name: /Record/ }).count()) === 0);
    await one.getByRole("button", { name: "Trace the cable" }).click();
    await t.check("patch: the way through the pair from the panel", await waitFor(async () => (await page.locator("[data-stop]").count()) === 4));
  });

  await t.step("the page of a panel", async () => {
    const { page } = await t.open("admin", `/devices/${ppA.id}`);
    const pairs = page.getByRole("table", { name: "Paired ports" });
    await t.check("panel: its overview has the pairs", await waitFor(async () => (await pairs.locator("tbody tr").count()) === 24 && (await pairs.locator('tr[data-pair="1"]').innerText()).includes("srv01")));
    const tabs = await page.getByRole("navigation", { name: "Device tabs" }).innerText();
    await t.check("panel: only the tabs that can hold something", tabs.split(/\s*\n\s*/).filter(Boolean).join("|") === "Overview|Network|History", tabs.replaceAll("\n", "|"));
    const main = await page.locator("main").innerText();
    await t.check("panel: nothing of collecting from it", !/Collect now|no host address|BMC/i.test(main), main.replace(/\s+/g, " ").slice(0, 600));
    await page.goto(`${t.base}/devices/${ppA.id}/trends`);
    await t.check("panel: an address of a tab it has not leads to its overview", await waitFor(() => new URL(page.url()).pathname === `/devices/${ppA.id}`));
    // Its form asks for no address; a server's does, and so does a panel that has one.
    await page.locator("main").getByRole("button", { name: "Edit", exact: true }).first().click();
    const sheet = page.getByRole("dialog");
    await sheet.getByLabel("Paired ports").waitFor();
    await t.check("panel: its form has no part for collecting", (await sheet.getByLabel("BMC address").count()) === 0);
    await page.keyboard.press("Escape");
    await page.goto(`${t.base}/devices/${srv.id}`);
    await page.locator("main").getByRole("button", { name: "Edit", exact: true }).first().click();
    await t.check("panel: a server's form has it", await waitFor(async () => (await page.getByRole("dialog").getByLabel("BMC address").count()) === 1));
  });

  await t.step("a cable recorded into a free pair", async () => {
    const { page } = await t.open("admin", `/devices/${ppA.id}/network`);
    const five = page.getByRole("table", { name: "Paired ports" }).locator('tr[data-pair="5"]');
    const record = five.getByRole("button", { name: "Record as cable F5" });
    await five.waitFor();
    const unseen = Number(await record.evaluate((b) => getComputedStyle(b).opacity));
    await five.hover();
    const seen = await waitFor(async () => Number(await record.evaluate((b) => getComputedStyle(b).opacity)) === 1);
    await t.check("patch: a free pair offers its record only on the row under the pointer", unseen === 0 && seen, `${unseen} then ${seen}`);
    await record.click();
    const form = page.getByRole("dialog");
    await t.check("patch: the form starts at the panel's port", await waitFor(async () => (await form.locator("input").evaluateAll((l) => l.map((i) => i.value))).includes("F5")));
    await page.keyboard.press("Escape");
  });

  await t.step("the way lit on the map", async () => {
    const { page } = await t.open("admin", `/cables/map?room=${room.id}`);
    await page.locator(`[data-box="device ${srv.id}"] button`).first().click();
    const bar = page.getByRole("region", { name: "Cables" });
    await bar.getByRole("button", { name: "Trace the cable" }).first().click();
    await page.getByRole("dialog", { name: "Cable path" }).locator("[data-stop]").first().waitFor();
    await page.keyboard.press("Escape");
    const lit = async (id) => (await page.locator(`[data-box="device ${id}"][data-on]`).count()) === 1;
    await t.check("patch: the devices of the whole way stay lit after the sheet", await waitFor(async () => (await lit(srv.id)) && (await lit(ppA.id)) && (await lit(ppB.id)) && (await lit(sw.id))));
  });

  await t.step("labels chosen from the lists and printed", async () => {
    const { page } = await t.open("vera", "/labels");
    await t.check("patch: the page says what to do with nothing chosen", await waitFor(() => page.getByText("Select devices, racks or cables from the lists").isVisible()));
    await page.getByRole("radio", { name: "Cables" }).click();
    await page.getByRole("checkbox", { name: "P-002" }).check();
    await t.check("patch: a cable has a label for each end", await waitFor(async () => (await page.locator("[data-label]").count()) === 2));
    await page.getByRole("radio", { name: "Racks" }).click();
    await page.getByRole("checkbox", { name: "RK1" }).check();
    await t.check("patch: and a rack one", await waitFor(async () => (await page.locator("[data-label]").count()) === 3 && page.url().includes(`rack=${rack.id}`)), page.url());
    await page.getByLabel("Label size").click();
    await page.getByRole("option", { name: "62 x 29 mm" }).click();
    await t.check("patch: the labels are drawn at the size chosen", await waitFor(async () => (await page.locator("[data-label] img").first().getAttribute("src"))?.includes(encodeURIComponent('width="62mm"'))));
    // Printing puts the labels alone on the paper, each a page of its size.
    await page.evaluate(() => (window.print = () => {}));
    await page.getByRole("button", { name: "Print", exact: true }).click();
    const paper = page.locator("[data-print]");
    await t.check("patch: the paper holds the three labels", await waitFor(async () => (await paper.locator("img").count()) === 3));
    await t.check("patch: a page of each label's size", (await paper.locator("style").textContent()).includes("size: 62mm 29mm"));
    // The size is this browser's, kept for the next time the page is opened in it.
    await page.goto(page.url().replace(/\?.*$/, "?tab=device"));
    // One that was chosen and is gone since is taken out and said; the labels of the others are drawn.
    const gone = await api.post("/devices", device("gone01", {}));
    await api.del(`/devices/${gone.id}`, 1);
    await page.goto(`${t.base}/labels?tab=device&device=${srv.id},${gone.id}`);
    await t.check("patch: what is gone is left out of the labels, and said", await waitFor(async () => (await page.locator("[data-label]").count()) === 1 && (await page.getByText("1 selected item no longer exists and was taken out of the selection.").isVisible()) && new URL(page.url()).searchParams.get("device") === String(srv.id)), `${page.url()} ${(await page.locator("main").innerText()).slice(-200)}`);
    // More than one request takes: said to be "not valid", with no word of a limit.
    const doc = { format: "dcimsum", version: 1, devices: Array.from({ length: 520 }, (_, i) => ({ name: `many-${String(i + 1).padStart(3, "0")}` })) };
    await api.post("/import", doc);
    const all = (await api.get("/devices?q=many-&limit=1000")).items.map((d) => d.id);
    await page.goto(`${t.base}/labels?tab=device&device=${all.join(",")}`);
    await t.check("patch: 520 devices have their 520 labels", await waitFor(async () => (await page.locator("[data-label]").count()) === 520, 20000), `${all.length} chosen, ${await page.locator("[data-label]").count()} drawn`);
    // The word typed into the filter goes when the menu asks for the page again.
    await page.goto(`${t.base}/labels`);
    await page.locator("main input.field").first().fill("P-00");
    await page.waitForURL(/q=P-00/);
    await page.getByRole("button", { name: "Manage", exact: true }).click();
    await page.getByRole("dialog", { name: "Manage" }).getByRole("button", { name: "Labels", exact: true }).click();
    await t.check("patch: the menu's own link empties the filter with the list", await waitFor(async () => !page.url().includes("q=") && (await page.locator("main input.field").first().inputValue()) === ""), page.url());
    await t.check("patch: the size is remembered", await waitFor(async () => (await page.getByLabel("Label size").innerText()).includes("62 x 29 mm")), await page.getByLabel("Label size").innerText().catch(() => ""));
  });
}
