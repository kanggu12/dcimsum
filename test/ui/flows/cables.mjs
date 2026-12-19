// Cables as a person records them: one with its other end open, filled in later, and the way from
// the audit log to the one cable an entry is about.
import { device, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const sheet = (page) => page.locator("aside[role=dialog]");
  const sw = await api.post("/devices", device("leaf-01", { kind: "switch" }));
  const cn = await api.post("/devices", device("cn01"));
  // pick chooses a device in one of the form's two device fields.
  const pick = async (page, label, name) => {
    await sheet(page).getByLabel(label).click();
    await page.keyboard.type(name);
    await page.getByRole("option", { name: new RegExp(name) }).first().click();
  };

  await t.step("cables: one end, then the other", async () => {
    const { page } = await t.open("admin", "/cables");
    await page.getByRole("button", { name: "Add cable" }).first().click();
    await pick(page, "A end device", "leaf-01");
    await sheet(page).getByLabel("Port").first().fill("Ethernet7");
    // A port without its device is neither an end nor an open one.
    await sheet(page).getByLabel("Port").nth(1).fill("eth0");
    const half = await sheet(page).getByRole("button", { name: "Create" }).isDisabled();
    await sheet(page).getByLabel("Port").nth(1).fill("");
    await sheet(page).getByRole("button", { name: "Create" }).click();
    await sheet(page).waitFor({ state: "detached" });
    const row = page.locator("main table tbody tr", { hasText: "leaf-01" });
    await row.waitFor();
    await t.check("cables: a cable is recorded with one end", half && (await row.innerText()).includes("Not recorded"), `half an end refused ${half}; ${await row.innerText()}`);
    await page.getByRole("button", { name: "One end only" }).click();
    await row.waitFor();
    await row.getByRole("cell", { name: "Copper" }).click();
    await pick(page, "B end device", "cn01");
    await sheet(page).getByLabel("Port").nth(1).fill("eth0");
    await sheet(page).getByRole("button", { name: "Save" }).click();
    await sheet(page).waitFor({ state: "detached" });
    await page.getByText("No cable matches.").waitFor();
    const c = (await api.get("/cables")).items[0];
    await t.check("cables: the other end is filled in later", c.b?.device_id === cn.id && c.b?.port === "eth0", JSON.stringify(c.b));
  });

  await t.step("cables: from the audit log", async () => {
    // Enough other cables that the one looked for is not on the list's first page.
    for (let i = 0; i < 60; i++) await api.post("/cables", { kind: "copper", status: "connected", a: { device_id: sw.id, port: `Ethernet${100 + i}` } });
    const last = await api.post("/cables", { kind: "fiber", status: "connected", label: "LOOKED-FOR", a: { device_id: sw.id, port: "Ethernet99" }, b: { device_id: cn.id, port: "eth9" } });
    const { page } = await t.open("admin", "/audit?entity=cable");
    await page.locator("main table tbody tr", { hasText: "leaf-01:Ethernet99" }).getByRole("link").first().click();
    await page.locator("main table tbody tr", { hasText: "LOOKED-FOR" }).waitFor();
    const n = await page.locator("main table tbody tr").count();
    await t.check("audit: a cable's entry leads to that cable", n === 1 && page.url().includes(`cable=${last.id}`), `${n} rows at ${page.url()}`);
    await page.getByRole("button", { name: "Clear filters" }).click();
    const all = await waitFor(async () => (await page.locator("main table tbody tr").count()) > 1);
    await t.check("cables: clearing the filter shows the others", !!all);
  });

  await t.step("device: a cable between two of its own ports", async () => {
    await api.post("/cables", { kind: "dac", status: "connected", a: { device_id: cn.id, port: "ib0" }, b: { device_id: cn.id, port: "ib1" } });
    const { page } = await t.open("admin", `/devices/${cn.id}/network`);
    const row = (port) => page.locator("main table tbody tr", { has: page.getByRole("cell", { name: port, exact: true }) });
    await row("ib0").waitFor();
    const [one, two] = [await row("ib0").innerText(), await row("ib1").innerText()];
    await t.check("device: a cable between two ports of one device is at both", one.includes("ib1") && two.includes("ib0"), `${one} | ${two}`);
  });
}
