// The breakers of a PDU and the sensors of a room, followed through the pages, and a definition of a device that no
// list fits made from what a device answers: looked for, tried, saved, exported, imported again and deleted, with what
// an operator sees of it. The machines are the example's, in the server's memory, so nothing is sent to anyone.
import { readFileSync } from "node:fs";
import { Api, password, waitFor } from "./lib.mjs";

export const fresh = true;

const own = "1.3.6.1.4.1.32473.2.1";

export default async function (t) {
  await t.server.stop();
  await t.server.start({ collect: true });
  const r = await fetch(t.base + "/api/v1/setup/admin", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code: t.server.setupCode(), username: "admin", display_name: "", password, locale: "en" }),
  });
  if (!r.ok) throw new Error(`setup admin: ${r.status}`);
  const api = new Api(t.base, r.headers.getSetCookie()[0].split(";")[0], (await r.json()).csrf);
  await api.put("/setup/install", { name: "Test", timezone: "UTC" });
  await api.post("/setup/finish", { start: "example" });
  for (const [name, role] of [["olga", "operator"], ["vera", "viewer"]]) await api.post("/users", { username: name, display_name: "", password, role, locale: "en" });
  const devices = (await api.get("/devices?limit=500")).items;
  const id = (name) => devices.find((d) => d.name === name).id;
  const hall = (await api.get("/rooms")).items.find((x) => x.name === "Hall A");
  const object = async (label) => (await api.get(`/room-objects?room_id=${hall.id}`)).items.find((o) => o.label === label);
  const collect = async (...ids) => {
    const { job_id } = await api.post("/collect", { device_ids: ids });
    return waitFor(async () => (await api.get(`/jobs/${job_id}`)).finished_at, 30000);
  };
  const pdu = id("pdu-a02-a");
  await collect(pdu, id("env-1"));

  await t.step("breakers", async () => {
    const { page } = await t.open("olga", `/devices/${pdu}`);
    const now = page.locator("main section").filter({ has: page.getByRole("heading", { name: "Current state" }) });
    await t.check("breakers: a PDU's page has what its breakers carry of their rating", await waitFor(async () => /Highest breaker load/.test(await now.innerText()) && /Breaker 3/.test(await now.innerText())), (await now.innerText()).replaceAll("\n", " "));
    // A limit of its own, lower than what the first breaker carries, is set where all limits of a device are.
    await page.getByRole("button", { name: "More" }).click();
    await page.getByRole("menuitem", { name: /Limits/ }).click();
    const sheet = page.locator("aside[role=dialog]");
    await sheet.getByRole("textbox", { name: "PDU breaker load, Warning" }).fill("5");
    await sheet.getByRole("button", { name: "Save", exact: true }).click();
    const issue = async () => (await api.get(`/issues?device=${pdu}&limit=50`)).items.find((i) => i.code === "snmp.bank_over" && i.subject === "Breaker 1");
    await t.check("breakers: over a limit set on the PDU's page, a breaker is an issue", await waitFor(async () => !!(await issue()), 10000), JSON.stringify(await issue()));
    const line = now.getByRole("link", { name: /High PDU breaker load.*Breaker 1/ });
    await line.waitFor();
    await t.check("breakers: which says its share, the limit and the amps", /\d%.*\(limit 5%\), [\d.]+ A \/ 20 A/.test(await line.innerText()), await line.innerText());
    await line.click();
    const row = page.locator("main table tr", { hasText: "Breaker 1" });
    await t.check("breakers: and leads to its row in the hardware", await waitFor(async () => page.url().includes("/hardware#snmp.bank_over/") && (await row.isVisible())), page.url());
    await page.goto(`${t.base}/devices/${pdu}/trends#bank`);
    await t.check("breakers: their graph has the day of the example", await waitFor(async () => /Load of phases and breakers/.test(await page.locator("main").innerText())), "");
  });

  await t.step("room", async () => {
    const { page } = await t.open("vera", `/devices/${id("env-1")}`);
    const now = page.locator("main section").filter({ has: page.getByRole("heading", { name: "Current state" }) });
    await t.check("room: a sensor unit has the aisles beside each other and says that all is clear", await waitFor(async () => { const s = await now.innerText(); return /Hot aisle/.test(s) && /Cold aisle/.test(s) && /All clear/.test(s) && /Dry/.test(s); }), (await now.innerText()).replaceAll("\n", " "));
    await page.goto(`${t.base}/devices?kind=sensor`);
    await t.check("room: sensors are a kind to look for among the devices", await waitFor(async () => (await page.locator("main tbody tr").count()) === 1 && /env-1/.test(await page.locator("main tbody").innerText())));
  });

  await t.step("plan", async () => {
    const { page } = await t.open("olga", `/plan/${hall.id}`);
    const probe = page.locator("svg [data-probe]");
    await t.check("plan: the four sensors say what they read", await waitFor(async () => (await probe.count()) === 4, 10000), `${await probe.count()}`);
    const said = async () => (await probe.evaluateAll((all) => all.map((e) => e.textContent))).join(" | ");
    await t.check("plan: a temperature, and the state of what knows two", /Cold aisle[\d.]+ °C/.test(await said()) && /FloorDry/.test(await said()) && /CeilingClear/.test(await said()), await said());
    const cold = await object("Cold aisle");
    await page.locator(`svg [data-key="room_object:${cold.id}"]`).first().click();
    const side = page.locator("aside").last();
    await side.getByRole("button", { name: /^Probe/ }).click();
    await page.getByRole("option", { name: "Hot aisle", exact: true }).click();
    await t.check("plan: another probe is picked for it in the side panel", await waitFor(async () => (await object("Cold aisle")).probe === "Hot aisle"), JSON.stringify(await object("Cold aisle")));
    await side.getByRole("button", { name: /^Device/ }).click();
    await page.getByRole("textbox", { name: "Type to filter" }).fill("pdu-a01-a");
    await page.getByRole("option", { name: "pdu-a01-a", exact: true }).click();
    const moved = await waitFor(async () => { const o = await object("Cold aisle"); return o.device_id === id("pdu-a01-a") && !o.probe; });
    await t.check("plan: a probe plugged into a PDU can stand on the plan too, and the other device's is let go of", moved, JSON.stringify(await object("Cold aisle")));
  });

  let file = "";
  await t.step("definition", async () => {
    const { page } = await t.open("admin", "/access/snmp");
    await page.getByText("No SNMP definitions").waitFor();
    await page.getByRole("button", { name: "New definition" }).click();
    const sheet = page.locator("aside[role=dialog]").first();
    await sheet.getByLabel("Name", { exact: true }).fill("Example PDU");
    await sheet.getByRole("button", { name: "Try on" }).click();
    await page.getByRole("textbox", { name: /Find|Filter|device/i }).last().fill("pdu-a01-a");
    await page.getByRole("option", { name: /pdu-a01-a/ }).click();
    await sheet.getByRole("button", { name: "Browse", exact: true }).click();
    const browse = page.locator("aside[role=dialog]").last();
    await browse.getByText(`${own}.2.1.0`, { exact: true }).waitFor();
    await browse.getByRole("textbox", { name: "Filter" }).fill(`${own}.2.1.0`);
    await browse.getByRole("button", { name: `Add ${own}.2.1.0` }).click();
    await browse.getByRole("textbox", { name: "Filter" }).fill(`${own}.3.1.2.`);
    await browse.getByRole("button", { name: `Add ${own}.3.1.2`, exact: true }).first().click();
    await t.check("definition: a column that was taken in is not offered again", await waitFor(async () => (await browse.getByRole("button", { name: `Add ${own}.3.1.2`, exact: true }).first().isDisabled())));
    await page.keyboard.press("Escape");
    // The last one taken in is open for its fields.
    const pick = async (name) => {
      await sheet.getByRole("button", { name: /^What it is/ }).click();
      await page.getByRole("option", { name, exact: true }).click();
    };
    await pick("Outlet: on or off");
    await sheet.getByLabel('Value for "On"').fill("1");
    await sheet.getByLabel('Value for "Off"').fill("2");
    await sheet.getByRole("button", { name: "Edit New value" }).click();
    await pick("PDU: Output power");
    await sheet.getByLabel("Multiply by").fill("0.1");
    await sheet.getByRole("button", { name: "Try", exact: true }).click();
    const watts = sheet.getByRole("button", { name: "Edit PDU: Output power" });
    await t.check("definition: tried, what was read stands beside what came back", await waitFor(async () => /[\d.]+ W/.test(await watts.innerText())) && /On, On/.test(await sheet.innerText()), (await sheet.innerText()).replaceAll("\n", " ").slice(0, 400));
    await sheet.getByRole("button", { name: "Use the value of the device" }).click();
    await t.check("definition: the devices' sysObjectID is taken from the one it was tried on", (await sheet.getByLabel(/sysObjectID begins with/).inputValue()) === own, await sheet.getByLabel(/sysObjectID begins with/).inputValue());
    await sheet.getByRole("button", { name: "Create", exact: true }).click();
    const saved = await waitFor(async () => (await api.get("/snmp/definitions")).items[0]);
    await t.check("definition: saved, it has both values and fits the example's twelve PDUs", saved?.entries.length === 2 && saved.fits === 12 && saved.entries.some((e) => e.states?.["2"] === "off") && saved.entries.some((e) => e.scale === 0.1), JSON.stringify(saved));
    await page.locator("main tbody tr", { hasText: "Example PDU" }).click();
    const [down] = await Promise.all([page.waitForEvent("download"), sheet.getByRole("button", { name: "Export" }).click()]);
    file = await down.path();
    const text = readFileSync(file, "utf8");
    await t.check("definition: exported, the file has no device in it", down.suggestedFilename() === "Example-PDU.json" && !/device/.test(text) && JSON.parse(text).entries.length === 2, text);
    await sheet.getByRole("button", { name: "Delete" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete", exact: true }).click();
    await t.check("definition: deleted, the list is empty again", await waitFor(() => page.getByText("No SNMP definitions").isVisible()));
    await page.locator('input[type="file"]').first().setInputFiles({ name: "x.json", mimeType: "application/json", buffer: Buffer.from('{"format":"dcimsum"}') });
    await t.check("definition: another file is refused in words", await waitFor(() => page.getByText("This file is not an SNMP definition.").first().isVisible()));
    await page.locator('input[type="file"]').first().setInputFiles({ name: "Example-PDU.json", mimeType: "application/json", buffer: readFileSync(file) });
    await sheet.getByRole("button", { name: "Create", exact: true }).click();
    await t.check("definition: and the file makes it again", await waitFor(async () => (await api.get("/snmp/definitions")).items[0]?.entries.length === 2));
  });

  await t.step("reader", async () => {
    const { page } = await t.open("olga", "/access/snmp");
    await page.locator("main tbody tr", { hasText: "Example PDU" }).click();
    const sheet = page.locator("aside[role=dialog]");
    await sheet.waitFor();
    await t.check("reader: an operator reads a definition and has no way to change it", (await sheet.getByRole("button", { name: /Save|Try|Browse|Delete/ }).count()) === 0 && (await sheet.innerText()).includes(`${own}.3.1.2`), (await sheet.innerText()).replaceAll("\n", " "));
    const answer = await page.evaluate(async (id) => (await fetch("/api/v1/snmp/walk", { method: "POST", headers: { "Content-Type": "application/json", "X-CSRF-Token": (await (await fetch("/api/v1/auth/me")).json()).csrf }, body: JSON.stringify({ device_id: id, oid: "1.3.6.1" }) })).status, pdu);
    // A device whose maker is not known here: its facts have only who it is.
    const { page: one } = await t.open("admin", "/devices");
    await one.route(`**/api/v1/devices/${id("env-1")}/facts`, async (r) => {
      const said = await (await r.fetch()).json();
      await r.fulfill({ json: { ...said, facts: said.facts.filter((f) => !f.key.startsWith("env.")) } });
    });
    await one.goto(`${t.base}/devices/${id("env-1")}`);
    await one.getByText("dcimsum has no list of values for its maker").waitFor();
    await one.locator("main").getByRole("link", { name: "New definition" }).click();
    const form = one.locator("aside[role=dialog]");
    await t.check("reader: a device of a maker that is not known leads an admin to a definition of it", await waitFor(async () => /env-1/.test(await form.getByRole("button", { name: "Try on" }).innerText())), await form.innerText());
    await t.check("reader: nor to look around in a device", answer === 403, String(answer));
    const audit = await api.get("/audit?limit=200");
    await t.check("reader: who looked where is in the audit log", audit.items.some((a) => a.action === "device.snmp_walk" && a.summary.includes("1.3.6.1.4.1")), JSON.stringify(audit.items.slice(0, 5).map((a) => a.action)));
  });
}
