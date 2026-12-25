// What a rack's drawing has room for: a vertical PDU along its rear, a single unit in a low window
// whose words are whole, a half-width node whose name keeps off its front; a row drawn slim and as wide
// as the window; racks of different rows side by side; and the notes and the sheet of adding, which
// leave in sight what is worked with.
import { device, place, sleep, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { room, rack } = await place(api);
  const more = (name, x, extra = {}) => api.post("/racks", { room_id: room.id, name, x_mm: x, y_mm: 600, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active", ...extra });
  const mates = [];
  for (let i = 2; i <= 8; i++) mates.push(await more(`RK${i}`, i * 600));
  const across = await more("XX1", 600, { y_mm: 4200 });
  const mount = (name, r, u, extra = {}) => api.post("/devices", device(name, { rack_id: r.id, position_u: u, ...extra }));
  await mount("cn-gypsy-01", rack, 1);
  await mount("cn-02", rack, 2);
  const cn3 = await mount("cn-03", rack, 3);
  for (let i = 1; i <= 2; i++) await mount(`node-${i}`, rack, 5, { bays: 2, bay: i });
  const strip = (name, extra) => mount(name, rack, null, { kind: "pdu", height_u: 0, pdu_outlets: 24, ...extra });
  const [a, b] = [await strip("pdu-rk1-a"), await strip("pdu-rk1-b")];
  await mount("far", across, 10);
  await user(api, "vera", "viewer");

  await t.step("vertical PDUs", async () => {
    const { page } = await t.open("vera", `/racks/${rack.id}`);
    const rear = page.getByRole("region", { name: "Rear" });
    const stands = rear.locator("[data-stand]");
    await waitFor(async () => (await stands.count()) === 2);
    const box = async (loc) => loc.boundingBox();
    const units = await box(rear.locator("[data-units]"));
    const [left, right] = [await box(rear.locator(`[data-plate="${a.id}"]`)), await box(rear.locator(`[data-plate="${b.id}"]`))];
    await t.check("strips: the first stands along the left of the rear, the second along the right", left.x + left.width <= units.x && right.x >= units.x + units.width && left.height > units.height * 0.9, JSON.stringify([left, right, units]));
    await t.check("strips: and none on the front", (await page.getByRole("region", { name: "Front" }).locator("[data-stand]").count()) === 0);
    await rear.locator(`[data-plate="${a.id}"]`).click();
    await t.check("strips: a press shows the device", await waitFor(() => page.getByRole("dialog").getByText("pdu-rk1-a").first().isVisible()));
  });

  // Where the record has it before where its name puts it: the first is moved over to the other's side.
  await t.step("the side of a vertical PDU", async () => {
    const { page } = await t.open("admin", `/devices/${a.id}`);
    await page.getByRole("button", { name: "Edit", exact: true }).first().click();
    const sheet = page.locator("aside[role=dialog]");
    await sheet.getByRole("radio", { name: "Right", exact: true }).click();
    await sheet.getByRole("button", { name: "Save" }).click();
    await sheet.waitFor({ state: "detached" });
    await page.goto(`${t.base}/racks/${rack.id}`);
    const side = (id) => page.getByRole("region", { name: "Rear" }).locator(`[data-plate="${id}"]`).getAttribute("data-stand");
    await page.getByRole("region", { name: "Rear" }).locator(`[data-plate="${a.id}"]`).waitFor();
    const at = [await side(a.id), await side(b.id)];
    await t.check("side: a PDU stands where its record says, and the other goes to the side with room", at[0] === "right" && at[1] === "left", at.join(", "));
  });

  await t.step("one unit in a low window", async () => {
    const { page } = await t.open("admin", `/racks/${rack.id}?row=front`);
    const plate = page.locator(`[data-rack="${rack.id}"] [data-plate="${cn3.id}"]`);
    await plate.waitFor();
    await sleep(400);
    // Every line of words is as high as what the plate has inside its edges, or lower.
    const cut = await page.locator(`[data-rack="${rack.id}"] [data-plate]`).evaluateAll((all) =>
      all.flatMap((p) => {
        const r = p.getBoundingClientRect();
        return [...p.querySelectorAll("span, div")]
          .filter((e) => e.children.length === 0 && e.textContent.trim())
          .filter((e) => {
            const range = document.createRange();
            range.selectNodeContents(e);
            const line = parseFloat(getComputedStyle(e).lineHeight);
            const w = range.getBoundingClientRect();
            const mid = (w.top + w.bottom) / 2;
            return mid - line / 2 < r.top + 0.5 || mid + line / 2 > r.bottom - 0.5;
          })
          .map((e) => e.textContent);
      }),
    );
    await t.check("one unit: its words are not cut at the foot", cut.length === 0, cut.slice(0, 4).join(", "));
    await page.goto(`${t.base}/racks/${rack.id}`);
    const node = page.getByRole("region", { name: "Front" }).locator(':is([title="node-1"], [data-tip="node-1"])').first();
    await node.waitFor();
    await sleep(300);
    const apart = await node.evaluate((p) => {
      const range = document.createRange();
      const name = [...p.querySelectorAll("span")].filter((e) => e.children.length === 0 && /node/.test(e.textContent)).at(-1) ?? p;
      range.selectNodeContents(name.parentElement);
      const art = p.querySelector("svg[data-drawing]");
      return art ? art.getBoundingClientRect().left - name.closest("[class*='flex-1']").getBoundingClientRect().right : 99;
    });
    await t.check("half a unit: its name keeps off its front", apart >= 6, `${apart} px`);
  });

  await t.step("a row in a wide window", async () => {
    const { page } = await t.open("admin", `/racks/${rack.id}?row=front`, { ctx: { viewport: { width: 2560, height: 1440 } } });
    const strip = page.locator("[data-strip]");
    await strip.waitFor();
    await sleep(600);
    const whole = await strip.evaluate((e) => [...e.querySelectorAll("[data-rack]")].filter((r) => r.getBoundingClientRect().right <= e.getBoundingClientRect().right + 1).length);
    const wide = await strip.evaluate((e) => e.getBoundingClientRect().width);
    await t.check("row: in a wide window it reaches over the page's column", whole === 8 && wide > 1700, `${whole} whole racks in ${wide} px`);
    await t.check("row: and the page does not scroll sideways", await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth));
    const before = (await page.locator(`[data-rack="${rack.id}"]`).boundingBox()).width;
    await page.getByRole("button", { name: "Narrow" }).click();
    let after;
    const slim = await waitFor(async () => (after = (await page.locator(`[data-rack="${rack.id}"]`).boundingBox()).width) < 140);
    await t.check("row: slim, a rack is as wide as its names need", slim && after < before && page.url().includes("slim=1"), `${before} px, then ${after}`);
  });

  await t.step("racks of two rows side by side", async () => {
    const { page } = await t.open("vera", "/racks");
    await page.getByLabel("Select RK1", { exact: true }).check();
    await page.getByLabel("Select XX1", { exact: true }).check();
    await page.getByRole("button", { name: "Side by side" }).click();
    const names = () => page.locator("[data-strip] h2").allInnerTexts();
    await t.check("beside: racks picked in the list stand side by side", (await waitFor(async () => (await names()).join() === "RK1,XX1")) && page.url().includes("with="), `${(await names()).join()} ${page.url()}`);
    await page.getByRole("button", { name: "Change racks" }).click();
    const ask = page.getByRole("alertdialog");
    await ask.getByLabel("Rack name or room").fill("RK3");
    await ask.getByRole("checkbox").first().check();
    await ask.getByRole("button", { name: "Show 3 racks" }).click();
    await t.check("beside: another is added from there", await waitFor(async () => (await names()).join() === "RK1,XX1,RK3"), (await names()).join());
    await page.getByRole("button", { name: "Whole row" }).click();
    await t.check("beside: and the row is a press away", await waitFor(async () => (await names()).length === 8), (await names()).join());
    // On the plan, with Shift while looking.
    await page.goto(`${t.base}/plan/${room.id}`);
    const drawn = (r) => page.locator(`svg [data-key="rack:${r.id}"]`).first();
    await drawn(rack).waitFor();
    await sleep(600);
    await drawn(rack).click();
    await sleep(700);
    await drawn(across).click({ modifiers: ["Shift"] });
    await page.locator("aside").getByText("2 selected").waitFor();
    await page.locator("aside").getByRole("link", { name: "Side by side" }).click();
    await t.check("beside: and racks picked on the plan", await waitFor(async () => (await names()).join() === "RK1,XX1"), (await names()).join());
  });

  await t.step("a device carried to a rack of another row", async () => {
    const { page } = await t.open("admin", `/racks/${rack.id}?row=front&with=${across.id}`);
    const plate = page.locator(`[data-rack="${rack.id}"] [data-plate="${cn3.id}"]`);
    await plate.waitFor();
    await sleep(500);
    // Its unit is under the window's foot.
    await plate.scrollIntoViewIfNeeded();
    await sleep(200);
    const from = await plate.boundingBox();
    const to = await page.locator(`[data-rack="${across.id}"]`).boundingBox();
    await page.mouse.move(from.x + 60, from.y + 6);
    await page.mouse.down();
    await page.mouse.move((from.x + to.x) / 2, from.y, { steps: 5 });
    await page.mouse.move(to.x + 80, from.y - 30, { steps: 5 });
    await page.mouse.up();
    await t.check("beside: a device is carried between them", await waitFor(async () => (await api.get(`/devices/${cn3.id}`)).rack_id === across.id));
    // The note of it takes what its words need, and leaves the menu.
    const note = page.locator("[role=status] .toast");
    await note.waitFor();
    await sleep(400);
    const at = await note.boundingBox();
    const need = await note.evaluate((e) => {
      const c = e.cloneNode(true);
      c.style.cssText = "position:fixed;left:0;width:max-content;visibility:hidden";
      e.after(c);
      const w = c.offsetWidth;
      c.remove();
      return w;
    });
    await t.check("note: it is as wide as its words", at.width <= need + 2, `${at.width} px for ${need}`);
    const menu = page.locator("header").getByRole("link", { name: "Racks", exact: true });
    const seen = await menu.evaluate((e) => getComputedStyle(e).opacity === "1" && document.elementFromPoint(e.getBoundingClientRect().x + 10, e.getBoundingClientRect().y + 10)?.closest("a") === e);
    await t.check("note: the menu beside it is to be pressed", seen);
    const under = await page.evaluate(() => {
      const n = document.querySelector("[role=status] .toast").getBoundingClientRect();
      return [...document.querySelectorAll("header a, header button")].filter((e) => {
        const b = e.getBoundingClientRect();
        return b.width > 0 && b.right > n.left && b.left < n.right && b.bottom > n.top && b.top < n.bottom;
      }).length;
    });
    await t.check("note: and nothing of the bar is under it", under === 0, `${under} under it`);
  });

  await t.step("adding several", async () => {
    const { page } = await t.open("admin", `/racks/${rack.id}`);
    await page.getByRole("button", { name: "Add device" }).click();
    const sheet = page.getByRole("dialog");
    await sheet.getByRole("radio", { name: "Several devices" }).click();
    await page.keyboard.type("cn001");
    const first = sheet.getByLabel("Start name", { exact: true });
    await t.check("several: the first name is typed at once", (await first.inputValue()) === "cn001", await first.inputValue());
    const foot = await sheet.getByRole("button", { name: /^Add \d+ devices$/ }).boundingBox();
    const units = await sheet.locator("[data-units]").boundingBox();
    await t.check("several: the whole rack is in sight at 800 px, its lowest units too", units.y + units.height < foot.y, `${Math.round(units.y + units.height)} of ${Math.round(foot.y)}`);
    await sheet.getByRole("radio", { name: "Device not in a rack" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Leave", exact: true }).click().catch(() => {});
    await sleep(300);
    await page.keyboard.type("x1");
    await t.check("several: and so is what is looked for", (await sheet.getByLabel(/Find/).first().inputValue()) === "x1");
  });
}
