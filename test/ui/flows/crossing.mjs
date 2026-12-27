// Going from page to page: the one that is left stands until the next one is whole, which comes in over it. Resting on a
// word of the menu asks for what its page begins with, and the page then asks for nothing more. While the one gives way to
// the other, presses, keys and the wheel go to what is there.
import { device, place, sleep, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { rack } = await place(api);
  for (let i = 1; i <= 60; i++) await api.post("/devices", device(`go-${String(i).padStart(2, "0")}`, i <= 8 ? { rack_id: rack.id, position_u: i * 3, host_ip: `192.0.2.${10 + i}` } : {}));
  const can = async (page) => page.evaluate(() => "startViewTransition" in document);
  const word = (page, name) => page.locator("header nav").getByRole("link", { name, exact: true });

  // see looks at every frame from the next press on: whether there ever was a page with nothing on it, or blocks where a
  // part will be, and whether it was a crossing.
  const see = (page) =>
    page.evaluate(() => {
      const s = (window.__seen = { bare: 0, blocks: 0, crossed: false, frames: 0, first: null });
      const was = document.querySelector("main h1")?.textContent;
      const f = () => {
        if (window.__seen !== s) return;
        const main = document.querySelector("main");
        s.frames++;
        if (document.documentElement.matches(":active-view-transition")) s.crossed = true;
        if (!main?.innerText.trim()) s.bare++;
        const blocks = [...(main?.querySelectorAll(".skeleton") ?? [])].filter((x) => x.offsetWidth && Number(getComputedStyle(x).opacity) > 0.05).length;
        if (blocks) s.blocks++;
        const h = main?.querySelector("h1")?.textContent;
        // What the page is as it takes the place of the other.
        if (!s.first && h && h !== was) s.first = { h, waits: main.querySelectorAll(".skeleton").length };
        if (s.frames < 90) requestAnimationFrame(f);
      };
      requestAnimationFrame(f);
    });

  await t.step("over the one before it", async () => {
    const { page } = await t.open("admin", "/", { ctx: { viewport: { width: 1440, height: 800 } } });
    await page.locator("main h1").first().waitFor();
    await sleep(2500);
    for (const name of ["Racks", "Devices", "Issues"]) {
      await word(page, name).hover();
      await sleep(400);
      await see(page);
      await word(page, name).click();
      await sleep(900);
      const s = await page.evaluate(() => window.__seen);
      await t.check(`${name}: comes over the page before it, with nothing bare and no blocks between them`, s.bare === 0 && s.blocks === 0 && s.first?.waits === 0 && (s.crossed || !(await can(page))), JSON.stringify(s));
    }
    // The address's query is of the same page.
    await see(page);
    await page.goto(`${t.base}/devices`);
    await page.locator("main tbody tr a").first().waitFor();
    await see(page);
    await page.locator("main thead button", { hasText: "Name" }).first().click();
    await waitFor(() => page.url().includes("sort="), 3000);
    await sleep(300);
    const s = await page.evaluate(() => window.__seen);
    await t.check("another order of the list is no other page", page.url().includes("sort=") && !s.crossed, page.url());
    await page.context().close();
  });

  await t.step("the list of devices by its address", async () => {
    const { page } = await t.open("admin", "/account");
    const asked = [];
    page.on("request", (r) => asked.push(new URL(r.url()).pathname));
    await page.goto(`${t.base}/devices`);
    await page.locator("main tbody tr a").first().waitFor();
    // The page of one device comes a moment later, with those of all others.
    await waitFor(() => asked.some((u) => /\/assets\/Device-/.test(u)), 5000);
    const [list, one] = [asked.indexOf("/api/v1/devices"), asked.findIndex((u) => /\/assets\/Device-/.test(u))];
    await t.check("asks for its rows before the page of one device", list >= 0 && one > list, JSON.stringify({ list, one }));
    await page.context().close();
  });

  await t.step("without motion", async () => {
    const { page } = await t.open("admin", "/", { ctx: { reducedMotion: "reduce", viewport: { width: 1440, height: 800 } } });
    await page.locator("main h1").first().waitFor();
    await see(page);
    await word(page, "Racks").click();
    await page.getByRole("heading", { name: "Racks", exact: true }).waitFor();
    await t.check("who wants no motion has none", !(await page.evaluate(() => window.__seen.crossed)));
    await page.context().close();
  });

  // Everything the page of a word begins with is asked for while the pointer rests on it.
  await t.step("ahead", async () => {
    const { page } = await t.open("admin", "/account", { ctx: { viewport: { width: 1440, height: 800 } } });
    await page.locator("main h1").first().waitFor();
    // The code of all pages is here by then.
    await sleep(3000);
    let asked = [];
    page.on("request", (r) => r.url().includes("/api/v1/") && r.method() === "GET" && asked.push(r.url().split("/api/v1")[1]));
    // Over a word on the way to another.
    const box = await word(page, "Racks").boundingBox();
    await page.mouse.move(box.x + 4, box.y - 5);
    await page.mouse.move(box.x + 4, box.y + 10);
    await page.mouse.move(box.x + 4, box.y + 200);
    await sleep(400);
    await t.check("a pointer on its way over a word asks for nothing", asked.length === 0, asked.join(" "));

    const bar = await page.locator("header nav a").evaluateAll((all) => all.map((a) => ({ name: a.textContent, path: a.getAttribute("href") })));
    await page.getByRole("button", { name: "Manage" }).click();
    const managed = await page.locator("[role=dialog] [data-to]").evaluateAll((all) => all.map((a) => ({ name: a.textContent, path: a.dataset.to, more: true })));
    await page.keyboard.press("Escape");
    await sleep(300);
    // From the press on every answer takes its time: what was not asked for by then is still on its way as the page comes.
    let late = false;
    await page.route(/\/api\/v1\/(?!events)/, async (r) => (late && (await sleep(500)), r.continue().catch(() => {})));
    const twice = [], waits = [];
    for (const p of [...bar, ...managed]) {
      if (p.more) {
        await page.getByRole("button", { name: "Manage" }).click();
        await sleep(300);
      }
      const at = p.more ? page.locator(`[role=dialog] [data-to="${p.path}"]`) : word(page, p.name);
      asked = [];
      await at.hover();
      await sleep(p.path === "/" ? 700 : 450);
      const ahead = [...asked];
      asked = [];
      late = true;
      await see(page);
      await at.click();
      await sleep(900);
      late = false;
      const s = await page.evaluate(() => window.__seen);
      if (asked.some((a) => ahead.includes(a))) twice.push(`${p.path}: ${asked.filter((a) => ahead.includes(a)).join(" ")}`);
      // Nothing of it waits as it is drawn for the first time.
      if (!s.first || s.first.waits) waits.push(`${p.path}: ${JSON.stringify(s.first)}, then asked ${asked.join(" ")}`);
    }
    await t.check("no question is asked twice for being asked ahead", twice.length === 0, twice.join("\n"));
    await t.check(`each of the ${bar.length + managed.length} pages of the menu is whole as it comes`, bar.length + managed.length > 20 && waits.length === 0, waits.join("\n"));
    // What is there is not asked for again.
    asked = [];
    await word(page, "Racks").hover();
    await sleep(400);
    await t.check("what is there is not asked for again", asked.length === 0, asked.join(" "));
    // The line under the bar is of what the page waits for.
    await page.unroute(/\/api\/v1\/(?!events)/);
    await page.route(/\/api\/v1\/(?!events)/, async (r) => (await sleep(700), r.continue().catch(() => {})));
    await page.reload();
    await page.locator("main h1").first().waitFor();
    await sleep(4000);
    asked = [];
    await word(page, "Power").hover();
    await sleep(300);
    await t.check("the bar has no line for what is asked ahead", asked.length > 0 && (await page.locator("header .fetching").getAttribute("data-on")) === "false", asked.join(" "));
    // A list with a filter asks for that, and not for all of it before.
    await page.evaluate(() => {
      const a = Object.assign(document.createElement("a"), { href: `${location.origin}/issues?level=critical`, textContent: "Critical ones" });
      document.querySelector("main").prepend(a);
    });
    asked = [];
    await page.getByRole("link", { name: "Critical ones" }).hover();
    await page.mouse.down();
    await sleep(400);
    await t.check("a link to a filtered list asks for no other", !asked.some((a) => a.startsWith("/issues")), asked.join(" "));
    await page.context().close();
  });

  // The block of ink stands on the word that was pressed from the press on, and stays there.
  await t.step("answers that take long", async () => {
    const { page } = await t.open("admin", "/", { ctx: { viewport: { width: 1440, height: 800 } } });
    await page.locator("main h1").first().waitFor();
    await sleep(2500);
    await page.route(/\/api\/v1\/(?!events)/, async (r) => (await sleep(1500), r.continue().catch(() => {})));
    const off = async (name) => {
      const [w, b] = [await word(page, name).boundingBox(), await page.locator("header nav > span[aria-hidden]").first().boundingBox()];
      return Math.round(Math.abs(w.x - b.x) + Math.abs(w.width - b.width));
    };
    await word(page, "Cables").click();
    await sleep(600);
    const early = await off("Cables");
    await page.getByRole("heading", { name: "Cables", exact: true }).waitFor();
    await sleep(2500);
    const late = await off("Cables");
    await t.check("the menu's block goes to the word that was pressed", early <= 1 && late <= 1, `${early} px off after 0.6 s, and ${late} at the end`);
    await page.context().close();
  });

  // Somebody who knows the way does not wait for the picture to end.
  await t.step("in the middle of it", async () => {
    const { page } = await t.open("admin", "/", { ctx: { viewport: { width: 1440, height: 800 } } });
    await page.locator("main h1").first().waitFor();
    await sleep(2500);
    // As long as a page takes to come over the other, that there is a middle to press in on a slow machine.
    await page.addStyleTag({ content: "::view-transition-old(root), ::view-transition-new(root) { animation-duration: 4s !important }" });
    const middle = async (go) => {
      await go();
      const on = await waitFor(() => page.evaluate(() => document.getAnimations().some((a) => a.effect?.pseudoElement?.startsWith("::view-transition") && a.currentTime > 0)), 3000);
      return on || !(await can(page));
    };
    const press = async (locator) => {
      const b = await locator.boundingBox();
      await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2, { delay: 40 });
    };
    await t.check("there is a middle", await middle(() => press(word(page, "Racks"))));
    await press(word(page, "Issues"));
    await t.check("a press on the menu goes there", await waitFor(() => page.url().endsWith("/issues"), 3000), page.url());

    await sleep(500);
    await middle(() => press(word(page, "Racks")));
    const row = page.locator("main tbody tr a", { hasText: rack.name }).first();
    await press(row);
    await t.check("a press on what came goes to it", await waitFor(() => page.url().includes(`/racks/${rack.id}`), 3000), page.url());

    await sleep(500);
    await middle(() => press(word(page, "Devices")));
    await press(page.locator("main input").first());
    await page.keyboard.type("go-07");
    await t.check("a field takes the press and what is typed", await waitFor(() => page.locator("main input").first().inputValue().then((v) => v === "go-07"), 3000), await page.locator("main input").first().inputValue());

    await sleep(500);
    await middle(() => press(word(page, "Dashboard")));
    await page.keyboard.press("/");
    await page.keyboard.type("go-0");
    await t.check("keys go to the page", await waitFor(() => page.getByPlaceholder("Name, address, serial, label, circuit, page").inputValue().then((v) => v === "go-0").catch(() => false), 3000));
    await page.keyboard.press("Escape");

    await sleep(500);
    await page.setViewportSize({ width: 1440, height: 420 });
    await middle(() => press(word(page, "Devices")));
    await page.mouse.move(700, 130);
    await page.mouse.wheel(0, 300);
    await t.check("the wheel moves the page", await waitFor(() => page.evaluate(() => window.scrollY > 30), 3000), String(await page.evaluate(() => window.scrollY)));
    await page.context().close();
  });

  // Where the window was: a page begins at its top, and going back goes to the place, far down a list too.
  await t.step("where it was", async () => {
    await user(api, "vic", "viewer");
    await api.post("/fields", { key: "cost_center", name: "Cost Center", kind: "text", unit: "", description: "", targets: ["device"], choices: [] });
    const { page } = await t.open("vic", "/devices", { ctx: { viewport: { width: 1280, height: 420 } } });
    await page.locator("main tbody tr a").first().waitFor();
    await sleep(600);
    const at = () => page.evaluate(() => Math.round(window.scrollY));
    await page.evaluate(() => window.scrollTo(0, 820));
    await sleep(200);
    const was = await at();
    await page.locator("main tbody tr a", { hasText: /^go-2/ }).nth(4).click();
    await page.locator("main h1", { hasText: /^go-2/ }).waitFor();
    await t.check("another page begins at its top", was === 820 && (await at()) === 0, `${was}, then ${await at()}`);
    await sleep(500);
    await see(page);
    await page.goBack();
    await page.getByRole("heading", { name: "Devices", exact: true }).waitFor();
    await t.check("and back is where the page was", await waitFor(async () => (await at()) === was, 2000), `${was}, and ${await at()}`);
    await sleep(400);
    const s = await page.evaluate(() => window.__seen);
    await t.check("the tab has the page's name", /^Devices - /.test(await page.title()), await page.title());
    await t.check("and it is said", (await page.locator("#page-said").textContent()) === "Devices", await page.locator("#page-said").textContent());
    // Read again on the way, the places are there still.
    await page.locator("main tbody tr a", { hasText: /^go-2/ }).nth(4).click();
    await page.locator("main h1", { hasText: /^go-2/ }).waitFor();
    await sleep(500);
    await page.reload();
    await page.locator("main h1", { hasText: /^go-2/ }).waitFor();
    await sleep(800);
    await page.goBack();
    await page.getByRole("heading", { name: "Devices", exact: true }).waitFor();
    await t.check("also after the page was read again", await waitFor(async () => (await at()) === was, 4000), `${was}, and ${await at()}`);
    // With other columns it stays where it is.
    await page.getByRole("button", { name: "Columns and filters" }).click();
    await page.evaluate(() => window.scrollTo(0, 30));
    await sleep(200);
    const stood = await at();
    await page.getByRole("checkbox", { name: "Column Cost Center" }).check();
    await waitFor(() => page.url().includes("cols="), 3000);
    await sleep(300);
    await t.check("with another column the list stays where it is", page.url().includes("cols=") && stood === 30 && (await at()) === stood, `${page.url()} ${stood}, and ${await at()}`);
    // An address typed anew begins at the top.
    await page.goto(`${t.base}/devices`);
    await page.locator("main tbody tr a").first().waitFor();
    await sleep(800);
    await t.check("an address that is typed begins at the top", (await at()) === 0, String(await at()));
    // Two presses on a word are one page to go back through.
    const deep = await page.evaluate(() => history.length);
    const b = await word(page, "Racks").boundingBox();
    await page.mouse.dblclick(b.x + 5, b.y + 5, { delay: 20 });
    await page.getByRole("heading", { name: "Racks", exact: true }).waitFor();
    await sleep(500);
    await page.goBack();
    await t.check("a double click is one page", await waitFor(() => page.url().includes("/devices"), 2000), `${page.url()}, ${deep}`);
    await t.check("coming over the other as well", s.bare === 0 && s.blocks === 0 && (s.crossed || !(await can(page))), JSON.stringify(s));
    await page.context().close();
  });
}
