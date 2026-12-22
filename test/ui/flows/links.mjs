// From what LLDP sees to the cables on record: a difference and a port open the cable's form filled
// in, many links are recorded at once, and a switch nothing is collected from has its ports from
// the machines plugged into it. What was seen is written into the data folder as a collection
// would leave it; a save of each device then works its drift out from that.
import { DatabaseSync } from "node:sqlite";
import { device, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const sheet = (page) => page.locator("aside[role=dialog]");
  const row = (page, text) => page.locator("main table tbody tr", { hasText: text }).locator("visible=true");
  const sw = await api.post("/devices", device("leaf-01", { kind: "switch" }));
  const cn = [];
  for (let i = 1; i <= 6; i++) cn.push(await api.post("/devices", device(`cn0${i}`)));
  // cn01 is on record in the port cn02 is really in.
  await api.post("/cables", { kind: "dac", status: "connected", label: "L-2", a: { device_id: cn[0].id, port: "eth0" }, b: { device_id: sw.id, port: "Ethernet2" } });

  const db = new DatabaseSync(`/w/data/${t.area}/dcimsum.db`);
  db.exec("PRAGMA busy_timeout = 10000");
  db.exec("BEGIN IMMEDIATE");
  const now = Date.now();
  for (const [i, d] of cn.entries()) {
    db.prepare("INSERT INTO runs (device_id, source, started_at, finished_at, outcome, duration_ms) VALUES (?, 'ssh', ?, ?, 'ok', 100)").run(d.id, now, now + 100);
    db.prepare("INSERT INTO device_now (device_id, ssh_ok, ssh_seen_at) VALUES (?, 1, ?) ON CONFLICT (device_id) DO UPDATE SET ssh_ok = 1, ssh_seen_at = excluded.ssh_seen_at").run(d.id, now + 100);
    // The switch calls itself by its full name, as switches do.
    db.prepare("INSERT INTO observed_neighbors (device_id, local_port, chassis_id, system_name, port_id, port_descr, mgmt_address, source) VALUES (?, 'eth0', '', 'leaf-01.example.net', ?, '', '', 'ssh')").run(d.id, `Ethernet${i + 1}`);
  }
  db.exec("COMMIT");
  db.close();
  // A save works out a device's drift.
  const fields = ["name", "kind", "status", "height_u", "face", "full_depth", "ssh_port", "bmc_protocol", "bmc_tls", "recorded_hostname", "recorded_manufacturer", "recorded_model", "recorded_serial", "asset_tag", "description", "tags", "collect_enabled"];
  for (const d of cn) {
    const cur = await api.get(`/devices/${d.id}`);
    await api.put(`/devices/${d.id}`, { ...Object.fromEntries(fields.map((k) => [k, cur[k]])), description: "x" }, cur.version);
  }

  await t.step("drift: a cable put right from the list", async () => {
    const { page } = await t.open("admin", "/drift");
    await row(page, "Cable, port eth0").getByRole("button", { name: "Edit cable" }).click();
    await sheet(page).getByText("Detected by LLDP:").waitFor();
    const was = await sheet(page).getByLabel("Port").nth(1).inputValue();
    await sheet(page).getByRole("button", { name: "Use these values" }).click();
    const is = await sheet(page).getByLabel("Port").nth(1).inputValue();
    await sheet(page).getByRole("button", { name: "Save" }).click();
    await sheet(page).waitFor({ state: "detached" });
    const gone = await waitFor(async () => (await row(page, "Cable, port eth0").count()) === 0, 5000);
    const c = (await api.get("/cables")).items[0];
    await t.check("drift: the cable's form takes what LLDP sees", was === "Ethernet2" && is === "Ethernet1" && c.b.port === "Ethernet1" && c.label === "L-2" && !!gone, `${was} to ${is}, saved ${c.b.port}`);
  });

  await t.step("drift: a neighbor recorded as a cable", async () => {
    const { page } = await t.open("admin", "/drift");
    const line = row(page, "leaf-01.example.net Ethernet2");
    await line.getByRole("button", { name: "Record as cable" }).click();
    await sheet(page).getByText("Detected by LLDP:").waitFor();
    const ports = [await sheet(page).getByLabel("Port").nth(0).inputValue(), await sheet(page).getByLabel("Port").nth(1).inputValue()];
    await sheet(page).getByRole("button", { name: "Create" }).click();
    await sheet(page).waitFor({ state: "detached" });
    const made = (await api.get(`/cables?device_id=${cn[1].id}`)).items[0];
    await t.check("drift: a neighbor becomes a cable with both ends filled in", ports.join() === "eth0,Ethernet2" && made?.a.device_id === cn[1].id && made?.b.device_id === sw.id, `${ports} ${JSON.stringify(made)}`);
  });

  await t.step("device: a port's neighbor, and a switch's ports", async () => {
    const { page } = await t.open("admin", `/devices/${sw.id}/network`);
    await row(page, "Ethernet3").waitFor();
    const text = await row(page, "Ethernet3").innerText();
    const matches = await row(page, "Ethernet1").innerText();
    await t.check("device: a switch's ports come from the machines in them", text.includes("cn03") && text.includes("Not recorded") && text.includes("detected from the other side") && matches.includes("Matches"), `${text} | ${matches}`);
    await row(page, "Ethernet3").getByRole("link", { name: "cn03" }).click();
    await page.waitForURL(new RegExp(`/devices/${cn[2].id}`));
    await page.goto(`${page.url().split("?")[0].replace(/\/$/, "")}/network`);
    await row(page, "eth0").getByRole("link", { name: "leaf-01" }).click();
    const there = await waitFor(async () => page.url().includes(`/devices/${sw.id}`));
    await t.check("device: a neighbor's name leads to the device on record", !!there, page.url());
    await page.goto(`${t.base}/devices/${cn[2].id}/network`);
    await row(page, "eth0").getByRole("button", { name: "Record as cable" }).click();
    await sheet(page).getByRole("button", { name: "Create" }).click();
    await sheet(page).waitFor({ state: "detached" });
    const ok = await waitFor(async () => (await row(page, "eth0").innerText()).includes("Matches"));
    await t.check("device: a port's neighbor is recorded from its row", !!ok, await row(page, "eth0").innerText());
  });

  await t.step("cables: many links at once", async () => {
    const { page } = await t.open("admin", "/cables");
    await page.getByRole("button", { name: "Record 3 device links" }).click();
    await sheet(page).getByRole("row", { name: /cn05/ }).waitFor();
    await sheet(page).getByRole("checkbox", { name: "cn05 eth0" }).uncheck();
    await sheet(page).getByRole("button", { name: "Record 2 cables" }).click();
    await sheet(page).waitFor({ state: "detached" });
    const left = await api.get("/cables/links");
    const n = (await api.get("/cables")).total;
    const button = await waitFor(async () => (await page.getByRole("button", { name: "Record 1 device link" }).count()) === 1);
    await t.check("cables: the links ticked are recorded in one go", left.total === 1 && left.items[0].a.device_name === "cn05" && n === 5 && !!button, `${left.total} left, ${n} cables`);
  });

  await t.step("a viewer has no way to change a cable", async () => {
    await user(api, "vera", "viewer");
    const { page } = await t.open("vera", `/devices/${sw.id}/network`);
    await row(page, "Ethernet1").waitFor();
    // Tracing a cable only reads, and is a viewer's too; its name has "cable" in it, so it is left
    // out of both counts.
    const table = page.locator("main table").first();
    const trace = (where) => where.getByRole("button", { name: /^Trace the cable( of .+)?$/ }).count();
    const n = (await table.getByRole("button").count()) - (await trace(table)) + (await page.getByRole("button", { name: /cable|device links?/i }).count()) - (await trace(page));
    await t.check("device: a viewer sees the ports without buttons", n === 0, `${n} buttons`);
  });
}
