// A window of any width: the menu gives its words up one at a time, no page is wider than its window while it is made
// narrower, rows of figures come out even, a pane that goes to another place glides there, and the button that saves a
// sheet stays over the keys of a phone.
import { Api, password, sleep } from "./lib.mjs";

export const fresh = true;

export default async function flow(t) {
  const code = t.server.setupCode();
  const r = await fetch(`${t.base}/api/v1/setup/admin`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code, username: "admin", password, locale: "en" }),
  });
  if (r.status !== 200) throw new Error(`setup/admin ${r.status}`);
  const api = new Api(t.base, r.headers.getSetCookie()[0].split(";")[0], (await r.json()).csrf);
  await api.put("/setup/install", { name: "Research computing at North campus", timezone: "UTC" });
  await api.post("/setup/finish", { start: "example" });
  const devices = (await api.get("/devices?limit=500")).items;
  const racks = (await api.get("/racks")).items;
  // Two frames after the window has its new width: what is drawn by it is drawn.
  const size = async (page, width, height = 900) => {
    await page.setViewportSize({ width, height });
    await page.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok))));
  };

  await t.step("the menu", async () => {
    for (const [name, locale] of [["flex-en", "en"], ["flex-ko", "ko"]]) {
      await api.post("/users", { username: name, display_name: "Administrator", password, role: "admin", locale });
      const { page } = await t.open(name, "/work", { ctx: { viewport: { width: 1800, height: 800 } } });
      await page.locator("main h1").first().waitFor();
      await page.evaluate(() => document.fonts.ready);
      const look = () =>
        page.evaluate(() => {
          const seen = (e) => !!e?.getClientRects().length && getComputedStyle(e).visibility === "visible";
          const nav = document.querySelector("header nav");
          const at = [...document.querySelector("header").lastElementChild.children].map((e) => e.getBoundingClientRect()).filter((b) => b.width > 0);
          return { words: [...nav.querySelectorAll("[data-word]")].filter(seen).length, all: nav.querySelectorAll("[data-word]").length, here: seen(nav.querySelector('[aria-current="page"]')), list: seen(nav.querySelector("[data-list]")), over: document.documentElement.scrollWidth - innerWidth, gap: Math.round(Math.min(...at.slice(1).map((b, i) => b.left - at[i].right))) };
        });
      const down = [];
      for (let w = 1800; w >= 640; w -= 20) {
        await size(page, w, 800);
        down.push({ w, ...(await look()) });
      }
      const up = [];
      for (let w = 640; w <= 1800; w += 20) {
        await size(page, w, 800);
        up.push({ w, ...(await look()) });
      }
      const wrong = down.filter((x) => x.over > 0 || x.gap < 0 || !x.here || x.list !== x.words < x.all);
      await t.check(`${locale}: at every width the bar holds, the open page is in it, and a list only for what is not`, wrong.length === 0, JSON.stringify(wrong.slice(0, 3)));
      const steps = down.slice(1).map((x, i) => down[i].words - x.words);
      await t.check(`${locale}: its words go one at a time`, Math.min(...steps) >= 0 && Math.max(...steps) === 1 + (steps.find((s) => s > 0) > 1 ? 1 : 0) && down.at(-1).words >= 2 && down.at(-1).words < down[0].words, JSON.stringify(down.map((x) => x.words)));
      await t.check(`${locale}: and come back at the widths they went at`, up.every((x) => down.find((y) => y.w === x.w).words === x.words), JSON.stringify(up.map((x) => x.words)));
      // What is in the list is one press further, and then in the bar.
      await size(page, 700, 800);
      await page.locator("header nav [data-list]").click();
      const card = page.locator("[role=dialog] button");
      const names = await card.allInnerTexts();
      await t.check(`${locale}: the list has the pages that are not in the bar`, names.length === down[0].all - (await look()).words, names.join(", "));
      const last = names.at(-1);
      await card.last().click();
      await t.check(`${locale}: the page chosen in the list is a word of the bar`, await page.locator('header nav [aria-current="page"]').filter({ hasText: last }).waitFor({ timeout: 5000 }).then(() => true, () => false), page.url());
      await size(page, 600, 800);
      await t.check(`${locale}: on a phone all of it is one button`, await page.getByRole("button", { name: locale === "ko" ? "메뉴" : "Menu", exact: true }).isVisible());
      await page.close();
    }
  });

  // From wide to narrow in one page, as a window is dragged: opened narrow each of them fits, and a drawing that had been
  // wide held its page as wide as it was.
  await t.step("no page is wider than its window", async () => {
    const paths = ["/", "/monitor/os", "/monitor/bmc", "/devices", `/devices/${devices.find((d) => d.name === "gpu05").id}`, "/racks", `/racks/${racks[0].id}`, "/power", "/issues", "/settings", "/plan", "/cables", "/teams", "/import"];
    const { page } = await t.open("admin", "/", { ctx: { viewport: { width: 1600, height: 900 } } });
    for (const path of paths) {
      await size(page, 2560);
      await page.goto(t.base + path);
      await page.locator("main h1").first().waitFor();
      await sleep(700);
      const wide = await page.evaluate(() => document.querySelector("main .page-in").getBoundingClientRect().width / innerWidth);
      const over = [];
      for (const w of [2200, 1900, 1500, 1279, 1100, 1023, 900, 767, 639, 500, 390, 340, 700, 1200]) {
        await size(page, w);
        await sleep(330);
        const o = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
        if (o > 0) over.push(`${w}: ${o}`);
      }
      await t.check(`${path.replace(/\d+$/, "N")}: at no width is it wider than the window`, over.length === 0, over.join(", "));
      await t.check(`${path.replace(/\d+$/, "N")}: a wide window is used`, wide > 0.95, wide.toFixed(2));
    }
    await page.close();
  });

  await t.step("rows of figures", async () => {
    const { page } = await t.open("admin", "/", { ctx: { viewport: { width: 1600, height: 900 } } });
    for (const path of ["/", "/monitor/os", "/monitor/bmc", `/devices/${devices.find((d) => d.name === "gpu05").id}`]) {
      await page.goto(t.base + path);
      await page.locator("main section.panel ul[data-flow] li").first().waitFor();
      const odd = [];
      for (let w = 2400; w >= 340; w -= 103) {
        await size(page, w);
        await sleep(280);
        // The last cell of each line ends where the row does, and the cells of a line are of one height.
        const bad = await page.evaluate(() =>
          [...document.querySelectorAll("main section.panel ul[data-flow]")].flatMap((ul) => {
            const box = ul.getBoundingClientRect();
            const lines = new Map();
            for (const li of ul.children) {
              const b = li.getBoundingClientRect();
              const top = [...lines.keys()].find((y) => Math.abs(y - b.top) < 2) ?? b.top;
              lines.set(top, [...(lines.get(top) ?? []), b]);
            }
            return [...lines.values()].filter((l) => Math.abs(Math.max(...l.map((b) => b.right)) - box.right) > 2 || Math.max(...l.map((b) => b.height)) - Math.min(...l.map((b) => b.height)) > 1).map((l) => `${l.length} in a line of ${Math.round(box.width)}`);
          }),
        );
        if (bad.length) odd.push(`${w}: ${bad.join("; ")}`);
      }
      await t.check(`${path.replace(/\d+$/, "N")}: every line of its figures is full, and even`, odd.length === 0, odd.join(" | "));
    }
    await page.close();
  });

  await t.step("a pane that goes to another place", async () => {
    // glides is what moves right after the window went over the width at which the panes of the page go under each other.
    const glides = async (page) => {
      await size(page, 1100);
      await sleep(600);
      await page.evaluate(() => {
        window.__glides = 0;
        const was = Element.prototype.animate;
        Element.prototype.animate = function (frames, how) {
          if (frames.transform && how?.duration === 240) window.__glides++;
          return was.call(this, frames, how);
        };
      });
      await size(page, 1090);
      const still = await page.evaluate(() => window.__glides);
      await size(page, 1010);
      const moved = await page.evaluate(() => window.__glides);
      return { still, moved };
    };
    const { page } = await t.open("admin", "/monitor/os", { ctx: { viewport: { width: 1100, height: 900 } } });
    await page.locator("main ol li").first().waitFor();
    await sleep(900);
    const a = await glides(page);
    await t.check("it glides there, and one that only gets narrower does not", a.still === 0 && a.moved > 0, JSON.stringify(a));
    const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
    await sleep(500);
    const left = await page.evaluate(() => [...document.querySelectorAll("main [data-flow] > *")].map((e) => getComputedStyle(e).transform).filter((x) => x !== "none").length);
    await t.check("it ends in its place, and pushes nothing out of the window on its way", left === 0 && over <= 0, `${left} moved, ${over} px over`);
    await page.close();
    const calm = (await t.open("admin", "/monitor/os", { ctx: { viewport: { width: 1100, height: 900 }, reducedMotion: "reduce" } })).page;
    await calm.locator("main ol li").first().waitFor();
    await sleep(500);
    const b = await glides(calm);
    await t.check("where no motion is wanted it stands there at once", b.moved === 0, JSON.stringify(b));
    await calm.close();
  });

  await t.step("the keys of a phone", async () => {
    const { page } = await t.open("admin", "/settings/install", { ctx: { viewport: { width: 390, height: 780 }, hasTouch: true } });
    const save = page.getByRole("dialog").locator("footer button").last();
    await save.waitFor();
    await sleep(500);
    const foot = async () => ((b) => Math.round(b.y + b.height))(await save.boundingBox());
    const plain = await foot();
    // As iOS has them: over the foot of a window that stays as high as it was.
    await page.evaluate(() => document.documentElement.style.setProperty("--keys", "336px"));
    const over = await foot();
    await page.evaluate(() => document.documentElement.style.removeProperty("--keys"));
    // As Android has them, asked by the page: in a window that is lower by them.
    await size(page, 390, 444);
    const lower = await foot();
    await t.check("the button that saves a sheet stands over them", plain <= 780 && over <= 780 - 336 && lower <= 444, JSON.stringify({ plain, over, lower }));
    await page.close();
  });
}
