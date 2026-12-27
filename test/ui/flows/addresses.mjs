// The address plan as a person works with it: a network's gateway and DHCP range keep out of the
// way of the address that is offered, a reservation outside the network is refused where it would
// not be seen, one in no network is listed and can be changed, and an address set aside for
// something else than the device that has it is a conflict.
import { device, place, sleep, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  await place(api);
  const sheet = (page) => page.locator("aside[role=dialog]");

  await t.step("addresses: gateway and DHCP range", async () => {
    const { page } = await t.open("admin", "/ip");
    await page.getByRole("button", { name: "Add network" }).first().click();
    const s = sheet(page);
    await s.getByLabel("Network", { exact: true }).fill("10.8.0.0/24");
    await s.getByLabel("VLAN name").fill("hosts");
    await s.getByLabel("Gateway").fill("10.9.0.1");
    await s.getByLabel("DNS").fill("10.8.0.53, 10.8.0.54");
    await s.getByLabel("DHCP start").fill("10.8.0.2");
    await s.getByLabel("DHCP end").fill("10.8.0.99");
    await s.getByRole("button", { name: "Create" }).click();
    const refused = await waitFor(async () => (await s.innerText()).includes("This address is not in the network."));
    await t.check("addresses: a gateway outside the network is refused at its field", !!refused);
    await s.getByLabel("Gateway").fill("10.8.0.1");
    await s.getByRole("button", { name: "Create" }).click();
    await s.waitFor({ state: "detached" });
    const facts = await waitFor(async () => {
      const text = await page.locator("main").innerText();
      return text.includes("10.8.0.2 - 10.8.0.99") && text;
    });
    await t.check("addresses: a network shows its gateway, resolvers and DHCP range", !!facts && facts.includes("10.8.0.53, 10.8.0.54") && facts.includes("hosts"), String(facts).slice(0, 300));
    // The gateway is .1 and .2 to .99 are the DHCP server's, so the first to offer is .100.
    await page.getByRole("button", { name: "Reserve address" }).first().click();
    const offered = await sheet(page).getByLabel("Address", { exact: true }).inputValue();
    await t.check("addresses: the address offered is past the gateway and the DHCP range", offered === "10.8.0.100", offered);

    // An address outside the network is refused before it is sent.
    await sheet(page).getByLabel("Address", { exact: true }).fill("10.9.0.5");
    const off = await sheet(page).getByRole("button", { name: "Reserve", exact: true }).isDisabled();
    const said = (await sheet(page).innerText()).includes("Not in 10.8.0.0/24.");
    await t.check("addresses: an address outside the network is not reserved from its page", off && said, `button off ${off}, said ${said}`);
    await sheet(page).getByLabel("Address", { exact: true }).fill("10.8.0.100");
    await sheet(page).getByLabel("Name", { exact: false }).first().fill("VIP");
    await sheet(page).getByRole("button", { name: "Reserve", exact: true }).click();
    await sheet(page).waitFor({ state: "detached" });
    await page.locator("tr", { hasText: "10.8.0.100" }).waitFor();

    // A device that takes it makes a conflict, and giving the reservation to the device ends it.
    await api.post("/devices", device("lb01", { host_ip: "10.8.0.100" }));
    const row = page.locator("tr", { hasText: "10.8.0.100" });
    const clash = await waitFor(async () => (await row.innerText()).includes("Conflict"));
    await t.check("addresses: a device at an address set aside for something else is a conflict", !!clash, await row.innerText());
    await row.getByRole("button", { name: "Edit the reservation of 10.8.0.100" }).click();
    await sheet(page).getByLabel("Name", { exact: false }).first().fill("lb01");
    await sheet(page).getByRole("button", { name: "Save" }).click();
    await sheet(page).waitFor({ state: "detached" });
    const settled = await waitFor(async () => !(await row.innerText()).includes("Conflict"));
    await t.check("addresses: a reservation under the device's own name is no conflict", !!settled, await row.innerText());
  });

  await t.step("addresses: the map", async () => {
    const net = (await api.get("/prefixes")).items.find((p) => p.cidr === "10.8.0.0/24");
    const { page } = await t.open("admin", `/ip/${net.id}`);
    const cell = (a) => page.locator(`[data-address="${a}"]`);
    await cell("10.8.0.1").waitFor();
    const kinds = await Promise.all(["10.8.0.0", "10.8.0.1", "10.8.0.50", "10.8.0.100", "10.8.0.101"].map((a) => cell(a).getAttribute("data-kind")));
    await t.check("addresses: the map says what each address is", kinds.join() === "edge,gateway,dhcp,host,free", kinds.join());
    await cell("10.8.0.100").hover();
    const card = page.locator("[data-hover-card]");
    await card.waitFor();
    await t.check("addresses: and who has it", (await card.innerText()).includes("lb01"), await card.innerText());
    // A free address is taken by pressing it.
    await cell("10.8.0.120").click();
    const asked = await sheet(page).getByLabel("Address", { exact: true }).inputValue();
    await sheet(page).getByLabel("Name", { exact: false }).first().fill("From the map");
    await sheet(page).getByRole("button", { name: "Reserve", exact: true }).click();
    await sheet(page).waitFor({ state: "detached" });
    const taken = await waitFor(async () => (await cell("10.8.0.120").getAttribute("data-kind")) === "reserved");
    await t.check("addresses: a free one is reserved from the map", asked === "10.8.0.120" && !!taken, asked);
    // The arrows go from cell to cell, and Enter opens the device that has the address.
    await cell("10.8.0.101").focus();
    await page.keyboard.press("ArrowLeft");
    await page.keyboard.press("Enter");
    await page.waitForURL(/\/devices\/\d+/);
    await t.check("addresses: an address leads to its device", !!(await waitFor(() => page.getByRole("heading", { name: "lb01" }).isVisible())));
  });

  await t.step("addresses: reservations in no network", async () => {
    await api.post("/reservations", { address: "203.0.113.9", name: "Lost one", description: "", device_id: null });
    const { page } = await t.open("admin", "/ip");
    const row = page.locator("tr", { hasText: "203.0.113.9" });
    await page.getByRole("link", { name: /^Reservations outside\s*1$/ }).click();
    await row.waitFor();
    await t.check("addresses: a reservation in no network is in a tab beside the networks", (await row.innerText()).includes("Lost one"));
    await row.getByRole("button", { name: "Release 203.0.113.9" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Release" }).click();
    await row.waitFor({ state: "detached" });
    await t.check("addresses: and can be freed there", (await api.get("/reservations?outside=true")).total === 0);
  });

  await t.step("addresses: a network of many addresses", async () => {
    const p = await api.post("/prefixes", { cidr: "10.20.0.0/16", name: "", vlan: null, site_id: null, description: "" });
    for (let i = 0; i < 230; i++) await api.post("/devices", device(`many-${String(i).padStart(3, "0")}`, { host_ip: `10.20.${i >> 7}.${(i & 127) + 1}` }));
    const { page } = await t.open("admin", `/ip/${p.id}`);
    await page.locator("main table tbody tr", { hasText: "10.20.0.1" }).first().waitFor();
    const first = await page.locator("main table tbody tr").count();
    await page.getByRole("button", { name: "Next page" }).click();
    await page.locator("main table tbody tr", { hasText: "many-050" }).waitFor();
    await page.getByRole("button", { name: "Page 5", exact: true }).click();
    await page.locator("main table tbody tr", { hasText: "many-229" }).waitFor();
    const last = await page.locator("main table tbody tr").count();
    await t.check("addresses: a large network comes a page at a time", first === 50 && last === 30, `first ${first}, last ${last}`);
    // Searching starts again from the first page.
    await page.getByLabel("Address, device or name").fill("many-005");
    await page.locator("main table tbody tr", { hasText: "many-005" }).waitFor();
    await sleep(300);
    const found = await page.locator("main table tbody tr").count();
    await t.check("addresses: a search finds one device among them", found === 1 && !page.url().includes("offset"), `${found} rows, ${page.url()}`);
  });

  // In a wide window the list goes on beside itself, down one column and then the next.
  await t.step("addresses: a wide window", async () => {
    const { page } = await t.open("admin", "/ip");
    const net = await api.post("/prefixes", { cidr: "10.77.0.0/24" });
    for (let i = 101; i < 126; i++) await api.post("/reservations", { address: `10.77.0.${i}`, name: `vip-${i}` });
    for (const [width, want] of [[1280, 1], [1920, 2], [2560, 3]]) {
      await page.setViewportSize({ width, height: 1200 });
      await page.goto(`${t.base}/ip/${net.id}`);
      await page.locator("tr", { hasText: "10.77.0.125" }).waitFor();
      const seen = await page.locator("main table").last().evaluate((table) => {
        const is = (c) => /^10\.77\./.test(c.textContent.trim());
        const rows = [...table.tBodies[0].rows].map((r) => [...r.cells].filter(is).map((c) => ({ text: c.textContent.trim(), left: Math.round(c.getBoundingClientRect().left), width: Math.round(c.getBoundingClientRect().width) })));
        const columns = Math.max(...rows.map((r) => r.length));
        const down = Array.from({ length: columns }, (_, c) => rows.map((r) => r[c]).filter(Boolean));
        return { columns, read: down.flat().map((x) => Number(x.text.split(".")[3])), widths: down.map((d) => d[0].width) };
      });
      const inOrder = seen.read.every((a, i) => !i || seen.read[i - 1] < a);
      await t.check(`addresses: ${want} beside each other at ${width}, read down and then across`, seen.columns === want && inOrder && seen.read.length === 25 && Math.max(...seen.widths) - Math.min(...seen.widths) <= 1, JSON.stringify(seen));
      const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
      await t.check(`addresses: nothing goes past the window at ${width}`, over <= 0, `${over} px`);
    }
  });
}
