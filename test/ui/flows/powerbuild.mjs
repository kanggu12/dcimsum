// The power of a whole room at once: the empty power page leads to it, what it would make is said and listed before anything is
// made, a rack that has a feed keeps it, one row can be done alone, and the guide's link opens it.
import { device, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const site = await api.post("/sites", { name: "Campus" });
  const hall = await api.post("/rooms", { site_id: site.id, name: "Hall A", width_mm: 9000, depth_mm: 8400, tile_mm: 600 });
  const racks = [];
  for (const [r, row] of ["A", "B"].entries()) for (let i = 0; i < 4; i++) racks.push(await api.post("/racks", { room_id: hall.id, name: `${row}0${i + 1}`, row_label: row, height_u: 42, width_mm: 600, depth_mm: 1200, x_mm: 1200 + 600 * i, y_mm: 1200 + 2400 * r, rotation: 0 }));
  // One PDU that stands there already, plugged into nothing.
  const old = await api.post("/devices", device("pdu-old", { kind: "pdu", rack_id: racks[0].id, collect_enabled: false }));

  const { page } = await t.open("admin", "/power", { ctx: { viewport: { width: 1366, height: 768 } } });
  const sheet = page.getByRole("dialog");
  const sum = () => sheet.getByRole("status").first().innerText();
  const make = sheet.getByRole("button", { name: "Create", exact: true });

  await t.step("one row", async () => {
    await page.locator("main").getByRole("button", { name: "Set up a room's power" }).last().click();
    await sheet.waitFor();
    await waitFor(async () => /16 circuits/.test(await sum()), 5000);
    const all = await sum();
    await sheet.getByLabel("Racks", { exact: true }).click();
    await page.getByRole("option", { name: /Row B/ }).click();
    await waitFor(async () => /8 circuits/.test(await sum()), 5000);
    const lines = await sheet.locator("tbody tr").count();
    const before = (await api.get("/power/circuits")).items.length;
    await make.click();
    await sheet.waitFor({ state: "detached" });
    const circuits = (await api.get("/power/circuits")).items;
    await t.check("room power: what it would make is said and listed first, and one row can be done alone", /16 circuits/.test(all) && lines === 4 && before === 0 && circuits.length === 8, `"${all}", ${lines} lines, ${before} then ${circuits.length} circuits`);
  });

  await t.step("the rest of the room", async () => {
    await page.goto(t.base + "/power?build=1");
    await sheet.waitFor();
    // The four racks that have their feeds keep them: only the others are counted.
    await waitFor(async () => /8 circuits/.test(await sum()), 5000);
    const said = await sum();
    // Another source for a panel that is fed: said at the field.
    await sheet.getByLabel("A Source").fill("UPS-Z");
    const refused = await waitFor(async () => (await sheet.locator(".error-text").count()) === 1 && (await make.isDisabled()), 4000);
    await sheet.getByLabel("A Source").fill("UPS-A");
    await make.and(page.locator(":enabled")).click();
    await sheet.waitFor({ state: "detached" });
    const circuits = (await api.get("/power/circuits")).items.length;
    const pdus = (await api.get("/devices?kind=pdu&limit=1")).total;
    await t.check("room power: a rack that is fed stays as it is, and a PDU that was there is used", /^Creates 8 circuits and \d+ PDUs|8 circuits/.test(said) && !!refused && circuits === 16 && pdus === 16, `"${said}", refused=${!!refused}, ${circuits} circuits, ${pdus} PDUs`);
    const at = new URL(page.url()).searchParams.has("build");
    await page.goto(t.base + "/power?build=1");
    await sheet.waitFor();
    await waitFor(async () => /already/.test(await sum()), 5000);
    await t.check("room power: once all is on record there is nothing to make", !at && (await make.isDisabled()), await sum());
    await page.keyboard.press("Escape");
    await sheet.waitFor({ state: "detached" });
    await t.check("room power: no error in the page on the way", page.errors.length === 0, page.errors.join(" | "));
  });
}
