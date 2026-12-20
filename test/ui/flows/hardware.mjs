// What collection reads of the hardware and who is on it, on the example data: a fault of a RAID
// controller leads to its row, the partitions of a disk open under it, the window of a restart says
// who is signed in, and what InfiniBand sees becomes cables of that kind.
import { Api, device, password, waitFor } from "./lib.mjs";

export const fresh = true;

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
  const named = async (name) => (await api.get(`/devices?q=${name}&limit=10`)).items.find((d) => d.name === name);
  const sheet = (page) => page.locator("aside[role=dialog]");
  const row = (page, text) => page.locator("main table tbody tr", { hasText: text }).locator("visible=true");

  await t.step("issues: a RAID fault leads to its row", async () => {
    const { page } = await t.open("admin", "/issues?q=cn027");
    const array = row(page, "RAID degraded");
    await array.waitFor();
    const all = await page.locator("main table tbody tr").allInnerTexts();
    // The failed disk behind the controller is told by the BMC as well, and is one fault.
    await t.check("issues: a failed disk that two tell of is one", all.filter((x) => x.includes("Disk fault")).length === 1, all.join(" | "));
    await array.getByRole("link", { name: /c0\/v239/ }).first().click();
    await page.waitForURL(/hardware#array/);
    const marked = page.locator("tr.row-marked");
    await marked.waitFor();
    const text = await marked.innerText();
    const seen = await waitFor(() => marked.evaluate((el) => { const b = el.getBoundingClientRect(); return b.top > 0 && b.bottom < innerHeight; }));
    await t.check("device: the array of the fault is marked and in sight", text.includes("c0/v239") && text.includes("Degraded") && seen, text);
    const disk = await row(page, "c0/252:2").innerText();
    await t.check("device: the disk that failed says so", disk.includes("Failed") && disk.includes("Critical"), disk);
  });

  await t.step("device: what is on a disk", async () => {
    const d = await named("st01");
    const { page } = await t.open("admin", `/devices/${d.id}/hardware`);
    const open = page.getByRole("button", { name: "Partitions of nvme1n1" });
    await open.waitFor();
    const closed = await row(page, /meta-state\s*LVM/).count();
    await open.click();
    const inside = await row(page, /meta-state\s*LVM/).innerText();
    await t.check("device: the partitions and volumes of a disk open under it", closed === 0 && inside.includes("ext4") && inside.includes("/var/lib/pool"), inside);
    await open.click();
    await t.check("device: and fold again", (await row(page, /meta-state\s*LVM/).count()) === 0);
  });

  await t.step("power: who is signed in", async () => {
    const gpus = (await api.get("/devices?tag=gpu&limit=100")).items;
    const told = (await api.post("/power/signed-in", { device_ids: gpus.map((d) => d.id) })).items;
    const busy = told.find((x) => x.users.length > 0) ?? told[0];
    const { page } = await t.open("admin", `/devices/${busy.device_id}`);
    await page.getByRole("button", { name: "Power", exact: true }).click();
    await page.getByRole("menuitem", { name: "Restart", exact: true }).click();
    const dialog = page.getByRole("alertdialog").or(page.getByRole("dialog"));
    const line = dialog.getByText(busy.users.length ? /signed in as of/ : /Nobody signed in/);
    await line.waitFor();
    const text = await line.innerText();
    await t.check("power: the window of a restart says who is signed in", busy.users.every((u) => text.includes(u)), text);
  });

  await t.step("cables: what InfiniBand sees", async () => {
    const rack = (await api.get("/racks?limit=500")).items.find((x) => x.name === "A07");
    const sw = await api.post("/devices", device("ib-a07", { kind: "switch", rack_id: rack.id, position_u: 40 }));
    const gpu = await named("gpu01");
    const { page } = await t.open("admin", `/devices/${gpu.id}/network`);
    const port = row(page, "exib_0/1");
    await port.waitFor();
    const before = await port.innerText();
    await port.getByRole("button", { name: "Record as cable" }).click();
    await sheet(page).getByText("Detected over InfiniBand:").waitFor();
    const filled = [await sheet(page).getByLabel("Port").nth(0).inputValue(), await sheet(page).getByLabel("Port").nth(1).inputValue()].join();
    await sheet(page).getByRole("button", { name: "Create" }).click();
    await sheet(page).waitFor({ state: "detached" });
    const made = (await api.get(`/cables?device_id=${sw.id}`)).items[0];
    const matches = await waitFor(async () => (await port.innerText()).includes("Matches"));
    await t.check("device: an InfiniBand neighbor is recorded as a cable of that kind with one press", before.includes("ib-a07") && filled === "exib_0/1,1" && made?.kind === "infiniband" && !!matches, `${filled} ${made?.kind}`);

    // The switch has no collection of its own: its ports are what the machines in them see.
    await page.goto(`${t.base}/devices/${sw.id}/network`);
    await row(page, "gpu04").first().waitFor();
    const ports = await page.locator("main table").first().locator("tbody tr").count();
    await t.check("device: an InfiniBand switch has its ports from its hosts", ports === 8, `${ports} ports`);
    await page.getByRole("button", { name: "Record 7 links found between devices" }).click();
    await sheet(page).getByRole("row", { name: /gpu02/ }).first().waitFor();
    // All of them are InfiniBand, so there is no kind to pick.
    const picks = await sheet(page).getByText("Type of the new cables").count();
    await sheet(page).getByRole("button", { name: "Record 7 cables" }).click();
    await sheet(page).waitFor({ state: "detached" });
    const cables = (await api.get(`/cables?device_id=${sw.id}`)).items;
    await t.check("cables: the rest of the switch is recorded in one go, as InfiniBand", picks === 0 && cables.length === 8 && cables.every((c) => c.kind === "infiniband"), `${cables.length} cables, ${[...new Set(cables.map((c) => c.kind))]}`);
  });
}
