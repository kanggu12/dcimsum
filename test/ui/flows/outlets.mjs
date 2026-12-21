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
  const ended = (name) => waitFor(async () => !!(await last(name))?.finished_at, 60000);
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
    await row.getByRole("button", { name: "Power of outlet" }).click();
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
    await t.check("server: the order ends", await ended("cn003"));
    const a = await last("cn003");
    await t.check("server: off and on again through both outlets", a.state === "confirmed" && a.via === "outlets", JSON.stringify(a));
    const steps = (await api.get(`/power/steps?power_action_id=${a.id}`)).items.filter((s) => s.step === "outlet_cycle" && s.state === "done");
    await t.check("server: a cycle on each PDU", steps.length === 2, JSON.stringify(steps));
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
