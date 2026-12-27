// The custom fields as people meet them: nothing of them anywhere while there are none, a field defined with its choices
// and filled in on a device and on a rack, the list with it as a column and a filter that a saved view keeps, a search
// that finds a value, many devices at once, two devices beside each other, two people in one form, a choice with another
// name and one that is left out, an alert channel that picks by one, and a field that is deleted.
import { device, place, sleep, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { room, rack } = await place(api);
  const made = [];
  for (let i = 1; i <= 6; i++) made.push(await api.post("/devices", device(`cn0${i}`, { rack_id: rack.id, position_u: i * 2 })));
  const [one, two] = made;
  await user(api, "olive", "operator");
  await user(api, "vera", "viewer");
  const sheet = (page) => page.locator("aside[role=dialog]");
  const fieldsOf = async (id) => (await api.get(`/devices/${id}`)).fields ?? {};
  const edit = async (page) => {
    await page.locator("main").getByRole("button", { name: /^Edit( rack)?$/ }).first().click();
    await sheet(page).waitFor();
  };
  // pick takes an answer in a list that opens under its field, which is named with what is picked in it now.
  const pick = async (page, within, label, option) => {
    await within.getByLabel(new RegExp(`^${label}(:.*)?$`)).click();
    await page.getByRole("option", { name: option, exact: true }).click();
  };

  await t.step("nothing of them while there are none", async () => {
    const { page } = await t.open("admin", "/devices");
    await page.locator("table tbody tr").first().waitFor();
    await t.check("fields: the list of devices has no way to them", (await page.getByText("Custom fields").count()) === 0);
    await page.goto(`${t.base}/devices/${one.id}`);
    await edit(page);
    await t.check("fields: neither has the page of a device or its form", (await page.getByText("Custom fields").count()) === 0);
    await page.goto(`${t.base}/fields`);
    await t.check("fields: the page says what they are for", await waitFor(() => page.getByText("a cost center, a contract, a security level", { exact: false }).isVisible()));
  });

  await t.step("one is defined with its choices", async () => {
    const { page } = await t.open("admin", "/fields");
    await page.locator("main").getByRole("button", { name: "Add field" }).click();
    const s = sheet(page);
    const add = s.getByRole("button", { name: "Create", exact: true });
    await s.getByLabel("Name", { exact: true }).fill("Cost Center");
    await t.check("fields: the key follows the name", (await s.getByLabel("Key", { exact: true }).inputValue()) === "cost_center", await s.getByLabel("Key", { exact: true }).inputValue());
    await s.getByLabel("Key", { exact: true }).fill("Cost Center");
    await t.check("fields: a key that is none is said at its field, and cannot be saved", (await add.isDisabled()) && (await s.locator(".error-text").innerText()).startsWith("Lower-case letters"));
    await s.getByLabel("Key", { exact: true }).fill("cost_center");
    await pick(page, s, "Kind", "Choice");
    await t.check("fields: a choice needs something to pick", await add.isDisabled());
    // A column of a sheet, pasted into the first line, is a line each.
    // Copied with the keys, as a person does: Firefox gives an event that a script made nothing to paste.
    await page.evaluate(() => {
      const from = Object.assign(document.createElement("textarea"), { id: "copied", value: "CC-1000\nCC-1100\nCC-1200\n" });
      document.querySelector("aside[role=dialog]").append(from);
      from.select();
    });
    await page.keyboard.press("ControlOrMeta+c");
    await page.evaluate(() => document.getElementById("copied").remove());
    await s.getByLabel("Choice 1", { exact: true }).focus();
    await page.keyboard.press("ControlOrMeta+v");
    await t.check("fields: a pasted list is a choice for each line", await waitFor(async () => (await s.getByLabel(/^Choice \d+$/).count()) === 3), `${await s.getByLabel(/^Choice \d+$/).count()} lines`);
    await s.getByRole("checkbox", { name: "Racks" }).check();
    await add.click();
    const stored = await waitFor(async () => (await api.get("/fields")).items[0]);
    await t.check("fields: it is kept as it was filled in", stored?.key === "cost_center" && stored.kind === "choice" && stored.choices.join() === "CC-1000,CC-1100,CC-1200" && stored.targets.join() === "device,rack", JSON.stringify(stored));
    // The same key once more is refused beside its field.
    await sheet(page).waitFor({ state: "detached" });
    await page.locator("main").getByRole("button", { name: "Add field" }).click();
    await s.getByLabel("Name", { exact: true }).fill("Center of cost");
    await s.getByLabel("Key", { exact: true }).fill("cost_center");
    await add.click();
    await t.check("fields: a key that is taken is said at its field", await waitFor(() => s.getByText("Another field has this key.").isVisible()));
  });
  for (const [key, name, kind, x] of [
    ["contract", "Contract", "text", {}],
    ["rent", "Rent", "number", { unit: "USD" }],
    ["installed_on", "Installed", "date", {}],
    ["leased", "Leased", "boolean", {}],
    ["runbook", "Runbook", "link", { targets: ["device", "rack"] }],
  ])
    await api.post("/fields", { key, name, kind, targets: ["device"], ...x });

  await t.step("they are filled in on a device", async () => {
    const { page } = await t.open("olive", `/devices/${one.id}`);
    await edit(page);
    const s = sheet(page);
    await pick(page, s, "Cost Center", "CC-1100");
    await s.getByLabel("Contract", { exact: true }).fill("C-2026-118");
    await s.getByLabel("Rent", { exact: false }).first().fill("1240.5");
    await s.getByLabel("Installed", { exact: true }).fill("2026-03-02");
    await pick(page, s, "Leased", "Yes");
    await s.getByLabel("Runbook", { exact: true }).fill("wiki.example.com/cn01");
    await s.getByRole("button", { name: "Save", exact: true }).click();
    await t.check("fields: an address that is none is said at its field", await waitFor(() => s.getByText("Write an address that begins with", { exact: false }).isVisible()), await s.locator(".error-text").allInnerTexts().then((x) => x.join("|")));
    await s.getByLabel("Runbook", { exact: true }).fill("https://wiki.example.com/cn01");
    await s.getByRole("button", { name: "Save", exact: true }).click();
    const want = { cost_center: "CC-1100", contract: "C-2026-118", rent: 1240.5, installed_on: "2026-03-02", leased: true, runbook: "https://wiki.example.com/cn01" };
    await t.check("fields: the form keeps each as what it is", await waitFor(async () => Object.entries(want).every(async ([k, v]) => (await fieldsOf(one.id))[k] === v) && (await fieldsOf(one.id)).runbook === want.runbook), JSON.stringify(await fieldsOf(one.id)));
    const link = page.locator("main").getByRole("link", { name: /wiki\.example\.com/ });
    await t.check("fields: the page of the device has them, and the address is a way to it", (await waitFor(() => link.isVisible())) && (await link.getAttribute("href")) === want.runbook && (await page.locator("main").getByText("1,240.5 USD").isVisible()));
    // One that is emptied is gone, and the others stay.
    await edit(page);
    await s.getByLabel("Contract", { exact: true }).fill("");
    await s.getByRole("button", { name: "Save", exact: true }).click();
    await t.check("fields: one that is emptied is taken away alone", await waitFor(async () => !("contract" in (await fieldsOf(one.id))) && (await fieldsOf(one.id)).cost_center === "CC-1100"), JSON.stringify(await fieldsOf(one.id)));
    await api.put(`/devices/${one.id}`, { ...device("cn01", { rack_id: rack.id, position_u: 2 }), fields: { ...want } }, (await api.get(`/devices/${one.id}`)).version);
    await page.goto(`${t.base}/devices/${one.id}/history`);
    await t.check("fields: the history has the change by its name", await waitFor(() => page.locator("main").getByText("Contract", { exact: true }).first().isVisible()));
  });

  await t.step("two people in the form of one device", async () => {
    const { page } = await t.open("olive", `/devices/${two.id}`);
    await edit(page);
    const s = sheet(page);
    await s.getByLabel("Contract", { exact: true }).fill("MINE");
    const now = await api.get(`/devices/${two.id}`);
    await api.put(`/devices/${two.id}`, { ...device("cn02", { rack_id: rack.id, position_u: 4 }), fields: { cost_center: "CC-1200" } }, now.version);
    await s.getByRole("button", { name: "Save", exact: true }).click();
    const both = async () => {
      const v = await fieldsOf(two.id);
      return v.contract === "MINE" && v.cost_center === "CC-1200";
    };
    // Changed in different fields, both are kept, with a question first or without.
    if (!(await waitFor(both, 2500))) {
      const again = page.getByRole("button", { name: /Save|Keep/ }).last();
      await again.click().catch(() => {});
    }
    await t.check("fields: what each of them filled in is kept", await waitFor(both), JSON.stringify(await fieldsOf(two.id)));
  });

  await t.step("a rack has those of racks", async () => {
    const { page } = await t.open("olive", `/racks/${rack.id}`);
    await edit(page);
    const s = sheet(page);
    await t.check("fields: a field of devices alone is not in its form", (await waitFor(async () => (await s.getByLabel("Cost Center", { exact: true }).count()) === 1)) && (await s.getByLabel("Contract", { exact: true }).count()) === 0);
    await pick(page, s, "Cost Center", "CC-1000");
    await s.getByRole("button", { name: "Save", exact: true }).click();
    await t.check("fields: the rack keeps it", await waitFor(async () => (await api.get(`/racks/${rack.id}`)).fields?.cost_center === "CC-1000"));
    await t.check("fields: and its page says it", await waitFor(() => page.locator("main").getByText("CC-1000").first().isVisible()));
    await page.goto(`${t.base}/racks?cols=cost_center&field=cost_center%3DCC-1000`);
    await t.check("fields: the list of racks has it as a column", await waitFor(async () => (await page.locator("table tbody tr").count()) === 1 && (await page.locator("table").getByRole("cell", { name: "CC-1000", exact: true }).isVisible())));
  });

  await t.step("a column and a filter, kept with a view", async () => {
    const { page } = await t.open("olive", "/devices");
    const rows = page.locator("main table tbody tr");
    await waitFor(async () => (await rows.count()) === 6);
    await page.getByRole("button", { name: "Columns and filters" }).click();
    const s = sheet(page);
    await s.getByRole("checkbox", { name: "Column Cost Center" }).check();
    await s.getByRole("checkbox", { name: "Column Rent" }).check();
    await pick(page, s, "Filter by Cost Center", "Filled in");
    await s.getByRole("button", { name: "Done" }).click();
    await t.check("fields: the list has the columns and those that are filled in", await waitFor(async () => (await rows.count()) === 2 && (await page.getByRole("columnheader", { name: "Cost Center" }).isVisible()) && (await page.locator("table").getByRole("cell", { name: "1,240.5 USD", exact: true }).isVisible())), (await rows.allInnerTexts()).join("|"));
    await page.getByRole("columnheader", { name: "Cost Center" }).getByRole("button").click();
    const first = async () => (await rows.first().innerText()).slice(0, 40);
    await t.check("fields: a press on the head of the column sorts by it", await waitFor(async () => page.url().includes("sort=field.cost_center") && (await first()).includes("cn01")), `${page.url()} ${await first()}`);
    // One column leaves room for the readings on a common screen, and what the list is sorted by has its column always.
    const heads = (name) => page.getByRole("columnheader", { name, exact: true });
    const was = page.viewportSize();
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(`${t.base}/devices?cols=cost_center`);
    await t.check("fields: with one of them the readings stay on a screen of 1440", await waitFor(async () => (await heads("Cost Center").isVisible()) && (await heads("CPU").isVisible())));
    await page.goto(`${t.base}/devices?cols=cost_center,rent,contract&sort=-memory`);
    await t.check("fields: with three of them the one that is sorted by stays", await waitFor(async () => (await heads("Rent").isVisible()) && (await heads("Memory").isVisible()) && !(await heads("CPU").isVisible())));
    await page.setViewportSize(was);
    await page.goto(`${t.base}/devices?cols=cost_center,rent&field=cost_center!%3D&sort=field.cost_center`);
    await waitFor(async () => (await rows.count()) === 2);
    await page.getByRole("button", { name: "Save as view" }).click();
    const dialog = page.getByRole("alertdialog");
    await dialog.getByLabel("Name").fill("With a cost center");
    await dialog.getByRole("button", { name: "Save", exact: true }).click();
    await dialog.waitFor({ state: "detached" });
    await page.goto(`${t.base}/devices`);
    await page.getByRole("navigation", { name: "Saved views" }).getByRole("link", { name: "With a cost center" }).click();
    await t.check("fields: a saved view has the filter and the columns", await waitFor(async () => (await rows.count()) === 2 && (await page.getByRole("columnheader", { name: "Rent" }).isVisible())), page.url());
    await page.getByRole("button", { name: "Remove the filter Cost Center" }).click();
    await t.check("fields: the filter goes by its cross and the columns stay", await waitFor(async () => (await rows.count()) === 6 && (await page.getByRole("columnheader", { name: "Rent" }).isVisible())), page.url());
    // More than a number, typed in the sheet, with the sheet still open.
    await page.getByRole("button", { name: "Columns and filters" }).click();
    await pick(page, s, "Filter by Rent", "From");
    await s.getByRole("spinbutton", { name: "Filter by Rent" }).fill("2000");
    await t.check("fields: a number is asked for as it is typed", await waitFor(() => page.url().includes(encodeURIComponent("rent>=2000"))), page.url());
  });

  await t.step("a search finds a value", async () => {
    const { page } = await t.open("vera", "/");
    await page.locator("main h1").first().waitFor();
    await page.keyboard.press("/");
    await page.keyboard.type("CC-1200");
    const found = page.locator("[role=option], [data-found]").filter({ hasText: "cn02" }).first();
    await t.check("fields: a search for a value finds the device", await waitFor(() => found.isVisible()));
    await page.goto(`${t.base}/fields`);
    await t.check("fields: who may only look does not define them", (await waitFor(() => page.getByText("Your account does not have access to this page.").isVisible())) && (await page.getByRole("button", { name: "Add field" }).count()) === 0, page.url());
  });

  await t.step("many devices at once", async () => {
    const { page } = await t.open("olive", "/devices?cols=cost_center,contract");
    for (const n of ["cn03", "cn04", "cn05"]) await page.getByRole("checkbox", { name: `Select ${n}` }).check();
    await page.getByRole("button", { name: "Change", exact: true }).click();
    const d = page.getByRole("alertdialog");
    await pick(page, d, "Custom fields", "Cost Center");
    await pick(page, d, "Cost Center", "CC-1000");
    await d.getByRole("button", { name: "Apply" }).click();
    const all = async (key, v) => (await Promise.all([2, 3, 4].map(async (i) => (await fieldsOf(made[i].id))[key]))).every((x) => x === v);
    await t.check("fields: the three have the value", await waitFor(() => all("cost_center", "CC-1000")));
    // A value is taken away by its own switch; a field that was picked and left empty changes nothing.
    await page.getByRole("checkbox", { name: "Select cn05" }).check();
    await page.getByRole("button", { name: "Change", exact: true }).click();
    await pick(page, d, "Custom fields", "Cost Center");
    const idle = await d.getByRole("button", { name: "Apply" }).isDisabled();
    await d.getByText("Take the value away").click();
    await d.getByRole("button", { name: "Apply" }).click();
    await t.check("fields: a value is taken away only where that is said", idle && (await waitFor(async () => !(await fieldsOf(made[4].id)).cost_center)), `${idle}`);
    await api.post("/devices/bulk", { items: [{ id: made[4].id, version: (await api.get(`/devices/${made[4].id}`)).version }], set: { fields: { cost_center: "CC-1000" } } });
    await page.reload();
    // Tags, a role and a warranty in the same dialog, with one press: what is left alone stays.
    for (const n of ["cn03", "cn04"]) await page.getByRole("checkbox", { name: `Select ${n}` }).check();
    await page.getByRole("button", { name: "Change", exact: true }).click();
    await d.getByLabel("Add tags").fill("batch-7");
    await page.keyboard.press("Enter");
    await d.getByLabel("Warranty until").fill("2030-06-30");
    await d.getByRole("button", { name: "Apply" }).click();
    const two = await waitFor(async () => {
      const l = await Promise.all([2, 3].map((i) => api.get(`/devices/${made[i].id}`)));
      return l.every((x) => x.tags?.includes("batch-7") && x.warranty_ends === "2030-06-30") && l;
    });
    await t.check("fields: tags and a warranty are given to several from the list", !!two && (await all("cost_center", "CC-1000")), JSON.stringify((two || []).map((x) => [x.name, x.tags, x.warranty_ends])));
  });

  await t.step("two devices beside each other", async () => {
    const { page } = await t.open("vera", `/devices/compare?ids=${one.id},${two.id}&lines=all`);
    const line = page.getByRole("row").filter({ has: page.getByRole("rowheader", { name: "Cost Center", exact: true }) });
    await t.check("fields: the comparison has them by their names", (await waitFor(() => line.isVisible())) && (await line.innerText()).includes("CC-1100") && (await line.innerText()).includes("CC-1200"));
  });

  await t.step("an alert channel picks by one", async () => {
    const { page } = await t.open("admin", "/alerts");
    const hook = await api.post("/alert-channels", { name: "Cost", kind: "webhook", enabled: false, address: "https://alerts.example.com/hook", tell_ended: true, level: "warning", language: "en", only: { fields: ["cost_center=CC-1100"] } });
    await page.reload();
    await page.getByText("Cost", { exact: true }).first().click();
    const s = sheet(page);
    await t.check("fields: the channel says which", await waitFor(() => s.getByText("CC-1100").first().isVisible()));
    await s.getByLabel("Name", { exact: true }).fill("Cost centers");
    await s.getByRole("button", { name: "Save", exact: true }).click();
    await t.check("fields: a save of the channel keeps the condition", await waitFor(async () => {
      const c = (await api.get("/alert-channels")).items.find((x) => x.id === hook.id);
      return c.name === "Cost centers" && c.only?.fields?.join() === "cost_center=CC-1100";
    }), JSON.stringify((await api.get("/alert-channels")).items.find((x) => x.id === hook.id)?.only));
  });

  await t.step("a choice with another name, and one that is left out", async () => {
    const { page } = await t.open("admin", "/fields");
    await page.getByRole("button", { name: "Edit Cost Center" }).click();
    const s = sheet(page);
    await t.check("fields: the kind of one that is filled in is settled", await waitFor(() => s.getByLabel("Kind", { exact: true }).isDisabled()));
    await s.getByLabel("Choice 2", { exact: true }).fill("CC-1150");
    await s.getByRole("button", { name: "Save", exact: true }).click();
    await t.check("fields: a new name for a choice is on what had the old one", await waitFor(async () => (await fieldsOf(one.id)).cost_center === "CC-1150"));
    await t.check("fields: and in the channel that picks by it", await waitFor(async () => (await api.get("/alert-channels")).items[0].only.fields.join() === "cost_center=CC-1150"));
    await s.waitFor({ state: "detached" });
    await page.getByRole("button", { name: "Edit Cost Center" }).click();
    await waitFor(() => s.getByText("on 1 device").first().isVisible());
    await s.getByRole("button", { name: "Remove CC-1200" }).click();
    await s.getByRole("button", { name: "Save", exact: true }).click();
    const ask = page.getByRole("alertdialog");
    await t.check("fields: one that is picked on something is asked about with how many", await waitFor(() => ask.getByText("CC-1200: 1 device").isVisible()));
    await ask.getByRole("button", { name: "Save and take them away" }).click();
    await t.check("fields: what had it has nothing now", await waitFor(async () => !("cost_center" in (await fieldsOf(two.id)))), JSON.stringify(await fieldsOf(two.id)));
    // One that a channel picks by does not go: it would pick by nothing.
    await s.waitFor({ state: "detached" });
    await page.getByRole("button", { name: "Edit Cost Center" }).click();
    await waitFor(() => s.getByText("on 1 device").first().isVisible());
    await s.getByRole("button", { name: "Remove CC-1150" }).click();
    await s.getByRole("button", { name: "Save", exact: true }).click();
    await ask.getByRole("button", { name: "Save and take them away" }).click();
    await t.check("fields: one that a channel picks by stays, and the channel is named", await waitFor(() => page.getByText("Cost centers").first().isVisible()));
    await t.check("fields: and nothing was taken away", (await fieldsOf(one.id)).cost_center === "CC-1150");
  });

  await t.step("two people at the values of one field", async () => {
    const tier = await api.post("/fields", { key: "tier", name: "Tier", kind: "choice", unit: "", description: "", targets: ["device"], choices: ["daily", "weekly"] });
    const d = await api.get(`/devices/${one.id}`);
    await api.post("/devices/bulk", { items: [{ id: d.id, version: d.version }], set: { fields: { tier: "daily" } } });
    const { page } = await t.open("admin", "/fields");
    await page.getByRole("button", { name: "Edit Tier" }).click();
    const s = sheet(page);
    await s.getByLabel("Choice 2", { exact: true }).fill("each week");
    // Somebody else gives the other one a new name and adds a third.
    await api.put(`/fields/${tier.id}`, { key: "tier", name: "Tier", kind: "choice", unit: "", description: "", targets: ["device"], choices: ["every day", "weekly", "never"], renamed: { daily: "every day" } }, tier.version);
    await s.getByRole("button", { name: "Save", exact: true }).click();
    const ask = page.getByRole("alertdialog");
    await t.check("fields: a value that somebody else renamed is not asked to be taken away", await waitFor(() => ask.getByRole("button", { name: "Keep my changes" }).isVisible()), await ask.innerText().catch(() => ""));
    await ask.getByRole("button", { name: "Keep my changes" }).click({ timeout: 3000 }).catch(() => {});
    const now = async () => (await api.get(`/fields/${tier.id}`)).choices.join(", ");
    await t.check("fields: what each of them did to the values is so", await waitFor(async () => (await now()) === "every day, each week, never"), await now());
    await t.check("fields: and the device keeps its own", (await fieldsOf(one.id)).tier === "every day", JSON.stringify(await fieldsOf(one.id)));
    const last = await api.get(`/fields/${tier.id}`);
    await api.del(`/fields/${tier.id}?with_values=true`, last.version);
  });

  await t.step("a sheet fills them in", async () => {
    const { page } = await t.open("olive", "/import");
    await page.getByRole("button", { name: "Import a spreadsheet" }).click();
    const s = sheet(page);
    const file = (rows) => ({ name: "more.csv", mimeType: "text/csv", buffer: Buffer.from(["name,rack,position_u,Cost Center,field.contract", ...rows].join("\n")) });
    await s.locator("input[type=file]").setInputFiles(file(["cn09,RK1,20,CC-1150,C-9", "cn10,RK1,22,CC-9999,"]));
    const line = s.getByRole("row").filter({ has: page.getByRole("cell", { name: "Cost Center", exact: true }) });
    await t.check("fields: a column with the name of one is taken for it", (await waitFor(() => line.first().isVisible())) && (await line.first().getByRole("button").first().innerText()).includes("Cost Center"), await s.innerText());
    await s.getByRole("button", { name: "Next" }).click();
    await t.check("fields: a value that is no choice is said with its row and its field", (await waitFor(() => s.getByText("CC-9999").first().isVisible())) && (await s.getByRole("cell", { name: /row 3/i }).first().innerText()).includes("Cost Center"), (await s.innerText()).slice(0, 600));
    await t.check("fields: with what there is to pick from", await waitFor(() => s.getByText(/Not one of its choices\. There are: .*CC-1150/).first().isVisible()));
    await s.getByRole("button", { name: "Back" }).click();
    await s.getByRole("button", { name: "Back" }).click();
    await s.locator("input[type=file]").setInputFiles(file(["cn09,RK1,20,CC-1150,C-9"]));
    await s.getByRole("button", { name: "Next" }).click();
    await s.getByRole("button", { name: "Import", exact: true }).click();
    const cn09 = async () => (await api.get("/devices?q=cn09")).items[0]?.fields;
    await t.check("fields: the rest comes in with its values", await waitFor(async () => JSON.stringify(await cn09()) === JSON.stringify({ contract: "C-9", cost_center: "CC-1150" }), 10000), JSON.stringify(await cn09()));
  });

  await t.step("a field is deleted", async () => {
    const { page } = await t.open("admin", "/fields");
    await page.getByRole("button", { name: "Edit Rent" }).click();
    const s = sheet(page);
    await s.getByRole("button", { name: "Delete", exact: true }).click();
    const ask = page.getByRole("alertdialog");
    await ask.getByText("on 1 device", { exact: false }).waitFor();
    await ask.getByRole("textbox").fill("Rent");
    await ask.getByRole("button", { name: "Delete field" }).click();
    await t.check("fields: it is gone with its values", await waitFor(async () => !(await api.get("/fields")).items.some((f) => f.key === "rent") && !("rent" in (await fieldsOf(one.id)))));
    // A view with a column of it opens as if it had none.
    await page.goto(`${t.base}/devices?cols=rent,cost_center&sort=field.rent&field=${encodeURIComponent("rent>=5")}`);
    await t.check("fields: a list that was sorted and filtered by it opens without", await waitFor(async () => (await page.locator("main table tbody tr").count()) === 7 && (await page.getByRole("columnheader", { name: "Cost Center" }).isVisible())), page.url());
    await page.goto(`${t.base}/audit`);
    await t.check("fields: the record of changes has it by name", await waitFor(() => page.locator("main").getByText("Rent", { exact: true }).filter({ visible: true }).first().isVisible()));
    await sleep(200);
    await t.check("fields: no fault on the page", page.errors.length === 0, page.errors.join("|"));
  });
}
