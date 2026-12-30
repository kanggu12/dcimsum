// The chain of power from end to end: the empty page, a source, a panel and a circuit recorded on
// the page and a PDU plugged in, the tree with its loads, what a failure of a source does in the
// list and on the plan, the rack's and the PDU's pages naming their circuit, a device's feeds
// where its fault points, what a viewer has, and a circuit deleted with its PDU left on none.
import { device, keepMine, place, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { room, rack } = await place(api);
  await user(api, "olive", "operator");
  await user(api, "vera", "viewer");
  const pdu = (name, u) => api.post("/devices", device(name, { kind: "pdu", rack_id: rack.id, position_u: u, height_u: 1, pdu_volts: 230, pdu_amps: 16, pdu_phases: 1 }));
  const pduA = await pdu("pdu-a", 41);
  const pduB = await pdu("pdu-b", 42);
  const server = (name, u) => api.post("/devices", device(name, { rack_id: rack.id, position_u: u, height_u: 1 }));
  const both = await server("both", 1);
  const lone = await server("lone", 2);
  const cord = (from, port, to, outlet) => api.post("/cables", { kind: "power", status: "connected", a: { device_id: from.id, port }, b: { device_id: to.id, port: outlet } });
  await cord(both, "PSU1", pduA, "1");
  await cord(both, "PSU2", pduB, "1");
  // Both cords of this one go into one PDU: it has no second way.
  await cord(lone, "PSU1", pduA, "2");
  await cord(lone, "PSU2", pduA, "3");
  const sheet = (page) => page.locator("aside[role=dialog]");
  const row = (page, name) => page.locator("main tbody tr", { hasText: name }).first();

  await t.step("nothing on record yet", async () => {
    const { page } = await t.open("vera", "/power");
    await page.getByText("No power chain on record").waitFor();
    await t.check("chain: the empty page says what it is for, and a viewer is offered no button", (await page.getByText("An operator records the UPSes, panels and circuits here.").count()) === 1 && (await page.locator("main").getByRole("button").count()) === 0);
    await t.check("menu: Power stands right after Racks", await page.locator("header nav a").allInnerTexts().then((x) => x.indexOf("Power") === x.indexOf("Racks") + 1), (await page.locator("header nav a").allInnerTexts()).join(","));
    // The energy of the months needs no chain, and says that nothing was read yet.
    await page.getByRole("link", { name: "Energy", exact: true }).click();
    await t.check("energy: without a reading the page says so", await waitFor(() => page.getByText("No power readings yet").isVisible()));
  });

  const { page } = await t.open("olive", "/power");
  // What the racks draw against their budgets is no part of the chain: it was gone with it.
  await t.step("racks with a budget and no chain", async () => {
    const was = await api.get(`/racks/${rack.id}`);
    const keep = { room_id: was.room_id, name: was.name, x_mm: was.x_mm, y_mm: was.y_mm, width_mm: was.width_mm, depth_mm: was.depth_mm, height_u: was.height_u, status: was.status };
    await api.put(`/racks/${rack.id}`, { ...keep, power_budget_w: 8000 }, was.version);
    const { page } = await t.open("vera", "/power");
    await page.getByText("No power chain on record").waitFor();
    const there = await waitFor(() => row(page, rack.name).isVisible());
    await t.check("chain: without a chain the racks are there with their budgets", there && (await row(page, rack.name).innerText()).includes("8"), there ? await row(page, rack.name).innerText() : "no row");
    await api.put(`/racks/${rack.id}`, keep, (await api.get(`/racks/${rack.id}`)).version);
  });

  await t.step("record a source, a panel and a circuit on the page", async () => {
    await page.getByRole("button", { name: "Add source" }).first().click();
    let s = sheet(page);
    await s.getByLabel("Name", { exact: true }).fill("UPS-A");
    await s.getByLabel(/^Side/).fill("A");
    await s.getByLabel(/^Rating/).fill("20");
    await s.getByRole("button", { name: "Create" }).click();
    await row(page, "UPS-A").waitFor();
    const sources = await api.get("/power/sources");
    await t.check("chain: a source made on the page is stored with its side and rating in watts", sources.items.length === 1 && sources.items[0].side === "A" && sources.items[0].rated_w === 20000, JSON.stringify(sources.items));

    // With one source, a new panel is fed by it unless someone says otherwise, and that is no change
    // to be asked about.
    await page.getByRole("button", { name: "Add panel" }).first().click();
    s = sheet(page);
    const fed = s.getByLabel("Fed by");
    await t.check("chain: the one source there is feeds a new panel", await waitFor(async () => (await fed.innerText()).includes("UPS-A"), 6000), await fed.innerText());
    await fed.click();
    await page.getByRole("option", { name: /UPS-A/ }).first().click();
    await page.keyboard.press("Escape");
    await t.check("chain: picked once more it is no change to be asked about", await waitFor(async () => (await s.count()) === 0, 4000));

    await row(page, "UPS-A").getByRole("button", { name: "More" }).click();
    await page.getByRole("menuitem", { name: "Add a panel fed by UPS-A" }).click();
    s = sheet(page);
    await s.getByLabel("Name", { exact: true }).fill("PP-A");
    await s.getByRole("button", { name: "Create" }).click();
    await row(page, "PP-A").waitFor();
    const panels = await api.get("/power/panels");
    await t.check("chain: a panel added under a source is fed by it, in the only room", panels.items.length === 1 && panels.items[0].source_name === "UPS-A" && panels.items[0].room_id === room.id, JSON.stringify(panels.items));

    await row(page, "PP-A").getByRole("button", { name: "More" }).click();
    await page.getByRole("menuitem", { name: "Add a circuit to PP-A" }).click();
    s = sheet(page);
    await s.getByLabel("Name", { exact: true }).fill("A-1");
    await s.getByLabel(/^Breaker \(A\)/).fill("16");
    await s.getByRole("button", { name: "Create" }).click();
    await row(page, "A-1").waitFor();

    await row(page, "A-1").getByRole("button", { name: "More" }).click();
    await page.getByRole("menuitem", { name: "Plug a PDU into A-1" }).click();
    const d = page.getByRole("alertdialog");
    // The dialog stands with its buttons in sight, a new PDU among them, and the list opens from its field.
    await t.check("chain: a new PDU is offered beside those on record", (await d.getByRole("button", { name: "New PDU" }).isVisible()) && (await page.getByPlaceholder("Find a device").count()) === 0);
    await d.getByLabel("PDU").click();
    await page.getByPlaceholder("Find a device").fill("pdu-a");
    await page.getByRole("option", { name: /pdu-a/ }).first().click();
    await d.getByRole("button", { name: "Plug in a PDU" }).click();
    await t.check("chain: a PDU plugged in from its circuit stands under it", await waitFor(async () => (await api.get("/power/circuits")).items[0]?.pdus.some((p) => p.name === "pdu-a")));

    // A server is not offered for a circuit: the list holds only PDUs and UPSs. The server refuses
    // one all the same, with the words for it.
    await row(page, "A-1").getByRole("button", { name: "More" }).click();
    await page.getByRole("menuitem", { name: "Plug a PDU into A-1" }).click();
    await d.getByLabel("PDU").click();
    await page.getByPlaceholder("Find a device").fill("both");
    await t.check("chain: the list of what a circuit feeds has no server", await waitFor(() => page.getByText("No devices match.").isVisible()));
    await page.keyboard.press("Escape");
    await d.getByRole("button", { name: "Cancel" }).click();
    const refused = await api.req("PUT", `/devices/${both.id}/circuit`, { circuit_id: (await api.get("/power/circuits")).items[0].id });
    await t.check("chain: a server is not plugged into a circuit through the API either", refused.status >= 400 && refused.status < 500 && (refused.data?.fields ?? []).some((f) => f.field === "circuit_id"), JSON.stringify(refused));
  });

  // The other side through the API, as a script would record it.
  const upsB = await api.post("/power/sources", { name: "UPS-B", side: "B", rated_w: 20000 });
  const ppB = await api.post("/power/panels", { room_id: room.id, source_id: upsB.id, name: "PP-B" });
  const b1 = await api.post("/power/circuits", { panel_id: ppB.id, name: "B-1", volts: 230, amps: 16 });
  await api.put(`/devices/${pduB.id}/circuit`, { circuit_id: b1.id });
  const upsA = (await api.get("/power/sources")).items.find((s) => s.name === "UPS-A");

  await t.step("the tree and a failure of a source", async () => {
    await page.reload();
    await row(page, "UPS-B").waitFor();
    const names = (await page.locator("main tbody tr").allInnerTexts()).map((x) => x.split("\n").join(" "));
    await t.check("chain: the tree goes from each source down to its PDUs", /UPS-A/.test(names[0]) && /PP-A/.test(names[1]) && /A-1.*pdu-a/.test(names[2]) && /UPS-B/.test(names[3]), names.join(" | "));
    await t.check("chain: the device with both cords in one PDU is counted and leads to its faults", (await page.getByRole("link", { name: "1 device not redundant" }).getAttribute("href")) === "/issues?code=power.single_source");
    await row(page, "UPS-A").getByRole("button", { name: "What if UPS-A fails" }).click();
    const pane = page.locator("main section", { hasText: "If Source UPS-A fails" });
    await pane.waitFor();
    await t.check("chain: a failure of a source says what goes dark and what is down to one feed", await waitFor(() => pane.getByText("1 go dark, 1 down to one feed").isVisible()), await pane.innerText());
    await t.check("chain: the failure is in the address", page.url().includes(`fail=source%3A${upsA.id}`) || page.url().includes(`fail=source:${upsA.id}`), page.url());
    const dark = pane.locator("svg g.cabinet rect").filter({ has: page.locator("xpath=self::*[contains(@style,'bad-dot')]") });
    await t.check("chain: the rack is marked on the plan of its room", await waitFor(async () => (await pane.locator("svg g.cabinet").count()) === 1 && (await pane.locator("svg g.cabinet rect[style*='bad-dot']").count()) === 1), `${await dark.count()}`);
    await t.check("chain: the parts under the failing source are marked in the tree", (await row(page, "pdu-a").locator(".dot-bad").count()) === 1 && (await row(page, "pdu-b").locator(".dot-bad").count()) === 0);
  });

  await t.step("the rack, the PDU and the device name their power", async () => {
    await page.goto(`${t.base}/racks/${rack.id}`);
    await t.check("chain: the rack's page names its circuits and their sources", await waitFor(() => page.getByRole("link", { name: "Power A-1 (UPS-A), B-1 (UPS-B)" }).isVisible()));
    await page.goto(`${t.base}/devices/${pduA.id}`);
    await t.check("chain: the PDU's page names its circuit, panel and source", await waitFor(() => page.getByRole("link", { name: "A-1, PP-A, UPS-A (A)" }).isVisible()));
    await page.goto(`${t.base}/devices/${lone.id}/hardware#feeds`);
    await t.check("chain: the device's feeds say that every power cable comes through one PDU", await waitFor(() => page.locator("#feeds").getByText("All of its power cables come through the PDU pdu-a.").isVisible()));
  });

  await t.step("a viewer", async () => {
    const { page } = await t.open("vera", "/power");
    await row(page, "UPS-A").waitFor();
    await t.check("chain: a viewer has no button to change the chain", (await page.getByRole("button", { name: /Add source|Add panel|More/ }).count()) === 0);
    await row(page, "B-1").getByRole("button", { name: "What if B-1 fails" }).click();
    await t.check("chain: a viewer asks what a failure does", await waitFor(() => page.getByText("0 go dark, 1 down to one feed").isVisible()));
  });

  await t.step("a panel that someone else changes meanwhile", async () => {
    const feeds = (await api.get("/power/sources")).items;
    const [a, b] = ["UPS-A", "UPS-B"].map((n) => feeds.find((x) => x.name === n));
    const panel = (await api.get("/power/panels")).items.find((x) => x.name === "PP-A");
    await page.goto(`${t.base}/power`);
    await row(page, "PP-A").getByRole("button", { name: "More" }).click();
    await page.getByRole("menuitem", { name: "Edit PP-A" }).click();
    const s = sheet(page);
    await s.getByLabel(/^Description/).fill("mine");
    const body = (x) => ({ room_id: x.room_id, source_id: x.source_id, name: x.name, volts: x.volts, amps: x.amps, phases: x.phases, description: x.description });
    await api.put(`/power/panels/${panel.id}`, { ...body(panel), source_id: b.id }, panel.version);
    await s.getByRole("button", { name: "Save" }).click();
    await keepMine(page);
    await s.waitFor({ state: "detached" });
    const now = await api.get(`/power/panels/${panel.id}`);
    await t.check("chain: the source someone else gave a panel stays when another keeps their description", now.source_id === b.id && now.description === "mine", JSON.stringify(now));
    await api.put(`/power/panels/${panel.id}`, { ...body(now), source_id: a.id }, now.version);
  });

  await t.step("a circuit deleted", async () => {
    await page.goto(`${t.base}/power`);
    await row(page, "B-1").getByRole("button", { name: "More" }).click();
    await page.getByRole("menuitem", { name: "Edit B-1" }).click();
    const s = sheet(page);
    await s.getByRole("button", { name: "Delete" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete" }).click();
    await t.check("chain: its PDU is left on no circuit, and the page says so", await waitFor(() => page.getByText("1 PDU on no circuit").isVisible()));
    await t.check("chain: the PDU stands under the words for it", await waitFor(async () => (await page.locator("main tbody tr", { hasText: "On no circuit" }).count()) === 1));
  });
}
