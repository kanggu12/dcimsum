// The room round the plan: its walls hold what is carried, a smaller room names what it would leave
// outside, racks go to another room by their form and by cut and paste, and a deleted room leads
// back to the list of rooms. Drawing with the tools is in draw.mjs.
import { device, place, sleep, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { site, room, rack } = await place(api);
  const other = await api.post("/rooms", { site_id: site.id, name: "R2", width_mm: 4800, depth_mm: 4800, tile_mm: 600 });
  const second = await api.post("/racks", { room_id: room.id, name: "RK2", x_mm: 1200, y_mm: 600, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" });
  const { page } = await t.open("admin", `/plan/${room.id}?edit=1`);
  const drawn = (id) => page.locator(`svg [data-key="rack:${id}"]`).first();
  const question = page.getByRole("alertdialog");
  const panel = page.locator("aside");
  const at = async (x, y) => {
    const p = await page.locator("[data-paper]").boundingBox();
    return [p.x + (x * p.width) / 6000, p.y + (y * p.width) / 6000];
  };
  const placeOf = async (id) => (({ x_mm, y_mm, room_id }) => ({ x_mm, y_mm, room_id }))(await api.get(`/racks/${id}`));
  const save = async () => {
    await page.keyboard.press("Control+s");
    await waitFor(async () => (await page.getByText(/unsaved change/i).count()) === 0);
  };

  await t.step("a rack dragged past the wall", async () => {
    await drawn(rack.id).waitFor();
    await sleep(700);
    await page.mouse.move(...(await at(900, 1200)));
    await page.mouse.down();
    await page.mouse.move(...(await at(400, 3000)), { steps: 5 });
    await page.mouse.move(...(await at(-900, 3000)), { steps: 5 });
    await page.mouse.up();
    await save();
    const p = await placeOf(rack.id);
    await t.check("room: a rack carried past the wall stands at it", p.x_mm === 0 && p.y_mm > 1500 && p.y_mm < 3600, JSON.stringify(p));
  });

  await t.step("an arrow held at the wall", async () => {
    await page.keyboard.press("Escape");
    await drawn(second.id).click();
    const before = await placeOf(second.id);
    await page.keyboard.down("Alt");
    for (let i = 0; i < 6; i++) await page.keyboard.down("ArrowRight");
    await page.keyboard.up("ArrowRight");
    await page.keyboard.up("Alt");
    const x = () => panel.getByLabel("From the left wall").inputValue();
    const moved = await x();
    await page.keyboard.press("Control+z");
    const back = await x();
    await t.check("room: an arrow held down is one step to take back", moved === String(before.x_mm + 60) && back === String(before.x_mm), `${before.x_mm} -> ${moved} -> ${back}`);
    for (let i = 0; i < 30; i++) await page.keyboard.press("ArrowRight");
    const end = await x();
    await t.check("room: the arrows stop at the wall", end === "5400", end);
    const field = panel.getByLabel("From the top wall");
    await field.fill("99999");
    await field.press("Enter");
    const y = await field.inputValue();
    await t.check("room: a place typed past the wall is at the wall", y === "4800", y);
    await save();
  });

  await t.step("the right button", async () => {
    await page.keyboard.press("Escape");
    await page.keyboard.press("e");
    await waitFor(async () => (await page.getByRole("group", { name: "Drawing tools" }).count()) === 0);
    await sleep(500);
    await page.mouse.click(...(await at(3000, 3000)), { button: "right" });
    await t.check("room: the right button on bare floor picks and moves nothing", !page.url().includes("rack="));
    await page.keyboard.press("Escape");
  });

  await t.step("a smaller room", async () => {
    await page.keyboard.press("e");
    await page.getByRole("button", { name: "Room settings", exact: true }).click();
    const sheet = page.getByRole("dialog");
    await sheet.getByLabel("Width").fill("4");
    await sheet.getByRole("button", { name: "Save" }).click();
    await question.getByText(/1 item would be outside/).waitFor();
    const said = await question.textContent();
    await t.check("room: what a smaller room leaves outside is named before it is saved", /RK2/.test(said ?? "") && (await api.get(`/rooms/${room.id}`)).width_mm === 6000, said ?? "");
    await question.getByRole("button", { name: "Save with this size" }).click();
    await waitFor(async () => (await api.get(`/rooms/${room.id}`)).width_mm === 4000);
    await panel.getByText("Outside the room:").waitFor();
    await panel.getByRole("button", { name: "Move into the room" }).click();
    await save();
    const p = await placeOf(second.id);
    await t.check("room: what stands outside is named and comes back in at a press", p.x_mm === 3400, JSON.stringify(p));
  });

  await t.step("a failed rack with a running device", async () => {
    await api.post("/devices", device("web-01", { rack_id: rack.id, position_u: 1 }));
    const { room_id, name, x_mm, y_mm, width_mm, depth_mm, height_u, version } = await api.get(`/racks/${rack.id}`);
    await api.put(`/racks/${rack.id}`, { room_id, name, x_mm, y_mm, width_mm, depth_mm, height_u, status: "failed" }, version);
    // The page fetches again at a pace set by what a fetch costs, so a busy machine takes longer.
    const counted = await waitFor(() => page.getByText("Critical", { exact: true }).count(), 15000);
    await t.check("room: a rack given up as failed is painted so whatever is in it", counted > 0);
  });

  await t.step("to another room by the form", async () => {
    await page.goto(`${t.base}/plan/${room.id}?rack=${second.id}`);
    await panel.getByRole("button", { name: "Edit", exact: true }).click();
    const sheet = page.getByRole("dialog");
    await sheet.getByLabel("Server room").click();
    await page.getByRole("option", { name: "R2" }).click();
    await sheet.getByRole("button", { name: "Save" }).click();
    const gone = await waitFor(async () => (await drawn(second.id).count()) === 0);
    const p = await placeOf(second.id);
    await t.check("room: a rack goes to another room from its form, inside its walls", gone && p.room_id === other.id && p.x_mm >= 0 && p.x_mm <= 4200 && p.y_mm >= 0 && p.y_mm <= 3600, JSON.stringify(p));
  });

  await t.step("to another room by cut and paste", async () => {
    await page.goto(`${t.base}/plan/${other.id}?edit=1`);
    await drawn(second.id).waitFor();
    await sleep(500);
    await drawn(second.id).click();
    await page.keyboard.press("Control+x");
    await save();
    // By the links of the app: what was cut is kept by the page.
    await page.getByRole("link", { name: "All rooms" }).first().click();
    await page.getByRole("link", { name: "R1" }).click();
    await drawn(rack.id).waitFor();
    await page.keyboard.press("e");
    await sleep(700);
    await page.keyboard.press("Control+v");
    await save();
    const names = (await api.get(`/racks?room_id=${room.id}`)).items.map((r) => r.name).sort();
    await t.check("room: a rack cut from one room keeps its name in another", names.join(" ") === "RK1 RK2", names.join(" "));
  });

  await t.step("a deleted room", async () => {
    await page.goto(`${t.base}/plan/${other.id}?edit=1`);
    await page.getByRole("button", { name: "Room settings", exact: true }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Delete" }).click();
    await question.getByRole("textbox").fill("R2");
    await question.getByRole("button", { name: "Delete" }).click();
    const there = await waitFor(() => page.url() === `${t.base}/plan`);
    await page.getByRole("link", { name: "R1" }).waitFor();
    await t.check("room: deleting the room of the plan leads to the list of rooms", there && (await page.getByText("R2").count()) === 0, page.url());
  });

  await t.check("room: no error on the page", page.errors.length === 0, page.errors.join(" | "));

  // How long the words of the tools are is up to the language and the room: with a long name the last of them went to a
  // line of its own, where some of them as signs leave all on one.
  await t.step("the tools with a long name", async () => {
    const long = await api.post("/rooms", { site_id: site.id, name: "Second hall of the east building", width_mm: 13200, depth_mm: 11400, tile_mm: 600 });
    const { page: wide } = await t.open("admin", `/plan/${long.id}?edit=1`, { ctx: { viewport: { width: 1920, height: 868 } } });
    await wide.getByRole("button", { name: "Done" }).waitFor();
    for (const [width, signs] of [[1920, false], [1420, true], [1380, true], [1920, false]]) {
      await wide.setViewportSize({ width, height: 868 });
      const seen = () => wide.evaluate(() => {
        const bar = document.querySelector("main h1").closest(".glass");
        const tops = [...bar.children].filter((e) => e.offsetHeight > 20).map((e) => e.offsetTop + e.offsetHeight / 2);
        return { line: Math.max(...tops) - Math.min(...tops) < 10, signs: !/Fit/.test(bar.innerText) };
      });
      await t.check(`tools: on one line at ${width}, ${signs ? "some as signs" : "in words"}`, await waitFor(async () => { const at = await seen(); return at.line && at.signs === signs; }, 4000), JSON.stringify(await seen()));
    }
  });
}
