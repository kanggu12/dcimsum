// What racks and devices weigh, as a person enters it and finds it again: a limit for many racks on
// the plan, the weight that comes with a model, the word when a rack is to hold too much (which
// stops nobody), that rack on its page, in the list, on the front page and on the plan, and the
// devices whose weight nobody wrote down.
import { device, place, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { room, rack } = await place(api);
  const other = await api.post("/racks", { room_id: room.id, name: "RK2", x_mm: 1200, y_mm: 600, width_mm: 600, depth_mm: 1200, height_u: 12, status: "active" });
  const mount = (name, r, u, extra = {}) => api.post("/devices", device(name, { rack_id: r.id, position_u: u, height_u: 4, recorded_manufacturer: "Example Storage", recorded_model: "EX-S60", ...extra }));
  for (let i = 0; i < 4; i++) await mount(`vault-${i + 1}`, rack, 1 + i * 4, { weight_kg: 104.5 });
  await mount("spare", other, 1, { recorded_model: "EX-X1" });
  await mount("twin", other, 5);
  const rackNow = (r) => api.get(`/racks/${r.id}`);
  await user(api, "vera", "viewer");

  await t.step("a limit for all racks of a room", async () => {
    const { page } = await t.open("admin", `/plan/${room.id}`);
    await page.locator(`[data-key="rack:${rack.id}"]`).waitFor();
    await page.getByRole("button", { name: "Edit plan" }).click();
    await page.keyboard.press("Control+a");
    const limit = page.locator("aside").getByLabel("Weight limit");
    await limit.fill("500");
    await limit.press("Enter");
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await t.check("weight: the limit of all the racks picked is saved with the plan", await waitFor(async () => (await rackNow(rack)).max_weight_kg === 500 && (await rackNow(other)).max_weight_kg === 500));
  });

  await t.step("adding a device that is too much", async () => {
    const { page } = await t.open("admin", `/racks/${rack.id}`);
    await t.check("weight: the rack's page says what it holds of its limit", await waitFor(() => page.locator("aside").getByText("418 / 500 kg").isVisible()));
    await page.getByRole("button", { name: "Add device" }).first().click();
    const sheet = page.getByRole("dialog");
    await sheet.getByLabel("Name", { exact: true }).fill("vault-5");
    // The model brings its weight along with its height.
    await sheet.getByLabel("Model", { exact: true }).fill("EX-S6");
    await page.getByRole("option").first().click();
    await t.check("weight: a model brings its weight", (await sheet.getByLabel("Weight").inputValue()) === "104.5" && (await sheet.getByLabel("Height").inputValue()) === "4", await sheet.getByLabel("Weight").inputValue());
    await t.check("weight: the form says that the rack would hold too much", await waitFor(() => sheet.getByText("RK1 would hold 522.5 kg, over its limit of 500 kg.").isVisible()));
    await sheet.getByRole("button", { name: "Create" }).click();
    await t.check("weight: and it is added all the same", await waitFor(async () => (await rackNow(rack)).weight_kg === 522.5));
    const fact = page.locator("aside").getByText("522.5 / 500 kg");
    await t.check("weight: a rack over its limit is red on its page", await waitFor(() => fact.evaluate((e) => e.classList.contains("text-bad")).catch(() => false)));
  });

  await t.step("where a rack that holds too much is found", async () => {
    const { page } = await t.open("admin", "/");
    await page.getByRole("link", { name: /Racks over their weight limit/ }).click();
    await t.check("weight: the front page leads to the racks over their limit", await waitFor(() => page.url().includes("show=heavy")), page.url());
    const rows = page.locator("table tbody tr");
    await t.check("weight: the list holds that rack alone", await waitFor(async () => (await rows.count()) === 1 && (await rows.first().innerText()).includes("522.5 / 500 kg")), (await rows.allInnerTexts()).join("|"));

    await page.goto(`${page.url().split("/racks")[0]}/plan/${room.id}`);
    await page.locator(`[data-key="rack:${rack.id}"]`).waitFor();
    await page.getByRole("button", { name: /^Color by/ }).click();
    await page.getByRole("option", { name: "Weight", exact: true }).click();
    const line = (words) => page.getByRole("button", { name: words });
    await t.check("weight: the plan's legend counts the rack over its limit and the one with gaps", await waitFor(async () => /1$/.test((await line(/Over the weight limit/).innerText()).trim()) && (await line(/No weights/).count()) === 1));
    await page.locator(`[data-key="rack:${rack.id}"]`).hover();
    const card = page.locator("[data-hover-card]");
    // What lies over the plan for a moment as the pointer comes to rest does not keep the card away.
    await page.evaluate(() => {
      const over = Object.assign(document.createElement("div"), { id: "over" });
      over.style.cssText = "position:fixed;inset:0;z-index:99";
      document.body.append(over);
      setTimeout(() => over.remove(), 700);
    });
    await t.check("weight: the card on the plan says how much too much", await waitFor(async () => (await card.innerText().catch(() => "")).includes("522.5 / 500 kg")));
    // Full, with the part past nine tenths in yellow, as the power has it.
    const gauge = await page.locator(`[data-key="rack:${rack.id}"] [data-gauge]`).getAttribute("data-gauge").catch(() => null);
    await t.check("weight: the level beside its devices is full", gauge === "100", gauge);
    await t.check("weight: nothing is broken on the way", (await page.getByText("Something went wrong").count()) === 0);
  });

  await t.step("devices without a weight", async () => {
    const { page } = await t.open("admin", `/racks/${other.id}`);
    await page.getByRole("button", { name: "2 devices have no weight" }).click();
    const ask = page.getByRole("alertdialog");
    // Once for each model; that of the other rack is known and filled in.
    await t.check("weight: a model known from another rack is filled in", await waitFor(async () => (await ask.getByLabel(/EX-S60/).inputValue()) === "104.5"));
    await ask.getByLabel(/EX-X1/).fill("40.25");
    await ask.getByRole("button", { name: "Save" }).click();
    await t.check("weight: both are saved, and the rack's sum is whole", await waitFor(async () => {
      const r = await rackNow(other);
      return r.weight_kg === 144.75 && r.unweighed === 0;
    }));
    await t.check("weight: and nothing is said to be missing any more", await waitFor(async () => (await page.locator("[data-unweighed]").count()) === 0));
  });

  // Each model is saved by itself: one that is refused leaves the others saved, and can be sent again.
  await t.step("one of several is refused", async () => {
    const third = await api.post("/racks", { room_id: room.id, name: "RK3", x_mm: 1800, y_mm: 600, width_mm: 600, depth_mm: 1200, height_u: 12, status: "active" });
    for (const [name, u, model] of [["ann", 1, "EX-A"], ["abe", 5, "EX-A"], ["bea", 9, "EX-B"]]) await mount(name, third, u, { recorded_model: model });
    const { page } = await t.open("admin", `/racks/${third.id}`);
    await page.getByRole("button", { name: "More", exact: true }).click();
    await page.getByRole("menuitem", { name: "Enter weights" }).click();
    const ask = page.getByRole("alertdialog");
    await ask.getByLabel(/EX-A/).fill("10");
    await ask.getByLabel(/EX-B/).fill("20");
    let n = 0;
    await page.route("**/api/v1/devices/bulk", (route) => (++n === 2 ? route.fulfill({ status: 503, contentType: "application/problem+json", body: JSON.stringify({ status: 503, title: "Service Unavailable" }) }) : route.continue()));
    await ask.getByRole("button", { name: "Save" }).click();
    await t.check("weight: what was saved is no longer asked for, and the refused one is", await waitFor(async () => (await ask.getByLabel(/EX-A/).count()) === 0 && (await ask.getByLabel(/EX-B/).inputValue()) === "20"));
    await ask.getByRole("button", { name: "Save" }).click();
    await t.check("weight: sent again it is saved", await waitFor(async () => (await rackNow(third)).weight_kg === 40), JSON.stringify(await rackNow(third)));
    await t.check("weight: the word for it counts all three", await waitFor(() => page.getByText("Saved the weight of 3 devices.").isVisible()));
  });

  await t.step("a device sent to a rack that is full by weight", async () => {
    const { page } = await t.open("admin", `/racks/${other.id}`);
    await page.locator("aside").getByLabel("Select twin").check();
    await page.getByRole("button", { name: "Move", exact: true }).click();
    const sheet = page.getByRole("dialog");
    await sheet.getByLabel("To", { exact: true }).click();
    await page.getByRole("option", { name: /RK1/ }).click();
    await t.check("weight: moving says it too", await waitFor(() => sheet.getByText("RK1 would hold 627 kg, over its limit of 500 kg.").isVisible()), await sheet.innerText());
  });

  await t.step("a viewer", async () => {
    await api.post("/devices", device("odd", { rack_id: other.id, position_u: 10 }));
    const { page } = await t.open("vera", `/racks/${other.id}`);
    await t.check("weight: a viewer reads how many have no weight, without a way to enter it", await waitFor(async () => (await page.getByText("1 device has no weight").isVisible()) && (await page.getByRole("button", { name: "1 device has no weight" }).count()) === 0));
  });
}
