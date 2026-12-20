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
    await page.getByText("soon-gone").waitFor({ state: "detached" });
    await sleep(300);
    await page.keyboard.press("/");
    await field.waitFor();
    await sleep(200);
    await t.check("search: a deleted device is no longer offered", !(await page.locator("[data-found=seen]").allInnerTexts()).some((s) => /soon-gone/.test(s)));
    await page.keyboard.press("Escape");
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
