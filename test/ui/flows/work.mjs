// Work orders from end to end: the example's two are there, a move is planned on the page with the
// app's pickers and the rack drawn beside them, the device is moved by someone else before the step
// is done and the page says so first, a move done and taken back from its note, two people at the
// same step at once, the example's install walked through on a phone with one hand (a put-in asks
// first), a take-out that deletes its device typed for, a work order called off, and one deleted.
import { Api, password, user, waitFor } from "./lib.mjs";

// The first run is made through the API here, with the example as the start.
export const fresh = true;

// freeAt is the highest unit of a rack where h units are free on both faces, or 0.
function freeAt(devices, height, h) {
  const taken = new Set();
  for (const d of devices) {
    if (d.position_u == null) continue;
    for (let u = d.position_u; u < d.position_u + d.height_u; u++) taken.add(u);
  }
  for (let u = height - h + 1; u >= 1; u--) {
    let ok = true;
    for (let i = 0; i < h; i++) if (taken.has(u + i)) ok = false;
    if (ok) return u;
  }
  return 0;
}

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
  await user(api, "olive", "operator");
  await user(api, "vera", "viewer");
  const sheet = (page) => page.locator("aside[role=dialog]");
  const named = async (name) => (await api.get(`/devices?q=${name}&limit=50`)).items.find((d) => d.name === name);
  const said = (where, text) => where.getByText(text).first().waitFor({ timeout: 15000 }).then(() => true, () => false);
  const orders = (await api.get("/work-orders?limit=50")).items;
  const planned = orders.find((w) => w.state === "planned");
  const done = orders.find((w) => w.state === "done");

  await t.step("the example's work orders, for a viewer", async () => {
    const { page } = await t.open("vera", "/work");
    // Rows with a link: the skeleton's rows have none.
    const rows = page.locator("main tbody tr", { has: page.locator("a") });
    await rows.first().waitFor();
    const todo = await rows.allTextContents();
    await t.check("list: the example's planned work order is to do, the done one is not", todo.length === 1 && todo[0].includes("Install gpu09 at A08") && todo[0].includes("0 of 3"), todo.join(" | "));
    await t.check("list: a viewer is offered no new work order", (await page.getByRole("button", { name: "New work order" }).count()) === 0);
    await page.getByRole("radio", { name: "Done" }).click();
    await t.check("list: the done ones on their own, in the address too", (await said(page.locator("main tbody"), "Rack gpu08 for burn-in")) && /show=done/.test(page.url()), page.url());
    await page.getByRole("link", { name: /Rack gpu08 for burn-in/ }).click();
    await page.waitForURL(/\/work\/\d+$/);
    await page.locator("main tbody tr", { hasText: /Done .* by/ }).first().waitFor();
    const doneBy = await page.locator("main tbody tr", { hasText: /Done .* by/ }).count();
    await t.check("order: each of its steps says when and by whom it was done", doneBy === 3, `${doneBy} done`);
    await t.check("order: a viewer is offered nothing to change", (await page.getByRole("button", { name: /Mark step|Edit|Add a step/ }).count()) === 0);
    await t.check("order: no errors on the page", page.errors.length === 0, page.errors.join(" | "));
  });

  // A move planned on the page: cn002 to the highest free units of A08.
  const cn = await named("cn002");
  const racks = (await api.get("/racks?limit=500")).items;
  const a08 = racks.find((x) => x.name === "A08");
  // Kept clear of where the example's install puts gpu09 as well.
  const inA08 = [...(await api.get(`/devices?rack=${a08.id}&limit=5000`)).items, ...(await api.get(`/work-orders/${planned.id}`)).steps.filter((s) => s.to).map((s) => s.to)];
  const to = freeAt(inA08, a08.height_u, cn.height_u);
  let order;
  const { page } = await t.open("olive", "/work");
  await t.step("plan a move", async () => {
    await page.getByRole("button", { name: "New work order" }).click();
    await sheet(page).getByLabel("Title").fill("Move cn002 to A08");
    await sheet(page).getByLabel("Ticket address").fill("ftp://tickets.example.net/OPS-9");
    await sheet(page).getByRole("button", { name: "Create" }).click();
    await t.check("new: a ticket address that is not a web address is refused under its field", await waitFor(() => sheet(page).locator("input[type=url][aria-invalid=true]").count(), 6000));
    await sheet(page).getByLabel("Ticket address").fill("https://tickets.example.net/browse/OPS-9");
    await sheet(page).getByRole("button", { name: "Create" }).click();
    await sheet(page).waitFor({ state: "detached" });
    await page.waitForURL(/\/work\/\d+$/);
    order = await api.get(`/work-orders/${page.url().split("/").pop()}`);
    await t.check("new: the work order is made and opened", order.title === "Move cn002 to A08" && order.ticket_url.endsWith("OPS-9"), JSON.stringify(order));

    await page.getByRole("button", { name: "Add a step" }).click();
    const s = sheet(page);
    await s.getByLabel("Device").click();
    await page.keyboard.type("cn002");
    await page.getByRole("option", { name: /cn002/ }).first().click();
    await s.getByLabel("Rack", { exact: true }).click();
    await page.getByRole("option", { name: /^A08/ }).first().click();
    // The rack is drawn beside the fields, and the first unit the device fits in is filled in.
    const first = await waitFor(async () => Number(await s.getByLabel("Position (lowest unit)").inputValue()) || 0, 8000);
    await t.check("step: the first free unit of the rack picked is filled in, and the rack is drawn", first > 0 && (await s.locator(".cabinet").count()) > 0, `unit ${first}`);
    // A unit that is taken says what is there before Save.
    const taken = inA08.find((d) => d.position_u != null && d.height_u > 0 && d.name);
    if (taken) {
      await s.getByLabel("Position (lowest unit)").fill(String(taken.position_u));
      await t.check("step: a unit that is taken names what is in the way, before Save", await said(s, `Overlaps with: ${taken.name}`), taken.name);
    }
    await s.getByLabel("Position (lowest unit)").fill(String(to));
    // It has cables where it is, which are named; the steps for them are left out here (workplan.mjs
    // has them planned).
    const cables = s.getByRole("switch", { name: "Add steps for its cables" });
    await t.check("step: a move to another rack names the cables of the device, and plans steps for them unless told not to", (await waitFor(() => cables.isVisible(), 6000)) && (await cables.getAttribute("aria-checked")) === "true" && (await said(s, /cables? plugged in/)));
    await cables.click();
    await s.getByRole("button", { name: "Add", exact: true }).click();
    await s.waitFor({ state: "detached" });
    await page.getByRole("button", { name: "Add a step" }).click();
    await sheet(page).getByRole("radio", { name: "Note" }).click();
    await sheet(page).getByLabel("What is to be done").fill("Label the new place.");
    await sheet(page).getByRole("button", { name: "Add", exact: true }).click();
    await sheet(page).waitFor({ state: "detached" });
    order = await api.get(`/work-orders/${order.id}`);
    const [move, note] = order.steps;
    await t.check("steps: the move goes where it was picked, the note after it", move?.kind === "move" && move.to?.rack_name === "A08" && move.to.position_u === to && note?.kind === "note", JSON.stringify(order.steps));
    const still = await named("cn002");
    await t.check("steps: planning changes nothing in the records", still.rack_id === cn.rack_id && still.position_u === cn.position_u);
    const plan = page.locator("main section", { hasText: "What the plan changes" });
    await t.check("plan: the rack is drawn with the device where it will stand", (await said(plan, "Comes in")) && (await plan.getByText("cn002").count()) >= 1);
  });

  await t.step("the records changed before the step is done", async () => {
    // Someone else moves cn002 within its own rack, as if by hand.
    const now = await named("cn002");
    const there = (await api.get(`/devices?rack=${now.rack_id}&limit=5000`)).items;
    const rack = racks.find((x) => x.id === now.rack_id);
    const elsewhere = freeAt(there, rack.height_u, now.height_u);
    await api.post("/devices/move", { items: [{ id: now.id, version: now.version, rack_id: now.rack_id, position_u: elsewhere }] });
    await t.check("changed: the step says so before anyone presses it", await said(page.locator("main"), "Changed since planned"));
    await page.getByRole("button", { name: "Mark step 1 done" }).click();
    const box = page.getByRole("alertdialog");
    await t.check("changed: done asks first, with what changed", (await said(box, "The records changed since this step was planned")) && (await said(box, `${rack.name} U${elsewhere}`)));
    await box.getByRole("button", { name: "Do it as planned" }).click();
    const moved = await waitFor(async () => {
      const d = await named("cn002");
      return d.rack_id === a08.id && d.position_u === to;
    }, 8000);
    await t.check("changed: done as planned, the device is where the step said", moved);
    const audit = (await api.get("/audit?entity=work_step&limit=20")).items;
    await t.check("audit: the step done is in the log, by who did it", audit.some((e) => e.action === "work_step.done" && e.actor === "olive"), JSON.stringify(audit.slice(0, 2)));

    // Done by a slip: the note that says so takes it back, and the device is where it stood.
    await page.getByRole("button", { name: "Undo", exact: true }).click();
    const back = await waitFor(async () => {
      const d = await named("cn002");
      return d.rack_id === now.rack_id && d.position_u === elsewhere;
    }, 8000);
    await t.check("undo: the move is taken back, the device is where it stood", back);
    const step = (await api.get(`/work-orders/${order.id}`)).steps[0];
    await t.check("undo: the step is not done again", step.done_at == null, JSON.stringify(step));
    await t.check("undo: taking it back is in the log", (await api.get("/audit?entity=work_step&limit=20")).items.some((e) => e.action === "work_step.undo" && e.actor === "olive"));
    // And done again, for the steps after.
    await page.getByRole("button", { name: "Mark step 1 done" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Do it as planned" }).click();
    await t.check("undo: done again, the device is where the step said", await waitFor(async () => (await named("cn002")).position_u === to, 8000));
    await t.check("changed: no errors on the page", page.errors.length === 0, page.errors.join(" | "));
  });

  await t.step("two people at the same step", async () => {
    const phone = { ctx: { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true } };
    const a = await t.open("olive", `/work/${planned.id}/steps`, phone);
    const b = await t.open("admin", `/work/${planned.id}/steps`, phone);
    for (const p of [a.page, b.page]) await p.getByRole("button", { name: "Done", exact: true }).waitFor();
    // The second page hears nothing more of the work order, as one whose phone was in a pocket.
    await b.page.route("**/api/v1/work-orders/**", (route) => (route.request().method() === "GET" ? route.abort() : route.continue()));
    await a.page.getByRole("button", { name: "Done", exact: true }).click();
    await t.check("two: the first to press it does the step and goes on to the next", await said(a.page, "Step 2 of 3"));
    await b.page.getByRole("button", { name: "Done", exact: true }).click();
    await t.check("two: the second is told someone else did it first", await said(b.page, "Someone else marked this step done first."));
    const audit = (await api.get("/audit?entity=work_step&limit=50")).items.filter((e) => e.action === "work_step.done" && e.summary.startsWith(planned.title));
    await t.check("two: the step is done once", audit.length === 1, `${audit.length} entries`);
    await b.ctx.close();

    // The thumb's bar: at the foot of the screen, the main button wide enough for a thumb.
    const main = await a.page.getByRole("button", { name: "Done", exact: true }).boundingBox();
    await t.check("phone: Done is at the foot of the screen and wide", main && main.y > 844 - 110 && main.width >= 150, JSON.stringify(main));
    await a.page.getByRole("button", { name: "Done", exact: true }).click();
    // A put-in is not taken back, so it asks first, naming the device and where it goes.
    const ask = a.page.getByRole("alertdialog");
    await t.check("phone: an install asks first, naming the device and the place", await said(ask, "Install gpu09 at A08 U17?"));
    await ask.getByRole("button", { name: "Install" }).click();
    await t.check("phone: the install done, on to the last step", await said(a.page, "Step 3 of 3"));
    const g = await named("gpu09");
    await t.check("phone: the new device is in the records where the step put it", g?.rack_name === "A08" && g.position_u === 17, JSON.stringify(g));
    await a.page.getByRole("button", { name: "Done", exact: true }).click();
    await t.check("phone: the last step done says every step is", await said(a.page, "Every step is done."));
    // The Done button is gone then: the keyboard is on the line that says so, not on nothing.
    const focused = await waitFor(() => a.page.evaluate(() => document.activeElement?.textContent?.includes("Every step is done.") ?? false), 4000);
    await t.check("phone: the keyboard is on that line after the last Done", focused, await a.page.evaluate(() => document.activeElement?.outerHTML.slice(0, 120)));
    const w = await api.get(`/work-orders/${planned.id}`);
    await t.check("phone: the work order is done", w.state === "done" && w.steps_done === 3, w.state);
    await t.check("phone: no errors on the page", a.page.errors.length === 0, a.page.errors.join(" | "));
  });

  await t.step("remove a device and delete its record", async () => {
    // A removal that deletes the device's record asks for its name, as deleting a device does.
    const spare = await named("cn060");
    const w = await api.post("/work-orders", { title: "Remove cn060", kind: "remove", state: "planned" });
    await api.post(`/work-orders/${w.id}/steps`, { kind: "remove", device_id: spare.id, delete_record: true });
    await page.goto(`${t.base}/work/${w.id}`);
    await page.getByRole("button", { name: "Mark step 1 done" }).click();
    const box = page.getByRole("alertdialog");
    await t.check("remove: it asks, with the device's name to type", await said(box, "Remove cn060?"));
    const go = box.getByRole("button", { name: "Remove", exact: true });
    await t.check("remove: not before the name is typed", await go.isDisabled());
    await box.getByRole("textbox").fill("cn060");
    await go.click();
    await t.check("remove: the device's record is deleted", await waitFor(async () => !(await named("cn060")), 8000));
  });

  await t.step("call off a work order", async () => {
    await page.goto(`${t.base}/work/${order.id}`);
    await page.getByRole("button", { name: "More", exact: true }).click();
    await page.getByRole("menuitem", { name: "Call off" }).click();
    const box = page.getByRole("alertdialog");
    await t.check("call off: it asks first, naming the work order", await said(box, "Call off Move cn002 to A08?"));
    await box.getByRole("button", { name: "Call off" }).click();
    await t.check("call off: the work order is called off", await waitFor(async () => (await api.get(`/work-orders/${order.id}`)).state === "called_off", 8000));
    await t.check("call off: its steps are offered nothing more", await waitFor(async () => (await page.getByRole("button", { name: /Mark step/ }).count()) === 0, 6000));
  });

  await t.step("delete a work order", async () => {
    await page.goto(`${t.base}/work/${done.id}`);
    await page.getByRole("button", { name: "Edit" }).click();
    await sheet(page).getByRole("button", { name: "Delete" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete" }).click();
    await page.waitForURL(/\/work$/);
    const left = (await api.get("/work-orders?limit=50")).items.map((w) => w.id);
    await t.check("delete: the work order is gone, back on the list", !left.includes(done.id), JSON.stringify(left));
    const g = await named("gpu08");
    await t.check("delete: what its steps did in the records stays", g?.rack_name === "A08");
  });
}
