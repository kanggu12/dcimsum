// Devices beside each other on the example data: two from the list of devices, only what differs
// and then every line, one more and the order of them, from a rack's list by somebody who may only
// look, and an address with a device that was deleted.
import { Api, password, user, waitFor } from "./lib.mjs";

export const fresh = true;

export default async function (t) {
  const r = await fetch(t.base + "/api/v1/setup/admin", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code: t.server.setupCode(), username: "admin", display_name: "", password, locale: "en" }),
  });
  if (!r.ok) throw new Error(`setup admin: ${r.status}`);
  const api = new Api(t.base, r.headers.getSetCookie()[0].split(";")[0], (await r.json()).csrf);
  await api.put("/setup/install", { name: "Test", timezone: "UTC" });
  await api.post("/setup/finish", { start: "example" });
  await user(api, "vera", "viewer");
  const devices = (await api.get("/devices?limit=500")).items;
  const at = Object.fromEntries(devices.map((d) => [d.name, d]));
  const sheet = (page) => page.locator("table.compare");
  const names = async (page) => (await sheet(page).locator("thead th a").allInnerTexts()).join(" ");
  // line is the row of the table that begins with these words.
  const line = (page, name) => sheet(page).getByRole("row").filter({ has: page.getByRole("rowheader", { name, exact: true }) }).filter({ has: page.getByRole("cell") });
  const lines = (page) => sheet(page).locator("tbody td").count();

  await t.step("from the list", async () => {
    const { page } = await t.open("admin", "/devices?q=gpu");
    await page.getByRole("checkbox", { name: "Select gpu02" }).check();
    await t.check("compare: one device is not enough", await page.getByRole("button", { name: "Compare" }).isDisabled());
    await page.getByRole("checkbox", { name: "Select gpu03" }).check();
    await page.getByRole("link", { name: "Compare" }).click();
    await sheet(page).locator("tbody").first().waitFor();
    await t.check("compare: the two are beside each other, and the address says so", (await names(page)) === "gpu02 gpu03" && page.url().endsWith(`/devices/compare?ids=${at.gpu02.id},${at.gpu03.id}`), page.url());
    // gpu03 lost its sixth GPU.
    const count = line(page, "GPUs");
    const gpu = line(page, "GPU 5");
    await t.check("compare: the GPU that is gone from one of them stands in its place", (await count.getByRole("cell").allInnerTexts()).join("|").replace(/\s/g, "") === "8|≠7" && (await gpu.getByRole("cell").nth(1).innerText()).includes("None"), `${await count.innerText()} / ${await gpu.innerText()}`);
    const only = page.getByRole("switch");
    await t.check("compare: only what differs to begin with", (await only.getAttribute("aria-checked")) === "true" && (await line(page, "Type").count()) === 0);
    const few = await lines(page);
    await only.click();
    await line(page, "Type").waitFor();
    await t.check("compare: the switch shows every line", (await lines(page)) > 4 * few && page.url().includes("lines=all") && (await line(page, "GPU 4").count()) > 0, `${few / 2} lines, then ${(await lines(page)) / 2}`);
    const serial = line(page, "Serial");
    await t.check("compare: what each has of its own is not marked", (await serial.count()) > 0 && (await serial.locator("td[data-odd]").count()) === 0);
    // The names stay in view.
    await sheet(page).evaluate((e) => (e.parentElement.parentElement.scrollTop = 2000));
    const head = await sheet(page).locator("thead th a").first().boundingBox();
    const box = await sheet(page).locator("xpath=../..").boundingBox();
    await t.check("compare: the names stay in view", head.y >= box.y && head.y < box.y + 40, `${head.y} in ${box.y}`);
  });

  await t.step("one more", async () => {
    const { page } = await t.open("admin", `/devices/compare?ids=${at.gpu02.id},${at.gpu03.id}`);
    await page.getByRole("button", { name: "Add a device" }).click();
    await page.getByRole("textbox", { name: "Find a device" }).fill("gpu08");
    await page.getByRole("option", { name: /gpu08/ }).click();
    await waitFor(async () => (await names(page)) === "gpu02 gpu03 gpu08");
    const status = line(page, "Status");
    await t.check("compare: a device is added, and the odd one among three is marked", (await names(page)) === "gpu02 gpu03 gpu08" && (await status.locator("td[data-odd]").count()) === 1 && (await status.locator("td[data-odd]").innerText()).includes("Staged"), await status.innerText());
    await page.getByRole("button", { name: "Options for gpu08" }).click();
    await page.getByRole("menuitem", { name: "Move to the front" }).click();
    await waitFor(async () => (await names(page)) === "gpu08 gpu02 gpu03");
    await page.getByRole("button", { name: "Options for gpu02" }).click();
    await page.getByRole("menuitem", { name: "Remove from comparison" }).click();
    await t.check("compare: moved to the front, and one taken out", await waitFor(async () => (await names(page)) === "gpu08 gpu03"), await names(page));
  });

  await t.step("from a rack", async () => {
    const { page } = await t.open("vera", `/racks/${at.gpu01.rack_id}`);
    await page.getByRole("checkbox", { name: "Select gpu01" }).check();
    await page.getByRole("checkbox", { name: "Select gpu02" }).check();
    const may = (await page.getByRole("button", { name: /^(Move|Delete|Collect now)$/ }).count()) === 0;
    await page.getByRole("link", { name: "Compare" }).click();
    await sheet(page).locator("thead").waitFor();
    await t.check("compare: a viewer compares two of a rack, and is offered nothing else", may && (await names(page)) === "gpu02 gpu01", await names(page));
    await page.getByText(/do not differ/).or(sheet(page).locator("tbody")).first().waitFor();
  });

  await t.step("one is gone", async () => {
    const d = await api.post("/devices", { name: "lent-01", kind: "server" });
    await api.del(`/devices/${d.id}`, d.version);
    const { page } = await t.open("admin", `/devices/compare?ids=${d.id},${at.gpu02.id},${at.gpu03.id}`);
    await sheet(page).locator("tbody").first().waitFor();
    await t.check("compare: an address with a deleted device shows the others", (await names(page)) === "gpu02 gpu03" && (await page.getByText("One of the devices was deleted.").count()) === 1);
    // Of two, the one that is left is named, and the next one picked stands beside it.
    await page.goto(`${t.base}/devices/compare?ids=${d.id},${at.gpu02.id}`);
    await page.getByText("Choose two to eight devices").waitFor();
    const left = page.locator("main").getByRole("button", { name: "gpu02" });
    await t.check("compare: of two, one of them deleted, the other is named", await left.waitFor({ timeout: 3000 }).then(() => true, () => false));
    await page.getByRole("button", { name: "Add a device" }).click();
    await page.keyboard.type("gpu03");
    await page.keyboard.press("Enter");
    await t.check("compare: and the next one is set beside it, without the deleted one", await waitFor(async () => (await names(page)) === "gpu02 gpu03" && decodeURIComponent(page.url()).endsWith(`ids=${at.gpu02.id},${at.gpu03.id}`)), page.url());
    await page.goto(`${t.base}/devices/compare`);
    await page.getByText("Choose two to eight devices").waitFor();
    await t.check("compare: with nothing to compare the page says how to begin", (await page.getByRole("button", { name: "Add a device" }).count()) === 1);
  });

  await t.step("on a phone", async () => {
    const { page } = await t.open("admin", `/devices/compare?ids=${at.gpu02.id},${at.gpu03.id}&lines=all`, { ctx: { viewport: { width: 360, height: 740 } } });
    await sheet(page).locator("tbody").first().waitFor();
    const wide = await sheet(page).evaluate((e) => [e.scrollWidth, e.parentElement.parentElement.clientWidth]);
    await t.check("compare: two devices fit on a phone", wide[0] <= wide[1], wide.join(" in "));
  });
}
