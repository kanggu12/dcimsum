// Lists at their edges: at no width of a window is one a few pixels wider than its pane, the words of a head that stands
// are read without the blur behind it, the list of a field is as wide as the field and its rows go to its edge under their
// scroll bar, the keyboard stays with what turns the pages, and a pane that a device may not have has no blocks.
import { Api, password, sleep, waitFor } from "./lib.mjs";

export const fresh = true;

export default async function flow(t) {
  const r = await fetch(`${t.base}/api/v1/setup/admin`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code: t.server.setupCode(), username: "admin", password, locale: "en" }),
  });
  if (r.status !== 200) throw new Error(`setup/admin ${r.status}`);
  const api = new Api(t.base, r.headers.getSetCookie()[0].split(";")[0], (await r.json()).csrf);
  await api.put("/setup/install", { name: "North", timezone: "UTC" });
  await api.post("/setup/finish", { start: "example" });
  const devices = (await api.get("/devices?limit=500")).items;
  const id = (name) => devices.find((d) => d.name === name).id;

  // Each eighth pixel: a column comes at one width, and what it asks for was a scroll bar's room more than there was.
  await t.step("every width", async () => {
    for (const locale of ["en", "ko"]) {
      await api.post("/users", { username: `lists-${locale}`, display_name: "", password, role: "admin", locale });
      const { page } = await t.open(`lists-${locale}`, "/", { ctx: { viewport: { width: 1320, height: 800 } } });
      for (const [path, least] of [["/issues", 768], ["/devices", 640], ["/power", 768], ["/labels", 768], [`/devices/${id("gpu05")}/hardware`, 1024], [`/devices/${id("cn010")}/hardware`, 1024]]) {
        await page.setViewportSize({ width: 1320, height: 800 });
        await page.goto(t.base + path);
        await page.locator("main tbody tr").first().waitFor();
        await waitFor(() => page.evaluate(() => !document.querySelector("main .skeleton")), 8000);
        await sleep(300);
        const lang = await page.evaluate(() => document.documentElement.lang);
        const past = [];
        for (let w = 1320; w >= least; w -= 8) {
          await page.setViewportSize({ width: w, height: 800 });
          const o = await page.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(() => ok(Math.max(0, ...[...document.querySelectorAll("main .list-rows, main .overflow-x-auto")].map((e) => e.scrollWidth - e.clientWidth)))))));
          // A pixel is what rounding a width in the middle of one leaves.
          if (o > 1) past.push(`${w}: ${o}`);
        }
        await t.check(`${path.replace(/\d+/, "N")} in ${locale}: no list of it is pushed sideways from ${least} px on`, lang === locale && past.length === 0, `${lang} ${past.join(", ")}`);
      }
      await page.context().close();
    }
  });

  await t.step("a head without a blur", async () => {
    for (const colorScheme of ["light", "dark"]) {
      const { page } = await t.open("admin", "/devices", { ctx: { colorScheme, viewport: { width: 1280, height: 620 } } });
      await page.locator("main tbody tr a").first().waitFor();
      await page.evaluate(() => window.scrollTo(0, 700));
      await sleep(300);
      const through = await page.evaluate(() => [".list-glass", ".list-foot"].map((q) => {
        const c = getComputedStyle(document.querySelector(`main ${q}`), "::before").backgroundColor;
        const cx = Object.assign(document.createElement("canvas"), { width: 1, height: 1 }).getContext("2d");
        cx.fillStyle = c;
        cx.fillRect(0, 0, 1, 1);
        return Math.round((cx.getImageData(0, 0, 1, 1).data[3] / 255) * 100);
      }));
      await t.check(`${colorScheme}: nine tenths of what passes under the head and the foot of a list are kept back`, through.every((a) => a >= 88), through.join(", "));
      await page.context().close();
    }
  });

  // One shape with its field, or wider by enough to be seen as wider; and every word of it is whole.
  await t.step("the lists of the fields", async () => {
    for (const locale of ["en", "ko"]) {
      const { page } = await t.open(`lists-${locale}`, "/devices");
      for (const width of [1536, 1280, 800, 390]) {
        await page.setViewportSize({ width, height: 800 });
        for (const path of ["/devices", "/issues"]) {
          await page.goto(t.base + path);
          await page.locator("main tbody tr").first().waitFor();
          // On a phone the devices have theirs behind a button.
          if (width < 640 && path === "/devices") await page.getByRole("button", { name: locale === "ko" ? "필터" : "Filters", exact: true }).click();
          await sleep(300);
          const wrong = [];
          const fields = page.locator(width < 640 && path === "/devices" ? "[role=dialog] button.field[aria-haspopup=listbox]" : "main button.field[aria-haspopup=listbox]").filter({ visible: true });
          const n = await fields.count();
          for (let k = 0; k < n; k++) {
            await fields.nth(k).click();
            await page.locator(".drop [role=option]").first().waitFor();
            await sleep(120);
            wrong.push(...(await page.evaluate(() => {
              const [f, d] = [document.querySelector("button.field[aria-expanded=true]"), document.querySelector(".drop")].map((e) => e.getBoundingClientRect());
              const bad = [];
              const more = d.width - f.width;
              if (Math.abs(more) > 0.6 && more < 11.4) bad.push(`${Math.round(more)} px wider than its field`);
              for (const e of document.querySelectorAll(".drop .drop-name")) {
                if (e.scrollWidth > e.clientWidth + 1) bad.push(`"${e.textContent}" is cut`);
              }
              return bad.slice(0, 3).map((b) => `${document.querySelector("button.field[aria-expanded=true]").textContent}: ${b}`);
            })));
            await page.keyboard.press("Escape");
            await sleep(180);
          }
          await t.check(`${path} at ${width} in ${locale}: the lists of its ${n} fields are as wide as they are or clearly wider, with whole words`, n > 2 && !wrong.length, wrong.join("; "));
        }
      }
      await page.context().close();
    }
  });

  // What is lit in a long list goes to its edge, under its scroll bar; and that shows where the list is and never moves it by
  // itself. A list that goes softly is asked, as the wheel of a browser without a window goes at once.
  await t.step("the scroll bar of a list", async () => {
    const { page } = await t.open("admin", "/devices", { ctx: { viewport: { width: 1280, height: 420 } } });
    await page.locator("main tbody tr").first().waitFor();
    const said = (pane, row) => page.evaluate(([pane, row]) => {
      const p = document.querySelector(pane);
      const list = p.querySelector("[role=listbox]") ?? p.querySelector(".drop-rows");
      const [box, r] = [p.getBoundingClientRect(), p.querySelector(row).getBoundingClientRect()];
      return { short: Math.round(box.right - parseFloat(getComputedStyle(p).borderRightWidth) - r.right), long: list.scrollHeight - list.clientHeight, bar: !!p.querySelector(".railed[data-scrolls] > .rail > div")?.offsetHeight };
    }, [pane, row]);
    const goes = async (pane) => page.evaluate(async (pane) => {
      const list = document.querySelector(`${pane} .railed`).firstElementChild;
      const thumb = document.querySelector(`${pane} .rail > div`);
      const most = Math.min(300, list.scrollHeight - list.clientHeight);
      list.scrollTop = 0;
      list.scrollBy({ top: most, behavior: "smooth" });
      const from = performance.now();
      while (performance.now() - from < 2500 && Math.abs(list.scrollTop - most) > 1) await new Promise((ok) => setTimeout(ok, 30));
      // The bar is told of the last of it a frame later.
      await new Promise((ok) => setTimeout(ok, 120));
      const [l, b] = [list.getBoundingClientRect(), thumb.getBoundingClientRect()];
      return { most, went: Math.round(list.scrollTop), at: Math.round(((b.top - l.top) / (l.height - b.height)) * 100), of: Math.round((list.scrollTop / (list.scrollHeight - list.clientHeight)) * 100) };
    }, pane);
    await page.locator("main button.field", { hasText: "Any type" }).click();
    await page.locator(".drop [role=option]").first().waitFor();
    await sleep(350);
    const field = await said(".drop", "[data-active]");
    await t.check("the row that is lit goes to the edge of its list, which has a bar", field.long > 40 && field.short === 0 && field.bar, JSON.stringify(field));
    const soft = await goes(".drop");
    await t.check("the list goes as far as it is told, softly, and its bar with it", Math.abs(soft.went - soft.most) <= 1 && Math.abs(soft.at - soft.of) <= 2, JSON.stringify(soft));
    const thumb = await page.locator(".drop .rail > div").boundingBox();
    await page.evaluate(() => (document.querySelector(".drop .railed").firstElementChild.scrollTop = 0));
    await sleep(120);
    const top = (await page.locator(".drop .rail > div").boundingBox()).y;
    await page.mouse.move(thumb.x + 6, top + 8);
    await page.mouse.down();
    await page.mouse.move(thumb.x + 6, top + 400, { steps: 6 });
    await sleep(120);
    await page.mouse.up();
    const dragged = await page.evaluate(() => {
      const list = document.querySelector(".drop .railed").firstElementChild;
      return { end: list.scrollHeight - list.clientHeight - list.scrollTop, open: !!document.querySelector(".drop"), here: !document.activeElement || document.activeElement !== document.body };
    });
    await t.check("dragged down it is at the end, still open, with the keyboard", Math.abs(dragged.end) <= 1 && dragged.open && dragged.here, JSON.stringify(dragged));
    const page0 = await page.evaluate(() => window.scrollY);
    await page.evaluate(() => (document.querySelector(".drop .railed").firstElementChild.scrollTop = 0));
    await page.mouse.move(thumb.x + 6, top + 60);
    await page.mouse.wheel(0, 60);
    await sleep(300);
    const wheeled = await page.evaluate(() => [Math.round(document.querySelector(".drop .railed")?.firstElementChild.scrollTop ?? -1), window.scrollY]);
    await t.check("the wheel over the bar turns the list, and not the page behind it", wheeled[0] > 20 && wheeled[1] === page0, JSON.stringify([wheeled, page0]));
    await page.keyboard.press("Escape");
    await page.keyboard.press("Escape");
    await page.keyboard.press("Control+k");
    await page.keyboard.type("cn0");
    await waitFor(() => page.locator("[data-found=device]").count().then((n) => n > 5), 5000);
    await sleep(400);
    const found = await said(".glass-sheet:has([role=listbox])", "[role=option][aria-selected=true]");
    const search = await goes(".glass-sheet");
    await t.check("and so is what the search found", found.long > 40 && found.short === 0 && found.bar && Math.abs(search.went - search.most) <= 1, JSON.stringify([found, search]));
    for (let i = 0; i < 9; i++) await page.keyboard.press("ArrowDown");
    await sleep(300);
    const seen = await page.evaluate(() => {
      const [row, list] = [document.querySelector("[role=option][aria-selected=true]"), document.querySelector(".glass-sheet [role=listbox]")].map((e) => e.getBoundingClientRect());
      return Math.round(Math.min(row.top - list.top, list.bottom - row.bottom));
    });
    await t.check("the row that the keyboard is on is in sight", seen >= 0, String(seen));
    await page.context().close();
  });

  // The racks of a large hall: all of them are asked for at once, and drawn a page at a time.
  await t.step("a hall of many racks", async () => {
    const { page } = await t.open("admin", "/", { ctx: { viewport: { width: 1280, height: 800 } } });
    await page.route(/\/api\/v1\/racks(\?.*)?$/, async (r) => {
      const res = await r.fetch();
      const all = await res.json();
      const items = Array.from({ length: 260 }, (_, i) => ({ ...all.items[i % all.items.length], id: 1000 + i, name: `H${String(i + 1).padStart(3, "0")}` }));
      await r.fulfill({ response: res, json: { ...all, items, total: items.length } });
    });
    await page.goto(`${t.base}/racks`);
    const rows = page.locator("main tbody tr");
    await rows.nth(20).waitFor();
    const nav = page.getByRole("navigation", { name: "Pages" });
    await t.check("they are drawn a page at a time", (await rows.count()) === 50 && (await nav.locator(".pager-page").allInnerTexts()).join(" ") === "1 2 3 4 5 6", `${await rows.count()}, ${await nav.innerText()}`);
    await nav.getByRole("button", { name: "Page 6", exact: true }).click();
    await waitFor(async () => (await rows.count()) === 10, 3000);
    await t.check("the last page has the rest", (await rows.count()) === 10 && (await rows.first().innerText()).includes("H251"), await rows.first().innerText());
    await page.getByRole("checkbox", { name: "Select all racks shown" }).check();
    const some = await page.getByText("10 racks selected").isVisible();
    await page.getByRole("button", { name: "Select all 260" }).click();
    await t.check("the box at the head is of those that are drawn, and a word of all of them", some && (await page.getByText("260 racks selected").isVisible()) && !(await page.getByRole("button", { name: "Select all 260" }).count()), String(some));
    await page.getByRole("button", { name: "Clear", exact: true }).click().catch(() => {});
    await page.getByRole("columnheader", { name: "Rack" }).getByRole("button").click();
    await waitFor(async () => (await rows.first().innerText()).includes("H260"), 3000);
    await t.check("another order begins at the first page, over all of them", !page.url().includes("offset=") && (await rows.first().innerText()).includes("H260"), `${page.url()} ${await rows.first().innerText()}`);
    await page.context().close();
  });

  // Pressed, a rack of the plan has its panel, and the plan goes aside under a pointer that stands still: another rack comes to
  // lie there, which nobody asked about.
  await t.step("the racks of a plan that goes aside", async () => {
    const { page } = await t.open("admin", `/plan/${(await api.get("/racks")).items.find((r) => r.name === "A04").room_id}`, { ctx: { viewport: { width: 1536, height: 730 } } });
    const cards = [];
    for (const name of ["A02", "A03", "A04", "A05", "A06"]) {
      const rack = (await api.get("/racks")).items.find((r) => r.name === name);
      await page.locator(`svg [data-key="rack:${rack.id}"]`).first().waitFor();
      await sleep(600);
      await page.locator(`svg [data-key="rack:${rack.id}"]`).first().click();
      await page.locator("aside").waitFor();
      let n = 0;
      for (let i = 0; i < 14; i++) {
        await sleep(100);
        n = Math.max(n, await page.locator("[data-hover-card]").count());
      }
      cards.push(`${name} ${n}`);
      await page.keyboard.press("Escape");
      await page.mouse.move(4, 400);
    }
    await t.check("no card comes for one that came under the pointer by itself", cards.every((c) => c.endsWith(" 0")), cards.join(", "));
    await page.context().close();
  });

  await t.step("turning pages with the keyboard", async () => {
    const { page } = await t.open("admin", "/devices", { ctx: { viewport: { width: 1280, height: 800 } } });
    await page.locator("main tbody tr a").first().waitFor();
    const here = () => page.evaluate(() => document.activeElement?.getAttribute("aria-label") ?? document.activeElement?.tagName);
    const [next, prev] = ["Next page", "Previous page"].map((name) => page.getByRole("button", { name, exact: true }));
    await next.focus();
    const ends = [];
    for (let i = 0; i < 6 && (await next.isEnabled()); i++) {
      await page.keyboard.press("Enter");
      await sleep(500);
      ends.push(await here());
    }
    await t.check("at the last page the keyboard is on the one that goes back", !(await next.isEnabled()) && ends.length > 1 && ends.at(-1) === "Previous page" && ends.slice(0, -1).every((e) => e === "Next page"), ends.join(", "));
    for (let i = 0; i < 6 && (await prev.isEnabled()); i++) {
      await page.keyboard.press("Enter");
      await sleep(500);
    }
    await t.check("and at the first on the one that goes on", !(await prev.isEnabled()) && (await here()) === "Next page", await here());
    await page.context().close();
  });

  // The pages of a long list by their numbers: as many cables as the example has, said to be 812.
  await t.step("the pages of a long list", async () => {
    for (const width of [1280, 390]) {
      const { page } = await t.open("admin", "/", { ctx: { viewport: { width, height: 800 }, ...(width < 640 ? { hasTouch: true, isMobile: true } : {}) } });
      await page.route(/\/api\/v1\/cables\?/, async (r) => {
        const res = await r.fetch({ url: r.request().url().replace(/offset=\d+/, "offset=0") });
        await r.fulfill({ response: res, json: { ...(await res.json()), total: 812 } });
      });
      await page.goto(`${t.base}/cables?offset=300`);
      const nav = page.getByRole("navigation", { name: "Pages" });
      await nav.waitFor();
      await sleep(400);
      const said = () => nav.locator("button").evaluateAll((all) => all.map((b) => b.textContent.trim()).filter(Boolean).join(" "));
      const now = () => nav.locator("[aria-current=page]").innerText();
      // What the line over them has lit, as parts of the list.
      const lit = () => page.evaluate(() => {
        const l = document.querySelector(".pager-line");
        const s = getComputedStyle(l, "::before");
        return [parseFloat(s.left) / l.clientWidth, (parseFloat(s.left) + parseFloat(s.width)) / l.clientWidth];
      });
      const whole = () => nav.evaluate((e) => {
        const [n, f] = [e.getBoundingClientRect(), e.closest(".list-foot").getBoundingClientRect()];
        const range = e.parentElement.querySelector(".pager-range").getBoundingClientRect();
        return n.right <= f.right - 8 && range.right <= n.left - 4 && document.documentElement.scrollWidth <= innerWidth;
      });
      await t.check(`at ${width}: the first, the last and those around the open one`, (await said()) === (width < 640 ? "1 … 7 … 17" : "1 … 6 7 8 … 17") && (await now()) === "7" && (await whole()), `${await said()}, on ${await now()}`);
      const [from, to] = await lit();
      await t.check(`at ${width}: the line over them says how far down the list that is`, from > 0.3 && to < 0.5 && to > from, `${from.toFixed(2)} to ${to.toFixed(2)}`);
      // A gap is a field to type one into.
      await nav.getByRole("button", { name: "Go to a page" }).first().click();
      await page.keyboard.type("12x");
      const typed = await nav.getByRole("textbox").inputValue();
      await page.keyboard.press("Enter");
      await waitFor(() => page.url().includes("offset=550"), 3000);
      await sleep(600);
      await t.check(`at ${width}: a page is typed into a gap, and has the keyboard then`, typed === "12" && (await now()) === "12" && page.url().includes("offset=550") && (await page.evaluate(() => document.activeElement.getAttribute("aria-current"))) === "page", `${typed}, ${page.url()}`);
      await nav.getByRole("button", { name: "Go to a page" }).first().click();
      await page.keyboard.type("400");
      await page.keyboard.press("Enter");
      await waitFor(() => page.url().includes("offset=800"), 3000);
      await sleep(600);
      // The line glides there: it is looked at once it has come.
      await waitFor(async () => Math.abs((await lit())[1] - 1) < 0.01, 5000);
      const end = await lit();
      await t.check(`at ${width}: past the last it is the last, and the line ends there`, (await now()) === "17" && Math.abs(end[1] - 1) < 0.01 && (await whole()), `${await now()}, ${end[1].toFixed(3)}`);
      await nav.getByRole("button", { name: "Page 1", exact: true }).click();
      await waitFor(async () => (await now()) === "1", 3000);
      await t.check(`at ${width}: a number leads to its page`, (await now()) === "1" && !(await nav.getByRole("button", { name: "Previous page" }).isEnabled()), page.url());
      await page.context().close();
    }
  });

  await t.step("where a device can go, on a tablet", async () => {
    const { page } = await t.open("admin", "/racks/find", { ctx: { viewport: { width: 1024, height: 800 } } });
    await page.locator("main [data-found]").nth(3).waitFor();
    await sleep(500);
    const tops = await page.locator("main [data-found]").evaluateAll((all) => all.slice(0, 2).map((e) => Math.round(e.getBoundingClientRect().top)));
    await t.check("the racks stand two beside each other", tops[0] === tops[1], tops.join(", "));
    await page.context().close();
  });

  await t.step("a pane that a device may not have", async () => {
    const cords = async (d) => (await api.get(`/devices/${d.id}/feeds`)).cords?.length ?? 0;
    const bare = await (async () => {
      for (const d of devices.filter((d) => ["switch", "server"].includes(d.kind))) if (!(await cords(d))) return d;
    })();
    const { page } = await t.open("admin", `/devices/${bare.id}`, { ctx: { viewport: { width: 1280, height: 800 } } });
    await page.locator("main h1").first().waitFor();
    await page.route(/\/feeds$/, async (r) => (await sleep(1500), r.continue().catch(() => {})));
    await page.evaluate(() => {
      window.__feeds = 0;
      const see = () => (document.getElementById("feeds") && window.__feeds++, requestAnimationFrame(see));
      see();
    });
    await page.locator('main a[href$="/hardware"]').first().click();
    await page.locator("main section h2").first().waitFor();
    await sleep(2200);
    await t.check(`${bare.name} has no power cord, and shows no pane of them while that is not known`, (await page.evaluate(() => window.__feeds)) === 0, String(await page.evaluate(() => window.__feeds)));
    await page.context().close();
  });

  // Every list goes by its address: what is typed is in it, the menu's own link takes it away again, and what is no place or
  // no kind of a list is its beginning and no filter, not an error.
  await t.step("a list and its address", async () => {
    const { page } = await t.open("admin", "/");
    for (const path of ["/devices", "/racks", "/racks/reserved", "/cables", "/issues", "/work", "/spares", "/models", "/models/firmware", "/rma", "/disposals", "/photos", "/labels", "/audit", "/clusters", "/ip", "/users"]) {
      await page.goto(`${t.base}${path}?q=zzz`);
      // The first field of the page that is typed in, but for the size of a label.
      const field = page.getByRole("main").locator('input:not([type=checkbox], [type=number], [type=file]):visible').first();
      await field.waitFor();
      const filled = await waitFor(async () => (await field.inputValue()) === "zzz");
      await field.fill("yyy");
      const told = await waitFor(() => new URL(page.url()).searchParams.get("q") === "yyy", 3000);
      await page.evaluate((to) => (history.pushState({}, "", to), dispatchEvent(new PopStateEvent("popstate"))), path);
      // With no photo at all there is no field to look through them.
      const emptied = await waitFor(async () => (await field.count()) === 0 || (await field.inputValue()) === "", 3000);
      await sleep(400);
      await t.check(`${path}: the field and the address follow each other`, filled && told && emptied && !page.url().includes("q="), `filled ${filled}, told ${told}, emptied ${emptied}, ${page.url()}`);
    }
    for (const path of ["/devices?offset=-5", "/issues?offset=-5", "/cables?offset=1.5", "/work?offset=-1", "/photos?offset=-5", "/drift?offset=-5", "/cables?kind=zzz", "/drift?kind=zzz"]) {
      const refused = [];
      const on = (r) => r.url().includes("/api/v1/") && r.status() === 422 && refused.push(r.url());
      page.on("response", on);
      await page.goto(t.base + path);
      await waitFor(() => page.evaluate(() => !document.querySelector("main .skeleton")), 8000);
      await sleep(300);
      page.off("response", on);
      await t.check(`${path} opens as the list`, refused.length === 0, refused.join(" "));
    }
    await page.context().close();
  });
}
