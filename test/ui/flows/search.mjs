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
