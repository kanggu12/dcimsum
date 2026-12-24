// The models devices are of, as a person uses them: a few letters fill a new device's form, what is entered
// of a model once goes before the library, what the devices lack is looked at and put in, a row of new
// devices and a sheet get the same, and the ports of a switch that nothing is read from take a cable.
import { device, place, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { rack } = await place(api);
  const dell = { recorded_manufacturer: "Dell", recorded_model: "PowerEdge R760" };
  const made = [];
  // The third weighs what somebody entered, and the last has a height that is not the model's.
  for (let i = 1; i <= 4; i++) made.push(await api.post("/devices", device(`app0${i}`, { rack_id: rack.id, position_u: 1 + 2 * i, height_u: i === 4 ? 1 : 2, ...(i === 3 ? { weight_kg: 31.4 } : {}), ...dell })));
  const leaf = await api.post("/devices", device("leaf01", { kind: "switch", recorded_manufacturer: "Cisco", recorded_model: "Nexus 93180YC-FX" }));
  await user(api, "vera", "viewer");
  const named = async (name) => (await api.get(`/devices?q=${name}`)).items.find((d) => d.name === name);
  const sheetOf = (page) => page.locator("aside[role=dialog]");

  await t.step("a new device by a few letters of its model", async () => {
    const { page } = await t.open("admin", "/devices?add=1");
    const sheet = sheetOf(page);
    const model = sheet.getByLabel("Model", { exact: true });
    await sheet.getByLabel("Name", { exact: true }).fill("new-1");
    await model.fill("r660x");
    const offer = page.getByRole("option", { name: /Dell PowerEdge R660xs/ });
    await t.check("models: a few letters find it in the library, which says so", await waitFor(async () => /Library, 1U/.test(await offer.innerText().catch(() => ""))), await page.locator("[role=listbox]").innerText().catch(() => ""));
    // By the keys alone: the arrow to the line and Enter, which sends the form only without a line.
    await page.keyboard.press("ArrowDown");
    await page.keyboard.press("Enter");
    await t.check("models: Enter on a line takes the model and does not send the form", (await sheet.isVisible()) && (await model.inputValue()) === "PowerEdge R660xs" && (await sheet.getByLabel("Manufacturer").inputValue()) === "Dell", await model.inputValue());
    const kg = await sheet.getByLabel("Weight").inputValue();
    await t.check("models: its height, weight and power inlets are in the form", (await sheet.getByLabel("Height").inputValue()) === "1" && Number(kg) > 10 && (await sheet.getByLabel("Power inlets").inputValue()) === "2", kg);
    await t.check("models: the form says where they are from", await sheet.getByText(/^Filled in from the library: 1U/).isVisible());
    // Another model takes the values of the first away with it.
    await model.fill("dl380 gen10 plus");
    await page.getByRole("option", { name: /^HPE ProLiant DL380 Gen10 Plus/ }).first().click();
    await t.check("models: another model brings its own values in their place", await waitFor(async () => (await sheet.getByLabel("Height").inputValue()) === "2" && (await sheet.getByLabel("Manufacturer").inputValue()) === "HPE"), await sheet.getByLabel("Height").inputValue());
    await sheet.getByLabel("Weight").fill("21.5");
    await sheet.getByRole("button", { name: "Create", exact: true }).click();
    await t.check("models: what is changed by hand is what is saved", await waitFor(async () => {
      const d = await named("new-1");
      return d && d.height_u === 2 && d.weight_kg === 21.5 && d.power_inlets === 2 && d.recorded_model === "ProLiant DL380 Gen10 Plus";
    }), JSON.stringify(await named("new-1")));
  });

  await t.step("a model typed whole", async () => {
    const { page } = await t.open("admin", "/devices?add=1");
    const sheet = sheetOf(page);
    await sheet.getByLabel("Name", { exact: true }).fill("new-2");
    await sheet.getByLabel("Weight").fill("17");
    await sheet.getByLabel("Manufacturer").fill("Dell Inc.");
    await sheet.getByLabel("Model", { exact: true }).fill("PowerEdge R640");
    await page.keyboard.press("Tab");
    await t.check("models: leaving the field fills what nobody set", await waitFor(async () => (await sheet.getByLabel("Power inlets").inputValue()) === "2"), await sheet.getByLabel("Power inlets").inputValue());
    await t.check("models: and leaves what was typed", (await sheet.getByLabel("Weight").inputValue()) === "17" && (await sheet.getByLabel("Manufacturer").inputValue()) === "Dell Inc.");
    // One that nobody knows is taken as it is: what the model before it brought goes, what was typed stays.
    await sheet.getByLabel("Model", { exact: true }).fill("Nobody 9000");
    await page.keyboard.press("Tab");
    await t.check("models: of a model nobody knows nothing stays or is said", await waitFor(async () => (await sheet.getByLabel("Power inlets").inputValue()) === "" && (await sheet.getByText(/^Filled in/).count()) === 0) && (await sheet.getByLabel("Weight").inputValue()) === "17", await sheet.getByLabel("Power inlets").inputValue());
  });

  await t.step("the list of models, and what its devices lack", async () => {
    const { page } = await t.open("admin", "/models");
    const row = page.locator("table tbody tr", { hasText: "PowerEdge R760" });
    await row.waitFor();
    const said = (await row.innerText()).replace(/\s+/g, " ");
    await t.check("models: the row counts the devices and what they lack", /\b4\b/.test(said) && said.includes("no weight 3") && said.includes("other height 1") && said.includes("no power inlets 4"), said);
    await row.getByRole("button", { name: "Fill in" }).click();
    const sheet = sheetOf(page);
    const lines = sheet.locator("table tbody tr");
    await t.check("models: the devices that would change are listed, with nothing changed yet", await waitFor(async () => (await lines.count()) === 4) && (await named("app01")).weight_kg == null, String(await lines.count()));
    // What somebody entered is changed only when asked for.
    const boxes = sheet.locator("ul input[type=checkbox]");
    const on = await boxes.evaluateAll((all) => all.map((b) => b.checked));
    await t.check("models: what is missing is chosen, another height or weight is not", on.join() === "true,false,false,true", on.join());
    await lines.filter({ hasText: "app02" }).getByRole("checkbox").uncheck();
    await sheet.getByRole("button", { name: "Change 3 devices" }).click();
    await sheet.waitFor({ state: "detached" });
    const all = await Promise.all(made.map((d) => api.get(`/devices/${d.id}`)));
    await t.check("models: the chosen ones have it, one left out and one weighed by hand do not", all[0].weight_kg > 20 && all[0].power_inlets === 2 && all[1].weight_kg == null && all[2].weight_kg === 31.4 && all[2].power_inlets === 2 && all[3].height_u === 1, JSON.stringify(all.map((d) => [d.weight_kg, d.power_inlets, d.height_u])));
    await t.check("models: the row lacks less by itself", await waitFor(async () => (await row.innerText()).includes("no weight 1")), await row.innerText());
  });

  await t.step("a list that is no longer true", async () => {
    const { page } = await t.open("admin", `/models?fill=${encodeURIComponent("Dell\nPowerEdge R760")}`);
    const sheet = sheetOf(page);
    await sheet.locator("table tbody tr", { hasText: "app02" }).waitFor();
    // Somebody weighs it meanwhile, and the live update does not come through.
    await page.route(/\/device-models\/fill$/, (r) => (r.request().postDataJSON().dry_run ? r.abort() : r.continue()));
    const d = await api.get(`/devices/${made[1].id}`);
    await api.put(`/devices/${d.id}`, { ...device("app02", { rack_id: rack.id, position_u: 5, height_u: 2, ...dell }), weight_kg: 26 }, d.version);
    await sheet.getByRole("button", { name: /^Change \d device/ }).click({ timeout: 3000 }).catch(() => {});
    await page.waitForTimeout(500);
    await t.check("models: a device that changed since is not written over", (await api.get(`/devices/${d.id}`)).weight_kg === 26 && (await api.get(`/devices/${d.id}`)).power_inlets == null, await sheet.innerText().catch(() => ""));
  });

  await t.step("a model entered once goes before the library", async () => {
    const { page } = await t.open("admin", "/models");
    await page.locator("table tbody tr", { hasText: "PowerEdge R760" }).click();
    const sheet = sheetOf(page);
    await sheet.getByLabel("Weight").fill("28.6");
    await sheet.getByLabel("Max power").fill("1100");
    await sheet.getByRole("button", { name: "Save", exact: true }).click();
    await sheet.waitFor({ state: "detached" });
    const facts = await api.get("/device-models/facts?manufacturer=Dell%20Inc.&model=PowerEdge%20R760");
    await t.check("models: what was entered is what is known of it", facts.weight_kg === 28.6 && facts.max_watts === 1100 && facts.from.weight_kg === "own" && facts.from.height_u === "library", JSON.stringify(facts.from));
    // The word after the save leads to the devices that have another weight now.
    await page.getByRole("button", { name: /^Fill in \d device/ }).click();
    await t.check("models: the word after it leads to the devices that differ", await waitFor(() => sheet.getByText(/devices? with another weight/).isVisible()));
    await page.keyboard.press("Escape");
    // A device form offers it before the library, with the weight that was entered.
    await page.goto(`${t.base}/devices?add=1`);
    await sheet.getByLabel("Model", { exact: true }).fill("r76");
    const first = page.getByRole("option").first();
    await t.check("models: a new device is offered the ones here first", await waitFor(async () => /Dell PowerEdge R760[\s\S]*4 here, 2U, 28\.6 kg/.test(await first.innerText().catch(() => ""))), await first.innerText().catch(() => ""));
  });

  await t.step("a model of one's own with its ports", async () => {
    const { page } = await t.open("admin", "/models?add=1");
    const sheet = sheetOf(page);
    await sheet.getByLabel("Manufacturer").fill("Example Networks");
    await sheet.getByLabel("Model", { exact: true }).fill("EN-32Q");
    await sheet.getByRole("button", { name: "Enter ports" }).click();
    await sheet.getByLabel("Names").fill("Ethernet[1-32]");
    await t.check("models: the form counts the ports as they are typed", await waitFor(() => sheet.getByText("32 ports").isVisible()));
    await sheet.getByLabel("Names").fill("Ethernet[32-1]");
    await sheet.getByRole("button", { name: "Create", exact: true }).click();
    await t.check("models: names that count down are refused at their field", await waitFor(async () => (await sheet.locator(".error-text").count()) === 1), await sheet.innerText());
    await sheet.getByLabel("Names").fill("Ethernet[1-32]");
    await sheet.getByRole("button", { name: "Create", exact: true }).click();
    await sheet.waitFor({ state: "detached" });
    const kept = (await api.get("/device-models?q=EN-32Q")).items[0];
    await t.check("models: it is in the list with no device yet", kept?.devices === 0 && kept.own.ports[0].names === "Ethernet[1-32]", JSON.stringify(kept?.own));
  });

  await t.step("a cable at a port of the model", async () => {
    const { page } = await t.open("admin", `/devices/${leaf.id}/network`);
    const port = page.locator('tr[data-port="Ethernet1/7"]');
    await port.waitFor();
    await port.hover();
    await port.getByRole("button", { name: "Add cable Ethernet1/7" }).click();
    const sheet = sheetOf(page);
    await t.check("models: the cable's form has the port", await waitFor(async () => (await sheet.locator("input").evaluateAll((all) => all.map((i) => i.value))).includes("Ethernet1/7")));
    // The other end is picked out of its device's list, which has the model's ports too.
    await api.post("/cables", { kind: "dac", status: "connected", a: { device_id: leaf.id, port: "Ethernet1/7" }, b: { device_id: made[0].id, port: "eth0" } });
    await page.keyboard.press("Escape");
    await t.check("models: a recorded cable stands at its port, among those of the model", await waitFor(async () => (await port.innerText()).includes("app01")) && (await page.locator("tr[data-port]").count()) > 50, String(await page.locator("tr[data-port]").count()));
  });

  await t.step("a row of new devices", async () => {
    const { page } = await t.open("admin", `/racks/${rack.id}`);
    await page.getByRole("button", { name: "Add device" }).first().click();
    const sheet = sheetOf(page);
    await sheet.getByRole("radio", { name: "Several devices" }).click();
    await sheet.getByLabel("Start name").fill("row-01");
    await sheet.getByLabel("How many").fill("3");
    await sheet.getByLabel("Model", { exact: true }).fill("r660xs");
    await page.getByRole("option", { name: /Dell PowerEdge R660xs/ }).first().click();
    await t.check("models: the row says what the model brought", await waitFor(() => sheet.getByText(/^Filled in from the library: 1U/).isVisible()));
    await sheet.getByRole("button", { name: "Add 3 devices" }).click();
    await t.check("models: each of the row has it", await waitFor(async () => {
      const d = await named("row-03");
      return d && d.height_u === 1 && d.weight_kg > 10 && d.power_inlets === 2 && d.recorded_manufacturer === "Dell";
    }), JSON.stringify(await named("row-03")));
  });

  await t.step("a sheet that names models alone", async () => {
    const { page } = await t.open("admin", "/import");
    await page.getByRole("button", { name: "Import a spreadsheet" }).click();
    const sheet = sheetOf(page);
    await sheet.locator("input[type=file]").setInputFiles({ name: "new.csv", mimeType: "text/csv", buffer: Buffer.from("name,manufacturer,model\nsh-1,HPE,ProLiant DL360 Gen10\nsh-2,HPE,ProLiant DL360 Gen10\nsh-3,Nobody,X\n") });
    await sheet.getByRole("button", { name: "Next" }).click();
    const said = sheet.getByText(/HPE ProLiant DL360 Gen10/).last();
    await t.check("models: the check says what the devices get by their model", await waitFor(async () => /2 devices: 13/.test(await said.innerText().catch(() => ""))), await sheet.innerText());
    await sheet.getByRole("button", { name: "Import", exact: true }).click();
    await t.check("models: and the import fills it in", await waitFor(async () => {
      const d = await named("sh-2");
      return d && d.height_u === 1 && d.weight_kg > 10 && (await named("sh-3")).weight_kg == null;
    }), JSON.stringify(await named("sh-2")));
  });

  await t.step("a viewer reads a model", async () => {
    const { page } = await t.open("vera", "/models");
    const row = page.locator("table tbody tr", { hasText: "PowerEdge R760" });
    await row.waitFor();
    await t.check("models: a viewer has no way to change one", (await page.getByRole("button", { name: /^Fill in|^Add model/ }).count()) === 0);
    await row.click();
    const sheet = sheetOf(page);
    await t.check("models: and reads what is known of it", await waitFor(() => sheet.getByText("28.6 kg").isVisible()) && (await sheet.locator("input").count()) === 0, await sheet.innerText());
    await page.keyboard.press("Escape");
    // Sorted by the weight, the search and the filter are in the address, as a link sent to someone has them.
    await page.getByRole("button", { name: "Weight" }).click();
    await page.getByLabel("Search by manufacturer, model, part number").fill("dell");
    await t.check("models: the order and the search are in the address", await waitFor(() => page.url().includes("sort=-weight") && page.url().includes("q=dell")), page.url());
    const file = await fetch(`${t.base}/api/v1/device-models/export?format=csv&q=dell`, { headers: { Cookie: api.cookie } });
    const text = await file.text();
    await t.check("models: the file has the models that were searched for", file.ok && text.includes("PowerEdge R760") && !text.includes("EN-32Q"), text.slice(0, 200));
  });
}
