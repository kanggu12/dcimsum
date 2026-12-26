// Finding a device by typing: Enter right after the last key picks what that text finds, not
// what the text before it found.
import { device, sleep, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  await api.post("/devices", device("web-01"));
  const w2 = await api.post("/devices", device("web-02"));
  await api.post("/devices", device("db-01"));
  const { page } = await t.open("admin", "/devices");
  await page.getByRole("heading", { name: "Devices" }).waitFor();

  await t.step("search", async () => {
    await page.locator("body").click({ position: { x: 5, y: 300 } });
    await page.keyboard.press("/");
    await page.getByRole("textbox", { name: "Search or jump to" }).waitFor();
    await page.keyboard.type("web-0");
    await page.getByRole("option").first().waitFor();
    await sleep(400);
    await page.keyboard.type("2");
    await page.keyboard.press("Enter");
    await page.waitForURL(/\/devices\/\d+/);
    const id = Number(page.url().split("/devices/")[1]);
    await t.check("search: Enter right after typing opens what the whole text finds", id === w2.id, `opened ${id}, web-02 is ${w2.id}`);
  });

  await t.step("search for a rack", async () => {
    const site = await api.post("/sites", { name: "Search site" });
    const room = await api.post("/rooms", { site_id: site.id, name: "Search hall", width_mm: 12000, depth_mm: 9000, tile_mm: 600 });
    const rack = await api.post("/racks", { room_id: room.id, name: "W77", x_mm: 1200, y_mm: 1200, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" });
    const d = await api.post("/devices", { ...device("in-w77"), rack_id: rack.id, position_u: 1 });
    await page.keyboard.press("/");
    await page.getByRole("textbox", { name: "Search or jump to" }).waitFor();
    await page.keyboard.type("w77");
    await page.locator("[data-found=rack]").first().waitFor();
    const first = await page.getByRole("option").first().getAttribute("data-found");
    await t.check("search: a rack named as typed comes first", first === "rack", `first was a ${first}`);
    await page.keyboard.press("Enter");
    await page.waitForURL(new RegExp(`/racks/${rack.id}$`));
    await t.check("search: a rack opens on its own page", await waitFor(() => page.getByRole("heading", { name: "W77" }).isVisible()), page.url());
    const name = page.locator("aside").getByText("W77", { exact: true }).first();
    // From a device the plan shows its rack too.
    await page.goto(`${t.base}/devices/${d.id}`);
    await page.getByRole("link", { name: "Search hall" }).click();
    await page.waitForURL(new RegExp(`/plan/${room.id}`));
    await name.waitFor({ timeout: 5000 }).catch(() => {});
    await t.check("device: its room's link picks the rack on the plan", await name.isVisible(), page.url());
  });

  await t.step("search: what was seen, what to add, where to go", async () => {
    const field = page.getByRole("textbox", { name: "Search or jump to" });
    const row = (text) => page.getByRole("option").filter({ hasText: text }).first();
    // The rack and the devices opened above come first, without a letter typed; from a field too.
    await page.goto(`${t.base}/devices`);
    await page.locator("main input").first().click();
    await page.keyboard.press("Control+k");
    await field.waitFor();
    const seen = await page.locator("[data-found=seen]").allInnerTexts();
    await t.check("search: what was looked at last is offered first", /^Search hall/.test(seen[0] ?? "") && /^in-w77/.test(seen[1] ?? "") && /^W77/.test(seen[2] ?? ""), seen.join(" | "));
    // A page by its name, and the arrows through the list.
    await field.fill("netw");
    await row("Add network").waitFor();
    await page.keyboard.press("Enter");
    await page.getByRole("dialog").getByLabel("Network", { exact: true }).waitFor();
    await t.check("search: a form is opened from anywhere, and the address does not keep it", new URL(page.url()).pathname === "/ip" && !page.url().includes("add="), page.url());
    await page.keyboard.press("Escape");
    await page.keyboard.press("Control+k");
    await field.fill("audit log");
    await row("Audit log").waitFor();
    await page.keyboard.press("Enter");
    await page.waitForURL(/\/audit/);
    // One that was deleted is offered until it is found gone, and then no more.
    const gone = await api.post("/devices", device("soon-gone"));
    await page.goto(`${t.base}/devices/${gone.id}`);
    await page.getByRole("heading", { name: "soon-gone" }).waitFor();
    await api.del(`/devices/${gone.id}`, gone.version);
    await page.goto(`${t.base}/devices/${gone.id}`);
    await page.getByText("Not found.").waitFor();
    await sleep(300);
    await page.keyboard.press("/");
    await field.waitFor();
    await sleep(200);
    await t.check("search: a deleted device is no longer offered", !(await page.locator("[data-found=seen]").allInnerTexts()).some((s) => /soon-gone/.test(s)));
    await page.keyboard.press("Escape");
  });

  // What is written on a breaker, a cable, a job sheet and a box: none of it was found.
  await t.step("search: what is written on things", async () => {
    const field = page.getByRole("textbox", { name: "Search or jump to" });
    const room = (await api.get("/rooms")).items.find((r) => r.name === "Search hall");
    const [a, b] = (await api.get("/devices?q=web-0")).items;
    const panel = await api.post("/power/panels", { room_id: room.id, name: "PP-S1", volts: 400, amps: 125 });
    const circuit = await api.post("/power/circuits", { panel_id: panel.id, name: "S1-02", volts: 230, amps: 16 });
    const cable = await api.post("/cables", { kind: "fiber", label: "T-A01-N04-1", a: { device_id: a.id, port: "eth0" }, b: { device_id: b.id, port: "eth0" } });
    const bare = await api.post("/cables", { kind: "dac", a: { device_id: a.id, port: "Ethernet5" }, b: { device_id: b.id, port: "Ethernet51" } });
    const spare = await api.post("/spares", { room_id: room.id, name: "Fan module 40 mm", part_number: "FM-40X", quantity: 2 });
    const order = await api.post("/work-orders", { title: "New machines", state: "planned" });
    await api.post(`/work-orders/${order.id}/steps`, { kind: "install", device: { name: "gpu09", kind: "server" } });
    // A device whose name holds the circuit's: the one named just so still comes first.
    await api.post("/devices", device("s1-02-node"));
    const look = async (text, kind, to) => {
      await page.goto(`${t.base}/drift`);
      await page.locator("main h1").waitFor();
      await page.keyboard.press("/");
      await field.waitFor();
      await field.fill(text);
      const row = page.locator(`[data-found=${kind}]`).first();
      const found = await waitFor(() => row.isVisible());
      const said = found ? (await row.innerText()).replace(/\n+/g, " | ") : "nothing";
      await sleep(300);
      const first = await page.getByRole("option").first().getAttribute("data-found").catch(() => "");
      if (found) await row.click();
      const there = await waitFor(() => to.test(page.url().slice(t.base.length)));
      await t.check(`search: "${text}" finds the ${kind.replace("_", " ")} and opens it`, found && there && first === kind, `${said}; first a ${first}; ${page.url().slice(t.base.length)}`);
      return said;
    };
    await look("S1-02", "power_circuit", new RegExp(`^/power\\?at=circuit(:|%3A)${circuit.id}$`));
    await look("pp-s1", "power_panel", new RegExp(`^/power\\?at=panel(:|%3A)${panel.id}$`));
    const ends = await look("t-a01-n04", "cable", new RegExp(`^/cables\\?cable=${cable.id}$`));
    await t.check("search: a cable says what it joins", ends.includes(a.name) && ends.includes(b.name), ends);
    // In front of a switch: the device and the port, of a cable that has no label.
    await look(`${a.name} ethernet5`, "cable", new RegExp(`^/cables\\?cable=${bare.id}$`));
    await look("gpu09", "work_order", new RegExp(`^/work/${order.id}$`));
    await look("fm-40x", "spare", /^\/spares$/);
    await t.check("search: a spare part opens over its list", await waitFor(async () => (await page.getByRole("dialog").getByLabel("Name", { exact: true }).inputValue()) === "Fan module 40 mm"), String(spare.id));
    await page.keyboard.press("Escape");
    await look("search hall", "room", new RegExp(`^/plan/${room.id}$`));
    // A new work order from anywhere, as a new device or cable.
    await page.keyboard.press("/");
    await field.fill("new work");
    await page.getByRole("option").filter({ hasText: "New work order" }).first().click();
    await page.getByRole("dialog").getByLabel("Title").waitFor();
    await t.check("search: a new work order is made from anywhere", new URL(page.url()).pathname === "/work" && !page.url().includes("add="), page.url());
    await page.keyboard.press("Escape");
    await page.getByRole("dialog").waitFor({ state: "hidden" });
  });

  await t.step("shortcuts", async () => {
    const list = page.getByRole("alertdialog", { name: "Shortcuts" });
    await page.goto(t.base + "/devices");
    await page.locator("main table tbody tr").first().waitFor();
    await page.keyboard.press("?");
    await list.waitFor();
    // Over the list itself the key does nothing more, and Escape closes the one there is.
    await page.keyboard.press("?");
    const one = await list.count();
    await page.keyboard.press("Escape");
    await list.waitFor({ state: "detached" });
    // In a field it is a letter.
    await page.locator("main input").first().click();
    await page.keyboard.type("?");
    await sleep(200);
    const typed = (await page.locator("main input").first().inputValue()) === "?" && (await list.count()) === 0;
    await page.locator("main input").first().fill("");
    await page.getByRole("button", { name: "Your account" }).click();
    await page.getByRole("button", { name: "Shortcuts" }).click();
    await list.waitFor();
    await page.keyboard.press("Escape");
    await list.waitFor({ state: "detached" });
    await t.check("shortcuts: ? and the account menu open the list, a field keeps the letter", one === 1 && typed, `${one} ${typed}`);
  });

  await t.step("device picker", async () => {
    await page.goto(t.base + "/cables");
    await page.getByRole("button", { name: "Add cable" }).first().click();
    const sheet = page.locator("aside[role=dialog]");
    await sheet.getByLabel("A end device").click();
    await sleep(300);
    await page.keyboard.type("web-0");
    await sleep(600);
    await page.keyboard.type("2");
    await page.keyboard.press("Enter");
    await sleep(500);
    const chosen = (await sheet.getByLabel("A end device").innerText()).trim();
    await t.check("device picker: Enter right after typing picks what the whole text finds", chosen === "web-02", `picked "${chosen}"`);
  });
}
