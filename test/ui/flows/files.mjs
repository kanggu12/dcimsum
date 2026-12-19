// The device list as a file: what is filtered is what the file holds, each form saves under its
// name, and the two that name jump hosts are an operator's.
import { readFileSync } from "node:fs";
import { device, user } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  await api.post("/devices", device("web01", { host_ip: "192.0.2.10", tags: ["web"] }));
  await api.post("/devices", device("web02", { host_ip: "192.0.2.11", tags: ["web"], description: "=1+1" }));
  await api.post("/devices", device("db01", { host_ip: "192.0.2.20" }));
  // take presses a row's button and gives the file back.
  const take = async (page, name) => {
    const [d] = await Promise.all([page.waitForEvent("download"), page.getByRole("link", { name: `Download: ${name}` }).click()]);
    return { name: d.suggestedFilename(), text: readFileSync(await d.path(), "utf8") };
  };

  await t.step("devices: the filtered list as files", async () => {
    const { page } = await t.open("admin", "/devices?q=web");
    await page.getByRole("button", { name: "Download" }).click();
    await page.getByText("2 devices").last().waitFor();
    const csv = await take(page, "CSV");
    await t.check("files: the CSV holds the filtered devices, formulas guarded", /^devices-.*\.csv$/.test(csv.name) && csv.text.includes("web01") && csv.text.includes("'=1+1") && !csv.text.includes("db01"), `${csv.name}: ${csv.text.slice(0, 80)}`);
    const xlsx = await take(page, "Excel");
    await t.check("files: the workbook is a workbook", /\.xlsx$/.test(xlsx.name) && xlsx.text.startsWith("PK"), xlsx.name);
    const ssh = await take(page, "ssh_config");
    await t.check("files: the ssh_config has the hosts", ssh.text.includes("Host web01\n  HostName 192.0.2.10") && !ssh.text.includes("db01"), ssh.name);
    const yml = await take(page, "Ansible inventory");
    await t.check("files: the inventory has the hosts and groups", yml.text.includes('"web02":') && yml.text.includes("tag_web:"), yml.name);
  });

  await t.step("a viewer takes the list and not the hosts", async () => {
    await user(api, "vera", "viewer");
    const { page } = await t.open("vera", "/devices");
    await page.getByRole("button", { name: "Download" }).click();
    await page.getByRole("link", { name: "Download: CSV" }).waitFor();
    const csv = await take(page, "CSV");
    const n = await page.getByRole("link", { name: /^Download:/ }).count();
    await t.check("files: a viewer is offered the sheets only", n === 2 && csv.text.includes("db01"), `${n} offered`);
  });

  await t.step("import and export: every device", async () => {
    const { page } = await t.open("admin", "/import");
    await page.getByRole("button", { name: "Download" }).click();
    const csv = await take(page, "CSV");
    await t.check("files: the import and export page gives every device", ["web01", "web02", "db01"].every((n) => csv.text.includes(n)));
  });
}
