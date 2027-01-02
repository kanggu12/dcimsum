// Forms in sheets: two people editing one thing, what the server refuses, and leaving a form
// while it saves or with changes in it.
import { device, place, sleep, user, waitFor } from "./lib.mjs";

export const apart = true;

export default async function (t) {
  const { api } = t;
  const { rack } = await place(api);
  const sheetOf = (page) => page.locator("aside[role=dialog]");
  const question = (page) => page.getByRole("alertdialog");

  // Someone else saves another field while the form is open: the two go together, and nobody is asked.
  await t.step("device form: two people at two fields", async () => {
    const d = await api.post("/devices", device("conflict-1", { rack_id: rack.id, position_u: 10 }));
    const { page } = await t.open("admin", `/devices/${d.id}`);
    await page.locator("main").getByRole("button", { name: "Edit", exact: true }).first().click();
    await sheetOf(page).getByLabel("Notes").fill("mine");
    const cur = await api.get(`/devices/${d.id}`);
    await api.put(`/devices/${d.id}`, device("conflict-1", { rack_id: rack.id, position_u: 10, recorded_serial: "THEIRS" }), cur.version);
    await sheetOf(page).getByRole("button", { name: "Save" }).click();
    await waitFor(async () => !(await sheetOf(page).isVisible()));
    await t.check("device form: it is said that the two were saved together", await waitFor(() => page.getByText("Saved together with what someone else saved meanwhile.").first().isVisible(), 3000));
    const now = await api.get(`/devices/${d.id}`);
    await t.check("device form: mine is saved and theirs stays", now.description === "mine" && now.recorded_serial === "THEIRS", `notes=${now.description} serial=${now.recorded_serial}`);
  });

  // Half of one person's place and half of another's is a place that nobody meant: that is asked.
  await t.step("device form: two people at one place", async () => {
    const d = await api.post("/devices", device("conflict-2", { rack_id: rack.id, position_u: 20 }));
    const other = await api.post("/racks", { room_id: rack.room_id, name: "OTHER", x_mm: 3600, y_mm: 600, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" });
    const { page } = await t.open("admin", `/devices/${d.id}`);
    await page.locator("main").getByRole("button", { name: "Edit", exact: true }).first().click();
    await sheetOf(page).getByLabel(/^Position/).first().fill("30");
    await api.put(`/devices/${d.id}`, device("conflict-2", { rack_id: other.id, position_u: 20 }), (await api.get(`/devices/${d.id}`)).version);
    await sheetOf(page).getByRole("button", { name: "Save" }).click();
    await t.check("device form: a place that both changed is asked about", await waitFor(() => question(page).getByRole("button", { name: "Keep my changes" }).isVisible(), 4000));
    await t.check("device form: and nothing is saved until then", (await api.get(`/devices/${d.id}`)).rack_id === other.id && (await api.get(`/devices/${d.id}`)).position_u === 20);
    await page.context().close();
  });

  // An address in use is said with the device that has it, which opens beside the form.
  await t.step("device form: an address in use", async () => {
    const has = await api.post("/devices", device("has-it", { host_ip: "192.0.2.77" }));
    const d = await api.post("/devices", device("wants-it"));
    const { page } = await t.open("admin", `/devices/${d.id}`);
    await page.locator("main").getByRole("button", { name: "Edit", exact: true }).first().click();
    await sheetOf(page).getByLabel("Host address").fill("192.0.2.77");
    await sheetOf(page).getByRole("button", { name: "Save" }).click();
    const link = sheetOf(page).locator(".error-text a");
    const told = await waitFor(() => link.isVisible());
    await t.check("device form: an address in use names the device that has it", told && (await link.innerText()) === "has-it" && (await link.getAttribute("href")) === `/devices/${has.id}` && (await link.getAttribute("target")) === "_blank", told ? await sheetOf(page).locator(".error-text").first().innerText() : "no link");
    await t.check("device form: it is said once", (await sheetOf(page).getByText("has-it").count()) === 1, String(await sheetOf(page).getByText("has-it").count()));
  });

  await t.step("user form: two people at two fields", async () => {
    await user(api, "olive", "operator");
    const olive = (await api.get("/users")).items.find((u) => u.username === "olive");
    const { page } = await t.open("admin", "/users");
    await page.locator("tbody tr").filter({ hasText: "olive" }).click();
    const save = sheetOf(page).getByRole("button", { name: "Save" });
    const before = await save.isDisabled();
    await sheetOf(page).getByLabel("Display name").fill("Olive Mine");
    await t.check("user form: there is nothing to save before something is changed", before && (await save.isEnabled()));
    await api.put(`/users/${olive.id}`, { display_name: "", role: "viewer", disabled: false }, olive.version);
    await sheetOf(page).getByRole("button", { name: "Save" }).click();
    await waitFor(async () => !(await sheetOf(page).isVisible()));
    const now = (await api.get("/users")).items.find((u) => u.username === "olive");
    await t.check("user form: mine is saved and theirs stays", now.display_name === "Olive Mine" && now.role === "viewer", `name=${now.display_name} role=${now.role}`);
  });

  await t.step("rack form: keep my changes", async () => {
    const { page } = await t.open("admin", `/racks/${rack.id}`);
    await page.getByRole("button", { name: "Edit rack" }).click();
    await sheetOf(page).getByLabel("Notes").fill("mine");
    const cur = await api.get(`/racks/${rack.id}`);
    const input = { room_id: cur.room_id, name: cur.name, row_label: "THEIRS", x_mm: cur.x_mm, y_mm: cur.y_mm, rotation: cur.rotation, width_mm: cur.width_mm, depth_mm: cur.depth_mm, height_u: cur.height_u, status: cur.status, power_budget_w: cur.power_budget_w ?? null, description: "theirs", tags: cur.tags ?? [] };
    await api.put(`/racks/${rack.id}`, input, cur.version);
    await sheetOf(page).getByRole("button", { name: "Save" }).click();
    // Escape on the question keeps the form and what was typed in it.
    await question(page).waitFor();
    await page.keyboard.press("Escape");
    await sleep(300);
    const kept = (await sheetOf(page).isVisible()) && (await sheetOf(page).getByLabel("Notes").innerText()) === "mine";
    await t.check("rack form: Escape on the conflict question keeps the form", kept);
    if (!kept) return;
    await sheetOf(page).getByRole("button", { name: "Save" }).click();
    await question(page).getByRole("button", { name: "Keep my changes" }).click();
    await waitFor(async () => !(await sheetOf(page).isVisible()));
    const now = await api.get(`/racks/${rack.id}`);
    await t.check("rack form: keep my changes saves mine and keeps theirs", now.description === "mine" && now.row_label === "THEIRS", `notes=${now.description} row=${now.row_label}`);
  });

  // A field the server refuses is said where the person sees it, whatever field it is. The rack
  // that goes away while the form is open is there when the page loads.
  const gone = await api.post("/racks", { room_id: rack.room_id, name: "GONE", x_mm: 2400, y_mm: 600, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" });
  const { page } = await t.open("admin", "/devices");
  await page.getByRole("heading", { name: "Devices" }).waitFor();
  async function refused(label, fill) {
    await page.getByRole("button", { name: "Add device" }).first().click();
    const sheet = sheetOf(page);
    await sheet.getByLabel("Name", { exact: true }).fill("refused-" + label.replace(/\W+/g, "-"));
    await fill(sheet);
    const answer = page.waitForResponse((r) => r.url().includes("/api/v1/devices") && r.request().method() === "POST");
    await sheet.getByRole("button", { name: "Create" }).click();
    const r = await answer;
    await sleep(300);
    const said = await sheet.evaluate((el) => [...el.querySelectorAll(".error-text,[role=alert],div:has(> .dot-bad)")].map((e) => e.textContent.trim()).filter(Boolean).join(" | "));
    await t.check(`device form: ${label} is said`, r.status() === 422 && said !== "", `HTTP ${r.status()}, shown "${said}"`);
    await page.keyboard.press("Escape");
    const leave = question(page).getByRole("button", { name: "Leave" });
    if (await leave.isVisible().catch(() => false)) await leave.click();
    await sheet.waitFor({ state: "hidden" });
  }
  await t.step("device form: interval", () => refused("an interval under 5 minutes", (s) => s.getByLabel("Collection interval").fill("1")));
  await t.step("device form: asset tag", () => refused("an asset tag over its length", (s) => s.getByLabel("Asset tag").fill("x".repeat(400))));
  await t.step("device form: rack gone", () =>
    refused("a rack deleted while the form was open", async (s) => {
      await s.getByLabel("Rack", { exact: true }).click();
      await page.getByRole("option", { name: /GONE/ }).click();
      await api.del(`/racks/${gone.id}`, gone.version);
    }),
  );

  // Enter in a field does what the main button does, and nothing while the button is off.
  await t.step("device form: Enter", async () => {
    await page.getByRole("button", { name: "Add device" }).first().click();
    const sheet = sheetOf(page);
    await sheet.getByLabel("Serial").press("Enter");
    const stays = await sheet.isVisible();
    await sheet.getByLabel("Name", { exact: true }).fill("by-enter");
    await sheet.getByLabel("Name", { exact: true }).press("Enter");
    await waitFor(() => page.url().match(/\/devices\/\d+$/));
    await t.check("device form: Enter in a field creates it", stays && (await api.get("/devices?q=by-enter")).total === 1, page.url());
    await page.goto(`${t.base}/devices`);
    await page.getByRole("heading", { name: "Devices" }).waitFor();
  });

  // An emptied number field is not sent as 0: the device takes the usual port.
  await t.step("device form: empty port", async () => {
    await page.getByRole("button", { name: "Add device" }).first().click();
    const sheet = sheetOf(page);
    await sheet.getByLabel("Name", { exact: true }).fill("empty-port");
    await sheet.getByLabel("SSH port", { exact: true }).fill("");
    await sheet.getByRole("button", { name: "Create" }).click();
    await waitFor(() => page.url().match(/\/devices\/\d+$/));
    const list = await api.get("/devices?q=empty-port");
    await t.check("device form: an empty SSH port saves the usual port", list.items[0]?.ssh_port === 22, `stored ${JSON.stringify(list.items.map((x) => x.ssh_port))}`);
  });

  // Leaving while the save is on its way: no question that says nothing was saved, and the page
  // goes where the person went, not where the answer would have taken it.
  await t.step("device form: leave while saving", async () => {
    const { page } = await t.open("admin", "/devices");
    await page.getByRole("heading", { name: "Devices" }).waitFor();
    await page.route(/\/api\/v1\/devices(\?.*)?$/, async (route) => {
      if (route.request().method() === "POST") await sleep(1500);
      await route.continue();
    });
    await page.getByRole("button", { name: "Add device" }).first().click();
    await sheetOf(page).getByLabel("Name", { exact: true }).fill("slow-save");
    await sheetOf(page).getByRole("button", { name: "Create" }).click();
    await sleep(200);
    await page.keyboard.press("Escape");
    await sleep(200);
    const asked = await question(page).isVisible().catch(() => false);
    await t.check("device form: Escape while saving does not ask to leave unsaved", !asked);
    if (asked) await question(page).getByRole("button", { name: "Leave" }).click();
    await sleep(2500);
    await t.check("device form: the saved device opens after a save that was not left", /\/devices\/\d+$/.test(page.url()), page.url());
  });
  await t.step("device form: go elsewhere while saving", async () => {
    const { page } = await t.open("admin", "/devices");
    await page.getByRole("heading", { name: "Devices" }).waitFor();
    await page.route(/\/api\/v1\/devices(\?.*)?$/, async (route) => {
      if (route.request().method() === "POST") await sleep(1500);
      await route.continue();
    });
    await page.getByRole("button", { name: "Add device" }).first().click();
    await sheetOf(page).getByLabel("Name", { exact: true }).fill("slow-save-2");
    await sheetOf(page).getByRole("button", { name: "Create" }).click();
    await sleep(200);
    await page.locator("header").getByRole("link", { name: "Cables" }).click();
    await sleep(3000);
    await t.check("device form: a link pressed while saving wins over the answer", page.url().endsWith("/cables"), page.url());
  });
  await t.step("device page: back while deleting", async () => {
    const d = await api.post("/devices", device("slow-delete"));
    const { page } = await t.open("admin", "/cables");
    // The device page is opened from the app's search, so that Back stays in the app.
    await page.getByRole("heading", { name: "Cables" }).waitFor();
    await page.locator("body").click({ position: { x: 5, y: 300 } });
    await page.keyboard.press("/");
    await page.getByRole("textbox", { name: "Search or jump to" }).fill("slow-delete");
    await page.getByRole("option", { name: /slow-delete/ }).click();
    await page.waitForURL(new RegExp(`/devices/${d.id}$`));
    await page.getByRole("button", { name: "More", exact: true }).click();
    await page.getByRole("menuitem", { name: "Delete" }).click();
    await page.route("**/api/v1/devices/delete", async (route) => {
      await sleep(1500);
      await route.continue();
    });
    const dlg = question(page);
    await dlg.locator("input").fill("slow-delete");
    await dlg.getByRole("button", { name: "Delete" }).click();
    await sleep(200);
    const cancel = dlg.getByRole("button", { name: "Cancel" });
    await t.check("device page: cancel is off while the delete is on its way", await cancel.isDisabled().catch(() => true));
    // Closed by Escape now, whether it was deleted would never be said.
    await page.keyboard.press("Escape");
    await sleep(300);
    await t.check("device page: Escape does not close the question while the delete is on its way", await dlg.isVisible());
    await page.goBack();
    await sleep(3000);
    await t.check("device page: an answer after going back does not move the page", page.url().endsWith("/cables"), page.url());
  });

  // A form with changes asks before a link or the back button takes the page away. The list is
  // opened by the app's own link, so that Back stays in the app (a back across two loads of the
  // page is the browser's, which no page can hold).
  await t.step("device form: leaving by a link or back", async () => {
    const { page } = await t.open("admin", "/cables");
    await page.locator("header").getByRole("link", { name: "Devices" }).click();
    await page.getByRole("heading", { name: "Devices" }).waitFor();
    await page.getByRole("button", { name: "Add device" }).first().click();
    await sheetOf(page).getByLabel("Name", { exact: true }).fill("typed-not-saved");
    await page.locator("header").getByRole("link", { name: "Cables" }).click();
    await sleep(500);
    const asked = await question(page).isVisible().catch(() => false);
    await t.check("device form: a header link asks first", asked && page.url().endsWith("/devices") && (await sheetOf(page).isVisible()), page.url());
    if (asked) await question(page).getByRole("button", { name: "Keep editing" }).click();
    await sleep(200);
    await page.goBack();
    await sleep(500);
    const askedBack = await question(page).isVisible().catch(() => false);
    await t.check("device form: the back button asks first", askedBack && page.url().endsWith("/devices"), page.url());
    if (askedBack) {
      await question(page).getByRole("button", { name: "Leave" }).click();
      await sleep(500);
      await t.check("device form: leave goes where the person went", page.url().endsWith("/cables") && !(await sheetOf(page).isVisible()), page.url());
    }
  });

  // Signing out takes every page away, a form with changes too: it asks first, as a link does.
  await t.step("device form: signing out", async () => {
    const { page } = await t.open("admin", "/devices");
    await page.getByRole("heading", { name: "Devices" }).waitFor();
    await page.getByRole("button", { name: "Add device" }).first().click();
    await sheetOf(page).getByLabel("Name", { exact: true }).fill("typed-before-signing-out");
    await page.getByRole("button", { name: "Your account" }).click();
    await page.getByRole("button", { name: "Sign out" }).click();
    await sleep(500);
    const asked = await question(page).isVisible().catch(() => false);
    const signedIn = (await page.context().request.get(t.base + "/api/v1/auth/me")).ok();
    await t.check("device form: signing out with changes asks first", asked && signedIn, `asked=${asked}, still signed in=${signedIn}`);
    if (!asked) return;
    await question(page).getByRole("button", { name: "Keep editing" }).click();
    await sleep(300);
    const kept = await sheetOf(page).getByLabel("Name", { exact: true }).inputValue().catch(() => "");
    await t.check("device form: staying keeps the form and what was typed", kept === "typed-before-signing-out", `"${kept}"`);
    await page.getByRole("button", { name: "Your account" }).click();
    await page.getByRole("button", { name: "Sign out" }).click();
    await question(page).getByRole("button", { name: "Leave" }).click();
    const out = await waitFor(async () => !(await page.context().request.get(t.base + "/api/v1/auth/me")).ok(), 4000);
    await t.check("device form: leaving signs out", out);
  });

  // The next of several has nothing that only one device can have. The address that SNMP is asked at was kept, and the second
  // switch showed what the first one read.
  await t.step("device form: the next one", async () => {
    const { page } = await t.open("admin", "/devices");
    await page.getByRole("button", { name: "Add device" }).first().click();
    const s = sheetOf(page);
    const model = async (name) => {
      await s.getByLabel("Model", { exact: true }).fill(name);
      await page.keyboard.press("Tab");
    };
    await s.getByLabel("Name", { exact: true }).fill("next-01");
    await s.getByLabel("Manufacturer", { exact: true }).fill("Dell");
    await model("PowerEdge R760");
    const brought = await waitFor(async () => (await s.getByLabel("Height", { exact: true }).inputValue()) === "2");
    await s.getByRole("switch", { name: /SNMP/ }).or(s.getByText("SNMP", { exact: true })).first().click();
    await s.getByLabel("SNMP address").fill("192.0.2.71");
    await s.getByRole("button", { name: "Save and add another" }).click();
    await waitFor(async () => (await s.getByLabel("Name", { exact: true }).inputValue()) === "next-02");
    const address = await s.getByLabel("SNMP address").inputValue();
    // Of the same model, and of another that nobody knows.
    const same = await s.getByLabel("Height", { exact: true }).inputValue();
    await model("Nobody-knows-1");
    await waitFor(async () => (await s.getByLabel("Weight", { exact: true }).inputValue()) === "");
    const other = [await s.getByLabel("Height", { exact: true }).inputValue(), await s.getByLabel("Weight", { exact: true }).inputValue()];
    await t.check("device form: the next device has no SNMP address of the last one", address === "", `"${address}"`);
    await t.check("device form: it is of the same model, whose size goes with it", brought && same === "2" && other.join() === "1,", `${same}, then ${other.join(" and ")}`);
    await s.getByRole("button", { name: "Create" }).click();
    await waitFor(async () => !(await s.isVisible()));
    const made = (await api.get("/devices?q=next-0&limit=10")).items.map((d) => [d.name, d.snmp_address ?? null, d.height_u]);
    await t.check("device form: both are stored so", JSON.stringify(made) === JSON.stringify([["next-01", "192.0.2.71", 2], ["next-02", null, 1]]), JSON.stringify(made));
  });

  // Somebody else saves what a sheet is open of, with nothing typed in it: that is no change of the one who looks at it.
  await t.step("network and team forms: somebody else saves", async () => {
    const net = await api.post("/prefixes", { cidr: "198.51.100.0/24", name: "hosts" });
    const team = await api.post("/teams", { name: "Storage" });
    for (const [path, what, change] of [
      [`/ip/${net.id}`, "network", () => api.put(`/prefixes/${net.id}`, { cidr: "198.51.100.0/24", name: "hosts", vlan: 77 }, net.version)],
      [`/teams/${team.id}`, "team", () => api.put(`/teams/${team.id}`, { name: "Storage", description: "theirs", members: [], groups: [], places: [] }, team.version)],
    ]) {
      const { page } = await t.open("admin", path);
      await page.getByRole("main").getByRole("button", { name: /^Edit/ }).first().click();
      const save = sheetOf(page).getByRole("button", { name: "Save" });
      await save.waitFor();
      const read = page.waitForResponse((r) => r.url().includes(path.startsWith("/ip") ? "/prefixes" : "/teams") && r.request().method() === "GET", { timeout: 8000 });
      await change();
      await read;
      await sleep(500);
      const off = await save.isDisabled();
      await sheetOf(page).getByRole("button", { name: "Cancel" }).click();
      const closed = await waitFor(async () => !(await sheetOf(page).isVisible()), 2000);
      await t.check(`${what} form: what somebody else saves is no change of it, and it closes without asking`, off && closed, `save off ${off}, closed ${closed}`);
    }
  });

  // A dialog that takes as much as a form asks as a form does: a press beside it took all of it.
  await t.step("many devices at once: a press beside it", async () => {
    const { page } = await t.open("admin", "/devices");
    for (const i of [0, 1]) await page.locator("main tbody tr").nth(i).locator("input[type=checkbox]").click();
    await page.getByRole("button", { name: "Change", exact: true }).click();
    const d = page.getByRole("alertdialog").first();
    await d.getByLabel("Add tags").click();
    // Not entered yet: it counts all the same.
    await page.keyboard.type("spring");
    const on = await d.getByRole("button", { name: "Apply" }).isEnabled();
    await page.mouse.click(12, 420);
    const asks = await waitFor(() => page.getByText("Leave without saving?").isVisible(), 2000);
    await t.check("many devices: a tag that is typed can be applied, and a press beside the dialog asks first", on && asks, `apply ${on}, asks ${asks}`);
    if (!asks) return;
    await page.getByRole("button", { name: "Keep editing" }).click();
    await d.getByRole("button", { name: "Apply" }).click();
    await waitFor(async () => (await page.getByRole("alertdialog").count()) === 0);
    const tagged = (await api.get("/devices?limit=200")).items.filter((x) => x.tags?.includes("spring")).length;
    await t.check("many devices: and what was typed is there after it", tagged === 2, `${tagged} devices`);
  });

  await t.step("openDCIM: a press beside its address", async () => {
    const { page } = await t.open("admin", "/import");
    await page.getByRole("button", { name: "Import from openDCIM" }).click();
    await sheetOf(page).getByLabel(/address/i).first().fill("https://dcim.example.com");
    await page.mouse.click(12, 420);
    const asks = await waitFor(() => page.getByText("Leave without saving?").isVisible(), 2000);
    await t.check("openDCIM: where it is and who signs in are asked about before they go", asks && (await sheetOf(page).isVisible()));
  });

  // Each is saved as it is picked, one after another: the second one was refused, as somebody else's change.
  await t.step("account: two picks in a row", async () => {
    await user(api, "picker", "viewer");
    const { page, ctx } = await t.open("picker", "/account");
    await ctx.route("**/api/v1/auth/prefs", async (r) => (await sleep(400), r.continue()));
    await page.getByRole("main").getByText("Dark", { exact: true }).click();
    await page.getByRole("main").getByText("한국어", { exact: true }).click();
    const me = async () => (await (await ctx.request.get(t.base + "/api/v1/auth/me")).json()).user;
    const both = await waitFor(async () => (await me()).theme === "dark" && (await me()).locale === "ko", 5000);
    await t.check("account: both picks are kept", both, JSON.stringify([(await me()).theme, (await me()).locale]));
  });

  // A room whose size is no round number, as one that was read from a drawing: only what was changed is saved.
  await t.step("room form: its name alone", async () => {
    const site = (await api.get("/sites")).items[0];
    const room = await api.post("/rooms", { site_id: site.id, name: "Odd hall", width_mm: 6004, depth_mm: 6096, tile_mm: 600 });
    await api.post("/racks", { room_id: room.id, name: "WALL", x_mm: 5404, y_mm: 600, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" });
    const { page } = await t.open("admin", "/plan");
    const row = page.locator("main li, main tr, main article, main section > div").filter({ hasText: "Odd hall" }).last();
    await row.getByRole("button", { name: "Edit", exact: true }).last().click();
    await sheetOf(page).getByLabel("Server room", { exact: true }).fill("Even hall");
    await sheetOf(page).getByRole("button", { name: "Save" }).click();
    const closed = await waitFor(async () => !(await sheetOf(page).isVisible()), 4000);
    const now = await api.get(`/rooms/${room.id}`);
    await t.check("room form: another name leaves the size as it is", closed && now.name === "Even hall" && now.width_mm === 6004 && now.depth_mm === 6096, `closed ${closed}, ${now.name} ${now.width_mm} x ${now.depth_mm}`);
  });
}
