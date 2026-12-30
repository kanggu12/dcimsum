// What every page shares stands on the same lines and as far apart: the bar over the page, the tiles of
// the settings, a sheet with its fields and buttons, and the two panes of the account. The places are read
// from the page; test/ui/measure.mjs looks at every picture for the rest.
import { Api, password, sleep, still } from "./lib.mjs";

export const fresh = true;

export default async function (t) {
  const r = await fetch(t.base + "/api/v1/setup/admin", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code: t.server.setupCode(), username: "admin", display_name: "Avery Admin", password, locale: "en" }),
  });
  if (!r.ok) throw new Error(`setup admin: ${r.status}`);
  const api = new Api(t.base, r.headers.getSetCookie()[0].split(";")[0], (await r.json()).csrf);
  await api.put("/setup/install", { name: "North campus", timezone: "UTC" });
  await api.post("/setup/finish", { start: "example" });
  const phone = { ctx: { viewport: { width: 360, height: 780 } } };
  const spread = (v) => (v.length ? Math.max(...v) - Math.min(...v) : Infinity);

  await t.step("the bar", async () => {
    const { page } = await t.open("admin", "/account");
    await page.locator("main h1").waitFor();
    await page.evaluate(() => document.fonts.ready);
    const got = await page.evaluate(() => {
      const c = document.createElement("canvas").getContext("2d");
      const feet = [];
      const walk = document.createTreeWalker(document.querySelector("header"), NodeFilter.SHOW_TEXT);
      for (let n = walk.nextNode(); n; n = walk.nextNode()) {
        if (!n.data.trim()) continue;
        const range = document.createRange();
        range.selectNodeContents(n);
        const b = range.getBoundingClientRect();
        if (!b.width) continue;
        const s = getComputedStyle(n.parentElement);
        c.font = `${s.fontWeight} ${s.fontSize} ${s.fontFamily}`;
        const m = c.measureText("H");
        // Drawn on whole pixels, half a one goes down.
        feet.push(Math.round(b.top + (b.height + m.fontBoundingBoxAscent - m.fontBoundingBoxDescent) / 2));
      }
      const main = document.querySelector("main");
      const pad = parseFloat(getComputedStyle(main).paddingLeft);
      const box = main.getBoundingClientRect();
      // The mark is drawn 2.5 px into its box, the arrow 3.5 px into the 14 of its own.
      return { feet, mark: document.querySelector("header svg.logo").getBoundingClientRect().left + 2.5 - box.left - pad, arrow: box.right - pad - ([...document.querySelectorAll("header svg.lucide")].at(-1).getBoundingClientRect().right - 3.5) };
    });
    await t.check("bar: its words stand on one line", got.feet.length > 10 && spread(got.feet) === 0, got.feet.join(" "));
    await t.check("bar: it begins and ends on the edges of the page under it", Math.abs(got.mark) <= 1 && Math.abs(got.arrow) <= 1, JSON.stringify(got));
  });

  await t.step("the settings", async () => {
    const { page } = await t.open("admin", "/settings");
    const tiles = (p) =>
      p.evaluate(() =>
        [...document.querySelectorAll('main a[href^="/settings/"]')].map((a) => {
          const b = a.getBoundingClientRect();
          return { name: a.querySelector("h2").textContent, left: Math.round(b.left), foot: Math.round(b.bottom), empty: Math.round(b.bottom - a.querySelector("dl").lastElementChild.lastElementChild.getBoundingClientRect().bottom) };
        }),
      );
    await page.locator('main a[href="/settings/backup"]').waitFor();
    const all = await tiles(page);
    const feet = [...new Set(all.map((x) => x.left))].map((left) => Math.max(...all.filter((x) => x.left === left).map((x) => x.foot)));
    await t.check("settings: the columns of tiles end on one line", feet.length === 3 && spread(feet) <= 1, JSON.stringify(feet));
    await t.check("settings: no tile is mostly empty", all.every((x) => x.empty <= 80), JSON.stringify(all.map((x) => [x.name, x.empty])));
    const small = (await t.open("admin", "/settings", phone)).page;
    await small.locator('main a[href="/settings/backup"]').waitFor();
    const cut = await small.locator("main dt").evaluateAll((d) => d.filter((x) => x.scrollWidth > x.clientWidth + 1).map((x) => x.textContent));
    await t.check("settings: on a phone no name is cut", cut.length === 0, cut.join(", "));
  });

  await t.step("a sheet", async () => {
    for (const [width, ctx] of [[1280, undefined], [360, phone]]) {
      const { page } = await t.open("admin", "/clusters", ctx);
      await page.getByRole("button", { name: /^Edit/ }).first().click();
      const sheet = page.getByRole("dialog");
      await sheet.getByLabel("Name").waitFor();
      await sleep(600);
      await still(sheet);
      const got = await sheet.evaluate((s) => {
        const b = s.getBoundingClientRect();
        const bar = document.querySelector("header").getBoundingClientRect().bottom;
        const field = s.querySelector(".field").getBoundingClientRect();
        const foot = s.querySelector("[data-foot]");
        const edit = [...foot.querySelectorAll(".btn")].map((x) => x.getBoundingClientRect()).slice(-2);
        const grid = s.querySelector("section > div");
        const parts = [...grid.children].map((x) => x.getBoundingClientRect());
        return {
          around: [b.top - bar, document.documentElement.clientWidth - b.right, innerHeight - b.bottom].map(Math.round),
          sign: Math.round(foot.querySelector(".btn-quiet svg").getBoundingClientRect().left - field.left),
          buttons: Math.round(edit[1].left - edit[0].right),
          fields: parts.slice(1).map((p, i) => Math.round(p.top - parts[i].bottom)),
        };
      });
      await t.check(`sheet at ${width}: it stands 12 px from what is round it`, got.around[0] === 12 && (width < 640 || (got.around[1] === 12 && got.around[2] === 12)), got.around.join(", "));
      await t.check(`sheet at ${width}: its first button begins where its fields do`, Math.abs(got.sign) <= 1, `${got.sign} px`);
      await t.check(`sheet at ${width}: its fields are 16 px apart and its buttons 12`, got.fields.length >= 2 && got.fields.every((g) => g === 16) && got.buttons === 12, JSON.stringify(got));
    }
  });

  await t.step("the account", async () => {
    const { page } = await t.open("admin", "/account");
    await page.getByRole("button", { name: "Change password" }).waitFor();
    // The panes come up one after the other.
    await sleep(800);
    const got = await page.evaluate(() => [...document.querySelectorAll("main section.panel")].map((s) => {
      const b = s.getBoundingClientRect();
      const all = [...s.querySelectorAll("button, input")].map((e) => e.getBoundingClientRect());
      return Object.fromEntries(Object.entries({ top: b.top, foot: b.bottom, left: b.left, right: b.right, over: Math.min(...all.map((e) => e.top)) - b.top, empty: b.bottom - Math.max(...all.map((e) => e.bottom)) }).map(([k, v]) => [k, Math.round(v)]));
    }));
    const [one, two, second] = got;
    await t.check("account: its two panes end on one line, each with 20 px under what stands last", one.foot === two.foot && [one, two].every((p) => Math.abs(p.empty - 21) <= 1), JSON.stringify(got));
    // The second step is a line under both, as wide as they are.
    await t.check("account: the second step stands under both, from edge to edge", got.length === 3 && second.top - one.foot === 16 && second.left === one.left && second.right === two.right && Math.abs(second.over - second.empty) <= 1, JSON.stringify(got));
  });
}
