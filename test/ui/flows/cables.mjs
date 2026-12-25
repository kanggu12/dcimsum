// Cables as a person records them: one with its other end open, filled in later, and the way from
// the audit log to the one cable an entry is about.
import { device, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const sheet = (page) => page.locator("aside[role=dialog]");
  const sw = await api.post("/devices", device("leaf-01", { kind: "switch" }));
  const cn = await api.post("/devices", device("cn01"));
  await api.post("/devices", device("cn02"));
  // pick chooses a device in one of the form's two device fields.
  const pick = async (page, label, name) => {
    await sheet(page).getByLabel(label).click();
    await page.keyboard.type(name);
    // The list has come to rest: a row that moves up under the press is not taken.
    await waitFor(async () => (await page.getByRole("option").count()) === 1);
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
    // Of the other end both are asked, or neither.
    const asks = async () => (await sheet(page).locator("label").allInnerTexts()).filter((l) => /optional/.test(l) && /B end|Port/.test(l)).map((l) => l.replace(/\s+/g, " ").trim()).join(", ");
    await t.check("cables: a port at the other end asks for its device", /Port/.test(await asks()) && !/B end/.test(await asks()), await asks());
    await sheet(page).getByLabel("Port").nth(1).fill("");
    await pick(page, "B end device", "cn02");
    await t.check("cables: and a device there for its port", (await sheet(page).getByRole("button", { name: "Create" }).isDisabled()) && !/Port/.test(await asks()), await asks());
    await sheet(page).getByRole("button", { name: "Clear" }).click();
    await t.check("cables: with neither the other end may be left open", /B end device/.test(await asks()) && /Port/.test(await asks()), await asks());
    await sheet(page).getByRole("button", { name: "Create" }).click();
    await sheet(page).waitFor({ state: "detached" });
    const row = page.locator("main table tbody tr", { hasText: "leaf-01" });
    await row.waitFor();
    await t.check("cables: a cable is recorded with one end", half && (await row.innerText()).includes("Not recorded"), `half an end refused ${half}; ${await row.innerText()}`);
    await page.getByRole("switch", { name: "One end only" }).click();
    await row.waitFor();
    await row.getByRole("cell", { name: "Copper" }).click();
    await pick(page, "B end device", "cn01");
    await sheet(page).getByLabel("Port").nth(1).fill("eth0");
    await sheet(page).getByRole("button", { name: "Save" }).click();
    await sheet(page).waitFor({ state: "detached" });
    await page.getByText("No cables match.").waitFor();
    const c = (await api.get("/cables")).items[0];
    await t.check("cables: the other end is filled in later", c.b?.device_id === cn.id && c.b?.port === "eth0", JSON.stringify(c.b));
  });

  await t.step("cables: one after another, from the ports a device has", async () => {
    const half40 = await api.post("/cables", { kind: "copper", status: "connected", a: { device_id: sw.id, port: "Ethernet40" } });
    const { page } = await t.open("admin", "/cables?add=1");
    const port = (n) => sheet(page).getByRole("combobox", { name: "Port" }).nth(n);
    await pick(page, "A end device", "leaf-01");
    await port(0).click();
    // Ethernet7 has the cable from before: the list says what is at it.
    const taken = page.getByRole("option", { name: /Ethernet7/ });
    await t.check("cables: the port list says which are taken, and by what", await waitFor(async () => (await taken.innerText()).includes("cn01 eth0")), await taken.innerText());
    // A cable with its other end open says that, and nothing after a comma.
    const half = page.getByRole("option", { name: /Ethernet40/ });
    await t.check("cables: a port whose cable has one end says so", await waitFor(async () => (await half.innerText()).trim().endsWith("in use, other end not recorded")), await half.innerText());
    await api.del(`/cables/${half40.id}`, half40.version);
    await port(0).fill("Ethernet8");
    await pick(page, "B end device", "cn01");
    await port(1).fill("eth1");
    await sheet(page).getByRole("button", { name: "Save and add another" }).click();
    const next = await waitFor(async () => (await port(0).inputValue()) === "Ethernet9" && (await port(1).inputValue()) === "eth2");
    await t.check("cables: the form stays for the next cable, each end at its next port", !!next, `${await port(0).inputValue()}, ${await port(1).inputValue()}`);
    // To the next server of the rack: the same port of another machine.
    await pick(page, "B end device", "cn02");
    await t.check("cables: another device is asked for the same port", (await port(1).inputValue()) === "eth1", await port(1).inputValue());
    // With that end taken away again its port goes too, and the cable can be saved with one end.
    await sheet(page).getByRole("button", { name: "Clear" }).click();
    const open = await waitFor(async () => (await port(1).inputValue()) === "" && (await sheet(page).getByRole("button", { name: "Create" }).isEnabled()));
    await t.check("cables: an end taken away leaves no port behind", !!open, await port(1).inputValue());
    await pick(page, "B end device", "cn02");
    await port(1).fill("eth1");
    await sheet(page).getByRole("button", { name: "Create" }).click();
    await sheet(page).waitFor({ state: "detached" });
    const all = (await api.get("/cables")).items.map((c) => `${c.a.device_name} ${c.a.port} ${c.b?.device_name} ${c.b?.port}`);
    await t.check("cables: both are there", all.includes("leaf-01 Ethernet8 cn01 eth1") && all.includes("leaf-01 Ethernet9 cn02 eth1"), all.join("; "));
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
