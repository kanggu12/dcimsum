// Rows of racks put down one after the other by the button and by copying: they stand in columns, in
// the order of their names, and face each other unless that is turned off. And the plan turned by
// quarters, where what is drawn and dragged is stored where it stands in the room.
import { place, sleep, still, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { site } = await place(api);
  const roomOf = (name, w, d) => api.post("/rooms", { site_id: site.id, name, width_mm: w, depth_mm: d, tile_mm: 600 });
  const racksOf = async (room) => (await api.get(`/racks?room_id=${room.id}&limit=1000`)).items;
  const save = async (page) => {
    await page.keyboard.press("Control+s");
    await waitFor(async () => (await page.getByText(/unsaved change/i).count()) === 0);
  };
  const rowsOf = (racks) => {
    const out = {};
    for (const r of racks) (out[r.name[0]] ??= []).push(r);
    return Object.fromEntries(Object.entries(out).map(([k, v]) => [k, { x: Math.min(...v.map((r) => r.x_mm)), y: Math.min(...v.map((r) => r.y_mm)), turn: [...new Set(v.map((r) => r.rotation ?? 0))].join() }]));
  };
  const say = (rows) => Object.entries(rows).map(([k, r]) => `${k} ${r.x},${r.y} ${r.turn}`).join(" | ");

  await t.step("four rows by the button", async () => {
    const room = await roomOf("Small hall", 14700, 10200);
    const { page } = await t.open("admin", `/plan/${room.id}?edit=1`);
    await page.getByLabel("Racks per row").fill("20");
    await page.keyboard.press("Tab");
    for (let i = 0; i < 4; i++) {
      await page.getByRole("button", { name: "Place 20 racks" }).click();
      await sleep(250);
    }
    await save(page);
    const rows = rowsOf(await racksOf(room));
    const list = ["A", "B", "C", "D"].map((k) => rows[k]);
    await t.check("rows: all four stand in the same columns", list.every((r) => r && r.x === list[0].x), say(rows));
    await t.check("rows: in the order of their names, an aisle apart", list.every((r, i) => r && (i === 0 || r.y - list[i - 1].y === 2400)), say(rows));
    await t.check("rows: each faces the one before it", list.map((r) => r?.turn).join() === "0,180,0,180", say(rows));
  });

  await t.step("a row copied, and rows that all face one way", async () => {
    const room = await roomOf("Long hall", 18000, 18000);
    const { page } = await t.open("admin", `/plan/${room.id}?edit=1`);
    await page.getByRole("button", { name: "Place 10 racks" }).click();
    await sleep(300);
    await page.keyboard.press("Escape");
    await page.keyboard.press("Control+a");
    await page.keyboard.press("Control+d");
    await sleep(200);
    await page.keyboard.press("Control+d");
    await sleep(200);
    await save(page);
    let rows = rowsOf(await racksOf(room));
    await t.check("rows: a copy of a row faces it", ["A", "B", "C"].map((k) => rows[k]?.turn).join() === "0,180,0" && rows.A.x === rows.B.x && rows.A.x === rows.C.x, say(rows));
    await page.keyboard.press("1");
    await page.getByRole("switch", { name: "Face the row before" }).click();
    await page.getByRole("button", { name: "Place 10 racks" }).click();
    await sleep(200);
    await page.getByRole("button", { name: "Place 10 racks" }).click();
    await save(page);
    rows = rowsOf(await racksOf(room));
    await t.check("rows: turned off, they all face the way chosen", rows.D?.turn === "0" && rows.E?.turn === "0", say(rows));
  });

  await t.step("the plan turned", async () => {
    // Its sides are no whole number of tiles, so that the lines of the floor begin elsewhere once it is turned.
    const room = await roomOf("Deep hall", 9100, 24250);
    const one = await api.post("/racks", { room_id: room.id, name: "A01", x_mm: 600, y_mm: 1200, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" });
    await api.post("/room-objects", { room_id: room.id, kind: "door", label: "Door", x_mm: 4200, y_mm: 23350, w_mm: 900, d_mm: 900, rotation: 0 });
    const { page } = await t.open("admin", `/plan/${room.id}`);
    // The rack's own face: Firefox counts what is hidden in the group round it as well.
    const drawn = page.locator(`svg [data-key="rack:${one.id}"] rect`).first();
    const paper = () => page.locator("[data-paper]").boundingBox();
    await drawn.waitFor();
    await sleep(500);
    const up = await paper();
    await page.getByRole("button", { name: "Turn the plan 90°" }).click();
    await sleep(500);
    const across = await paper();
    await t.check("turned: a deep room lies across the window, and larger", across.width > across.height && across.width > up.height * 1.2, `${Math.round(up.width)}x${Math.round(up.height)}, then ${Math.round(across.width)}x${Math.round(across.height)}`);
    const s = across.width / 24250;
    const b = await drawn.boundingBox();
    // The top of the room is at the right: 1200 mm from that wall, and 600 mm from the top.
    const near = (a, c) => Math.abs(a - c) < 2.5;
    await t.check("turned: a rack stands where it does in the room", near(across.x + across.width - (b.x + b.width), 1200 * s) && near(b.y - across.y, 600 * s) && b.width > b.height, JSON.stringify(b));
    // The tiles keep their names: the middle of the rack is in column B, where row 3 meets row 4.
    await page.mouse.move(b.x + b.width / 2, b.y + b.height / 2);
    const spot = await page.locator("[data-spot]").textContent();
    await t.check("turned: the tiles keep their names", /^0\.[89]\d, 1\.[78]\d m {2}B[34]$/.test(spot), spot);
    await page.keyboard.press("e");
    await page.getByRole("group", { name: "Drawing tools" }).waitFor();
    await sleep(700);
    const c = await still(drawn);
    const k = (await paper()).width / 24250;
    const [x, y] = [c.x + c.width / 2, c.y + c.height / 2];
    await page.mouse.move(x, y);
    await page.mouse.down();
    // To the left on the screen is down the room, and down is to the right in it.
    await page.mouse.move(x - 1500 * k, y + 500 * k, { steps: 5 });
    await page.mouse.move(x - 3000 * k, y + 1200 * k, { steps: 5 });
    await page.mouse.up();
    await page.getByText("1 unsaved change").first().waitFor();
    await page.keyboard.press("1");
    await page.getByLabel("Racks per row").fill("5");
    await page.keyboard.press("Tab");
    await page.getByRole("button", { name: "Place 5 racks" }).click();
    await save(page);
    const all = await racksOf(room);
    const moved = all.find((r) => r.id === one.id);
    await t.check("turned: a rack dragged is stored where it stands, on the lines of the floor", moved.x_mm === 1800 && moved.y_mm === 4200 && (moved.rotation ?? 0) === 0, JSON.stringify([moved.x_mm, moved.y_mm, moved.rotation]));
    const row = all.filter((r) => r.name.startsWith("B"));
    // The tool keeps the side of the room that racks face, so the row runs down the screen and across the room.
    await t.check("turned: a row put down in it runs and faces as the others in the room", row.length === 5 && row.every((r) => (r.rotation ?? 0) === 0 && r.y_mm === row[0].y_mm && r.x_mm % 300 === 0 && r.x_mm >= 0 && r.x_mm + 600 <= 9100), JSON.stringify(row.map((r) => [r.name, r.x_mm, r.y_mm, r.rotation])));
    await page.reload();
    await drawn.waitFor();
    await sleep(500);
    const again = await paper();
    await t.check("turned: the room is seen so on the next visit", again.width > again.height, `${again.width}x${again.height}`);
    // Four quarters are one whole turn.
    for (let i = 0; i < 3; i++) await page.keyboard.press("Shift+R"), await sleep(200);
    await sleep(300);
    const home = await paper();
    await t.check("turned: four turns bring it back", home.width < home.height, `${home.width}x${home.height}`);
    await t.check("turned: no error on the page", page.errors.length === 0, page.errors.join(" | "));
  });
}
