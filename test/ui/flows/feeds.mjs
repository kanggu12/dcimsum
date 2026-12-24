// The power of a new room, from the first UPS to the server, without leaving the way: a number that is
// none is said at its field, circuits are added several at once and each like the last, a circuit with
// no PDU to plug in leads to a new one, the PDU's own page picks its circuit and takes a cable into a
// free outlet, a cable into an outlet is a power cable, and an empty patch panel shows its ports. The
// keyboard goes back to where a sheet was opened from.
import { device, place, sleep, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { room, rack } = await place(api);
  await user(api, "olive", "operator");
  await user(api, "vera", "viewer");
  const sheet = (page) => page.locator("aside[role=dialog]");
  const box = (page) => page.getByRole("alertdialog");
  const row = (page, name) => page.locator("main tbody tr", { hasText: name }).first();
  const more = async (page, name, item) => {
    await row(page, name).getByRole("button", { name: `More for ${name}` }).click();
    await page.getByRole("menuitem", { name: item }).click();
  };

  const { page } = await t.open("olive", "/power");
  page.setDefaultTimeout(8000);

  await t.step("numbers that are none", async () => {
    await page.getByRole("button", { name: "Add source" }).click();
    let s = sheet(page);
    await s.getByLabel("Name", { exact: true }).fill("UPS-A");
    await s.getByLabel(/^Side/).fill("A");
    await s.getByLabel(/^Rating/).fill("-80");
    await t.check("numbers: a rating below nothing is said at its field, and holds the save", (await s.locator(".error-text").count()) === 1 && (await s.getByRole("button", { name: "Create" }).isDisabled()));
    await s.getByLabel(/^Rating/).fill("62.5");
    await s.getByRole("button", { name: "Create" }).click();
    await row(page, "UPS-A").waitFor();
    await t.check("numbers: a rating with a point is kept", (await api.get("/power/sources")).items[0].rated_w === 62500);
    await page.getByRole("button", { name: "Add panel" }).click();
    s = sheet(page);
    await s.getByLabel("Name", { exact: true }).fill("PP-A");
    await s.getByLabel(/^Voltage/).fill("380");
    await s.getByLabel(/^Breaker/).fill("160.5");
    await t.check("numbers: a breaker of 160.5 A is said, and not saved as none", (await s.locator(".error-text").innerText()).includes("whole number") && (await s.getByRole("button", { name: "Create" }).isDisabled()));
    await s.getByLabel(/^Breaker/).fill("160");
    await s.getByRole("button", { name: "Create" }).click();
    await row(page, "PP-A").waitFor();
    // The same in an edit, where the number that was there was taken away.
    await more(page, "PP-A", "Edit PP-A");
    await s.getByLabel(/^Breaker/).fill("160.5");
    await sleep(200);
    if (!(await s.getByRole("button", { name: "Save" }).isDisabled())) await s.getByRole("button", { name: "Save" }).click();
    await sleep(500);
    await t.check("numbers: an edit with a point does not take the breaker away", (await api.get("/power/panels")).items[0].amps === 160);
    if (await s.count()) {
      await page.keyboard.press("Escape");
      await box(page).getByRole("button", { name: /Leave/ }).click().catch(() => {});
      await s.waitFor({ state: "detached" });
    }
  });

  await t.step("circuits in a row", async () => {
    await more(page, "PP-A", "Add a circuit to PP-A");
    const s = sheet(page);
    const v = (label) => s.getByLabel(label).inputValue();
    // The first of a panel of 380 V: between a phase and neutral.
    await waitFor(async () => (await v(/^Voltage/)) === "220");
    await t.check("circuits: the first takes the voltage of its panel", (await v(/^Voltage/)) === "220", await v(/^Voltage/));
    await s.getByLabel("Name", { exact: true }).fill("A-01");
    await s.getByLabel(/^Breaker number/).fill("1");
    await s.getByLabel(/^Breaker \(A\)/).fill("20");
    // The list of circuits comes late, as on a slow line: the form does not wait for it, and leaves what is typed next.
    const list1 = (u) => u.pathname.endsWith("/power/circuits");
    await page.route(list1, async (r) => {
      if (r.request().method() === "GET") await sleep(1500);
      await r.continue().catch(() => {});
    });
    await s.getByRole("button", { name: "Save and add another" }).click();
    await waitFor(async () => (await v("Name")) === "A-02", 1200);
    await t.check("circuits: the next one is like the last, one on", (await v("Name")) === "A-02" && (await v(/^Breaker number/)) === "2" && (await v(/^Voltage/)) === "220" && (await v(/^Breaker \(A\)/)) === "20", `${await v("Name")} ${await v(/^Breaker number/)} ${await v(/^Voltage/)} ${await v(/^Breaker \(A\)/)}`);
    await s.getByLabel("How many").fill("11");
    await sleep(2500);
    await page.unroute(list1);
    await t.check("circuits: several say their first and last name", (await s.getByText("A-02 to A-12").count()) === 1, `${await v("Name")}, ${await v("How many")}`);
    await s.getByRole("button", { name: "Add 11 circuits" }).click();
    await s.waitFor({ state: "detached" });
    const list = (await api.get("/power/circuits")).items;
    await t.check("circuits: twelve are there, with their breakers", list.length === 12 && list[11].name === "A-12" && list[11].breaker === "12" && list.every((c) => c.volts === 220 && c.amps === 20), JSON.stringify(list.map((c) => [c.name, c.breaker, c.volts, c.amps])));
    // One of a name that is there is said before it is sent.
    await page.getByRole("button", { name: "Add circuit" }).click();
    await waitFor(async () => (await v("Name")) === "A-13");
    await s.getByLabel("Name", { exact: true }).fill("a-05");
    await t.check("circuits: a name the panel has is said before it is sent", (await s.getByText("Another one has this name.").isVisible()) && (await s.getByRole("button", { name: "Create" }).isDisabled()));
    await page.keyboard.press("Escape");
    await box(page).getByRole("button", { name: /Leave/ }).click();
    await s.waitFor({ state: "detached" });
  });

  let pdu;
  await t.step("a circuit with no PDU to plug in", async () => {
    await more(page, "A-01", "Plug a PDU into A-01");
    await t.check("plug: with no PDU on record it says so, and offers a new one", (await waitFor(() => box(page).getByText("No PDU is on record yet.").isVisible())) && (await box(page).getByRole("button", { name: "New PDU" }).isVisible()));
    await box(page).getByRole("button", { name: "New PDU" }).click();
    const s = sheet(page);
    await s.getByLabel("Name", { exact: true }).fill("pdu-1");
    await s.getByLabel("Rack", { exact: true }).click();
    await page.getByRole("option", { name: /^RK1/ }).click();
    await s.getByLabel(/^Outlets/).fill("24");
    await t.check("plug: the form of the new PDU has the circuit it was opened from", /A-01/.test(await s.getByLabel("Circuit", { exact: true }).innerText()));
    await s.getByRole("button", { name: "Create" }).click();
    await s.waitFor({ state: "detached" });
    pdu = (await api.get("/devices?q=pdu-1")).items[0];
    await t.check("plug: the new PDU is on its circuit", (await api.get("/power/circuits")).items[0].pdus.some((p) => p.name === "pdu-1"));
    await t.check("plug: and stands under it on the page", await waitFor(() => row(page, "pdu-1").isVisible()));
  });

  await t.step("the PDU's own page", async () => {
    await page.goto(`${t.base}/devices/${pdu.id}`);
    await page.getByRole("button", { name: "Change circuit" }).click();
    await box(page).getByLabel("Circuit").click();
    await page.getByRole("option", { name: /A-02/ }).click();
    await box(page).getByRole("button", { name: "Save" }).click();
    await t.check("pdu: its page changes its circuit", await waitFor(async () => (await api.get("/power/circuits")).items[1].pdus.some((p) => p.name === "pdu-1")));
    await api.post("/devices", device("srv-1", { rack_id: rack.id, position_u: 10 }));
    await page.getByRole("button", { name: "Outlet 3, free: add a power cable" }).click();
    const s = sheet(page);
    const ports = s.getByLabel(/^Port/);
    await t.check("pdu: a free outlet starts a power cable into it", (await ports.nth(1).inputValue()) === "3" && /Power/.test(await s.getByLabel("Type", { exact: true }).innerText()), `${await ports.nth(1).inputValue()} ${await s.getByLabel("Type", { exact: true }).innerText()}`);
    await s.getByLabel(/^A end device/).click();
    await page.keyboard.type("srv-1");
    await page.getByRole("option", { name: /srv-1/ }).first().click();
    await ports.nth(0).fill("PSU1");
    await s.getByRole("button", { name: "Create" }).click();
    await s.waitFor({ state: "detached" });
    await t.check("pdu: the outlet is taken at once", await waitFor(() => page.getByRole("link", { name: "Outlet 3: srv-1", exact: true }).isVisible()));
    const { page: v } = await t.open("vera", `/devices/${pdu.id}`);
    await v.getByRole("heading", { name: "Outlets" }).waitFor();
    await t.check("pdu: a viewer has none of the buttons", (await v.getByRole("button", { name: /Change circuit|Add power cable|free: add/ }).count()) === 0);
  });

  await t.step("a cable from the server's side", async () => {
    const srv = (await api.get("/devices?q=srv-1")).items[0];
    await page.goto(`${t.base}/devices/${srv.id}/network`);
    await page.getByRole("button", { name: "Add cable" }).click();
    const s = sheet(page);
    const kind = s.getByLabel("Type", { exact: true });
    await t.check("cable: between others it starts as copper", /Copper/.test(await kind.innerText()));
    await s.getByLabel(/^B end device/).click();
    await page.keyboard.type("pdu-1");
    await page.getByRole("option", { name: /pdu-1/ }).first().click();
    await t.check("cable: into a PDU it is a power cable", await waitFor(async () => /Power/.test(await kind.innerText())), await kind.innerText());
    const ports = s.getByLabel(/^Port/);
    await t.check("cable: and its ports are asked for as such", (await ports.nth(0).getAttribute("placeholder")) === "PSU1");
    await ports.nth(0).fill("PSU2");
    await ports.nth(1).fill("4");
    await s.getByRole("button", { name: "Create" }).click();
    await s.waitFor({ state: "detached" });
    const made = (await api.get("/cables")).items.find((c) => c.a.port === "PSU2");
    await t.check("cable: the server has it as one that feeds the server", made?.kind === "power" && (await api.get(`/devices/${srv.id}/feeds`)).cords.length === 2, JSON.stringify(made));
  });

  await t.step("an empty patch panel", async () => {
    const panel = await api.post("/devices", { ...device("patch-1", { kind: "patch_panel", rack_id: rack.id, position_u: 40 }), panel_ports: 24 });
    await page.goto(`${t.base}/devices/${panel.id}/network`);
    await t.check("panel: its pairs are there before the first cable", await waitFor(async () => (await page.locator("main tbody tr").count()) === 24), `${await page.locator("main tbody tr").count()} rows`);
  });

  await t.step("the keyboard after a sheet that waited", async () => {
    await page.goto(`${t.base}/power`);
    await row(page, "PP-A").waitFor();
    for (const [name, item] of [["UPS-A", "Edit UPS-A"], ["PP-A", "Edit PP-A"], ["A-01", "Edit A-01"]]) {
      const b = row(page, name).getByRole("button", { name: `More for ${name}` });
      await b.focus();
      await page.keyboard.press("Enter");
      await page.getByRole("menuitem", { name: item }).focus();
      await page.keyboard.press("Enter");
      await sheet(page).getByLabel("Name", { exact: true }).waitFor();
      await sleep(300);
      await page.keyboard.press("Escape");
      await sheet(page).waitFor({ state: "detached" });
      await t.check(`focus: after ${item} the keyboard is where it was`, await waitFor(() => b.evaluate((e) => e === document.activeElement)), await page.evaluate(() => document.activeElement?.tagName));
    }
  });

  await t.step("a large chain", async () => {
    // Four panels of 40 circuits under a source: more than is drawn whole.
    const src = await api.post("/power/sources", { name: "UPS-L", side: "L", rated_w: 200000 });
    const names = (p) => Array.from({ length: 40 }, (_, i) => `L${p}-${String(i + 1).padStart(2, "0")}`);
    for (let p = 1; p <= 4; p++) {
      const panel = await api.post("/power/panels", { room_id: room.id, source_id: src.id, name: `PP-L${p}`, volts: 380, amps: 250 });
      await api.post(`/power/panels/${panel.id}/circuits`, { names: names(p), amps: 20 });
    }
    // A server on the PDU of L3-07 and on one of L4-07, which could not carry it alone.
    const l = (await api.get("/power/circuits")).items;
    const pduOn = async (name, circuit, amps) => {
      const d = await api.post("/devices", device(name, { kind: "pdu", height_u: 0, pdu_volts: 220, pdu_amps: amps }));
      await api.put(`/devices/${d.id}/circuit`, { circuit_id: l.find((c) => c.name === circuit).id });
      return d;
    };
    const big = await pduOn("pdu-l3", "L3-07", 20);
    await pduOn("pdu-l4", "L4-07", 20);
    await page.goto(`${t.base}/power`);
    await row(page, "PP-L2").waitFor();
    const drawn = () => page.locator("main section").first().locator("tbody tr").count();
    await t.check("large: its panels are folded, and say what is in them", (await page.getByText("L2-07").count()) === 0 && /40 circuits/.test(await row(page, "PP-L2").innerText()) && (await drawn()) < 60, `${await drawn()} rows: ${(await row(page, "PP-L2").innerText()).replace(/\s+/g, " ")}`);
    await row(page, "PP-L2").getByRole("button", { name: "What is under PP-L2" }).click();
    await t.check("large: one opened shows its circuits", await waitFor(async () => (await page.getByText("L2-07", { exact: true }).count()) === 1));
    await row(page, "PP-L2").getByRole("button", { name: "What is under PP-L2" }).click();
    await t.check("large: and folds again", await waitFor(async () => (await page.getByText("L2-07", { exact: true }).count()) === 0));
    // From a PDU's page the way there leads to its place in the tree, whatever is folded over it.
    await page.goto(`${t.base}/power?at=pdu:${big.id}`);
    await t.check("large: a part pointed at is in sight", await waitFor(async () => (await page.locator("main tr[aria-current]", { hasText: "pdu-l3" }).count()) === 1));
    // A circuit added to a folded panel opens it.
    await page.goto(`${t.base}/power`);
    await more(page, "PP-L1", "Add a circuit to PP-L1");
    const s = sheet(page);
    await waitFor(async () => (await s.getByLabel("Name", { exact: true }).inputValue()) === "L1-41");
    await s.getByRole("button", { name: "Create" }).click();
    await t.check("large: a circuit added to a folded panel is seen under it", await waitFor(() => page.getByText("L1-41", { exact: true }).isVisible()));
    for (const x of (await api.get("/power/panels")).items) if (x.name.startsWith("PP-L")) await api.del(`/power/panels/${x.id}`, x.version);
    await api.del(`/power/sources/${src.id}`, src.version);
  });

  await t.step("a room whose chain is gone", async () => {
    const r2 = await api.post("/rooms", { site_id: room.site_id, name: "R2", width_mm: 6000, depth_mm: 6000, tile_mm: 600 });
    const pp = await api.post("/power/panels", { room_id: r2.id, name: "PP-R2" });
    await page.goto(`${t.base}/power?room=${r2.id}`);
    await row(page, "PP-R2").waitFor();
    await api.del(`/power/panels/${pp.id}`, pp.version);
    await waitFor(async () => (await page.getByText("PP-R2").count()) === 0);
    await t.check("room: the choice of rooms stays, as the way back to the others", await page.getByRole("button", { name: /Server room/ }).isVisible());
  });

  await t.step("a panel form opened before the rooms came", async () => {
    for (const r of (await api.get("/rooms")).items) if (r.name === "R2") await api.del(`/rooms/${r.id}`, r.version);
    const { page: late } = await t.open(null, "/");
    await late.context().request.post(t.base + "/api/v1/auth/login", { data: { username: "olive", password: t.password } });
    await late.route("**/api/v1/rooms", async (r) => (await sleep(2000), r.continue()));
    await late.goto(`${t.base}/power`);
    await late.getByRole("button", { name: "Add panel" }).click();
    await waitFor(async () => /R1/.test(await sheet(late).innerText()), 5000);
    await late.keyboard.press("Escape");
    await sleep(500);
    await t.check("panel: left as it was filled in, it asks nothing", (await box(late).count()) === 0 && (await sheet(late).count()) === 0);
  });

  await t.check("no errors on the page", page.errors.length === 0, page.errors.join(" | "));
}
