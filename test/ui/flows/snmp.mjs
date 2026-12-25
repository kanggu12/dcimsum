// Switches and PDUs read over SNMP, followed through the pages: a switch's ports and the addresses
// it has learned, a link only those addresses tell of made a cable, what a PDU measures, SNMP set
// up on a device and the credentials of both versions. The machines are the example's, in the
// server's memory, so nothing is sent to anyone.
import { Api, login, password, waitFor } from "./lib.mjs";

export const fresh = true;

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
  const devices = (await api.get("/devices?limit=500")).items;
  const id = (name) => devices.find((d) => d.name === name).id;
  for (const [name, role] of [["olga", "operator"], ["vera", "viewer"]]) await api.post("/users", { username: name, display_name: "", password, role, locale: "en" });
  const leaf = id("leaf-a07");
  const section = (page, title) => page.locator("main section", { has: page.getByRole("heading", { name: title, exact: true }) });
  const sheet = (page) => page.locator("aside[role=dialog]");
  // Collected once by hand, so that no check waits for the schedule.
  const collect = async (...ids) => {
    const { job_id } = await api.post("/collect", { device_ids: ids });
    return waitFor(async () => (await api.get(`/jobs/${job_id}`)).finished_at, 30000);
  };

  await t.step("one that is read over SNMP alone", async () => {
    const pdu = await api.post("/devices", { name: "pdu-new", kind: "pdu", status: "active", host_ip: "192.0.2.77", snmp_enabled: true, collect_enabled: true, height_u: 1, tags: [] });
    const { page } = await t.open("admin", `/devices/${pdu.id}`);
    // The example has a rule that gives every device an SSH credential: nothing is signed in to with it here.
    const line = page.locator("main dl", { hasText: "SNMP" }).first();
    await t.check("alone: its page says that it is read over SNMP, and where SSH is given", await waitFor(async () => /Read over SNMP\s*Give it an SSH credential/.test(await line.innerText())), (await line.innerText()).replaceAll("\n", " "));
    await page.getByRole("button", { name: "Edit" }).first().click();
    await t.check("alone: and so does its form", await sheet(page).getByText("once it has an SSH credential of its own").isVisible());
    await page.context().close();
    await api.del(`/devices/${pdu.id}`, (await api.get(`/devices/${pdu.id}`)).version);
  });

  await t.step("collect", async () => {
    const { page } = await t.open("admin", `/devices/${leaf}`);
    const runs = async () => (await api.get(`/devices/${leaf}/runs?source=snmp`)).items;
    const before = (await runs()).length;
    await page.getByRole("button", { name: "Collect now" }).click();
    await t.check("collect: a switch is read over SNMP when asked by hand", await waitFor(async () => (await runs()).length > before && (await runs())[0].outcome === "ok", 30000), JSON.stringify((await runs())[0]));
    const line = page.locator("main dl", { hasText: "SNMP" });
    await t.check("collect: the device's page says how SNMP went", await waitFor(async () => /SNMP\s+Succeeded/.test(await line.first().innerText()), 10000), (await line.first().innerText()).replaceAll("\n", " "));
  });

  await t.step("ports", async () => {
    const { page } = await t.open("vera", `/devices/${leaf}/network`);
    const ports = section(page, "Port states");
    const rows = ports.locator("tbody tr");
    await rows.first().waitFor();
    const said = await ports.innerText();
    await t.check("ports: how many are up is said, and the first twelve are shown", /\d+ of 50 up/.test(said) && (await rows.count()) === 12, `${await rows.count()} rows`);
    await ports.getByRole("textbox").fill("gpu02");
    const one = await waitFor(async () => (await rows.count()) === 1 && (await rows.first().innerText()).includes("Ethernet2"));
    await t.check("ports: one is found by what is written on it", one, await ports.innerText());
    await rows.first().getByRole("button", { name: "Show" }).click();
    await t.check("ports: the rest of a port is under its row", await waitFor(async () => /MTU\s+9,000/.test(await ports.innerText())));
    await ports.getByRole("textbox").fill("");
    await ports.getByRole("radio", { name: "Down", exact: true }).click();
    const down = await waitFor(async () => (await rows.count()) === 12 && !/\bUp\b/.test((await rows.allInnerTexts()).join(" ")));
    await t.check("ports: those that are down are shown alone", down, (await rows.allInnerTexts()).slice(0, 2).join(" | "));
    await ports.getByRole("textbox").fill("no such port");
    await t.check("ports: a search that finds none says so", await waitFor(() => ports.getByText("No ports match.").isVisible()));
  });

  await t.step("learned addresses", async () => {
    const mac = (await api.get(`/devices/${leaf}/macs`)).items.find((m) => m.owner_name === "st01");
    const { page } = await t.open("vera", `/devices/${leaf}/network`);
    const macs = section(page, "Learned MAC addresses");
    await macs.getByRole("textbox").fill(mac.mac.toUpperCase());
    const rows = macs.locator("tbody tr");
    await t.check("addresses: a machine is found by its address, however it is typed", await waitFor(async () => (await rows.count()) === 1 && (await rows.first().innerText()).includes("st01")), await macs.innerText());
    await macs.getByRole("link", { name: "st01" }).click();
    await t.check("addresses: its name leads to it", await waitFor(async () => page.url().endsWith(`/devices/${mac.owner_id}`)), page.url());
  });

  await t.step("a cable from an address", async () => {
    const { page } = await t.open("olga", `/devices/${leaf}/network`);
    const before = (await api.get(`/cables/links?device_id=${leaf}`)).items;
    await page.getByRole("button", { name: `Record ${before.length} device links` }).click();
    const list = sheet(page).locator("tbody tr");
    await waitFor(async () => (await list.count()) === before.length);
    const ticked = await sheet(page).locator("tbody input:checked").count();
    const marked = await sheet(page).getByText("Found by MAC address").locator("visible=true").count();
    await t.check("links: those found by an address are marked, and start without a tick", before.length === 3 && ticked === 0 && marked === 3, `${before.length} links, ${ticked} ticked, ${marked} marked`);
    await list.filter({ hasText: "st01" }).getByRole("checkbox").click();
    await sheet(page).getByRole("button", { name: "Record 1 cable" }).click();
    await sheet(page).waitFor({ state: "detached" });
    const left = (await api.get(`/cables/links?device_id=${leaf}`)).items;
    const port = (await api.get(`/devices/${leaf}/ports`)).items.find((p) => p.port === "Ethernet21");
    await t.check("links: the one ticked is a cable now, and the others are not", left.length === 2 && !!port.cable && port.state === "matches", `${left.length} left, ${port.state}`);
  });

  await t.step("pdu", async () => {
    const pdu = devices.find((d) => d.kind === "pdu").id;
    await collect(pdu);
    const load = await api.get(`/devices/${pdu}/pdu`);
    const { page } = await t.open("vera", `/devices/${pdu}`);
    const panel = page.locator("main section", { has: page.locator("table", { hasText: "Measured by the PDU" }) }).first();
    await panel.waitFor();
    const said = (await panel.innerText()).replaceAll("\n", " ");
    await t.check("pdu: its own measure stands beside what the devices draw", /Current load\s+[\d.]+ kW/.test(said) && /[\d.]+ A/.test(said) && /Total of connected devices/.test(said), said.slice(0, 400));
    await t.check("pdu: the API has the same measure", load.measured_w > 0 && load.outlets.some((o) => o.measured_w > 0), JSON.stringify(load).slice(0, 200));
    const rows = await panel.locator("tbody tr").count();
    await t.check("pdu: each outlet in use has a row", rows > 0, `${rows} rows`);
  });

  await t.step("set up on a device", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn001")}`);
    await page.getByRole("button", { name: "Edit", exact: true }).click();
    const address = sheet(page).getByLabel("SNMP address");
    const hidden = (await address.count()) === 0;
    await sheet(page).getByRole("switch", { name: "SNMP" }).click();
    await address.fill("not an address!");
    await sheet(page).getByRole("button", { name: "Save" }).click();
    const refused = await waitFor(async () => (await address.getAttribute("aria-invalid")) === "true");
    await t.check("form: the address is asked for once SNMP is on, and a wrong one is refused at its field", hidden && refused);
    await address.fill("192.0.2.240:1161");
    await sheet(page).getByRole("button", { name: "Save" }).click();
    await sheet(page).waitFor({ state: "detached" });
    const d = await api.get(`/devices/${id("cn001")}`);
    await t.check("form: the address is kept with its port", d.snmp_enabled === true && d.snmp_address === "192.0.2.240:1161" && !d.reach_unconfirmed, `${d.snmp_enabled} ${d.snmp_address}`);
  });

  await t.step("an operator's address waits for an admin", async () => {
    const olga = await login(t.base, "olga");
    await olga.put(`/devices/${id("leaf-a08")}`, { ...(await writable(api, id("leaf-a08"))), snmp_address: "192.0.2.241" }, (await api.get(`/devices/${id("leaf-a08")}`)).version);
    const d = await api.get(`/devices/${id("leaf-a08")}`);
    await t.check("form: an operator's change of the SNMP address is not sent a credential until an admin confirms", d.reach_unconfirmed === true, String(d.reach_unconfirmed));
  });

  await t.step("credentials", async () => {
    const { page } = await t.open("admin", "/access/credentials");
    const kind = async (name) => {
      await sheet(page).getByLabel("Type").click();
      await page.getByRole("option", { name }).click();
    };
    await page.getByRole("button", { name: "Add credential" }).click();
    await sheet(page).getByLabel("Name", { exact: true }).fill("flow v3");
    await kind("SNMP v3 user");
    await sheet(page).getByLabel("User name").fill("reader");
    const save = sheet(page).getByRole("button", { name: "Create" });
    await sheet(page).getByLabel("Authentication password").fill("made-up-signing");
    const half = await save.isDisabled();
    await sheet(page).getByLabel("Privacy password").fill("made-up-sealing");
    await t.check("credentials: version 3 asks for both passwords", half && (await save.isEnabled()));
    await save.click();
    await sheet(page).waitFor({ state: "detached" });
    await page.getByRole("button", { name: "Add credential" }).click();
    await sheet(page).getByLabel("Name", { exact: true }).fill("flow v2c");
    await kind("SNMP v2c community");
    const noUser = (await sheet(page).getByLabel("User name").count()) === 0;
    await sheet(page).getByLabel("Community").fill("made-up-community");
    await save.click();
    await sheet(page).waitFor({ state: "detached" });
    const all = await api.get("/credentials");
    const text = JSON.stringify([all, await api.get("/audit?limit=50")]);
    const v3 = all.items.find((c) => c.name === "flow v3");
    await t.check("credentials: both are kept, and no secret comes back", noUser && v3?.kind === "snmp_v3" && v3.auth_protocol !== "" && all.items.some((c) => c.name === "flow v2c") && !text.includes("made-up-"), JSON.stringify(v3));
    // Opened again: the secrets are not there, and saving without them keeps them.
    await page.locator("main tbody tr", { hasText: "flow v3" }).click();
    const empty = (await sheet(page).getByLabel("Authentication password").inputValue()) === "" && (await sheet(page).getByLabel("Privacy password").inputValue()) === "";
    await sheet(page).getByLabel("Name", { exact: true }).fill("flow v3 again");
    await sheet(page).getByRole("button", { name: "Save" }).click();
    await sheet(page).waitFor({ state: "detached" });
    const kept = (await api.get("/credentials")).items.find((c) => c.name === "flow v3 again");
    await t.check("credentials: a name changed alone leaves the passwords as they are", empty && !!kept && kept.has_secret !== false, JSON.stringify(kept));
  });
}

// writable is a device as a PUT takes it.
async function writable(api, id) {
  const d = await api.get(`/devices/${id}`);
  const keys = [
    "name", "kind", "status", "role_id", "tags", "description", "rack_id", "position_u", "height_u", "face", "full_depth", "bays", "bay", "host_ip", "ssh_port",
    "access_path_id", "bmc_address", "bmc_protocol", "bmc_tls", "bmc_access_path_id", "snmp_enabled", "snmp_address", "collect_enabled", "collect_interval_min",
    "recorded_manufacturer", "recorded_model", "recorded_serial", "recorded_hostname", "asset_tag",
  ];
  return Object.fromEntries(keys.filter((k) => d[k] !== undefined).map((k) => [k, d[k]]));
}
