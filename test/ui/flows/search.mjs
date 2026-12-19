// Finding a device by typing: Enter right after the last key picks what that text finds, not
// what the text before it found.
import { device, sleep } from "./lib.mjs";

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
    await page.getByRole("textbox", { name: "Find a device" }).waitFor();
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
    await page.getByRole("textbox", { name: "Find a device" }).waitFor();
    await page.keyboard.type("w77");
    await page.locator("[data-found=rack]").first().waitFor();
    const first = await page.getByRole("option").first().getAttribute("data-found");
    await t.check("search: a rack named as typed comes first", first === "rack", `first was a ${first}`);
    await page.keyboard.press("Enter");
    await page.waitForURL(new RegExp(`/plan/${room.id}`));
    const name = page.locator("aside").getByText("W77", { exact: true }).first();
    await name.waitFor({ timeout: 5000 }).catch(() => {});
    await t.check("search: a rack opens on its plan, picked", await name.isVisible(), page.url());
    // From a device the plan shows its rack too.
    await page.goto(`${t.base}/devices/${d.id}`);
    await page.getByRole("link", { name: "Search hall" }).click();
    await page.waitForURL(new RegExp(`/plan/${room.id}`));
    await name.waitFor({ timeout: 5000 }).catch(() => {});
    await t.check("device: its room's link picks the rack on the plan", await name.isVisible(), page.url());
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
