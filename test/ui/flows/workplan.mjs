// New servers brought in by one work order: ten of them planned in one go, one more after another,
// the cable of one that is not on record yet, and labels for all of them once they are in. A device
// moved to another rack with the steps for its cables. What a check found of a device, on the
// device's own page. A maintenance window called off, whose work orders keep its time.
import { device, place, still, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const api = t.api;
  const p = await place(api);
  const rack2 = await api.post("/racks", { room_id: p.room.id, name: "RK2", x_mm: 1800, y_mm: 600, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" });
  const leaf = await api.post("/devices", device("leaf-1", { kind: "switch", rack_id: p.rack.id, position_u: 42 }));
  const web = await api.post("/devices", device("web1", { rack_id: p.rack.id, position_u: 10 }));
  const pdu = async (name, rack) => api.post("/devices", device(name, { kind: "pdu", rack_id: rack.id, height_u: 0, pdu_outlets: 8 }));
  const [pdu1, pdu2] = [await pdu("pdu-1", p.rack), await pdu("pdu-2", rack2)];
  await api.post("/cables", { kind: "copper", label: "N-1", a: { device_id: web.id, port: "eno1" }, b: { device_id: leaf.id, port: "Ethernet1" } });
  await api.post("/cables", { kind: "power", a: { device_id: web.id, port: "PSU1" }, b: { device_id: pdu1.id, port: "3" } });
  const sheet = (page) => page.locator("aside[role=dialog]");
  const box = (page) => page.getByRole("alertdialog");
  const named = async (name) => (await api.get(`/devices?q=${name}&limit=50`)).items.find((d) => d.name === name);

  const w = await api.post("/work-orders", { title: "New nodes", kind: "install", state: "planned" });
  const steps = async (id = w.id) => (await api.get(`/work-orders/${id}`)).steps ?? [];
  const { page } = await t.open("admin", `/work/${w.id}`);
  const pick = async (label, text, option = text) => {
    await sheet(page).getByLabel(label, { exact: true }).first().click();
    await page.keyboard.type(text);
    // Once the list has come to rest: a row that goes from under the press is not taken.
    const row = page.getByRole("option", { name: new RegExp(option) }).first();
    await still(row);
    await row.click();
  };

  await t.step("several devices planned in one go", async () => {
    await page.getByRole("button", { name: "Add a step" }).click();
    const s = sheet(page);
    await t.check("many: a step of an install is an install at first", (await s.getByRole("radio", { name: "Install", exact: true }).getAttribute("aria-checked")) === "true");
    await s.getByRole("radio", { name: "Several at once" }).click();
    await s.getByLabel("Rack", { exact: true }).click();
    await page.getByRole("option", { name: /^RK2/ }).click();
    await s.getByLabel("First name").fill("node-01").catch(async () => s.locator("input.mono").first().fill("node-01"));
    await s.getByLabel("How many").last().fill("10");
    const go = s.getByRole("button", { name: "Add 10 steps" });
    await t.check("many: the button says how many steps", await waitFor(() => go.isEnabled(), 6000));
    await t.check("many: they are drawn in the rack", (await s.locator(".cabinet").getByText("node-10").count()) > 0);
    await go.click();
    await s.waitFor({ state: "detached" });
    const list = await steps();
    await t.check(
      "many: a step for each, counting on in name and unit, to be active when put in",
      list.length === 10 && list[9].device.name === "node-10" && list[9].position_u === list[0].position_u + 9 && list.every((x) => x.device.status === "active" && x.to.rack_name === "RK2"),
      JSON.stringify(list.map((x) => [x.device.name, x.position_u, x.device.status])),
    );
  });

  await t.step("one after another", async () => {
    await page.getByRole("button", { name: "Add a step" }).click();
    const s = sheet(page);
    await t.check("one: a new device is active unless said otherwise", /Active/.test(await s.getByLabel("Status").innerText()), await s.getByLabel("Status").innerText());
    await s.getByLabel("Name", { exact: true }).fill("store-1");
    await s.getByLabel("Model", { exact: true }).fill("ST-9");
    await page.keyboard.press("Escape");
    if (await page.getByRole("alertdialog").count()) await page.getByRole("button", { name: "Keep editing" }).click();
    await s.getByLabel("Rack", { exact: true }).click();
    await page.getByRole("option", { name: /^RK2/ }).click();
    const free = await waitFor(async () => Number(await s.getByLabel("Position (lowest unit)").inputValue()) || 0, 6000);
    await t.check("one: its place is free of what the other steps put there", free === 11, `U${free}`);
    await s.getByRole("button", { name: "Save and add another" }).click();
    await t.check("one: the next name follows", await waitFor(async () => (await s.getByLabel("Name", { exact: true }).inputValue()) === "store-2", 6000), await s.getByLabel("Name", { exact: true }).inputValue());
    await t.check("one: with the same model and the next free unit", (await s.getByLabel("Model", { exact: true }).inputValue()) === "ST-9" && (await waitFor(async () => (await s.getByLabel("Position (lowest unit)").inputValue()) === "12", 6000)), await s.getByLabel("Position (lowest unit)").inputValue());
    await s.getByRole("button", { name: "Add", exact: true }).click();
    await s.waitFor({ state: "detached" });
    const list = await steps();
    await t.check("one: two more steps", list.length === 12 && list[11].device.name === "store-2" && list[11].position_u === 12, JSON.stringify(list.slice(10).map((x) => [x.device.name, x.position_u])));
  });

  await t.step("the cables of devices not on record yet", async () => {
    await page.getByRole("button", { name: "Add a step" }).click();
    const s = sheet(page);
    await s.getByRole("radio", { name: "Connect", exact: true }).click();
    await s.getByLabel("Device", { exact: true }).click();
    await page.keyboard.type("node-01");
    const option = page.getByRole("option", { name: /node-01/ }).first();
    await option.waitFor();
    await t.check("cable: the device a step puts in is offered, and says so", /installed in step 1/.test(await option.innerText()), (await option.innerText()).replace(/\n/g, " "));
    await option.click();
    await s.getByLabel("Port", { exact: true }).fill("eth0");
    await pick(/^Other end/, "leaf-1");
    await s.getByLabel("Port", { exact: true }).last().fill("Ethernet11");
    await page.keyboard.press("Tab");
    await s.getByLabel("Label").fill("C-01");
    await s.getByRole("button", { name: "Save and add another" }).click();
    // The next server, from the same port of it to the next port of the switch.
    await t.check("cable: the next one starts at the next device and port", await waitFor(async () => /node-02/.test(await s.getByLabel("Device", { exact: true }).innerText()) && (await s.getByLabel("Port", { exact: true }).last().inputValue()) === "Ethernet12", 6000), (await s.getByLabel("Device", { exact: true }).innerText()) + " " + (await s.getByLabel("Port", { exact: true }).last().inputValue()));
    // To a PDU it is a power cable until someone says otherwise.
    await pick(/^Other end/, "pdu-2");
    await t.check("cable: to a PDU it is a power cable", await waitFor(async () => /Power/.test(await s.getByLabel("Cable kind").innerText()), 6000), await s.getByLabel("Cable kind").innerText());
    await s.getByLabel("Port", { exact: true }).first().fill("PSU1");
    await s.getByLabel("Port", { exact: true }).last().fill("1");
    await page.keyboard.press("Tab");
    await s.getByRole("button", { name: "Add", exact: true }).click();
    await s.waitFor({ state: "detached" });
    const [a, b] = (await steps()).slice(12);
    await t.check("cable: each waits for the step that puts its device in", a.subject === "node-01 eth0 - leaf-1 Ethernet11" && a.waits_for[0]?.seq === 1 && b.cable.kind === "power" && b.waits_for[0]?.seq === 2, JSON.stringify([a.subject, a.waits_for, b.subject, b.cable.kind, b.waits_for]));
    await t.check("cable: the page says which step is first, and offers no Done until then", (await page.getByText("After step 1, which installs node-01.").count()) === 1 && (await page.getByRole("button", { name: "Mark step 13 done" }).isDisabled()));
    // Put in, and connected.
    await page.getByRole("button", { name: "Mark step 1 done" }).click();
    await box(page).getByRole("button", { name: "Install" }).click();
    const mark = page.getByRole("button", { name: "Mark step 13 done" });
    await t.check("cable: with its device in it can be done", await waitFor(() => mark.isEnabled(), 6000));
    await mark.click();
    const node = await waitFor(() => named("node-01"), 6000);
    const cable = await waitFor(async () => (await api.get(`/cables?device_id=${node.id}`)).items[0], 6000);
    await t.check("cable: it goes to the device that was put in, with its label", node.status === "active" && cable?.label === "C-01" && cable.b.port === "Ethernet11", JSON.stringify(cable ?? null));
    // What was put in and cabled is labelled next.
    const labels = page.getByRole("link", { name: "Make labels" });
    await labels.waitFor();
    await waitFor(async () => (await labels.getAttribute("href")).includes("cable="), 6000);
    const href = await labels.getAttribute("href");
    await t.check("labels: the work order leads to the labels of what it put in", href.includes(`device=${node.id}`) && href.includes(`cable=${cable.id}`), href);
    await t.check("install: no errors on the page", page.errors.length === 0, page.errors.join(" | "));
  });

  await t.step("a device moved to another rack with its cables", async () => {
    const m = await api.post("/work-orders", { title: "Move web1", kind: "move", state: "planned" });
    await page.goto(`${t.base}/work/${m.id}`);
    await page.getByRole("button", { name: "Add a step" }).click();
    const s = sheet(page);
    await pick("Device", "web1");
    await s.getByLabel("Rack", { exact: true }).click();
    await page.getByRole("option", { name: /^RK2/ }).click();
    await t.check("move: the cables it has are named", await waitFor(async () => /2 cables plugged in/.test(await s.innerText()) && /leaf-1 Ethernet1/.test(await s.innerText()), 6000));
    await s.getByLabel("Position (lowest unit)").fill("30");
    await s.getByRole("button", { name: "Add", exact: true }).click();
    await s.waitFor({ state: "detached" });
    const list = await steps(m.id);
    // Outlet 1 of it is planned for node-02 already.
    await t.check(
      "move: each is disconnected before it and connected after it, the power one at the PDU there",
      list.map((x) => x.kind).join() === "disconnect,disconnect,move,connect,connect" && list[4].subject === "web1 PSU1 - pdu-2 2" && list[3].cable.label === "N-1",
      JSON.stringify(list.map((x) => `${x.kind} ${x.subject}`)),
    );
    // One planned without them says what stays plugged in, on the page and on the phone.
    const bare = await api.post("/work-orders", { title: "Move leaf-1", kind: "move", state: "planned" });
    await api.post(`/work-orders/${bare.id}/steps`, { kind: "move", face: "front", device_id: leaf.id, rack_id: rack2.id, position_u: 40, text: "" });
    const hand = await t.open("admin", `/work/${bare.id}/steps`, { ctx: { viewport: { width: 390, height: 800 } } });
    await t.check("move: the phone says what is plugged in", await waitFor(async () => /cables? plugged in: .*web1 eno1/.test(await hand.page.locator("main").innerText()), 6000), (await hand.page.locator("main").innerText()).replace(/\n/g, " / ").slice(0, 200));
    await page.goto(`${t.base}/work/${bare.id}`);
    await page.getByRole("button", { name: "More for step 1" }).click();
    await page.getByRole("menuitem", { name: "Add steps for its cables" }).click();
    await t.check("move: the steps for them are added from its menu", await waitFor(async () => (await steps(bare.id)).length > 1, 6000), JSON.stringify((await steps(bare.id)).map((x) => `${x.kind} ${x.subject}`)));
    await t.check("move: no errors on the page", page.errors.length === 0, page.errors.join(" | "));
  });

  // Whoever plugs a power cable in knows the outlet: a step that has none asks for it on the phone, and it can be left open.
  await t.step("the outlet of a power cable, at the rack", async () => {
    const w = await api.post("/work-orders", { title: "Feed web1", kind: "other", state: "planned" });
    const open = (port) => api.post(`/work-orders/${w.id}/steps`, { kind: "connect", face: "front", text: "", cable: { kind: "power", label: "", status: "connected", a: { device_id: web.id, port } } });
    await open("PSU2");
    await open("PSU3");
    const hand = await t.open("admin", `/work/${w.id}/steps`, { ctx: { viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true } });
    const ask = hand.page.getByRole("alertdialog");
    await hand.page.getByRole("button", { name: "Done", exact: true }).click();
    await ask.getByText(/Where does web1 PSU2 .*go\?/).waitFor();
    // The PDU of its rack is the only one, and so it is that one.
    await t.check("outlet: the PDU of the rack is picked where there is one", await waitFor(async () => /pdu-1/.test(await ask.getByRole("button", { name: /PDU/ }).first().innerText()), 6000), await ask.innerText());
    await ask.getByLabel("Outlet").fill("7");
    await ask.getByRole("button", { name: "Done", exact: true }).click();
    const cable = await waitFor(async () => (await api.get(`/cables?device_id=${web.id}&limit=100`)).items.find((c) => [c.a, c.b].some((e) => e?.port === "PSU2")), 6000);
    await t.check("outlet: the cable is recorded with both its ends", [cable?.a, cable?.b].some((e) => e?.device_name === "pdu-1" && e.port === "7"), JSON.stringify(cable ?? null));
    await waitFor(async () => /2 of 2|PSU3/.test(await hand.page.locator("main").innerText()), 6000);
    await hand.page.getByRole("button", { name: "Done", exact: true }).click();
    await ask.getByRole("button", { name: "Not known" }).click();
    const bare = await waitFor(async () => (await api.get(`/cables?device_id=${web.id}&limit=100`)).items.find((c) => [c.a, c.b].some((e) => e?.port === "PSU3")), 6000);
    await t.check("outlet: one that nobody knows is left open", !!bare && !bare.b, JSON.stringify(bare ?? null));
    await t.check("outlet: no errors on the page", hand.page.errors.length === 0, hand.page.errors.join(" | "));
  });

  await t.step("what a check found of a device", async () => {
    const c = await api.post("/rack-checks", { rack_id: p.rack.id });
    await api.put(`/rack-checks/${c.id}/marks/${web.id}`, { verdict: "missing", serial: "", note: "empty rails" });
    await api.post(`/rack-checks/${c.id}/end`, { rest: "leave" });
    await page.goto(`${t.base}/devices/${web.id}`);
    await t.check("found: the device's page says it was not in its rack", await waitFor(async () => /Rack check: not in RK1: empty rails/.test(await page.locator("main").innerText()), 6000));
    await page.goto(`${t.base}/checks/${c.id}`);
    await page.getByText("Missing").first().waitFor();
    const text = await page.locator("main table").innerText();
    await t.check("found: a check ended early names the devices it left", text.includes("leaf-1") && text.includes("pdu-1") && text.includes("Not marked"), text.replace(/\s+/g, " "));
    // Several devices at once lead to their labels.
    await page.goto(`${t.base}/devices`);
    await page.getByLabel("Select web1").or(page.locator("tbody tr", { hasText: "web1" }).locator("input[type=checkbox]")).first().check();
    await page.locator("tbody tr", { hasText: "leaf-1" }).locator("input[type=checkbox]").first().check();
    const href = await page.getByRole("link", { name: "Make labels" }).getAttribute("href");
    await t.check("labels: devices picked in the list have theirs made together", href.includes(String(web.id)) && href.includes(String(leaf.id)), href);
  });

  await t.step("a window called off", async () => {
    const at = (h) => new Date(Math.floor(Date.now() / 1000) * 1000 + h * 3600e3).toISOString();
    const q = await api.post("/quiet-times", { room_id: p.room.id, starts_at: at(48), ends_at: at(50), reason: "Switch swap" });
    const plan = await api.post("/work-orders", { title: "Swap leaf-1", kind: "other", state: "planned", quiet_time_id: q.id });
    await user(api, "olive", "operator");
    const o = await t.open("olive", "/issues");
    await o.page.getByRole("button", { name: "Maintenance window" }).first().click();
    const s = sheet(o.page);
    await t.check("window: it names the work orders in it", await waitFor(async () => /Swap leaf-1/.test(await s.innerText()), 6000));
    await s.getByRole("button", { name: "Cancel", exact: true }).first().click();
    await t.check("window: called off, its work order is said to keep its time", await o.page.locator(".toast-text", { hasText: "Its work order keeps its time" }).waitFor({ timeout: 6000 }).then(() => true, () => false));
    const now = await api.get(`/work-orders/${plan.id}`);
    await t.check("window: and it does", now.from === plan.from && now.to === plan.to && now.quiet_time_id === null, JSON.stringify({ from: now.from, was: plan.from }));
  });
}
