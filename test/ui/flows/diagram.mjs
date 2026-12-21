// The cable diagram: a room's cables between its switches and racks, what one device is cabled to,
// and the way from a line to the cable's form.
import { device, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const site = await api.post("/sites", { name: "Lab" });
  const room = async (name) => api.post("/rooms", { name, site_id: site.id, width_mm: 8000, depth_mm: 6000 });
  // The first room by name has no rack: the diagram does not start there.
  await room("Attic");
  const [hall, annex] = [await room("Hall"), await room("Store")];
  const rack = async (name, r, x) => api.post("/racks", { name, room_id: r.id, height_u: 42, x_mm: x, y_mm: 600, width_mm: 600, depth_mm: 1000, rotation: 0 });
  const racks = [await rack("A01", hall, 600), await rack("A02", hall, 1800), await rack("B01", annex, 600)];
  const at = (r, u) => ({ rack_id: r.id, position_u: u });
  const spine = await api.post("/devices", device("spine", { kind: "switch", ...at(racks[0], 42) }));
  const leaf = [];
  const cn = [];
  for (const i of [0, 1]) {
    leaf.push(await api.post("/devices", device(`leaf-${i + 1}`, { kind: "switch", ...at(racks[i], 40) })));
    await api.post("/cables", { kind: "fiber", status: "connected", a: { device_id: spine.id, port: `Ethernet${i + 1}` }, b: { device_id: leaf[i].id, port: "Ethernet49" } });
    for (let n = 1; n <= 24; n++) {
      const d = await api.post("/devices", device(`cn${i + 1}${String(n).padStart(2, "0")}`, at(racks[i], n)));
      cn.push(d);
      await api.post("/cables", { kind: "dac", status: "connected", a: { device_id: d.id, port: "eth0" }, b: { device_id: leaf[i].id, port: `Ethernet${n}` } });
    }
  }
  const far = await api.post("/devices", device("far-01", at(racks[2], 5)));
  await api.post("/cables", { kind: "copper", status: "planned", a: { device_id: far.id, port: "eth0" }, b: { device_id: leaf[0].id, port: "Ethernet40" } });

  const box = (page, name) => page.locator("main button[aria-pressed]", { hasText: name }).first();
  const list = (page) => page.getByRole("region", { name: "Cables" });
  const rows = (page) => list(page).locator("tbody tr");

  await t.step("diagram: a room by rack, then one rack opened", async () => {
    const { page } = await t.open("admin", "/cables");
    await page.getByRole("link", { name: "Diagram" }).click();
    await box(page, "leaf-1").waitFor();
    const closed = await page.getByRole("button", { name: /^Open rack/ }).count();
    const servers = await box(page, "cn101").count();
    await t.check("diagram: a room of 49 servers starts with its racks closed", closed === 3 && servers === 0, `${closed} closed, ${servers} servers drawn`);
    await box(page, "leaf-1").click();
    await rows(page).first().waitFor();
    const n = await rows(page).count();
    await t.check("diagram: a switch lists every cable in it", n === 26, `${n} rows`);
    await page.getByRole("button", { name: "Open rack A01" }).click();
    await box(page, "cn101").click();
    const one = await waitFor(async () => (await rows(page).count()) === 1);
    const says = await rows(page).first().innerText();
    await t.check("diagram: a server's own end comes first", !!one && says.indexOf("cn101") < says.indexOf("leaf-1"), says);
    await page.keyboard.press("Escape");
    await t.check("diagram: Escape puts the list away", !!(await waitFor(async () => (await list(page).count()) === 0)));
  });

  await t.step("diagram: one device, and a cable's form from it", async () => {
    const { page } = await t.open("admin", `/devices/${far.id}/network`);
    await page.getByRole("link", { name: "Show in diagram" }).click();
    await box(page, "far-01").waitFor();
    const drawn = await page.locator("main button[aria-pressed]").allInnerTexts();
    await t.check("diagram: a device alone with what it is cabled to", page.url().includes(`device=${far.id}`) && drawn.some((x) => x.includes("leaf-1")) && !drawn.some((x) => x.includes("spine")), drawn.join(" | "));
    await box(page, "far-01").click();
    // The row's state, not the last cell: that one follows the cable through its patch panels.
    await rows(page).first().getByRole("cell").nth(3).click();
    const sheet = page.locator("aside[role=dialog]");
    await sheet.getByLabel("Label").fill("CROSS-1");
    await sheet.getByRole("button", { name: "Save" }).click();
    await sheet.waitFor({ state: "detached" });
    const c = (await api.get(`/cables?device_id=${far.id}`)).items[0];
    await t.check("diagram: a cable is edited from the list under the drawing", c.label === "CROSS-1", JSON.stringify(c));
  });

  await t.step("diagram: the list and the drawing share what they are narrowed by", async () => {
    const { page } = await t.open("admin", "/cables?kind=fiber");
    await page.getByRole("link", { name: "Diagram" }).click();
    await box(page, "spine").waitFor();
    const n = await page.locator("main button[aria-pressed]").count();
    await t.check("diagram: only fiber", n === 3 && page.url().includes("kind=fiber"), `${n} boxes at ${page.url()}`);
  });
}
