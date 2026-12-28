// Sheets, dialogs and the search over the page: where the keyboard is when one opens, that Tab
// stays in it, where the keyboard goes after it closes, and which one Escape closes. Lists of a
// combo close when the keyboard leaves them, also the ones put at the end of <body>.
import { device, focusInfo, password, sleep, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const d = await api.post("/devices", device("db-01"));
  await api.post("/devices", device("web-01"));
  // Two rooms, so that the devices' filters have a room; more than twelve racks, so that the
  // rack of the device form is a combo with a field to filter its list.
  const site = await api.post("/sites", { name: "S1" });
  const rooms = [];
  for (const name of ["R1", "R2"]) rooms.push(await api.post("/rooms", { site_id: site.id, name, width_mm: 6000, depth_mm: 6000, tile_mm: 600 }));
  for (let i = 0; i < 14; i++) {
    await api.post("/racks", { room_id: rooms[0].id, name: `RK${String(i).padStart(2, "0")}`, x_mm: 600 + (i % 4) * 700, y_mm: 600 + Math.floor(i / 4) * 1300, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" });
  }
  const { page } = await t.open("admin", "/devices");
  await page.getByRole("heading", { name: "Devices" }).waitFor();
  const sheet = page.locator("aside[role=dialog]");

  // A form that opens with a field to type in has the keyboard in that field.
  await t.step("autofocus", async () => {
    for (const [path, button] of [
      ["/devices", "Add device"],
      ["/users", "Add user"],
      ["/account/tokens", "Create token"],
    ]) {
      await page.goto(t.base + path);
      await page.getByRole("button", { name: button }).first().click();
      await sheet.waitFor();
      await sleep(300);
      const f = await focusInfo(page, "aside[role=dialog]");
      await t.check(`"${button}" opens with the keyboard in its first field`, f.tag === "input" && f.inside, f.desc);
      await page.keyboard.press("Escape");
      await sheet.waitFor({ state: "hidden" });
    }
  });

  // Tab goes round inside an open sheet, the sheet has a name, and Escape gives the keyboard back
  // to what opened it.
  await t.step("sheet focus", async () => {
    await page.goto(t.base + "/users");
    const row = page.locator("tbody tr").filter({ hasText: "admin" });
    await row.focus();
    await page.keyboard.press("Enter");
    await sheet.waitFor();
    let out = 0;
    for (let i = 0; i < 15; i++) {
      await page.keyboard.press("Tab");
      if (!(await focusInfo(page, "aside[role=dialog]")).inside) out++;
    }
    await t.check("Tab stays inside an open sheet", out === 0, `${out} of 15 presses left it`);
    await page.keyboard.press("Shift+Tab");
    await t.check("Shift+Tab stays inside an open sheet", (await focusInfo(page, "aside[role=dialog]")).inside);
    const named = await sheet.evaluate((el) => {
      const id = el.getAttribute("aria-labelledby");
      return (id && document.getElementById(id)?.textContent) || el.getAttribute("aria-label") || "";
    });
    await t.check("a sheet is named by its title", named.includes("Avery Admin"), `name "${named}"`);
    await page.keyboard.press("Escape");
    await sheet.waitFor({ state: "hidden" });
    const back = await page.evaluate(() => document.activeElement?.tagName.toLowerCase() === "tr" && document.activeElement.textContent.includes("admin"));
    await t.check("Escape gives the keyboard back to the row that opened the sheet", back, (await focusInfo(page)).desc);
  });

  await t.step("dialog focus", async () => {
    await page.goto(`${t.base}/devices/${d.id}`);
    // From a menu, which is gone by then: the keyboard goes back to what opened that.
    const opener = page.getByRole("button", { name: "More", exact: true });
    await opener.click();
    await page.getByRole("menuitem", { name: "Delete" }).click();
    const dlg = page.getByRole("alertdialog");
    await dlg.waitFor();
    let out = 0;
    for (let i = 0; i < 8; i++) {
      await page.keyboard.press("Tab");
      if (!(await focusInfo(page, "[role=alertdialog]")).inside) out++;
    }
    await t.check("Tab stays inside an open dialog", out === 0, `${out} of 8 presses left it`);
    const named = await dlg.evaluate((el) => {
      const id = el.getAttribute("aria-labelledby");
      return (id && document.getElementById(id)?.textContent) || el.getAttribute("aria-label") || "";
    });
    await t.check("a dialog is named by its title", named.includes("db-01"), `name "${named}"`);
    await page.keyboard.press("Escape");
    await dlg.waitFor({ state: "hidden" });
    await t.check("Escape gives the keyboard back to the button that opened the dialog", await opener.evaluate((el) => el === document.activeElement), (await focusInfo(page)).desc);
  });

  // The token is shown once: a slipped Escape must not throw it away.
  await t.step("token shown once", async () => {
    await page.goto(t.base + "/account/tokens");
    await page.getByRole("button", { name: "Create token" }).first().click();
    await sheet.getByLabel("Name").fill("nightly");
    await sheet.getByRole("button", { name: "Create", exact: true }).click();
    const dlg = page.getByRole("alertdialog");
    await dlg.waitFor();
    await page.mouse.click(5, 400);
    await page.keyboard.press("Escape");
    await sleep(300);
    await t.check("the token shown once stays on a click beside it and on Escape", await dlg.isVisible());
  });

  // Escape closes the top one only: the search over a sheet, then the sheet.
  await t.step("escape order", async () => {
    await page.goto(t.base + "/devices");
    await page.locator("tbody tr").filter({ hasText: "db-01" }).locator("td").nth(3).click();
    await sheet.waitFor();
    await page.keyboard.press("/");
    const input = page.getByRole("textbox", { name: "Search or jump to" });
    await input.waitFor();
    await page.keyboard.press("Escape");
    await sleep(300);
    const searchOpen = await input.isVisible().catch(() => false);
    await t.check("Escape over a sheet closes the search and leaves the sheet", !searchOpen && (await sheet.isVisible()), `search open=${searchOpen}`);
    // A list open in a sheet: Escape closes the list and leaves the sheet (as it did before).
    await page.keyboard.press("Escape");
    await sheet.waitFor({ state: "hidden" });
    await page.getByRole("button", { name: "Add device" }).first().click();
    await sheet.getByLabel("Type").click();
    await page.getByRole("listbox").waitFor();
    await page.keyboard.press("Escape");
    await sleep(200);
    await t.check("Escape in an open list closes the list and leaves the sheet", !(await page.getByRole("listbox").isVisible().catch(() => false)) && (await sheet.isVisible()));
  });

  // Tab from a combo's list: from the filter field of a long one, which is put at the end of
  // <body>, the keyboard went to the page under the sheet and the list stayed open; a short one's
  // list stayed open after the keyboard had left its button.
  // A shortcut pressed right after Escape, while the sheet with the field still glides out.
  await t.step("shortcut while a sheet goes", async () => {
    await page.goto(t.base + "/devices");
    await page.getByRole("button", { name: "Add device" }).first().click();
    await sheet.waitFor();
    await sleep(300);
    await page.keyboard.press("Escape");
    await page.keyboard.press("/");
    const field = page.getByRole("textbox", { name: "Search or jump to" });
    await t.check("the search opens", await field.waitFor({ timeout: 3000 }).then(() => true, () => false));
    await page.keyboard.type("db");
    // Past the end of the sheet's way out, which must not take the keyboard from the search.
    await sleep(600);
    await page.keyboard.type("-0");
    await t.check("the search keeps the keyboard when the sheet is gone", (await field.inputValue().catch(() => "")) === "db-0", await focusInfo(page));
    await page.keyboard.press("Escape");
    await sleep(400);
    // The same with a menu of the bar on its way out.
    await page.getByRole("button", { name: "Manage" }).click();
    await page.locator('[role=dialog][aria-modal="true"]').waitFor();
    await sleep(300);
    await page.keyboard.press("Escape");
    await page.keyboard.press("/");
    await field.waitFor({ timeout: 3000 }).catch(() => {});
    await sleep(600);
    await page.keyboard.type("web");
    await t.check("the search keeps the keyboard when a menu is gone", (await field.inputValue().catch(() => "")) === "web", await focusInfo(page));
    await page.keyboard.press("Escape");
    await sleep(400);
  });

  // The bar holds its pages, the search and the account in one line where it is narrowest with all of
  // them, in both languages, and leaves room for a toast between; one breakpoint lower they fold away.
  await t.step("the bar at 1280 and under", async () => {
    for (const [name, locale] of [["bar-en", "en"], ["bar-ko", "ko"]]) {
      await api.post("/users", { username: name, display_name: "Administrator", password, role: "admin", locale });
      for (const width of [1280, 1024]) {
        const { page: p } = await t.open(name, "/work", { ctx: { viewport: { width, height: 800 } } });
        await p.locator("main h1").waitFor();
        const bar = await p.evaluate(() => {
          const header = document.querySelector("header");
          const inside = [...header.firstElementChild.nextElementSibling.children].map((e) => e.getBoundingClientRect()).filter((r) => r.width > 0);
          const nav = header.querySelector("nav");
          const last = nav?.lastElementChild?.getBoundingClientRect();
          return {
            // What stands in it: its glass goes on under the place of the scroll bar.
            over: Math.round(Math.max(...inside.map((r) => r.right)) - header.clientWidth),
            // The least room between two neighbours; under 0 one lies over the other.
            gap: Math.round(Math.min(...inside.slice(1).map((r, i) => r.left - inside[i].right))),
            spill: last && last.width ? Math.round(last.right - nav.getBoundingClientRect().right) : 0,
            here: nav?.querySelector('[aria-current="page"]')?.textContent,
          };
        });
        const want = width < 1280 ? undefined : { en: "Work orders", ko: "현장 작업" }[locale];
        await t.check(`the bar holds its words at ${width} in ${locale}`, bar.over <= 0 && bar.gap >= 0 && bar.spill <= 0 && (width < 1280 || bar.here === want), JSON.stringify(bar));
        await p.close();
      }
    }
  });

  // What was done is told where the bar has room for it, and under the bar where it has none: the menu and the search
  // stay in reach, and so does the button that closes a sheet.
  await t.step("a notice and the bar", async () => {
    for (const [width, more] of [[1440, {}], [1280, {}], [768, {}], [360, { hasTouch: true, isMobile: true }]]) {
      const { page: p } = await t.open("admin", "/settings/backup", { ctx: { viewport: { width, height: 800 }, ...more } });
      await p.locator("aside[role=dialog]").getByRole("button", { name: "Back up now" }).click();
      const note = p.locator("[role=status] .toast");
      await note.waitFor();
      // It has come in.
      await note.evaluate((n) => Promise.all(n.getAnimations().map((a) => a.finished)));
      const seen = await note.evaluate((n) => {
        const at = n.getBoundingClientRect();
        const reach = (e) => {
          const r = e.getBoundingClientRect();
          const top = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2);
          return e === top || e.contains(top);
        };
        const there = (e) => e.getBoundingClientRect().width > 0 && getComputedStyle(e).visibility === "visible";
        // The bar's own, and the button in the head of the sheet.
        const lost = [...document.querySelectorAll("header a, header button")].filter((e) => there(e) && !reach(e));
        return { at: [at.left, at.top, at.right, at.bottom].map(Math.round), lost: lost.map((e) => e.getAttribute("aria-label") || e.textContent.trim()), on: reach(n) };
      });
      await t.check(`a notice at ${width} takes nothing of the bar and does not hide`, seen.on && seen.lost.length === 0 && seen.at[0] >= 0 && seen.at[2] <= width, JSON.stringify(seen));
      await p.close();
    }
  });

  // A sheet glides in for some 400 ms. A list opened in that time, by a quick hand, ends under its
  // field as any other.
  await t.step("a list opened while its sheet comes in", async () => {
    const { page } = await t.open("admin", "/settings");
    await page.locator('a[href="/settings/install"]').click();
    const field = page.getByRole("dialog").getByLabel("Time zone");
    // Pressed by script: a click by the test tool would wait until the sheet stands still.
    const early = await field.evaluate((e) => {
      const x = e.getBoundingClientRect().left;
      e.click();
      return x;
    });
    await page.getByRole("listbox").waitFor();
    await sleep(900);
    const [f, l] = [await field.boundingBox(), await page.getByRole("listbox").boundingBox()];
    await t.check("a list opened while its sheet comes in stands under its field", Math.abs(f.x - l.x) < 1.5, `field ${Math.round(f.x)}, list ${Math.round(l.x)}, opened when the field was at ${Math.round(early)}`);
  });

  // A list hangs on its field, its words under the field's; on a phone a list wider than its field
  // ran out of the window to the right, where nobody could scroll to.
  await t.step("where a list stands", async () => {
    for (const ctx of [{ viewport: { width: 1280, height: 800 } }, { viewport: { width: 360, height: 700 } }]) {
      const w = ctx.viewport.width;
      const { page } = await t.open("admin", "/audit", { ctx });
      for (const label of ["Any target", "Any time"]) {
        const field = page.locator("button[aria-haspopup=listbox]").filter({ hasText: label });
        await field.click();
        await page.getByRole("listbox").waitFor();
        await sleep(400);
        const [f, l, n] = [await field.boundingBox(), await page.locator(".drop").boundingBox(), await page.locator("[role=option] > span").first().evaluate((e) => e.getBoundingClientRect().left)];
        const say = `field ${Math.round(f.x)}+${Math.round(f.width)}, list ${Math.round(l.x)}+${Math.round(l.width)}, words at ${Math.round(n)}`;
        await t.check(`${w} px: the list of "${label}" is in the window`, l.x >= 8 && l.x + l.width <= w - 8 && l.y + l.height <= ctx.viewport.height, say);
        await t.check(`${w} px: the list of "${label}" hangs on its field`, Math.abs(l.y - (f.y + f.height - 1)) < 1, `field ends at ${f.y + f.height}, list begins at ${l.y}`);
        // Its sides run with the field's, or well clear of them.
        const off = [l.x - f.x, l.x + l.width - f.x - f.width].map(Math.abs);
        await t.check(`${w} px: no side of the list of "${label}" almost meets the field's`, off.every((o) => o < 1.5 || o >= 10), say);
        if (off[0] < 1.5) await t.check(`${w} px: the words of "${label}" stand under the field's`, Math.abs(n - f.x - 10) < 1.5, say);
        await page.keyboard.press("Escape");
        await page.getByRole("listbox").waitFor({ state: "hidden" });
      }
    }
  });

  await t.step("combo lists and Tab", async () => {
    await page.goto(t.base + "/devices");
    await page.getByRole("button", { name: "Add device" }).first().click();
    await sheet.waitFor();
    await sleep(300);
    const list = page.getByRole("listbox");
    for (const key of ["Tab", "Shift+Tab"]) {
      await sheet.getByLabel("Rack", { exact: true }).click();
      await list.waitFor();
      const inFilter = await page.evaluate(() => !!document.activeElement?.closest(".drop"));
      await page.keyboard.press(key);
      await sleep(200);
      const f = await focusInfo(page, "aside[role=dialog]");
      const open = await list.count();
      await t.check(`${key} from a long combo's filter keeps the keyboard in the sheet and closes the list`, inFilter && f.inside && open === 0, `in filter=${inFilter}, focus ${f.desc} inside=${f.inside}, list open=${open > 0}`);
    }
    await sheet.getByLabel("Type", { exact: true }).click();
    await list.waitFor();
    await page.keyboard.press("Tab");
    await sleep(200);
    const f = await focusInfo(page, "aside[role=dialog]");
    const open = await list.count();
    await t.check("Tab off a short combo closes its list", open === 0 && f.inside, `list open=${open > 0}, focus ${f.desc}`);
    await page.keyboard.press("Escape");
    await sheet.waitFor({ state: "hidden" });
  });

  // What a screen reader is told of a list: the row the arrows are on, by the one thing it listens
  // to, the element that holds the keyboard.
  await t.step("lists by the keyboard alone", async () => {
    const told = () =>
      page.evaluate(() => {
        const row = document.getElementById(document.activeElement?.getAttribute("aria-activedescendant") ?? "");
        return row?.matches("[role=option][data-active]") ? row.textContent : `nothing (${document.activeElement?.tagName} ${document.activeElement?.getAttribute("role") ?? ""})`;
      });
    await page.goto(t.base + "/devices");
    await page.getByRole("button", { name: "Add device" }).first().click();
    await sheet.waitFor();
    await sleep(300);
    const type = sheet.getByLabel("Type", { exact: true });
    await type.focus();
    await page.keyboard.press("ArrowDown");
    const list = page.getByRole("listbox", { name: "Type" });
    await list.waitFor();
    const first = await told();
    await page.keyboard.press("ArrowDown");
    const second = await told();
    await page.keyboard.press("End");
    const last = await told();
    await t.check("the row the arrows are on is told, in a short list", first.startsWith("Server") && second !== first && last !== second && !last.startsWith("nothing"), [first, second, last].join(", "));
    // The one it had, so that the form can be closed without a question.
    await page.keyboard.press("Home");
    await page.keyboard.press("Space");
    await list.waitFor({ state: "hidden" });
    await t.check("Space picks it, and the keyboard is back at the field", (await type.textContent()) === first && (await type.evaluate((e) => e === document.activeElement)), `${await type.textContent()}, ${(await focusInfo(page)).desc}`);
    await sheet.getByLabel("Rack", { exact: true }).click();
    await page.getByRole("listbox", { name: "Rack" }).waitFor();
    await page.keyboard.press("ArrowDown");
    const rack = await told();
    await t.check("and in a long one, from its filter", !rack.startsWith("nothing"), rack);
    await page.keyboard.press("Escape");
    await page.keyboard.press("Escape");
    await sheet.waitFor({ state: "hidden" });

    // The list of devices is asked for as it opens: the arrow comes before it, and Tab leaves it.
    await page.goto(t.base + "/cables");
    await page.getByRole("button", { name: "Add cable" }).first().click();
    await sheet.waitFor();
    await sleep(300);
    const pick = sheet.locator("button[aria-haspopup=listbox]").first();
    await pick.focus();
    await page.keyboard.press("Enter");
    await page.keyboard.press("ArrowDown");
    await page.getByRole("option").first().waitFor();
    const device = await told();
    await page.keyboard.press("Tab");
    await sleep(200);
    const f = await focusInfo(page, "aside[role=dialog]");
    await t.check("the list of devices tells its row, and Tab leaves it for the next field", !device.startsWith("nothing") && f.inside && (await page.getByRole("listbox").count()) === 0, `${device}; then ${f.desc}`);
    await page.keyboard.press("Escape");
    await sheet.waitFor({ state: "hidden" });

    // A search names what Enter would open.
    await page.keyboard.press("/");
    await page.keyboard.type("db-0");
    // What was looked at before stands there until the answer is in, and may be db-01 as well.
    const lit = () => page.evaluate(() => document.getElementById(document.activeElement?.getAttribute("aria-activedescendant") ?? "")?.textContent ?? "");
    await t.check("the search tells its row too", await waitFor(async () => (await lit()).includes("db-01")), await lit());
    await page.keyboard.press("Escape");
  });

  // The filters of a phone are labelled fields; each label names its combo.
  await t.step("phone filter labels", async () => {
    const { page: p } = await t.open("admin", "/devices", { ctx: { viewport: { width: 360, height: 740 } } });
    await p.getByRole("heading", { name: "Devices" }).waitFor();
    await p.getByRole("button", { name: "Filters" }).click();
    const s = p.locator("aside[role=dialog]");
    await s.waitFor();
    const found = [];
    for (const name of ["Status", "Type", "Room", "Power", "Other filters"]) found.push(`${name}: ${await s.getByLabel(name, { exact: true }).count()}`);
    await t.check("each of the phone's five filter labels names its combo", found.every((x) => x.endsWith(": 1")), found.join(", "));
  });

  // The device search is a layer too: Tab stays in it.
  await t.step("search palette Tab", async () => {
    await page.goto(t.base + "/devices");
    await page.getByRole("heading", { name: "Devices" }).waitFor();
    await page.keyboard.press("/");
    const input = page.getByRole("textbox", { name: "Search or jump to" });
    await input.waitFor();
    let out = 0;
    for (let i = 0; i < 3; i++) {
      await page.keyboard.press(i === 1 ? "Shift+Tab" : "Tab");
      if (!(await input.evaluate((el) => el === document.activeElement))) out++;
    }
    await t.check("Tab stays in the device search", out === 0, `${out} of 3 presses left it; focus ${(await focusInfo(page)).desc}`);
    await page.keyboard.press("Escape");
  });

  // What a button of the plan opens hangs at the end of the page: the arrows in it are its own, and
  // not those that move a picked rack or go to the next one.
  await t.step("panels of the plan", async () => {
    const racks = (await api.get(`/racks?room_id=${rooms[0].id}`)).items;
    const [first, second] = [racks.find((r) => r.name === "RK00"), racks.find((r) => r.name === "RK01")];
    await page.goto(`${t.base}/plan/${rooms[0].id}`);
    const it = page.locator(`[data-key="rack:${second.id}"]`);
    await it.click();
    const side = page.locator("aside").first();
    await waitFor(async () => (await side.innerText()).startsWith("RK01"));
    const open = async (name) => {
      await page.locator("button[aria-haspopup=dialog]").filter({ hasText: name }).first().focus();
      await page.keyboard.press("Enter");
      await page.locator(".drop[role=dialog]").waitFor();
    };
    await open("Export");
    await page.keyboard.press("ArrowLeft");
    await sleep(300);
    await t.check("ArrowLeft in the open Export panel does not pick another rack", (await side.innerText()).startsWith("RK01"), (await side.innerText()).slice(0, 40));
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: "Edit plan" }).click();
    await sleep(500);
    await it.click();
    await open("Show");
    const at = await it.boundingBox();
    for (let i = 0; i < 3; i++) await page.keyboard.press("ArrowRight");
    await sleep(300);
    const now = await it.boundingBox();
    await t.check("the arrows in the open Show panel leave the picked rack where it is", Math.abs(now.x - at.x) < 1, `${at.x} to ${now.x}`);
    await page.keyboard.press("Escape");
    await t.check("and neither rack has moved", JSON.stringify((await api.get(`/racks?room_id=${rooms[0].id}`)).items.filter((r) => [first.id, second.id].includes(r.id)).map((r) => r.x_mm)) === JSON.stringify([first.x_mm, second.x_mm]));
  });
}
