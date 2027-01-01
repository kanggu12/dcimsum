// A window of any width: the menu gives its words up one at a time, no page is wider than its window while it is made
// narrower, rows of figures come out even, a pane that goes to another place glides there, and the button that saves a
// sheet stays over the keys of a phone. What a second look found is at the end, one step for each.
import { Api, password, sleep, waitFor } from "./lib.mjs";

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
  // In Safari the scroll bar is no part of the width that the styles ask for: what comes at a width is there later by that.
  const bar = t.kind === "webkit" ? 12 : 0;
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
          return { words: [...nav.querySelectorAll("[data-word]")].filter(seen).length, all: nav.querySelectorAll("[data-word]").length, here: seen(nav.querySelector('[aria-current="page"]')), list: seen(nav.querySelector("[data-list]")), over: document.documentElement.scrollWidth - innerWidth, gap: Math.round(Math.min(...at.slice(1).map((b, i) => b.left - at[i].right))), find: find() };
          // The search is its sign alone, or a field with its word whole.
          function find() {
            const e = document.querySelector("header .field");
            const word = [...e.querySelectorAll("span.truncate")].find((x) => x.getClientRects().length);
            return word ? word.scrollWidth <= word.clientWidth + 1 : e.getBoundingClientRect().width <= 41;
          }
        });
      const down = [];
      for (let w = 1800; w >= 640 + bar; w -= 20) {
        await size(page, w, 800);
        down.push({ w, ...(await look()) });
      }
      const up = [];
      for (let w = down.at(-1).w; w <= 1800; w += 20) {
        await size(page, w, 800);
        up.push({ w, ...(await look()) });
      }
      const wrong = down.filter((x) => x.over > 0 || x.gap < 0 || !x.here || x.list !== x.words < x.all || !x.find);
      await t.check(`${locale}: at every width the bar holds, the open page is in it, the search has its word or is a button, and a list only for what is not`, wrong.length === 0, JSON.stringify(wrong.slice(0, 3)));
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
    const paths = ["/", "/monitor/os", "/monitor/bmc", "/devices", `/devices/${devices.find((d) => d.name === "gpu05").id}`, "/racks", `/racks/${racks[0].id}`, "/power", "/power/energy", "/reliability", "/rca", "/rca/actions", "/rca/analysis", "/issues", "/settings", "/plan", "/cables", "/teams", "/models/firmware", "/rma", `/rma/${(await api.get("/rmas")).items[0].id}`, "/disposals", "/import"];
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
      // Two of them, one in the other, cost the fields and the buttons that are off a line in Safari on a phone.
      const twice = await page.evaluate(() => {
        const sides = (e) => e && getComputedStyle(e).overflowX === "clip" && getComputedStyle(e).overflowY === "visible";
        const cuts = [...document.querySelectorAll("*")].filter(sides);
        return { one: cuts.length > 0, in: cuts.filter((e) => cuts.some((o) => o !== e && o.contains(e))).map((e) => `${e.tagName} ${e.className}`) };
      });
      await t.check(`${path.replace(/\d+$/, "N")}: it is cut at its sides in one place`, twice.one && twice.in.length === 0, twice.in.join(", "));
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
          if (how?.duration === 240) window.__glides++;
          return was.call(this, frames, how);
        };
      });
      // Ten pixels less, three times: at one of them a line of words or of racks may be one more, by the letters of the
      // browser, and what is under it goes down.
      const steps = [];
      for (const w of [1090, 1080, 1070]) {
        const had = await page.evaluate(() => window.__glides);
        await size(page, w);
        steps.push((await page.evaluate(() => window.__glides)) - had);
      }
      const still = steps.filter((n) => n > 0).length;
      await page.evaluate(() => (window.__glides = 0));
      await size(page, 1010);
      const moved = await page.evaluate(() => window.__glides);
      return { still, moved };
    };
    const { page } = await t.open("admin", "/monitor/os", { ctx: { viewport: { width: 1100, height: 900 } } });
    await page.locator("main ol li").first().waitFor();
    await sleep(900);
    const a = await glides(page);
    await t.check("it glides there, and one that only gets narrower does not", a.still <= 1 && a.moved > 0, JSON.stringify(a));
    const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
    await sleep(500);
    const left = await page.evaluate(() => [...document.querySelectorAll("main .panel, main [data-flow] > *")].map((e) => getComputedStyle(e).transform).filter((x) => x !== "none").length);
    await t.check("it ends in its place, and pushes nothing out of the window on its way", left === 0 && over <= 0, `${left} moved, ${over} px over`);
    await page.close();
    const calm = (await t.open("admin", "/monitor/os", { ctx: { viewport: { width: 1100, height: 900 }, reducedMotion: "reduce" } })).page;
    await calm.locator("main ol li").first().waitFor();
    await sleep(500);
    const b = await glides(calm);
    await t.check("where no motion is wanted it stands there at once", b.moved === 0, JSON.stringify(b));
    await calm.close();
  });

  // What a script draws by the width of the window goes with it in one step too, on a page longer than the window: a window
  // that is put beside another one has no second step.
  await t.step("a window that is made narrow at once", async () => {
    const folds = async (width) => {
      const { page } = await t.open("admin", `/racks/${racks[0].id}`, { ctx: { viewport: { width, height: 900 } } });
      await page.locator("main .panel").first().waitFor();
      await sleep(1500);
      return { page, high: () => page.evaluate(() => document.querySelector("main").offsetHeight) };
    };
    const small = await folds(900);
    const want = await small.high();
    await small.page.close();
    const { page, high } = await folds(1300);
    await size(page, 900, 900);
    await sleep(700);
    await t.check("a rack is drawn as in one that was narrow from the first", Math.abs((await high()) - want) < 60, `${await high()}, ${want}`);
    await page.close();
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

  // The parts of a page that move, stopped at some moments of it: what is seen of one lies over no other.
  await t.step("no pane flies over another", async () => {
    const id = devices.find((d) => d.name === "gpu05").id;
    for (const [path, from, to] of [["/settings", 1440, 1390], ["/settings", 1100, 1050], ["/", 1030, 1010], ["/?view=detail", 1030, 1010], ["/monitor/os", 1030, 1010], ["/monitor/bmc", 1030, 1010], [`/devices/${id}`, 1255, 1215], ["/import", 1290, 1270], [`/racks/${racks[0].id}`, 1030, 1010]]) {
      // By the width of the window, but for one that goes by that of its panes. In Safari a rack's drawings are under each
      // other a moment before their free units are folded, and out of sight at that moment.
      const by = bar;
      if (by && path.startsWith("/racks/")) continue;
      const { page } = await t.open("admin", path, { ctx: { viewport: { width: from + by, height: 1200 } } });
      await page.locator("main .panel").first().waitFor();
      await sleep(1500);
      // Held at its first moment as soon as it begins.
      await page.evaluate(() => {
        window.__held = [];
        const was = Element.prototype.animate;
        Element.prototype.animate = function (frames, how) {
          const a = was.call(this, frames, how);
          if (how?.duration === 240) (a.pause(), window.__held.push(a));
          return a;
        };
      });
      await page.evaluate(() => (window.__tops = new Map([...document.querySelectorAll("main .panel")].map((e) => [e, e.getBoundingClientRect().top]))));
      await size(page, to + by, 1200);
      await sleep(400);
      // One that glides sets out from where it was seen.
      const jumped = await page.evaluate(() => {
        for (const a of window.__held) a.currentTime = 0;
        return [...document.querySelectorAll("main .panel")].filter((e) => getComputedStyle(e).transform !== "none" && getComputedStyle(e).opacity === "1").map((e) => [e.querySelector("h2")?.textContent, Math.round(e.getBoundingClientRect().top - (window.__tops.get(e) ?? NaN))]).filter(([, d]) => Math.abs(d) > 30);
      });
      const seen = jumped.map(([name, d]) => `${name} begins ${d} px off`);
      for (const at of [0, 60, 120, 200])
        seen.push(
          ...(await page.evaluate((at) => {
            for (const a of window.__held) a.currentTime = at;
            const panes = [...document.querySelectorAll("main .panel")].filter((e) => !e.parentElement.closest(".panel")).map((e) => {
              const b = e.getBoundingClientRect();
              const cut = /inset\(\S+ \S+ (-?[\d.]+)px/.exec(getComputedStyle(e).clipPath);
              return { name: (e.querySelector("h2")?.textContent ?? "").slice(0, 14), l: b.left, r: b.right, t: b.top, b: b.bottom - Math.max(0, cut ? Number(cut[1]) : 0) };
            });
            return panes.flatMap((p, i) => panes.slice(i + 1).filter((q) => Math.min(p.r, q.r) - Math.max(p.l, q.l) > 14 && Math.min(p.b, q.b) - Math.max(p.t, q.t) > 14).map((q) => `${at} ms: ${p.name} and ${q.name}`));
          }, at)),
        );
      const n = await page.evaluate(() => window.__held.length);
      await t.check(`${path.replace(/\d+$/, "N")} from ${from} to ${to}: something moves, and no pane lies over another`, n > 0 && seen.length === 0, `${n} move; ${seen.slice(0, 4).join("; ")}`);
      await page.close();
    }
  });

  await t.step("an open menu and another width", async () => {
    // Wide enough for all of the words beside a scroll bar as well, which takes 12 px in WebKit.
    const { page } = await t.open("admin", "/", { ctx: { viewport: { width: 1400, height: 800 } } });
    await page.locator("main h1").first().waitFor();
    await sleep(500);
    const open = () => page.locator("[role=dialog]").count();
    const inBar = () => page.evaluate(() => !!document.activeElement?.closest("header") && document.activeElement.getClientRects().length > 0 && getComputedStyle(document.activeElement).visibility === "visible");
    await page.locator("header nav [data-manage]").click();
    await size(page, 1400, 640);
    await t.check("it stays while the window gets lower, as by the keys of a phone", (await open()) === 1);
    await size(page, 800, 640);
    await sleep(60);
    await t.check("narrower, it is closed at once and the keyboard is in the bar", (await open()) === 0 && (await inBar()), `${await open()} open`);
    await page.locator("header nav [data-list]").click();
    await size(page, 1400, 800);
    await sleep(60);
    await t.check("the list closes where all of its pages are words again, and the keyboard is in the bar", (await open()) === 0 && (await inBar()), `${await open()} open`);
    await t.check("all of them are words there", (await page.locator("header nav [data-list][data-out]").count()) === 1);
    // A word that has the keyboard and goes into the list hands it on, and has it back.
    await page.locator("header nav [data-word]").last().focus();
    await size(page, 800, 800);
    const at = (what) => waitFor(() => page.evaluate((w) => !!document.activeElement?.matches(w), what), 3000);
    const on = await at("[data-list]");
    await size(page, 1400, 800);
    await t.check("the keyboard goes into the list with a word, and comes out with it", on && (await at("[data-word]")), `${on ? "went" : "did not go"} into it`);
    await page.close();
    const phone = (await t.open("admin", "/audit", { ctx: { viewport: { width: 390, height: 700 }, hasTouch: true } })).page;
    await phone.locator("main h1").first().waitFor();
    await phone.getByRole("button", { name: "Menu", exact: true }).click();
    await sleep(400);
    const row = await phone.locator('[role=dialog] [aria-current="page"]').boundingBox();
    await t.check("a phone's menu opens with the page that is open in sight", !!row && row.y > 48 && row.y + row.height < 700, JSON.stringify(row));
    await phone.close();
    const lying = (await t.open("admin", "/", { ctx: { viewport: { width: 844, height: 390 }, hasTouch: true } })).page;
    await lying.locator("main h1").first().waitFor();
    await lying.locator("header nav [data-manage]").click();
    await sleep(400);
    await t.check("a menu longer than the window fades out where it goes on", await lying.locator("[role=dialog] .more").evaluate((e) => e.hasAttribute("data-more") && getComputedStyle(e).maskImage !== "none"));
    await lying.close();
  });

  await t.step("rows and columns of a wide window", async () => {
    const { page } = await t.open("admin", "/issues", { ctx: { viewport: { width: 1440, height: 900 } } });
    await page.locator("main tbody tr").first().waitFor();
    const rows = async () => new Set(await page.locator("main input.field, main .mb-3 button.field").evaluateAll((all) => all.filter((e) => e.getClientRects().length).map((e) => Math.round(e.getBoundingClientRect().top / 8)))).size;
    const [at1440] = [await rows()];
    await size(page, 2560);
    await t.check("the filters of the issues are one row in a wide window", at1440 === 1 && (await rows()) === 1, `${at1440} rows at 1440, ${await rows()} at 2560`);
    await page.goto(`${t.base}/alerts`);
    await size(page, 1920);
    await page.locator("main tbody tr").first().waitFor();
    const most = await page.locator("main tbody tr").first().locator("td").evaluateAll((all) => all.map((e) => parseFloat(getComputedStyle(e).maxWidth)).filter((n) => n > 0));
    await t.check("what a channel tells has the room of a wide window", most.includes(520), most.join(", "));
    // The words of a row are not lost from one another.
    await size(page, 3840, 1300);
    for (const [path, column, limit] of [["/devices", 2, 470], ["/work", 0, 600], ["/cables", 0, 640]]) {
      await page.goto(t.base + path);
      await page.locator("main tbody tr").first().waitFor();
      await sleep(500);
      const wide = await page.locator("main thead th").nth(column).evaluate((e) => Math.round(e.getBoundingClientRect().width));
      const over = await page.evaluate(() => document.querySelector("main table").scrollWidth - document.querySelector("main table").parentElement.clientWidth);
      await t.check(`${path}: at 3840 no column takes all that is left`, wide <= limit && over <= 0, `${wide} px, ${over} over`);
    }
    // The two tiles beside each other, with no hole in either.
    for (const w of [1440, 2300, 2560]) {
      await size(page, w, 1300);
      await page.goto(`${t.base}/?view=detail`);
      await page.locator("main section.panel h2").first().waitFor();
      await sleep(900);
      const got = await page.evaluate(() => {
        const panes = ["Devices", "Racks"].map((n) => [...document.querySelectorAll("main section.panel")].find((x) => x.querySelector("h2")?.textContent === n));
        const holes = panes.flatMap((p) => [...(p?.children ?? [])].map((part) => Math.round(part.getBoundingClientRect().bottom - Math.max(...[...part.querySelectorAll("a, li, svg")].map((e) => e.getBoundingClientRect().bottom)))));
        const [a, b] = panes.map((p) => p.getBoundingClientRect());
        return { level: Math.abs(a.top - b.top) < 2 && Math.abs(a.bottom - b.bottom) < 2, holes };
      });
      await t.check(`the breakdown at ${w}: its two tiles end on one line, and none has a hole`, got.level && got.holes.every((h) => h <= 60), JSON.stringify(got));
    }
    await page.close();
  });

  await t.step("a page changes once", async () => {
    const { page } = await t.open("admin", "/monitor/os", { ctx: { viewport: { width: 1060, height: 900 } } });
    await page.locator("main ol li").first().waitFor();
    await sleep(600);
    const looks = [];
    for (let w = 1060; w >= 980; w -= 4) {
      await size(page, w);
      looks.push(await page.evaluate(() => [...document.querySelectorAll("main [data-flow]")].map((f) => getComputedStyle(f).gridTemplateColumns.split(" ").length).join()));
    }
    const turns = looks.slice(1).filter((x, i) => x !== looks[i]).length;
    await t.check("its figures and its panes go into other lines at one width", turns === 1, [...new Set(looks)].join(" | "));
    await page.close();
  });

  await t.step("what is written stays readable", async () => {
    const { page } = await t.open("admin", "/audit", { ctx: { viewport: { width: 1100, height: 900 } } });
    const cut = [];
    for (const path of ["/audit", "/racks", "/cables", "/devices", "/issues", "/work", "/models", "/models/firmware", "/spares", "/rma", "/disposals"]) {
      await size(page, 1100);
      await page.goto(t.base + path);
      await page.locator("main input.field").first().waitFor();
      await sleep(400);
      for (let w = 1100; w >= 640; w -= 20) {
        await size(page, w);
        const short = await page.locator("main input.field").first().evaluate((e) => {
          const [s, c] = [getComputedStyle(e), document.createElement("canvas").getContext("2d")];
          c.font = `${s.fontWeight} ${s.fontSize} ${s.fontFamily}`;
          return Math.round(c.measureText(e.placeholder).width - (e.getBoundingClientRect().width - parseFloat(s.paddingLeft) - parseFloat(s.paddingRight) - 2));
        });
        if (short > 0) cut.push(`${path} at ${w}: ${short}`);
      }
    }
    await t.check("what a list searches is said whole at every width of a tablet", cut.length === 0, cut.slice(0, 6).join(", "));
    // The words beside the dial of the processors are one line each.
    await size(page, 2560);
    await page.goto(`${t.base}/devices/${devices.find((d) => d.name === "gpu05").id}`);
    await page.locator("main section.panel ul[data-flow] li").first().waitFor();
    const folded = [];
    for (let w = 2560; w >= 1260; w -= 50) {
      await size(page, w);
      await sleep(80);
      const lines = await page.locator("main section.panel ul[data-flow] li").first().locator("p").evaluateAll((all) => all.map((p) => Math.round(p.getBoundingClientRect().height / 20)));
      if (Math.max(...lines) > 2) folded.push(`${w}: ${lines.join()}`);
    }
    await t.check("the words beside the dial of a device do not pile up", folded.length === 0, folded.join(" | "));
    // Its buttons come after what is said of it, or beside its name, and a long name is read.
    const long = await api.post("/devices", { name: "dgx-h100-rack12-node07-training", kind: "server" }).catch(() => null);
    for (const [id, w] of [[devices.find((d) => d.name === "gpu05").id, 820], [long?.id, 768]]) {
      if (!id) continue;
      await size(page, w);
      await page.goto(`${t.base}/devices/${id}`);
      await page.locator("main h1").first().waitFor();
      await sleep(500);
      const got = await page.evaluate(() => {
        const row = document.querySelector("main h1").parentElement;
        const [h1, actions] = [row.querySelector("h1").getBoundingClientRect(), [...row.children].find((e) => e.querySelector("button.btn") && e.tagName !== "H1").getBoundingClientRect()];
        const facts = [...row.children].at(-1).getBoundingClientRect();
        const name = row.querySelector("h1 .truncate");
        return { between: actions.top >= h1.bottom - 4 && actions.bottom <= facts.top + 8, cut: name.scrollWidth - name.clientWidth };
      });
      await t.check(`a device at ${w}: its buttons are not between its name and its place, and the name is whole`, !got.between && got.cut <= 1, JSON.stringify(got));
    }
    // The table of the power chain has its last button in the pane.
    await page.goto(`${t.base}/power`);
    await page.locator("main tbody tr").first().waitFor();
    const past = [];
    for (let w = 700; w >= 640; w -= 10) {
      await size(page, w);
      const o = await page.locator("main table").first().evaluate((e) => Math.round(e.getBoundingClientRect().right - e.parentElement.getBoundingClientRect().right));
      if (o > 0) past.push(`${w}: ${o}`);
    }
    await t.check("the power chain has its last button in the pane at every width of a small tablet", past.length === 0, past.join(", "));
    await page.close();
  });

  await t.step("a plan on a phone that lies on its side", async () => {
    const { page } = await t.open("admin", `/plan/${racks[0].room_id}`, { ctx: { viewport: { width: 844, height: 390 }, hasTouch: true } });
    const paper = page.locator("main [data-paper]").first();
    await paper.waitFor();
    await sleep(900);
    const [b, tools, legend] = [await paper.boundingBox(), await page.locator("main .glass").first().boundingBox(), await page.locator("main [data-legend]").boundingBox()];
    const over = (a) => Math.min(a.x + a.width, b.x + b.width) - Math.max(a.x, b.x) > 0 && Math.min(a.y + a.height, b.y + b.height) - Math.max(a.y, b.y) > 0;
    await t.check("the room has the height of the window, beside the tools and the legend", b.height >= 200 && !over(tools) && !over(legend) && b.x + b.width <= 844, JSON.stringify({ b, tools, legend }));
    await page.close();
  });

  await t.step("tiles that come late", async () => {
    const { page } = await t.open("admin", "/account", { ctx: { viewport: { width: 1440, height: 900 } } });
    await page.locator("main h1").first().waitFor();
    await page.route("**/api/v1/example", async (route) => (await sleep(700), route.continue()));
    await page.goto(`${t.base}/import`);
    const tiles = page.locator("main section section.panel");
    await tiles.first().waitFor();
    await sleep(150);
    const first = await tiles.count();
    await sleep(1500);
    await t.check("the tiles of the import come together, the example's with them", first === (await tiles.count()) && first >= 6, `${first}, then ${await tiles.count()}`);
    await page.close();
  });
}
