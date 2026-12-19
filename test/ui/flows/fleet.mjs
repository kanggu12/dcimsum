// Devices compared with each other: the drift page names two devices that say the same serial and
// the one of a group left behind in an upgrade. What collection saw is written into the data folder
// as a collection would leave it.
import { DatabaseSync } from "node:sqlite";
import { device } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const role = await api.post("/roles", { name: "Compute" });
  const made = [];
  for (let i = 1; i <= 5; i++) made.push(await api.post("/devices", device(`cn0${i}`, { role_id: role.id, recorded_model: "EX-1", recorded_serial: i === 5 ? "SN-002" : `SN-00${i}` })));
  const db = new DatabaseSync(`/w/data/${t.area}/dcimsum.db`);
  db.exec("PRAGMA busy_timeout = 10000");
  db.exec("BEGIN IMMEDIATE");
  const fact = db.prepare("INSERT INTO facts (device_id, key, value, source, run_id, observed_at, changed_at) VALUES (?, ?, ?, 'ssh', 1, ?, ?)");
  for (const [i, d] of made.entries()) {
    fact.run(d.id, "kernel.release", JSON.stringify(i === 2 ? "5.15.0-105" : "6.8.0-51"), Date.now(), Date.now());
    fact.run(d.id, "memory.total_bytes", JSON.stringify((i === 2 ? 448 : 512) * 2 ** 30 - i * 2 ** 20), Date.now(), Date.now());
  }
  db.exec("COMMIT");
  db.close();

  await t.step("the same serial on two devices", async () => {
    const { page } = await t.open("admin", "/drift");
    await page.getByRole("link", { name: "Same twice 1" }).click();
    const table = page.locator("main table");
    await table.getByText("SN-002").waitFor();
    const text = (await table.innerText()).replace(/\s+/g, " ");
    await t.check("fleet: the two devices of one serial are listed", text.includes("cn02") && text.includes("cn05") && !text.includes("cn01") && page.url().endsWith("/drift/duplicates"), text);
    // Put right on one of them, the pair is gone, by the event of the save.
    const d = await api.get(`/devices/${made[4].id}`);
    await api.put(`/devices/${d.id}`, { ...device("cn05", { role_id: role.id, recorded_model: "EX-1", recorded_serial: "SN-005" }) }, d.version);
    await page.getByText("No two devices have the same serial or hostname.").waitFor();
    await t.check("fleet: a serial put right leaves the page", true);
  });

  await t.step("one unlike its group", async () => {
    const { page } = await t.open("admin", "/drift/outliers");
    const table = page.locator("main table");
    await table.getByText("5.15.0-105").waitFor();
    const text = (await table.innerText()).replace(/\s+/g, " ");
    await t.check("fleet: the one left behind is named with what the group has", text.includes("cn03") && text.includes("6.8.0-51") && text.includes("448 GiB 512 GiB 4 of 5 devices") && !text.includes("cn01"), text);
  });
}
