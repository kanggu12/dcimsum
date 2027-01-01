// What is picked with: the calendar of a day, a day with its time and a stretch of days, a time of day, and a list that takes
// several. By the mouse, by the keyboard alone, and with a finger on a small window, where nothing may stand outside of it.
// None of them is the browser's own.
import { place, sleep, waitFor } from "./lib.mjs";

const pad = (n) => String(n).padStart(2, "0");

export default async function (t) {
  const { api } = t;
  await place(api);
  await api.post("/rooms", { site_id: 1, name: "Hall B", width_mm: 6000, depth_mm: 6000 }).catch(() => {});
  const now = new Date();
  const month = `${now.getUTCFullYear()}-${pad(now.getUTCMonth() + 1)}`;
  const sheet = (page) => page.locator("aside[role=dialog]");
  const cal = (page) => page.locator(".cal");
  const day = (page, n) => cal(page).locator(".cal-day:not([data-other])").nth(n - 1);

  const add = async (page) => {
    await page.goto(`${t.base}/devices`);
    await page.getByRole("button", { name: "Add device" }).first().click();
    await sheet(page).getByLabel("Name", { exact: true }).fill("cal01");
    return sheet(page).getByLabel("Warranty until");
  };

  await t.step("a day", async () => {
    const { page } = await t.open("admin", "/devices");
    const field = await add(page);
    const sign = field.locator("xpath=..").getByRole("button", { name: "Choose a day" });
    await sign.click();
    await t.check("controls: today is marked in the calendar", (await cal(page).locator("[aria-current=date]").innerText()) === String(now.getUTCDate()));
    await day(page, 17).click();
    await t.check("controls: a day that is pressed is in the field, and the calendar is gone", (await field.inputValue()) === `${month}-17` && (await cal(page).count()) === 0, await field.inputValue());

    // By its month: the next year, March, the last day of it that there is.
    await sign.click();
    await page.getByRole("button", { name: "Choose a month" }).click();
    await page.getByRole("button", { name: "Next year" }).click();
    await page.getByRole("button", { name: "Mar", exact: true }).click();
    await day(page, 31).click();
    await t.check("controls: a day of another year is four presses away", (await field.inputValue()) === `${now.getUTCFullYear() + 1}-03-31`, await field.inputValue());

    // The keyboard: down opens it on the day that is in the field, the arrows go over the end of the month, Enter takes it.
    await field.focus();
    await page.keyboard.press("ArrowDown");
    await cal(page).waitFor();
    await page.keyboard.press("ArrowRight");
    await page.keyboard.press("ArrowDown");
    await page.keyboard.press("Enter");
    await t.check("controls: the arrows go from day to day, over the end of a month", (await field.inputValue()) === `${now.getUTCFullYear() + 1}-04-08`, await field.inputValue());
    await t.check("controls: the keyboard is back in the field after it", await field.evaluate((x) => x === document.activeElement));
    await page.keyboard.press("ArrowDown");
    await cal(page).waitFor();
    await page.keyboard.press("PageUp");
    await page.keyboard.press("Escape");
    await t.check("controls: Escape closes the calendar alone and changes nothing", (await cal(page).count()) === 0 && (await sheet(page).count()) === 1 && (await field.inputValue()) === `${now.getUTCFullYear() + 1}-04-08`);
    // Typed, it is taken as well, and the calendar goes where it says.
    await field.fill("2030-02-14");
    await page.keyboard.press("ArrowDown");
    await t.check("controls: the calendar opens on the day that was typed", (await cal(page).locator("[aria-selected=true]").getAttribute("aria-label")) === "Thursday, February 14, 2030", await cal(page).locator("[aria-selected=true]").getAttribute("aria-label"));
    await page.getByRole("dialog", { name: "Choose a day" }).getByRole("button", { name: "Clear" }).click();
    await t.check("controls: a day can be taken away", (await field.inputValue()) === "");
    await t.check("controls: nothing of the browser's own is among them", (await page.locator("select, input[type=date], input[type=time], input[type=datetime-local], input[type=month], input[type=color]").count()) === 0);
    await t.check("controls: no page breaks", page.errors.length === 0, page.errors.join("; "));
  });

  await t.step("a day with its time, and several rooms", async () => {
    const { page } = await t.open("admin", "/issues");
    await page.getByRole("button", { name: "Maintenance window" }).first().click();
    await sheet(page).getByRole("radio", { name: "Rooms" }).click();
    await sheet(page).getByRole("button", { name: "Rooms" }).click();
    const rows = page.getByRole("option");
    const n = await rows.count();
    for (let i = 0; i < n; i++) await rows.nth(i).click();
    await t.check("controls: a list that takes several stays open while they are ticked", n > 1 && (await page.locator("[role=option][aria-selected=true]").count()) === n, `${n} rooms`);
    await rows.nth(0).click();
    await t.check("controls: a second press takes one back", (await page.locator("[role=option][aria-selected=true]").count()) === n - 1);
    await page.keyboard.press("Escape");
    await t.check("controls: what was ticked stands under the list", (await sheet(page).locator(".tag").count()) === n - 1 && (await sheet(page).count()) === 1);

    await sheet(page).getByRole("radiogroup", { name: "Start" }).getByRole("radio", { name: "Set a time" }).click();
    await sheet(page).getByRole("button", { name: "Choose a day and a time" }).click();
    await page.getByRole("button", { name: "Next month" }).click();
    await day(page, 9).click();
    const field = sheet(page).locator("input[data-open]");
    const next = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth() + 1, 9));
    const date = next.toISOString().slice(0, 10);
    await t.check("controls: a day keeps the calendar open for its time", (await field.inputValue()).startsWith(`${date} `) && (await cal(page).count()) === 1, await field.inputValue());
    await page.getByRole("listbox", { name: "Time" }).getByRole("option", { name: "22:30" }).click();
    const starts = sheet(page).locator("input").first();
    await t.check("controls: a time ends it", (await starts.inputValue()) === `${date} 22:30` && (await cal(page).count()) === 0, await starts.inputValue());
    await sheet(page).getByRole("button", { name: "Add", exact: true }).click();
    const made = await waitFor(async () => (await api.get("/quiet-times")).items[0]);
    // It is changed from the list, and keeps what is not touched.
    await page.getByRole("button", { name: "Maintenance window" }).first().click();
    await sheet(page).getByRole("button", { name: "Edit", exact: true }).click();
    const end = sheet(page).getByLabel("Ends").or(sheet(page).locator("input").nth(1)).first();
    await end.fill(`${date} 23:45`);
    await sheet(page).getByRole("button", { name: "Save", exact: true }).click();
    const changed = await waitFor(async () => {
      const q = (await api.get("/quiet-times")).items[0];
      return q?.version > 1 && q;
    });
    await t.check("controls: a window that is there is changed", !!changed && new Date(changed.ends_at).toISOString() === `${date}T23:45:00.000Z` && changed.starts_at === made?.starts_at && changed.name === made?.name, JSON.stringify(changed ?? null).slice(0, 300));
    await t.check("controls: the window is the one that was picked", new Date(made?.starts_at).toISOString() === `${date}T22:30:00.000Z`, JSON.stringify(made ?? null).slice(0, 160));
  });

  await t.step("the time of a work order", async () => {
    const { page } = await t.open("admin", "/work");
    await page.getByRole("button", { name: "New work order" }).first().click();
    await sheet(page).getByLabel("Title").fill("Swap a disk");
    await sheet(page).getByRole("radiogroup", { name: "When" }).getByRole("radio", { name: "At a time" }).click();
    await sheet(page).getByRole("button", { name: "Choose a day and a time" }).first().click();
    await page.getByRole("button", { name: "Next month" }).click();
    await day(page, 3).click();
    await page.getByRole("listbox", { name: "Time" }).getByRole("option", { name: "22:00" }).click();
    // Its end by a time alone is the first one after that, on the day after where it has to be.
    const ends = sheet(page).getByLabel(/^Until/);
    const pick = async (clock) => {
      await sheet(page).getByRole("button", { name: "Choose a day and a time" }).last().click();
      await page.getByRole("listbox", { name: "Time" }).getByRole("option", { name: clock }).click();
      return ends.inputValue();
    };
    const after = await pick("02:00");
    await ends.fill("");
    const same = await pick("23:30");
    await t.check("controls: an end by its time alone comes after the start", /-04 02:00$/.test(after) && /-03 23:30$/.test(same), `${after}, ${same}`);
    // A start by its time alone is still to come: midnight is over today, whenever this runs.
    const starts = sheet(page).getByLabel(/^From/);
    const day3 = await starts.inputValue();
    await starts.fill("");
    await sheet(page).getByRole("button", { name: "Choose a day and a time" }).first().click();
    await page.getByRole("listbox", { name: "Time" }).getByRole("option", { name: "00:00" }).click();
    const alone = await starts.inputValue();
    const tomorrow = new Date(Date.now() + 864e5).toISOString().slice(0, 10);
    await t.check("controls: a start by its time alone is not over yet", alone === `${tomorrow} 00:00`, alone);
    await starts.fill(day3);
    // It is in the sheet, also for a field at its left side.
    await sheet(page).getByRole("button", { name: "Choose a day and a time" }).first().click();
    await sleep(300);
    const out = await page.locator(".drop").evaluate((d) => Math.round(document.querySelector("aside[role=dialog]").getBoundingClientRect().left - d.getBoundingClientRect().left));
    await t.check("controls: the calendar of a field at the left keeps in the sheet", out <= 0, `${out} px out of it`);
    await page.keyboard.press("Escape");
    await sheet(page).getByRole("button", { name: "Create", exact: true }).click();
    const w = await waitFor(async () => (await api.get("/work-orders")).items.find((x) => x.title === "Swap a disk"));
    await t.check("controls: a work order's time is picked as a window's is", /-03T22:00:00/.test(w?.starts_at ?? ""), JSON.stringify(w ?? null).slice(0, 200));
  });

  // One stop for the keyboard in a row of choices, and the arrows from one to the next.
  await t.step("a row of choices by the keyboard", async () => {
    const { page } = await t.open("admin", "/work");
    const row = page.getByRole("radiogroup").first();
    await row.getByRole("radio").first().focus();
    await page.keyboard.press("ArrowRight");
    const [second, stops] = [row.getByRole("radio").nth(1), row.locator("[tabindex='0']")];
    await t.check("controls: an arrow goes to the next choice and takes it", (await waitFor(async () => (await second.getAttribute("aria-checked")) === "true")) && (await second.evaluate((x) => x === document.activeElement)) && (await stops.count()) === 1);
  });

  await t.step("a stretch of days", async () => {
    const { page } = await t.open("admin", "/issues?state=closed");
    await page.getByRole("button", { name: /Any time/ }).click();
    await page.getByRole("button", { name: "Previous month" }).click();
    await day(page, 20).click();
    await day(page, 5).click();
    await day(page, 12).click();
    // The second was before the first, and so the first of a new one.
    const [from, to] = [await page.getByLabel("From", { exact: true }).inputValue(), await page.getByLabel("To", { exact: true }).inputValue()];
    // With nothing chosen it opens where the last 24 hours begin: on the first of a month that is in the one before.
    const began = new Date(now.getTime() - 24 * 3600_000);
    const last = new Date(Date.UTC(began.getUTCFullYear(), began.getUTCMonth() - 1, 5)).toISOString().slice(0, 8);
    await t.check("controls: two days are a stretch, whole days of it", from === `${last}05 00:00` && to === `${last}12 23:59`, `${from} ${to}`);
    await t.check("controls: the days between are one band", (await cal(page).locator("[data-within]").count()) === 8, String(await cal(page).locator("[data-within]").count()));
    await page.getByRole("button", { name: "Show", exact: true }).click();
    await page.waitForURL(/from=/);
    await page.getByRole("button", { name: / ~ / }).click();
    await page.getByRole("button", { name: "Last month" }).click();
    const q = new URL(page.url()).searchParams;
    await t.check("controls: a month by its name is all of it", new Date(Number(q.get("from"))).getUTCDate() === 1 && new Date(Number(q.get("to"))).getUTCDate() === 1, page.url());
  });

  await t.step("what a sign says under the pointer", async () => {
    const { page } = await t.open("admin", "/racks");
    const tip = page.locator(".tip");
    await page.locator("main h1").waitFor();
    // One whose words are not on the screen.
    const at = page.locator("[title]").filter({ hasNotText: /\S/ }).first();
    const words = await at.getAttribute("title");
    const box = await at.boundingBox();
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
    await t.check("controls: a sign says what it is in a pane of the app", (await waitFor(async () => (await tip.count()) === 1 && (await tip.innerText()) === words)), words);
    const b = await tip.boundingBox();
    await t.check("controls: it stands beside the sign and in the window", b.x >= 0 && b.x + b.width <= 1280 && (b.y >= box.y + box.height || b.y + b.height <= box.y), JSON.stringify([b, box]));
    await t.check("controls: the browser has none to show meanwhile", (await page.locator(`[title="${words}"]`).count()) < (await page.locator(`:is([title="${words}"], [data-tip="${words}"])`).count()));
    await page.mouse.move(2, 790);
    await t.check("controls: it goes with the pointer, and the title is back", (await waitFor(async () => (await tip.count()) === 0)) && (await page.locator("[data-tip]").count()) === 0);
  });

  await t.step("with a finger", async () => {
    const { page } = await t.open("admin", "/devices", { ctx: { viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true } });
    const inside = () =>
      page.locator(".drop").evaluate((d) => {
        const b = d.getBoundingClientRect();
        return { ok: b.left >= 0 && b.right <= innerWidth && b.top >= 0 && b.bottom <= innerHeight, day: Math.min(...[...d.querySelectorAll(".cal-day")].map((x) => Math.min(x.offsetWidth, x.offsetHeight))) };
      });
    const field = await add(page);
    await field.locator("xpath=..").getByRole("button", { name: "Choose a day" }).click();
    await sleep(400);
    const one = await inside();
    await t.check("controls: on a phone the calendar is in the window, and a day is big enough for a finger", one.ok && one.day >= 36, JSON.stringify(one));
    await page.goto(`${t.base}/issues`);
    await page.getByRole("button", { name: "Maintenance window" }).first().click();
    await sheet(page).getByRole("radiogroup", { name: "Start" }).getByRole("radio", { name: "Set a time" }).click();
    await sheet(page).getByRole("button", { name: "Choose a day and a time" }).click();
    await sleep(400);
    const two = await inside();
    await t.check("controls: and with the times beside it", two.ok && two.day >= 32, JSON.stringify(two));
    await page.keyboard.press("Escape");
    // What is pressed is what is under the finger 17 px beside its middle, and it looks no larger for it.
    const small = await sheet(page).evaluate((s) =>
      [...s.querySelectorAll("[role=radio]")].map((x) => {
        x.scrollIntoView({ block: "center" });
        const b = x.getBoundingClientRect();
        const at = document.elementFromPoint(b.x + b.width / 2, b.y + b.height / 2 - 17);
        return at === x ? null : `${x.textContent} ${Math.round(b.width)}x${Math.round(b.height)}`;
      }).filter(Boolean),
    );
    await t.check("controls: a choice of a row takes a finger", small.length === 0, small.join(", "));
  });
}
