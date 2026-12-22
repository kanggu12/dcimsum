// Switching devices through the outlets of PDUs, on the machines of the example: its PDUs switch their
// outlets in the server's memory, and the machines in them go off and on with them. A switch with no
// BMC is switched by its outlets alone, a server through them instead of its BMC, and a PDU's page
// switches one outlet. Nothing is sent to anyone.
import { Api, password, waitFor } from "./lib.mjs";

export const fresh = true;

export default async function (t) {
  // Orders are given by collection.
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
  const devices = (await api.get("/devices?limit=500")).items;
  const id = (name) => devices.find((d) => d.name === name).id;
  for (const [name, role] of [["vera", "viewer"], ["otto", "operator"]]) await api.post("/users", { username: name, display_name: "", password, role, locale: "en" });

  const menu = (page) => page.getByRole("button", { name: "Power", exact: true });
  const last = async (name) => (await api.get(`/power/actions?device_id=${id(name)}&limit=1`)).items[0];
  // An order to a node with work on it waits for the work to end first, some 30 seconds more.
  const ended = (name, ms = 60000) => waitFor(async () => !!(await last(name))?.finished_at, ms);
  const outlets = async (name) => (await api.post("/power/outlets", { device_ids: [id(name)] })).items;

  await t.step("a switch with no BMC", async () => {
    const before = await outlets("leaf-a01");
    await t.check("switch: its outlets are on record, and can be switched", before.length > 0 && before.every((o) => o.switchable), JSON.stringify(before));
    const { page } = await t.open("admin", `/devices/${id("leaf-a01")}`);
    await menu(page).click();
    const items = await page.getByRole("menuitem").allInnerTexts();
    await t.check("switch: the menu has what outlets do, and nothing that asks an operating system", items.join("|") === "Power on|Force power off|Force restart", items.join("|"));
    await page.getByRole("menuitem", { name: "Force power off", exact: true }).click();
    const ask = page.getByRole("alertdialog");
    await ask.getByText("PDU outlets", { exact: true }).waitFor();
    const said = await ask.innerText();
    await t.check("switch: the window names each outlet it switches, with its state", before.every((o) => said.includes(`${o.pdu_name}, outlet ${o.outlet}`)) && /, on/.test(said), said.replaceAll("\n", " "));
    await t.check("switch: there is no choice of the BMC", (await ask.getByRole("radiogroup", { name: "Control through" }).count()) === 0);
    await ask.locator("input.mono").fill("leaf-a01");
    await ask.getByRole("button", { name: "Force power off" }).click();
    await t.check("switch: the order ends", await ended("leaf-a01"));
    const a = await last("leaf-a01");
    await t.check("switch: through the outlets, and read back", a.state === "confirmed" && a.via === "outlets" && a.power_after === "off", JSON.stringify(a));
    const told = await waitFor(() => page.getByText("leaf-a01: Force power off through PDU outlets. Done, read back from the PDU").first().isVisible(), 20000);
    await t.check("switch: the note says it was read back from the PDU", told);
    const steps = (await api.get(`/power/steps?power_action_id=${a.id}`)).items.map((s) => `${s.step} ${s.target} ${s.state}`);
    await t.check("switch: each outlet has its steps", before.every((o) => steps.includes(`outlet_off ${o.pdu_name}/${o.outlet} done`) && steps.includes(`read_back ${o.pdu_name}/${o.outlet} done`)), steps.join(" | "));
    const after = await waitFor(async () => (await outlets("leaf-a01")).every((o) => o.state === "off"), 20000);
    await t.check("switch: its PDUs say its outlets are off", after, JSON.stringify(await outlets("leaf-a01")));
    const audit = (await api.get("/audit?limit=50")).items.map((e) => `${e.action} ${e.summary}`);
    await t.check("switch: the order and each outlet are in the audit log", audit.some((s) => s.startsWith("device.power_force_off leaf-a01")) && audit.some((s) => s.startsWith("device.power_outlet_off leaf-a01")), audit.slice(0, 6).join(" | "));
  });

  await t.step("a PDU's own outlet", async () => {
    const cord = (await outlets("leaf-a01"))[0];
    const { page } = await t.open("admin", `/devices/${cord.pdu_id}`);
    const row = page.locator("main tr", { has: page.getByRole("link", { name: "leaf-a01", exact: true }) });
    await row.waitFor({ timeout: 20000 });
    await t.check("pdu: the outlet is said to be off", /Off/.test(await row.innerText()), await row.innerText());
    await t.check("pdu: the strip marks the outlet off, in words as well", await page.getByRole("link", { name: `Outlet ${cord.outlet}: leaf-a01, off`, exact: true }).isVisible());
    await row.getByRole("button", { name: "Power of outlet" }).click();
    const offered = await page.getByRole("menuitem").allInnerTexts();
    await t.check("pdu: an outlet that is off is offered only to be switched on", offered.length === 1, offered.join("|"));
    await page.getByRole("menuitem", { name: "Turn on", exact: true }).click();
    const ask = page.getByRole("alertdialog");
    await t.check("pdu: the window says what gets power again", await ask.getByText("leaf-a01 gets power from this outlet again.").isVisible());
    await ask.getByRole("button", { name: "Turn on" }).click();
    const pdu = devices.find((d) => d.id === cord.pdu_id).name;
    await t.check("pdu: the order ends", await ended(pdu));
    const a = await last(pdu);
    await t.check("pdu: one outlet of the PDU, as asked", a.state === "confirmed" && a.via === "outlet" && a.outlet === cord.outlet, JSON.stringify(a));
    // Off again, which asks for the name of what is plugged in.
    await row.getByRole("button", { name: "Power of outlet" }).click();
    await page.getByRole("menuitem", { name: "Turn off", exact: true }).click();
    const off = page.getByRole("alertdialog");
    const confirm = off.getByRole("button", { name: "Turn off" });
    await t.check("pdu: switching off waits for the name of the device in it", await confirm.isDisabled());
    await page.keyboard.press("Escape");
  });

  await t.step("a server through its outlets", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn003")}`);
    await menu(page).click();
    await page.getByRole("menuitem", { name: "Force restart", exact: true }).click();
    const ask = page.getByRole("alertdialog");
    const choice = ask.getByRole("radiogroup", { name: "Control through" });
    await choice.waitFor();
    await t.check("server: the BMC is what it offers first", (await choice.getByRole("radio", { name: "BMC" }).getAttribute("aria-checked")) === "true");
    await choice.getByRole("radio", { name: "PDU outlets" }).click();
    await ask.getByText("PDU outlets", { exact: true }).nth(0).waitFor();
    const said = await ask.innerText();
    await t.check("server: both of its outlets are named", (said.match(/outlet \d+/g) ?? []).length === 2, said.replaceAll("\n", " "));
    await ask.locator("input.mono").fill("cn003");
    await ask.getByRole("button", { name: "Force restart" }).click();
    await t.check("server: the order ends", await ended("cn003", 120000));
    const a = await last("cn003");
    await t.check("server: off and on again through both outlets", a.state === "confirmed" && a.via === "outlets", JSON.stringify(a));
    const steps = (await api.get(`/power/steps?power_action_id=${a.id}`)).items.filter((s) => s.step === "outlet_cycle" && s.state === "done");
    await t.check("server: a cycle on each PDU", steps.length === 2, JSON.stringify(steps));
  });

  await t.step("a PDU's outlet of a node in a cluster", async () => {
    // The nodes are known once the clusters were read the first time.
    const nodes = await waitFor(async () => (await api.post("/power/nodes", { device_ids: [id("cn001"), id("cn005"), id("cn006")] })).items.filter((n) => n.can_drain).length === 3, 30000);
    await t.check("cluster: the example's nodes are read", nodes);
    const pduA = id("pdu-a01-a");
    // The other power cable of a device, on the other PDU of its rack.
    const other = async (name) => (await outlets(name)).find((o) => o.pdu_id !== pduA);
    const switchOff = async (page, name) => {
      const row = page.locator("main tr", { has: page.getByRole("link", { name, exact: true }) });
      await row.waitFor({ timeout: 20000 });
      await row.getByRole("button", { name: "Power of outlet" }).click();
      await page.getByRole("menuitem", { name: "Turn off", exact: true }).click();
      const ask = page.getByRole("alertdialog");
      await ask.getByText("In the clusters").waitFor();
      return ask;
    };

    // Kept on by its other power cable: the node runs on, and nothing is asked of it.
    let { page } = await t.open("admin", `/devices/${pduA}`);
    let ask = await switchOff(page, "cn001");
    const kept = await waitFor(() => ask.getByText("cn001 keeps power through its other power cables.").isVisible(), 10000);
    const said = await ask.innerText();
    await t.check("cluster: a device kept on by its other cable is said so, with its node, and no drain is asked", kept && /slurm-cn cn001/.test(said) && (await ask.getByRole("radiogroup", { name: "The nodes" }).count()) === 0, said.replaceAll("\n", " "));
    await page.keyboard.press("Escape");

    // Its only power cable: the node is taken out of work first, by the device's own order through
    // its outlets, which are this one alone.
    const cable = (await api.get(`/devices/${(await other("cn005")).pdu_id}/pdu`)).outlets.find((o) => o.device_name === "cn005");
    await api.del(`/cables/${cable.cable_id}`, (await api.get(`/cables/${cable.cable_id}`)).version);
    ({ page } = await t.open("admin", `/devices/${pduA}`));
    ask = await switchOff(page, "cn005");
    await ask.getByText("cn005 has no other power cable, so it loses power.").waitFor();
    const choice = ask.getByRole("radiogroup", { name: "The nodes" });
    await t.check("cluster: the only cable of a node offers to take it out of work first", (await choice.getByRole("radio", { name: "Take out of work first" }).getAttribute("aria-checked")) === "true");
    await ask.getByLabel("Minutes to wait for the nodes to empty").fill("2");
    await ask.locator("input.mono").fill("cn005");
    const sent = page.waitForRequest((q) => q.url().endsWith("/api/v1/power") && q.method() === "POST");
    await ask.getByRole("button", { name: "Turn off" }).click();
    const body = JSON.parse((await sent).postData());
    await t.check("cluster: the order goes to the device through its outlets, with the drain", body.device_ids.join() === String(id("cn005")) && body.via === "outlets" && body.drain === true && body.drain_wait_min === 2 && body.action === "force_off", JSON.stringify(body));
    const done = await waitFor(async () => (await last("cn005"))?.finished_at, 120000);
    const a = await last("cn005");
    const steps = (await api.get(`/power/steps?power_action_id=${a.id}`)).items.map((s) => `${s.step} ${s.target} ${s.state}`);
    await t.check("cluster: the node was taken out of work, then the outlet switched off", !!done && a.state === "confirmed" && steps.includes("drain slurm-cn/cn005 done") && steps.some((s) => s.startsWith("outlet_off pdu-a01-a/") && s.endsWith(" done")), `${a.state} ${steps.join(" | ")}`);

    // Its other power cable already off: the device's order would switch that one too, so the
    // person is sent to the device's own power dialog to take the node out of work first.
    const otherCord = await other("cn006");
    await api.post("/power", { device_ids: [otherCord.pdu_id], action: "force_off", via: "outlet", outlet: otherCord.outlet });
    await t.check("cluster: the other cable of cn006 is off", await waitFor(async () => (await other("cn006"))?.state === "off", 30000));
    ({ page } = await t.open("admin", `/devices/${pduA}`));
    ask = await switchOff(page, "cn006");
    await ask.getByText("The other power cables of cn006 are off, so it loses power.").waitFor();
    await ask.getByRole("button", { name: "Continue with cn006" }).click();
    const device = page.getByRole("alertdialog").filter({ hasText: "Force cn006 to power off?" });
    await t.check("cluster: the device's own power dialog opens, with its node and the drain", await waitFor(() => device.getByRole("radiogroup", { name: "The nodes" }).isVisible(), 10000));
    await page.keyboard.press("Escape");
  });

  await t.step("outlets that cannot be switched", async () => {
    // A PDU that SNMP is off for, and a machine with no BMC in it.
    const pdu = await api.post("/devices", { name: "pdu-plain", kind: "pdu", pdu_outlets: 8 });
    const dev = await api.post("/devices", { name: "box-1", kind: "server" });
    await api.post("/cables", { kind: "power", a: { device_id: dev.id, port: "PSU1" }, b: { device_id: pdu.id, port: "4" } });
    const { page } = await t.open("admin", `/devices/${dev.id}`);
    await menu(page).click();
    await page.getByRole("menuitem", { name: "Force power off", exact: true }).click();
    const ask = page.getByRole("alertdialog");
    await ask.getByText("Its power cables go to outlets that cannot be controlled.").waitFor();
    const said = (await ask.innerText()).replace(/\s+/g, " ");
    await t.check("cannot: the window says why, and asks for no name and no order", /pdu-plain has SNMP off or no SNMP address\./.test(said) && (await ask.getByRole("textbox").count()) === 0 && (await ask.getByRole("button", { name: "Force power off" }).count()) === 0, said);
    await ask.getByRole("link", { name: "Edit PDU" }).click();
    const form = page.getByRole("dialog");
    await t.check("cannot: the way to put it right opens the PDU's form", await waitFor(async () => (await form.getByLabel("Name", { exact: true }).inputValue()) === "pdu-plain", 10000), page.url());
    await t.check("cannot: once, as the address no longer asks for it", !page.url().includes("edit"), page.url());
    await page.keyboard.press("Escape");
  });

  await t.step("several without a BMC", async () => {
    // Two switches with no BMC and a patch panel, which neither a BMC nor an outlet can switch.
    await api.post("/devices", { name: "leaf-pp", kind: "patch_panel" });
    const { page } = await t.open("admin", "/devices?q=leaf-");
    for (const n of ["leaf-a03", "leaf-a04", "leaf-pp"]) await page.locator("main tbody tr", { has: page.getByRole("link", { name: n, exact: true }) }).getByRole("checkbox").click();
    await menu(page).click();
    await page.getByRole("menuitem", { name: "Force power off", exact: true }).click();
    const ask = page.getByRole("alertdialog");
    await ask.getByText("PDU outlets", { exact: true }).waitFor();
    const said = await ask.innerText();
    await t.check("several: the two switches are switched through their outlets, the patch panel left out", /Force 2 devices to power off\?/.test(said) && /leaf-a03, leaf-a04/.test(said) && !/leaf-pp/.test(said), said.replaceAll("\n", " "));
    await ask.getByRole("textbox").fill("2");
    const sent = page.waitForRequest((q) => q.url().endsWith("/api/v1/power") && q.method() === "POST");
    await ask.getByRole("button", { name: "Force power off" }).click();
    const body = JSON.parse((await sent).postData());
    await t.check("several: the order goes to both switches through their outlets", body.device_ids.length === 2 && body.via === "outlets" && body.action === "force_off", JSON.stringify(body));
  });

  await t.step("who may", async () => {
    const cord = (await outlets("leaf-a02"))[0];
    for (const who of ["vera", "otto"]) {
      const { page } = await t.open(who, `/devices/${cord.pdu_id}`);
      await page.locator("main tr", { has: page.getByRole("link", { name: "leaf-a02", exact: true }) }).waitFor({ timeout: 20000 });
      await t.check(`${who}: no switch on the PDU's page`, (await page.getByRole("button", { name: "Power of outlet" }).count()) === 0);
      await page.goto(`${t.base}/devices/${id("leaf-a02")}`);
      await page.locator("main h1").first().waitFor();
      await t.check(`${who}: no power menu`, (await menu(page).count()) === 0);
    }
  });
}
