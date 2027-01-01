// The window is all that scrolls. No page has a box in it that scrolls by itself or shows a scroll bar, whatever the
// window's size, but for a table that is too wide for a small one, and all of them end alike. The head of a list goes
// along under the bar and its foot at the foot of the window; another order, filter or page begins at the head, and back
// is where the window was. What hangs from a field goes with it, and not under the bar.
import { Api, password, press, sleep, waitFor } from "./lib.mjs";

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
  const racks = (await api.get("/racks")).items;
  const first = async (path) => (await api.get(path)).items[0]?.id;
  const gpu = devices.find((d) => d.name === "gpu05").id;
  const five = devices.slice(0, 5).map((d) => d.id).join(",");

  const size = async (page, width, height) => {
    await page.setViewportSize({ width, height });
    await page.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok))));
  };
  // What of a page scrolls, and how it ends: how far what it holds is from the line at its foot, and that from the end of
  // the page. What lies over the page (fixed) may scroll in itself.
  const look = (page) =>
    page.evaluate(() => {
      const over = (e) => {
        for (let p = e; p && p.id !== "main"; p = p.parentElement) if (getComputedStyle(p).position === "fixed") return true;
        return false;
      };
      const all = [...document.querySelectorAll("main *")];
      const inner = all.filter((e) => /auto|scroll/.test(getComputedStyle(e).overflowY) && e.scrollHeight > e.clientHeight + 2 && !over(e)).map((e) => `${e.tagName}.${String(e.className).slice(0, 60)} ${e.clientHeight} of ${e.scrollHeight}`);
      // A bar is seen by the room that it takes, also where what it scrolls is a pixel longer than its box.
      const bars = all.filter((e) => e instanceof HTMLElement && e.clientWidth > 0 && !over(e)).flatMap((e) => {
        const s = getComputedStyle(e);
        if (!/auto|scroll/.test(s.overflowX + s.overflowY)) return [];
        const px = (...of) => of.reduce((n, k) => n + parseFloat(s[k]), 0);
        const down = e.offsetWidth - e.clientWidth - px("borderLeftWidth", "borderRightWidth") > 2;
        const side = e.offsetHeight - e.clientHeight - px("borderTopWidth", "borderBottomWidth") > 2;
        // Pushed sideways in a small window: devices beside each other, code as it is written, and any table on a phone.
        const may = !down && innerWidth < 1280 && (e.matches("pre") || (e.matches(".list-rows[data-wide]") && (innerWidth < 1024 || e.querySelector(".compare"))));
        return (down || side) && !may ? [`${down ? "a bar down" : ""}${side ? "a bar along the foot of" : ""} ${e.tagName}.${String(e.className).slice(0, 50)}, ${e.scrollWidth} in ${e.clientWidth}`] : [];
      });
      const foot = document.querySelector(".shell > footer").getBoundingClientRect();
      const last = Math.max(...[...document.querySelectorAll("main .page-in > *")].filter((e) => !over(e)).map((e) => e.getBoundingClientRect().bottom));
      const doc = document.documentElement;
      return { inner, bars, wide: doc.scrollWidth - innerWidth, high: doc.scrollHeight - innerHeight, gap: Math.round(foot.top - last), end: Math.round(doc.scrollHeight - scrollY - foot.bottom) };
    });
  // Where the head of the first list is, and what is to be seen there.
  const head = (page) =>
    page.evaluate(() => {
      const thead = document.querySelector("main .list-rows thead");
      const r = thead.getBoundingClientRect();
      const box = thead.closest(".list-rows").getBoundingClientRect();
      const at = document.elementFromPoint(box.left + 30, 48 + r.height / 2);
      return { top: Math.round(r.top), seen: thead.contains(at), list: Math.round(box.top), y: Math.round(scrollY) };
    });
  const to = async (page, y) => {
    // The page hears of it with the next frame, which in WebKit without a graphics card is a quarter of a second away.
    await page.evaluate(
      (y) =>
        new Promise((ok) => {
          const was = scrollY;
          window.addEventListener("scroll", ok, { once: true });
          window.scrollTo(0, y);
          if (scrollY === was) ok();
          setTimeout(ok, 3000);
        }),
      y,
    );
    await sleep(250);
  };

  await t.step("every page", async () => {
    const paths = ["/", "/plan", "/racks", "/racks/find", "/racks/reserved", `/racks/${racks[0].id}`, "/power", "/power/energy", "/reliability", "/rca", "/rca/actions", "/rca/analysis", "/devices", `/devices/compare?ids=${five}`, `/devices/${gpu}`, `/devices/${gpu}/trends`, `/devices/${gpu}/hardware`, `/devices/${gpu}/network`, `/devices/${gpu}/history`, `/devices/${gpu}/software`, `/devices/${gpu}/raw`, `/devices/${devices.find((d) => d.name === "leaf-a01").id}/network`, "/photos", "/cables", "/cables/map", "/ip", `/ip/${await first("/prefixes")}`, "/drift", "/drift/checks", "/monitor/os", "/monitor/bmc", "/issues", "/issues?state=all", "/clusters", "/work", "/models", "/models/firmware", "/spares", "/rma", `/rma/${await first("/rmas")}`, "/disposals", `/disposals/${await first("/disposals")}`, "/labels", "/jobs", "/access/credentials", "/access/keys", "/audit", "/alerts", "/alerts/log", "/teams", `/teams/${await first("/teams")}`, "/fields", "/users", "/settings", "/account", "/account/api"];
    const { page } = await t.open("admin", "/", { ctx: { viewport: { width: 1440, height: 900 } } });
    const gaps = new Map();
    for (const path of paths) {
      await size(page, 1440, 900);
      await page.goto(t.base + path);
      await page.locator("main h1").first().waitFor();
      await waitFor(() => page.evaluate(() => !document.querySelector("main .skeleton")), 8000);
      await sleep(300);
      const wrong = [];
      for (const [w, h] of [[1920, 1080], [1440, 900], [1280, 800], [1093, 513], [820, 1180], [390, 844]]) {
        await size(page, w, h);
        await sleep(300);
        const s = await look(page);
        if (s.inner.length) wrong.push(`${w}x${h}: ${s.inner.join("; ")}`);
        if (s.bars.length) wrong.push(`${w}x${h}: ${s.bars.join("; ")}`);
        if (s.wide > 0) wrong.push(`${w}x${h}: ${s.wide} px wider than the window`);
        // A pixel for a page whose height is no whole number of them.
        if (s.end < 0 || s.end > 1) wrong.push(`${w}x${h}: the foot is ${s.end} px over the end`);
        // One that is shorter than the window has the rest of it over its foot.
        if (s.high > 0) gaps.set(s.gap, [...(gaps.get(s.gap) ?? []), `${path} ${w}`]);
        else if (s.gap < 32) wrong.push(`${w}x${h}: ${s.gap} px over the foot`);
      }
      await t.check(`${path.replace(/\d+(,\d+)*/g, "N")}: nothing in it scrolls by itself or shows a bar, and its foot is its end`, wrong.length === 0, wrong.join(" | "));
    }
    await t.check("what a page holds ends as far over its foot on all of them", gaps.size === 1, JSON.stringify([...gaps].map(([g, on]) => [g, on.length, on.slice(0, 3)])));
    await page.close();
  });

  await t.step("a list", async () => {
    const { page } = await t.open("admin", "/devices", { ctx: { viewport: { width: 1280, height: 620 } } });
    await page.locator("main tbody tr a").first().waitFor();
    await sleep(500);
    const pager = () => page.evaluate(() => {
      const f = document.querySelector("main .list-foot");
      const b = f.getBoundingClientRect();
      const at = document.elementFromPoint(b.left + 30, b.bottom - 5);
      return { bottom: Math.round(b.bottom), seen: f.contains(at), stands: f.hasAttribute("data-stuck") };
    });
    const start = await head(page);
    // The browser says that it stands there when it comes to it.
    await page.locator("main .list-foot[data-stuck]").waitFor({ timeout: 10000 }).catch(() => {});
    const foot = await pager();
    await t.check("what turns its pages is at the foot of the window from the first, clear of its edge", foot.bottom === 606 && foot.seen && foot.stands, JSON.stringify(foot));
    await to(page, 900);
    const on = await head(page);
    // Made of the head itself, its glass was as large as the table in WebKit: it lay over the rows and took their presses.
    // It is drawn by the box over the list, which nothing can be pressed on.
    const pressed = await page.evaluate(() => {
      const box = [...document.querySelectorAll("main tbody input[type=checkbox]")].find((e) => e.getBoundingClientRect().top > 300);
      const b = box.getBoundingClientRect();
      const [glass, head] = [getComputedStyle(document.querySelector(".list-glass"), "::before"), document.querySelector(".list-rows thead").getBoundingClientRect()];
      return { row: document.elementFromPoint(b.left + 5, b.top + 5) === box, glass: parseFloat(glass.height), head: head.height };
    });
    await t.check("the glass of the head is as high as that, and a press on a row is one on the row", pressed.row && Math.abs(pressed.glass - pressed.head) < 1, JSON.stringify(pressed));
    await t.check("its head goes along under the bar", start.top > 100 && on.top === 48 && on.seen, JSON.stringify([start, on]));
    await to(page, 100000);
    const end = await pager();
    await t.check("and the foot comes to rest with the list", end.bottom < 560 && !end.stands && (await page.locator(".shell > footer").isVisible()), JSON.stringify(end));

    // The keyboard: what it goes to is not under the head, nor under the foot.
    await to(page, 900);
    const hidden = [];
    for (const key of ["Shift+Tab", "Tab"]) {
      await page.evaluate(() => {
        const links = [...document.querySelectorAll("main .list-rows tbody a")].filter((a) => a.getClientRects().length);
        links.find((a) => a.getBoundingClientRect().top > 300).focus({ preventScroll: true });
      });
      for (let i = 0; i < 40; i++) {
        await page.keyboard.press(key);
        const at = await page.evaluate(() => {
          const e = document.activeElement;
          const b = e.getBoundingClientRect();
          return { ok: e.contains(document.elementFromPoint(b.left + b.width / 2, b.top + b.height / 2)) || !e.closest("main tbody"), y: Math.round(b.top), what: e.textContent.trim().slice(0, 20) || e.getAttribute("aria-label") };
        });
        if (!at.ok) hidden.push(`${key} ${i}: ${at.what} at ${at.y}`);
      }
    }
    await t.check("what the keyboard goes to is in sight", hidden.length === 0, hidden.slice(0, 4).join("; "));

    // Another order, another page: from the head on.
    await to(page, 900);
    await page.locator("main thead button", { hasText: "Name" }).first().click();
    await waitFor(() => page.url().includes("sort="), 3000);
    await sleep(500);
    const sorted = await head(page);
    await t.check("another order begins at the head of the list", sorted.list === 48 && sorted.top === 48, JSON.stringify(sorted));
    await to(page, 800);
    await page.getByRole("button", { name: "Next page" }).click();
    await waitFor(() => page.url().includes("offset="), 3000);
    await sleep(500);
    const second = await head(page);
    await t.check("and so does the next page", second.list === 48, JSON.stringify(second));
    await to(page, 700);
    const row = page.locator("main tbody tr a").filter({ visible: true }).nth(24);
    const name = await row.innerText();
    await row.click();
    await page.locator("main h1", { hasText: name }).waitFor();
    await page.goBack();
    await page.getByRole("heading", { name: "Devices", exact: true }).waitFor();
    await t.check("back from a device is where the window was, on that page of the list", page.url().includes("offset=") && (await waitFor(async () => (await head(page)).y === 700, 4000)), `${page.url()} ${JSON.stringify(await head(page))}`);
    // At the top already, nothing moves.
    await to(page, 60);
    await press(page, page.getByRole("button", { name: "Previous page" }));
    await waitFor(() => !page.url().includes("offset="), 3000);
    await sleep(500);
    await t.check("with its head in sight it stays where it is", (await head(page)).y === 60, JSON.stringify(await head(page)));
    // Read again.
    await to(page, 640);
    await page.reload();
    await page.locator("main tbody tr a").first().waitFor();
    await t.check("read again it is where it was", await waitFor(async () => (await head(page)).y === 640, 4000), JSON.stringify(await head(page)));

    // With devices picked their bar is under the list's foot, and all of the page can be brought over it.
    await page.locator("main tbody input[type=checkbox]").nth(12).check();
    await sleep(400);
    const bar = await page.evaluate(() => Math.round([...document.querySelectorAll("main .fixed")].at(-1).getBoundingClientRect().top));
    const over = await pager();
    await t.check("the bar of what is picked has the list's foot over it", bar < 600 && over.bottom === bar - 14 && over.seen, JSON.stringify([bar, over]));
    await to(page, 100000);
    const last = await page.evaluate(() => Math.round(document.querySelector(".shell > footer").getBoundingClientRect().bottom));
    await t.check("and the page ends above it", last === bar, `${last} and ${bar}`);
    await page.close();
  });

  // The foot comes up with the window's, and no further than under the head of its list and a row: over the head, the words of
  // both were in one line.
  await t.step("a list that begins at the foot of the window", async () => {
    const { page } = await t.open("admin", "/devices", { ctx: { viewport: { width: 390, height: 900 } } });
    for (const [path, w] of [["/devices", 390], ["/cables", 390], ["/issues", 390], ["/devices", 1280], ["/cables", 1280]]) {
      await size(page, w, 900);
      await page.goto(t.base + path);
      await page.locator("main .list-foot").waitFor();
      await waitFor(() => page.evaluate(() => !document.querySelector("main .skeleton")), 8000);
      await sleep(400);
      const from = await page.evaluate(() => Math.round(document.querySelector("main .list-foot").parentElement.getBoundingClientRect().top));
      const over = [];
      let least = Infinity;
      for (let h = from + 40; h < from + 260; h += 20) {
        await size(page, w, h);
        await sleep(150);
        const s = await page.evaluate(() => {
          const foot = document.querySelector("main .list-foot");
          const [f, head] = [foot.getBoundingClientRect(), foot.previousElementSibling.querySelector("thead").getBoundingClientRect()];
          return { between: Math.round(f.top - head.bottom), low: Math.round(innerHeight - f.bottom), seen: head.bottom < innerHeight };
        });
        least = Math.min(least, s.between);
        if (s.seen && s.between < 24) over.push(`${h}: ${s.between} px under the head`);
        // With room for all three it stands where it always does.
        if (h > from + 200 && s.low !== 14) over.push(`${h}: ${s.low} px over the window's foot`);
      }
      await t.check(`${path} ${w} wide: what turns the pages leaves the head and a row free`, over.length === 0, over.join(", ") || `${least} px`);
    }
    await page.close();
  });

  // What a row opens beside its list is in the address, and is no other list.
  await t.step("a row that opens a sheet", async () => {
    const { page } = await t.open("admin", "/account/api", { ctx: { viewport: { width: 1280, height: 700 } } });
    for (const path of ["/account/api", "/cables"]) {
      await page.goto(t.base + path);
      const rows = page.locator("main tbody tr").filter({ visible: true });
      await rows.nth(12).waitFor();
      await sleep(400);
      await to(page, 420);
      const at = path === "/cables" ? page.locator("main tbody tr button").filter({ visible: true }).nth(12) : rows.nth(12).locator("td").nth(1);
      await press(page, at);
      await page.locator("[role=dialog]").first().waitFor();
      await sleep(400);
      const open = await page.evaluate(() => scrollY);
      await page.keyboard.press("Escape");
      await sleep(500);
      const shut = await page.evaluate(() => scrollY);
      await t.check(`${path}: the list stays where it is as a row opens and closes`, open === 420 && shut === 420, `${open}, then ${shut}`);
    }
    await page.close();
  });

  await t.step("wider than its pane", async () => {
    const { page } = await t.open("admin", `/devices/compare?ids=${five}`, { ctx: { viewport: { width: 1093, height: 513 } } });
    await page.locator("main .compare tbody tr").first().waitFor();
    await sleep(500);
    const is = await page.evaluate(() => {
      const box = document.querySelector("main .list-rows");
      return { wide: box.scrollWidth > box.clientWidth + 1, own: box.scrollHeight > box.clientHeight + 2, can: CSS.supports("animation-timeline: scroll()") };
    });
    await to(page, 260);
    const down = await head(page);
    // A browser that cannot move it with the window leaves it at the top of the table.
    await t.check("it is pushed sideways, and its head goes along all the same", is.wide && !is.own && (is.can ? Math.abs(down.top - 48) <= 1 && down.seen : down.top < 48), JSON.stringify([is, down]));
    await page.evaluate(() => document.querySelector("main .list-rows").scrollTo(40, 0));
    await sleep(200);
    const side = await page.evaluate(() => {
      const [name, dev] = [...document.querySelectorAll("main .compare thead th")].map((e) => Math.round(e.getBoundingClientRect().left));
      return { name, dev, row: Math.round(document.querySelector("main .compare tbody td").getBoundingClientRect().left) };
    });
    await t.check("its columns stay under their heads, and what a line is about at the left", side.dev === side.row && side.name === (await page.evaluate(() => Math.round(document.querySelector("main .list-rows").getBoundingClientRect().left))), JSON.stringify(side));
    await page.close();
  });

  await t.step("a long list among others", async () => {
    const { page } = await t.open("admin", `/devices/${(await api.get("/devices?q=gpu01")).items[0].id}/hardware`, { ctx: { viewport: { width: 1280, height: 800 } } });
    const memory = page.locator("#group-memory");
    const all = memory.getByRole("button", { name: /^Show all \d+$/ }).first();
    await all.waitFor();
    const rows = memory.locator("table").first().locator("tbody tr");
    const few = await rows.count();
    const n = Number((await all.innerText()).match(/\d+/)[0]);
    await all.click();
    await sleep(200);
    await t.check("shows its first few, and all of it when asked", few < n && n > 15 && (await rows.count()) === n, `${few} of ${n}, then ${await rows.count()}`);
    const fewer = memory.getByRole("button", { name: "Show fewer" }).first();
    await fewer.scrollIntoViewIfNeeded();
    const was = (await fewer.boundingBox()).y;
    await fewer.click();
    await sleep(200);
    const now = await all.boundingBox();
    const y = await page.evaluate(() => [scrollY, document.documentElement.scrollHeight - innerHeight]);
    await t.check("folded again, its button is where it was pressed", (await rows.count()) === few && now && (Math.abs(now.y - was) <= 1 || y[0] === 0 || Math.abs(y[0] - y[1]) <= 1), `${was}, then ${now?.y}, at ${y}`);

    // Beside its drawings a rack lists what there is room for.
    await size(page, 1280, 700);
    const full = [...racks].sort((a, b) => b.devices - a.devices)[0];
    await page.goto(`${t.base}/racks/${full.id}`);
    const list = page.getByRole("complementary", { name: "Devices in this rack" });
    await list.locator("li").first().waitFor();
    await sleep(500);
    const ends = () => page.evaluate(() => {
      const aside = document.querySelector("main aside");
      const low = Math.max(...[...document.querySelectorAll("main section[aria-label] .cabinet")].map((e) => e.getBoundingClientRect().bottom));
      const seen = [...aside.querySelectorAll("li")].filter((e) => e.getClientRects().length);
      const cut = seen.filter((e) => e.getBoundingClientRect().bottom > e.parentElement.getBoundingClientRect().bottom + 1).length;
      return { aside: Math.round(aside.getBoundingClientRect().bottom), low: Math.round(low), shown: seen.length, all: aside.querySelectorAll("li").length, cut };
    });
    const held = await ends();
    await t.check("a rack's list ends where its drawings do, with whole rows", held.cut === 0 && held.aside <= held.low + 12, JSON.stringify(held));
    if (held.shown < held.all) {
      await list.getByRole("button", { name: /^Show all/ }).click();
      await sleep(300);
      const open = await ends();
      await t.check("and shows all of them when asked", open.shown === open.all && open.cut === 0, JSON.stringify(open));
    }
    await page.close();
  });

  await t.step("labels", async () => {
    const { page } = await t.open("admin", "/labels?tab=device", { ctx: { viewport: { width: 1280, height: 700 } } });
    const row = page.locator("main tbody tr").nth(40);
    await row.waitFor();
    await sleep(300);
    await row.scrollIntoViewIfNeeded();
    const was = await page.evaluate(() => scrollY);
    await press(page, row);
    await waitFor(() => page.url().includes("device="), 3000);
    await page.locator("main [data-label]").first().waitFor();
    await sleep(300);
    const label = await page.locator("main [data-label]").first().boundingBox();
    await t.check("a box ticked far down leaves the window where it is, with its label in sight beside it", was > 500 && (await page.evaluate(() => scrollY)) === was && label.y > 48 && label.y + label.height < 700, `${was}, ${await page.evaluate(() => scrollY)}, ${JSON.stringify(label)}`);
    await page.close();
  });

  await t.step("what hangs from a field", async () => {
    const { page } = await t.open("admin", "/issues", { ctx: { viewport: { width: 1280, height: 620 } } });
    await page.locator("main tbody tr").first().waitFor();
    await sleep(400);
    const field = page.locator("main button.field").first();
    const drop = page.locator(".drop");
    await field.click();
    await drop.waitFor();
    await sleep(350);
    const together = () => page.evaluate(() => {
      const [f, d] = [document.querySelector("main button.field[aria-expanded=true]"), document.querySelector(".drop")].map((e) => e?.getBoundingClientRect());
      return f && d ? { off: Math.round(d.top - f.bottom), top: Math.round(d.top) } : null;
    });
    await to(page, 40);
    // On a busy machine a frame may be late.
    await waitFor(async () => Math.abs((await together())?.off ?? 99) <= 2, 1000);
    const along = await together();
    await t.check("its list goes with it as the page is scrolled", along && Math.abs(along.off) <= 2, JSON.stringify(along));
    const under = await page.evaluate(() => scrollY + document.querySelector("main button.field[aria-expanded=true]").getBoundingClientRect().bottom - 48);
    await to(page, under + 4);
    await t.check("and is gone once the field is under the bar", (await drop.count()) === 0, String(await drop.count()));
    // Opened from far down, over the field: it ends under the bar.
    await size(page, 1280, 420);
    await to(page, 0);
    await page.goto(`${t.base}/devices`);
    await page.locator("main tbody tr a").first().waitFor();
    await field.click();
    await drop.waitFor();
    await sleep(350);
    const box = await drop.boundingBox();
    await t.check("where there is little room it does not lie over the bar", box.y >= 48 && box.y + box.height <= 420, JSON.stringify(box));
    await page.close();
  });

  // A page with a scroll bar and one without are as wide, and the one without has no strip at its edge where the bar would be.
  await t.step("the room of the scroll bar", async () => {
    const { page } = await t.open("admin", "/devices", { ctx: { viewport: { width: 1440, height: 700 } } });
    const seen = [];
    for (const path of ["/devices", "/teams", "/plan/1"]) {
      await page.goto(t.base + path);
      await page.locator(path === "/plan/1" ? "[data-paper]" : "main h1").first().waitFor();
      await sleep(400);
      seen.push(
        await page.evaluate(() => {
          const root = document.documentElement;
          const [bar] = document.querySelectorAll("header.bar");
          return { long: root.scrollHeight > innerHeight, strip: innerWidth - root.clientWidth, over: root.scrollWidth - root.clientWidth, right: Math.round([...bar.querySelectorAll("button")].filter((b) => b.offsetWidth).at(-1).getBoundingClientRect().right) };
        }),
      );
    }
    const [long, short, plan] = seen;
    await t.check("room: the bar ends at one place on all of them, and none is pushed sideways", long.right === short.right && long.right === plan.right && seen.every((x) => x.over <= 0), JSON.stringify(seen));
    if (t.kind === "chromium") await t.check("room: a page that does not scroll goes to the edge of the window", long.long && !short.long && !plan.long && short.strip === 0 && plan.strip === 0, JSON.stringify(seen));
    await page.context().close();
  });
}
