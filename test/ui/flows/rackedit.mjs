// What a person does on a rack's page and the list of racks: moving devices by the pointer and by
// the keys, over what is in the way and back again; adding one, several or one that waits outside;
// sending them to another rack; doing one thing with those picked; finding, viewing and copying.
import { device, flick, place, sleep, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { room, rack } = await place(api);
  const more = (name, x, extra = {}) => api.post("/racks", { room_id: room.id, name, x_mm: x, y_mm: 600, width_mm: 600, depth_mm: 1200, height_u: 12, status: "active", ...extra });
  const moves = await more("RK2", 1200, { power_budget_w: 5000 });
  const adds = await more("RK3", 1800);
  const full = await more("RK4", 2400, { height_u: 2 });
  await user(api, "vera", "viewer");
  const mount = (name, r, u, extra = {}) => api.post("/devices", device(name, { rack_id: r.id, position_u: u, ...extra }));
  const get = (d) => api.get(`/devices/${d.id}`);
  const rackOf = async (r) => (await api.get(`/devices?rack=${r.id}&limit=100&sort=name`)).items;

  // A front face, its plates, and how high a unit of it is, which is as the window allows.
  const faceOf = (page, label = "Front") => page.locator(`section[aria-label="${label}"]`);
  const plateOf = (page, name) => faceOf(page).locator(`[role=button]:is([title="${name}"], [data-tip="${name}"])`);
  const unitOf = (page) => faceOf(page).locator("[data-uh]").getAttribute("data-uh").then(Number);
  const alertOf = (page) => page.locator("main [role=alert]");
  const openRack = async (who, r, query = "", opts) => {
    const { page } = await t.open(who, `/racks/${r.id}${query}`, opts);
    // What is not there in 8 s is not coming; the 30 s of the browser's own wait adds up.
    page.setDefaultTimeout(8000);
    await faceOf(page).waitFor();
    await sleep(500);
    return page;
  };
  // drag takes a plate by its middle and moves it by so many units up and pixels right.
  const drag = async (page, name, up, right = 0, drop = true) => {
    const b = await plateOf(page, name).boundingBox();
    const uh = await unitOf(page);
    const [x, y] = [b.x + b.width / 2, b.y + b.height / 2];
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.mouse.move(x + right / 2, y - (up * uh) / 2, { steps: 6 });
    await page.mouse.move(x + right, y - up * uh, { steps: 6 });
    if (drop) await page.mouse.up();
  };

  const one = await mount("one", moves, 1);
  const two = await mount("two", moves, 5, { height_u: 2 });
  const n1 = await mount("n1", moves, 8, { bays: 4, bay: 1 });
  await mount("n2", moves, 8, { bays: 4, bay: 2 });
  await mount("fill-1", full, 1);
  await mount("fill-2", full, 2);

  await t.step("a viewer's drag", async () => {
    const page = await openRack("vera", moves);
    const cursor = await plateOf(page, "one").evaluate((e) => getComputedStyle(e).cursor);
    await drag(page, "one", 2, 30);
    await sleep(500);
    await t.check("rack: a viewer's drag neither moves the device nor leaves the page", page.url().endsWith(`/racks/${moves.id}`) && (await get(one)).position_u === 1 && !(await page.getByRole("dialog").count()), page.url());
    await t.check("rack: a viewer is not shown a hand that grabs", cursor === "pointer", cursor);
    await plateOf(page, "one").click();
    const sheet = page.getByRole("dialog");
    await t.check("rack: a press on a device shows it beside the rack", await waitFor(() => sheet.getByRole("button", { name: "Open device" }).isVisible()));
    await sheet.getByRole("button", { name: "Open device" }).click();
    await t.check("rack: and opens its page from there", await waitFor(() => page.url().endsWith(`/devices/${one.id}`)), page.url());
  });

  await t.step("drag, undo", async () => {
    const page = await openRack("admin", moves);
    await drag(page, "one", 2);
    await t.check("rack: a device dragged two units up is there", await waitFor(async () => (await get(one)).position_u === 3));
    await page.getByRole("button", { name: "Undo" }).last().click();
    await t.check("rack: Undo puts it back", await waitFor(async () => (await get(one)).position_u === 1));
    // Two bays to the right: a bay is a quarter of the face.
    const quarter = (await plateOf(page, "n1").boundingBox()).width;
    await drag(page, "n1", 0, quarter * 2);
    await t.check("rack: a node dragged sideways goes to another bay", await waitFor(async () => (await get(n1)).bay === 3), `bay ${(await get(n1)).bay}`);
  });

  await t.step("drag onto another", async () => {
    const page = await openRack("admin", moves);
    await sleep(300);
    await drag(page, "one", 4, 0, false);
    await sleep(200);
    const badge = await faceOf(page).locator(".mono.pointer-events-none").first().innerText();
    const red = await plateOf(page, "two").evaluate((e) => [getComputedStyle(e).borderTopColor, getComputedStyle(document.documentElement).getPropertyValue("--bad-dot")]);
    await t.check("rack: while dragged over another the badge names the device and its unit", /one U5/.test(badge), badge);
    const plain = await plateOf(page, "n2").evaluate((e) => getComputedStyle(e).borderTopColor);
    await t.check("rack: what is in the way is marked", red[0] !== plain, `${red[0]}, others ${plain}`);
    await page.mouse.up();
    await alertOf(page).waitFor();
    const said = await alertOf(page).innerText();
    await t.check("rack: the refusal names what is there", said.includes("two") && said.includes("U5") && (await get(one)).position_u === 1, said);
    await alertOf(page).getByRole("button", { name: "Allow overlap" }).click();
    await t.check("rack: anyway puts it there", await waitFor(async () => (await get(one)).position_u === 5));
    await t.check("rack: and the refusal goes", await waitFor(async () => (await alertOf(page).count()) === 0));
    // A device that overlaps is saved for something else without a word about its place.
    const form = async () => {
      await page.goto(`${t.base}/devices/${one.id}`);
      await page.getByRole("button", { name: "Edit", exact: true }).first().click();
      await page.getByRole("dialog").getByLabel("Notes").fill("moved by hand");
      await page.getByRole("dialog").getByRole("button", { name: "Save" }).click();
    };
    await form();
    await t.check("device form: a note on an overlapping device is saved", await waitFor(async () => (await get(one)).description === "moved by hand"));
    await api.post("/devices/move", { items: [{ id: one.id, version: (await get(one)).version, rack_id: moves.id, position_u: 1, face: "front" }] });
  });

  await t.step("keys", async () => {
    const page = await openRack("admin", moves);
    await plateOf(page, "one").focus();
    for (let i = 0; i < 2; i++) await page.keyboard.press("ArrowUp");
    const told = await page.locator("main [aria-live=polite].sr-only").first().innerText();
    await t.check("rack: the arrows say where the device is held", told.includes("U3"), told);
    await page.keyboard.press("Escape");
    await page.keyboard.press("ArrowUp");
    await page.keyboard.press("Enter");
    await t.check("rack: Escape lets go and Enter puts it down", await waitFor(async () => (await get(one)).position_u === 2), `U${(await get(one)).position_u}`);
    await waitFor(() => page.getByText("Moved one to U2.").isVisible());
    await plateOf(page, "two").focus();
    await page.keyboard.press("Space");
    await t.check("rack: Space opens the device's card", await waitFor(() => page.getByRole("dialog").getByRole("button", { name: "Open device" }).isVisible()));
  });

  await t.step("touch", async () => {
    const page = await openRack("admin", moves, "", { ctx: { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true } });
    const action = await plateOf(page, "two").evaluate((e) => getComputedStyle(e).touchAction);
    await t.check("rack: a plate lets a finger scroll the page", action === "manipulation", action);
    const b = await plateOf(page, "two").boundingBox();
    const cdp = await page.context().newCDPSession(page);
    const finger = (type, y) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: type === "touchEnd" ? [] : [{ x: b.x + b.width / 2, y }] });
    const y = b.y + b.height / 2;
    await finger("touchStart", y);
    // Until it is picked up, which a person sees: one that moves before that scrolls the page.
    await waitFor(() => plateOf(page, "two").evaluate((e) => e.className.includes("cursor-grabbing")));
    for (let i = 1; i <= 6; i++) await finger("touchMove", y - (i * 22 * 4) / 6);
    // The free units over it were one folded row, which opens under it: where it stands is said.
    const scrolled = await page.evaluate(() => window.scrollY);
    const badge = await faceOf(page).locator(".mono.pointer-events-none").first().innerText();
    await finger("touchEnd");
    const moved = await waitFor(async () => (await get(two)).position_u !== 5);
    const at = `U${(await get(two)).position_u}`;
    await t.check("rack: held for a moment a finger moves the device, not the page", moved && badge === at && scrolled === 0, `${at}, badge ${badge}, scrolled ${scrolled}`);
    // Where it was, for the parts that follow.
    const now = await get(two);
    await api.post("/devices/move", { items: [{ id: two.id, version: now.version, rack_id: moves.id, position_u: 5, face: "front" }] });
  });

  const sheet = (page) => page.getByRole("dialog");
  const dialog = (page) => page.getByRole("alertdialog");
  await t.step("sweep", async () => {
    const page = await openRack("admin", adds);
    const from = await faceOf(page).getByRole("button", { name: "Add a device at U3" }).boundingBox();
    // Let go before the last step is drawn, the sweep is as long as the hand went.
    await flick(page, [from.x + 40, from.y + from.height / 2], [from.x + 40, from.y + from.height / 2 - 44]);
    await sheet(page).waitFor();
    const quick = await sheet(page).getByLabel("Height").inputValue();
    await t.check("rack: a quick sweep is as long as the hand went", quick === "3", `${quick} high`);
    await page.keyboard.press("Escape");
    await sheet(page).waitFor({ state: "detached" });
    await page.mouse.move(from.x + 40, from.y + from.height / 2);
    await page.mouse.down();
    await page.mouse.move(from.x + 40, from.y + from.height / 2 - 44, { steps: 8 });
    await page.mouse.up();
    await sheet(page).waitFor();
    const [u, h] = [await sheet(page).getByLabel("Position (lowest unit)").inputValue(), await sheet(page).getByLabel("Height").inputValue()];
    await t.check("rack: free units swept give a device its place and height", u === "3" && h === "3", `U${u}, ${h} high`);
    await sheet(page).getByLabel("Name", { exact: true }).fill("box");
    await sheet(page).getByLabel("Model").fill("M-3000");
    await sheet(page).getByRole("button", { name: "Create" }).click();
    await t.check("rack: the device is made there", await waitFor(async () => (await rackOf(adds)).some((d) => d.name === "box" && d.position_u === 3 && d.height_u === 3)));
  });

  await t.step("several at once", async () => {
    const page = await openRack("admin", adds);
    await faceOf(page).getByRole("button", { name: "Add a device at U7" }).click();
    await sheet(page).getByRole("radio", { name: "Several devices" }).click();
    await sheet(page).getByLabel("Start name").fill("node-09");
    await sheet(page).getByLabel("How many").fill("3");
    await sheet(page).getByLabel("Width").click();
    await page.getByRole("option", { name: "1/2 width" }).click();
    // The addresses count on as the names do, and half an address adds nothing.
    await sheet(page).getByLabel("Start host address").fill("192.0.2");
    const button = sheet(page).getByRole("button", { name: "Add 3 devices" });
    const half = await button.isDisabled();
    await sheet(page).getByLabel("Start host address").fill("192.0.2.254");
    await sheet(page).getByLabel("Start BMC address").fill("198.51.100.9");
    await button.click();
    const made = await waitFor(async () => {
      const all = (await rackOf(adds)).filter((d) => d.name.startsWith("node-"));
      return all.length === 3 && all;
    });
    const at = (made || []).map((d) => `${d.name} U${d.position_u} ${d.bay}/${d.bays}`).join(", ");
    const ips = (await Promise.all((made || []).map((d) => api.get(`/devices/${d.id}`)))).map((d) => `${d.host_ip} ${d.bmc_address}`).join(", ");
    await t.check("rack: their addresses are counted on as well", half && ips === "192.0.2.254 198.51.100.9, 192.0.2.255 198.51.100.10, 192.0.3.0 198.51.100.11", `${half} ${ips}`);
    await t.check("rack: three nodes fill two units side by side, their names counted on", at === "node-09 U7 1/2, node-10 U7 2/2, node-11 U8 1/2", at);
    // The other half of the last one's unit is free, and can be pressed.
    await sleep(500);
    await faceOf(page).getByRole("button", { name: "Add a device at U8, bay 2 of 2" }).click();
    const whole = [await sheet(page).getByLabel("Position (lowest unit)").inputValue(), await sheet(page).getByRole("radio", { name: "Bay 2 of 2" }).getAttribute("aria-checked")];
    await t.check("rack: the free half of a half filled unit takes a device", whole[0] === "8" && whole[1] === "true", whole.join(", "));
    // A name that is taken refuses them all.
    await sheet(page).getByRole("radio", { name: "Several devices" }).click();
    await sheet(page).getByLabel("Start name").fill("node-11");
    await sheet(page).getByLabel("How many").fill("2");
    await sheet(page).getByRole("button", { name: "Add 2 devices" }).click();
    await t.check("rack: a taken name refuses the whole row and is named", (await waitFor(() => sheet(page).getByText("These names are already in use: node-11").isVisible())) && (await rackOf(adds)).length === 4);
    // The refusal speaks of what was sent, not of the name typed since.
    await sheet(page).getByLabel("Start name").fill("node-31");
    await sleep(200);
    const note = await sheet(page).getByText(/These names are already in use/).innerText();
    await t.check("rack: the refusal keeps the name that was refused while another is typed", note.endsWith(": node-11"), note);
  });

  await t.step("a device that waits outside", async () => {
    const spare = await api.post("/devices", device("spare", { height_u: 2 }));
    const page = await openRack("admin", adds);
    await page.locator("main").getByRole("button", { name: "Add device" }).first().click();
    await sheet(page).getByRole("radio", { name: "Device not in a rack" }).click();
    await sheet(page).getByLabel("spare").check();
    // Enter in the search looks for the next one to pick; it does not put in what is picked.
    await sheet(page).getByLabel("Find a device").fill("spare");
    await page.keyboard.press("Enter");
    await sleep(300);
    await t.check("rack: Enter in the search of the devices outside puts nothing in", (await sheet(page).isVisible()) && (await get(spare)).rack_id == null);
    await sheet(page).getByRole("button", { name: "Place in the rack", exact: true }).click();
    const now = await waitFor(async () => {
      const d = await get(spare);
      return d.rack_id === adds.id && d;
    });
    await t.check("rack: a device out of a rack is mounted at the first place it fits", now?.position_u === 1, `U${now?.position_u}`);
  });

  await t.step("a model like the others", async () => {
    const page = await openRack("admin", adds);
    await page.locator("main").getByRole("button", { name: "Add device" }).first().click();
    await sheet(page).getByLabel("Name", { exact: true }).fill("box2");
    await sheet(page).getByLabel("Model").fill("M-30");
    await page.getByRole("option", { name: /M-3000/ }).click();
    const h = await waitFor(async () => (await sheet(page).getByLabel("Height").inputValue()) === "3");
    await t.check("device form: a model others have fills in their height", h, await sheet(page).getByLabel("Height").inputValue());
    // Into a rack that is full: no free unit is made up, and the form says so.
    await sheet(page).getByLabel("Rack", { exact: true }).click();
    await page.getByRole("option", { name: /RK4/ }).click();
    await t.check("device form: a full rack is said to be full, and no unit is taken", (await waitFor(() => sheet(page).getByText("has no space").isVisible())) && (await sheet(page).getByLabel("Position (lowest unit)").inputValue()) === "");
    await sheet(page).getByLabel("Rack", { exact: true }).click();
    await page.getByRole("option", { name: /RK1/ }).click();
    await t.check("device form: another rack gives its own first free unit", await waitFor(async () => (await sheet(page).getByLabel("Position (lowest unit)").inputValue()) === "1"));
  });

  await t.step("picked together", async () => {
    // One of the two faces the rear: what is sent together keeps the way each faces.
    const n2 = (await rackOf(moves)).find((d) => d.name === "n2");
    await api.post("/devices/move", { items: [{ id: n2.id, version: n2.version, rack_id: moves.id, position_u: 8, face: "rear", bays: 4, bay: 2 }] });
    const page = await openRack("admin", moves);
    const list = page.locator('aside[aria-label="Devices in this rack"]');
    await list.getByLabel("Select n1").check();
    await list.getByLabel("Select n2").check();
    await page.getByText("2 selected").waitFor();
    await page.getByLabel("Set status").click();
    await page.getByRole("option", { name: "Offline" }).click();
    await t.check("rack: those picked change status together", await waitFor(async () => (await rackOf(moves)).filter((d) => d.status === "offline").map((d) => d.name).join() === "n1,n2"));
    await sleep(500);
    await page.getByRole("button", { name: "Change", exact: true }).click();
    await dialog(page).getByLabel("Add tags", { exact: true }).fill("blue");
    await page.keyboard.press("Enter");
    await dialog(page).getByRole("button", { name: "Apply" }).click();
    await t.check("rack: and are tagged together", await waitFor(async () => (await rackOf(moves)).filter((d) => d.tags?.includes("blue")).length === 2));
    await sleep(500);
    await page.getByRole("button", { name: "Move", exact: true }).click();
    await sheet(page).getByLabel("To", { exact: true }).click();
    await page.getByRole("option", { name: /RK1/ }).click();
    await sheet(page).getByRole("button", { name: "Move", exact: true }).click();
    const there = await waitFor(async () => {
      const l = await rackOf(rack);
      return l.length === 2 && l;
    });
    const at = (there || []).map((d) => `${d.name} U${d.position_u} ${d.bay}/4 ${d.face}`).join(", ");
    await t.check("rack: and go to another rack in the places they had to each other", at === "n1 U1 3/4 front, n2 U1 2/4 rear", at);
    await page.getByRole("button", { name: "Undo" }).last().click();
    await t.check("rack: which Undo takes back", await waitFor(async () => (await rackOf(rack)).length === 0 && (await get(n1)).position_u === 8));
  });

  await t.step("find and views", async () => {
    const page = await openRack("admin", moves, "?view=role");
    await t.check("rack: the view is taken from the address", (await page.getByRole("radio", { name: "Role" }).getAttribute("aria-checked")) === "true");
    await t.check("rack: a view with nothing to show says so", await waitFor(() => page.getByText("No device has a role.").isVisible()));
    await page.getByRole("radio", { name: "Power" }).click();
    await t.check("rack: and is put into it", await waitFor(() => page.url().includes("view=power")), page.url());
    await page.getByLabel("Find in this rack").fill("tw");
    await sleep(300);
    const dim = await plateOf(page, "one").evaluate((e) => Number(getComputedStyle(e).opacity));
    const lit = await plateOf(page, "two").evaluate((e) => Number(getComputedStyle(e).opacity));
    await t.check("rack: looking for a device leaves the others in the background", dim < 0.5 && lit === 1, `${dim}, ${lit}`);
  });

  await t.step("copy", async () => {
    const page = await openRack("admin", moves);
    await page.getByRole("button", { name: "More", exact: true }).click();
    await page.getByRole("menuitem", { name: "Copy this rack" }).click();
    const name = dialog(page).getByLabel("New rack name");
    await t.check("rack: a copy is offered the next free name", await waitFor(async () => (await name.inputValue()) === "RK5"), await name.inputValue());
    await name.fill("RK9");
    await dialog(page).getByRole("switch").click();
    await dialog(page).getByRole("button", { name: "Copy", exact: true }).click();
    const copy = await waitFor(async () => (await api.get("/racks")).items.find((r) => r.name === "RK9"));
    const inside = copy ? await rackOf(copy) : [];
    await t.check("rack: a copy has planned copies of the devices", inside.length === 4 && inside.every((d) => d.status === "planned"), inside.map((d) => d.name).join(", "));
    await page.getByRole("button", { name: "Open" }).click();
    await t.check("rack: its note opens it", await waitFor(() => page.url().endsWith(`/racks/${copy?.id}`)), page.url());
  });

  await t.step("picture, print and code", async () => {
    const page = await openRack("admin", moves);
    const choose = async (name) => {
      await page.getByRole("button", { name: "More", exact: true }).click();
      await page.getByRole("menuitem", { name }).click();
    };
    for (const kind of ["SVG", "PNG"]) {
      const [file] = await Promise.all([page.waitForEvent("download", { timeout: 20000 }), choose(`Save as image (${kind})`)]);
      await t.check(`rack: the drawing is saved as ${kind}`, file.suggestedFilename() === `R1-RK2.${kind.toLowerCase()}`, file.suggestedFilename());
    }
    // By its address too, as a page takes it into an image: what the server lets a drawing load is
    // no less than it needs. Looked at in a canvas, where one that was not drawn is all one colour.
    for (const path of [`/racks/${moves.id}/image`, `/rooms/${moves.room_id}/plan.svg`]) {
      const colours = await page.evaluate(async (src) => {
        const img = new Image();
        img.src = src;
        await img.decode();
        const c = document.createElement("canvas");
        c.width = img.width;
        c.height = img.height;
        const g = c.getContext("2d");
        g.drawImage(img, 0, 0);
        return new Set(new Uint32Array(g.getImageData(0, 0, c.width, c.height).data.buffer)).size;
      }, `/api/v1${path}`).catch((e) => String(e));
      await t.check(`rack: ${path.split("/").pop()} is drawn as an image of a page`, colours > 20, `${colours} colours`);
    }
    await page.evaluate(() => (window.print = () => (window.printed = document.querySelector(".print-sheet tbody")?.rows.length)));
    await choose("Print");
    await t.check("rack: the printed sheet lists its devices", await waitFor(() => page.evaluate(() => window.printed === 4)), String(await page.evaluate(() => window.printed)));
    await page.evaluate(() => window.dispatchEvent(new Event("afterprint")));
    await t.check("rack: and goes after printing", await waitFor(async () => (await page.locator(".print-sheet").count()) === 0));
    await choose("QR code for this page");
    await t.check("rack: the code is of this page's address", await waitFor(() => dialog(page).getByRole("img", { name: `${t.base}/racks/${moves.id}` }).isVisible()));
  });

  await t.step("the list of racks", async () => {
    const { page } = await t.open("admin", "/devices");
    await page.locator("header").getByRole("link", { name: "Racks", exact: true }).click();
    const rows = page.locator("main tbody tr");
    await t.check("racks: reached from the menu", await waitFor(async () => (await rows.count()) === 5), `${await rows.count()} rows`);
    await page.getByRole("button", { name: "Space", exact: true }).click();
    await t.check("racks: the fullest first", await waitFor(async () => (await rows.first().innerText()).trim().startsWith("RK4")), await rows.first().innerText());
    await page.getByLabel("Find a rack by name, room or tag").fill("rk2");
    await t.check("racks: found by name", await waitFor(async () => (await rows.count()) === 1));
    await rows.first().click();
    await t.check("racks: a row opens the rack", await waitFor(() => page.url().endsWith(`/racks/${moves.id}`)), page.url());
  });

  await t.step("a PDU", async () => {
    const pdu = await api.post("/devices", device("pdu-a", { kind: "pdu", rack_id: moves.id, position_u: null, height_u: 0, pdu_volts: 230, pdu_amps: 16, pdu_phases: 1, pdu_outlets: 8 }));
    await api.post("/cables", { kind: "power", status: "connected", a: { device_id: two.id, port: "PSU1" }, b: { device_id: pdu.id, port: "3" } });
    const { page } = await t.open("admin", `/devices/${pdu.id}`);
    const part = page.locator("section", { has: page.getByRole("heading", { name: "Outlets" }) });
    await part.waitFor();
    await t.check("PDU: what it can give", await waitFor(() => part.getByText("3.68 kW").isVisible()));
    await t.check("PDU: each outlet is drawn, the used one a way to its device", (await part.getByRole("listitem").count()) === 8 && (await part.getByRole("link", { name: "Outlet 3: two" }).getAttribute("href")) === `/devices/${two.id}`);
  });
}
