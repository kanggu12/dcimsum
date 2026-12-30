// A page of a list is as long as its window has room for: all of it is seen at once, and its foot stands clear of the window's
// edge. Whoever wants more of them on a page says so, and then the foot goes along clear of the edge.
import { Api, password, sleep, waitFor } from "./lib.mjs";

export const fresh = true;

export default async function flow(t) {
  const r = await fetch(`${t.base}/api/v1/setup/admin`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ code: t.server.setupCode(), username: "admin", password, locale: "en" }) });
  const api = new Api(t.base, r.headers.getSetCookie()[0].split(";")[0], (await r.json()).csrf);
  await api.put("/setup/install", { name: "North", timezone: "UTC" });
  await api.post("/setup/finish", { start: "example" });
  await waitFor(async () => (await api.get("/devices?q=gpu03")).total > 0, 20000);
  const rack = (await api.get("/racks")).items[0].id;
  const gpu = (await api.get("/devices?q=gpu03")).items[0].id;
  // How far the page is over its window, and which panes end a hair from the window's foot or lie on its sides.
  const look = (page) =>
    page.evaluate(() => {
      const near = [...document.querySelectorAll("main .panel, main .list-foot, main .foot-bar-box, .dock")].flatMap((e) => {
        const s = e.matches(".list-foot[data-stuck]") ? { bottom: e.getBoundingClientRect().bottom, left: e.getBoundingClientRect().left + 10 } : e.getBoundingClientRect();
        return Math.abs(s.bottom - innerHeight) < 8 || Math.abs(s.left) < 8 ? [`${e.className.slice(0, 40)} ${Math.round(s.left)},${Math.round(s.bottom)}`] : [];
      });
      return { over: document.documentElement.scrollHeight - innerHeight, near };
    });
  const lines = (page) => page.locator("main tbody tr[data-row]").count();
  const settled = async (page) => {
    await waitFor(() => page.evaluate(() => !document.querySelector("main .skeleton")), 8000);
    await sleep(350);
  };

  await t.step("every list", async () => {
    const { page } = await t.open("admin", "/", { fit: true, ctx: { viewport: { width: 1920, height: 945 } } });
    const wrong = [];
    for (const [w, h] of [[1920, 945], [1440, 800], [2560, 1300]]) {
      await page.setViewportSize({ width: w, height: h });
      for (const path of ["/devices", "/issues", "/issues?state=all", "/cables", "/clusters", "/racks", "/power", "/power/racks", "/drift", "/drift/outliers", "/labels", "/jobs", "/audit", "/monitor/log", "/access/keys", "/models", "/models/firmware", "/rma", "/disposals"]) {
        await page.goto(t.base + path);
        await page.locator("main h1").first().waitFor();
        await settled(page);
        // A list of groups is as long as most of its pages are, and the tree of the power is whole.
        const may = path === "/drift" || path === "/power" || path.startsWith("/models") ? 0.25 * h : 4;
        // How many rows there is room for is known once the first are drawn, and then the list is asked for as long.
        let s;
        await waitFor(async () => (s = await look(page)).over <= may && !s.near.length, 3000);
        if (s.over > may) wrong.push(`${path} ${w}x${h}: ${s.over} px over the window`);
        if (s.near.length) wrong.push(`${path} ${w}x${h}: ${s.near.join("; ")}`);
      }
    }
    await t.check("fitting: a list is seen whole, and nothing of it ends at the window's edge", wrong.length === 0, wrong.join(" | "));
    await page.context().close();
  });

  await t.step("the dashboard, and the parts of the longest pages", async () => {
    const { page } = await t.open("admin", "/", { fit: true, ctx: { viewport: { width: 1920, height: 945 } } });
    const wrong = [];
    for (const [path, may] of [["/", 0.002], ["/?view=detail", 0.35], [`/racks/${rack}`, 0.1], [`/devices/${gpu}`, 0.2], [`/devices/${gpu}/bmc`, 0.1], [`/devices/${gpu}/software`, 0.1], ["/monitor/os", 0.1], ["/monitor/bmc", 0.1]]) {
      await page.goto(t.base + path);
      await page.locator("main h1").first().waitFor();
      await settled(page);
      await sleep(400);
      const s = await look(page);
      if (s.over > may * 945) wrong.push(`${path}: ${s.over} px`);
    }
    await t.check("fitting: they go into a window of a full screen, or nearly", wrong.length === 0, wrong.join(" | "));
    // Its rows of panes end together.
    await page.goto(t.base);
    await page.locator("main h1").first().waitFor();
    await settled(page);
    const even = await page.evaluate(() => {
      const b = [...document.querySelectorAll("main [data-flow] > .panel")].map((e) => e.getBoundingClientRect());
      const rows = [...new Set(b.map((r) => Math.round(r.top)))].map((y) => b.filter((r) => Math.round(r.top) === y));
      return rows.map((row) => ({ n: row.length, ends: new Set(row.map((r) => Math.round(r.bottom))).size }));
    });
    await t.check("fitting: the panes of the dashboard stand in rows that begin and end on one line", even.length === 3 && even[1].n === 2 && even[2].n === 2 && even.every((r) => r.ends === 1), JSON.stringify(even));
    await page.context().close();
  });

  // On a small laptop what needs a look is a line, and all of it is in the window; the last day of power is with the breakdown.
  await t.step("the dashboard in a low window", async () => {
    const { page } = await t.open("admin", "/", { fit: true, ctx: { viewport: { width: 1366, height: 650 } } });
    const wrong = [];
    for (const [w, h, low] of [[1366, 650, true], [1440, 720, true], [1440, 800, false], [1536, 730, true]]) {
      await page.setViewportSize({ width: w, height: h });
      await page.goto(t.base);
      await page.locator("main h1").first().waitFor();
      await settled(page);
      await sleep(300);
      const s = await look(page);
      const line = await page.getByRole("region", { name: "Needs attention" }).count();
      if (s.over > 2 || (line === 1) !== low) wrong.push(`${w}x${h}: ${s.over} px over, ${line ? "a line" : "a pane"}`);
    }
    await t.check("fitting: the dashboard goes into the window of a small laptop", wrong.length === 0, wrong.join(" | "));
    await page.context().close();
  });

  // The pages of a list whose rows are not all as high as each other: each device is on one of them.
  await t.step("no device on two pages", async () => {
    const all = new Set((await api.get("/drift?limit=500")).items.map((x) => x.device_id)).size;
    for (const [w, h] of [[1440, 800], [1366, 650]]) {
      const { page } = await t.open("admin", "/drift", { fit: true, ctx: { viewport: { width: w, height: h } } });
      await page.locator("main tbody tr").nth(2).waitFor();
      const seen = [];
      for (let i = 0; i < 40; i++) {
        await settled(page);
        seen.push(...(await page.evaluate(() => [...document.querySelectorAll('main tbody a[href^="/devices/"]')].map((a) => /^\/devices\/\d+$/.exec(a.getAttribute("href"))?.[0]).filter(Boolean))).filter((x, k, a) => a.indexOf(x) === k));
        const next = page.getByRole("button", { name: "Next page" });
        if (!(await next.isVisible()) || (await next.isDisabled())) break;
        const range = await page.locator(".pager-range").innerText();
        await next.click();
        await waitFor(async () => (await page.locator(".pager-range").innerText()) !== range, 5000);
      }
      const twice = seen.filter((x, i) => seen.indexOf(x) !== i);
      await t.check(`length: each device with a difference is on one page (${w}x${h})`, twice.length === 0 && seen.length === all, `${seen.length} of ${all}, twice: ${twice}`);
      await page.context().close();
    }
  });

  await t.step("how long a page is", async () => {
    const { page } = await t.open("admin", "/devices", { fit: true, ctx: { viewport: { width: 1440, height: 800 } } });
    await page.locator("main tbody tr[data-row]").first().waitFor();
    await settled(page);
    const at800 = await lines(page);
    await page.getByRole("button", { name: "Next page" }).click();
    await waitFor(() => page.url().includes(`offset=${at800}`), 3000);
    await waitFor(async () => (await page.locator(".pager-range b").innerText()).startsWith(`${at800 + 1}-`), 3000);
    await sleep(300);
    const head = () => page.locator("main tbody tr[data-row] a").first().innerText();
    const first = await head();
    const asked = [];
    page.on("request", (q) => /\/api\/v1\/devices\?/.test(q.url()) && asked.push(q.url()));
    await page.setViewportSize({ width: 1440, height: 1000 });
    await sleep(500);
    const at1000 = await lines(page);
    const kept = (await head()) === first;
    await t.check("length: a higher window has more on a page, asks for nothing, and what was at its head still is", at1000 >= at800 + 4 && kept && asked.length === 0, `${at800}, then ${at1000}, ${first} ${kept}, ${asked.length} asked`);
    // Another length, of every list.
    await page.getByRole("button", { name: /^Rows per page/ }).click();
    await page.getByRole("option", { name: "50 per page" }).click();
    await waitFor(async () => (await lines(page)) === 50, 5000);
    // The foot is marked with the next frame that is drawn, which WebKit takes its time for with this many rows.
    const from = Date.now();
    await page.locator("main .list-foot[data-stuck]").waitFor({ timeout: 5000 }).catch(() => {});
    const took = Date.now() - from;
    await sleep(300);
    const long = await look(page);
    const foot = await page.evaluate(() => {
      const f = document.querySelector("main .list-foot");
      return { stuck: f.hasAttribute("data-stuck"), clear: Math.round(innerHeight - f.getBoundingClientRect().bottom) };
    });
    await t.check("length: with 50 on a page it goes on below the window, and its foot goes along clear of the edge", (await lines(page)) === 50 && long.over > 500 && foot.stuck && foot.clear >= 10 && long.near.length === 0, JSON.stringify([long, foot, took]));
    await page.goto(`${t.base}/cables`);
    await page.locator("main tbody tr").nth(30).waitFor();
    await t.check("length: and so has every other list", (await page.locator("main tbody tr").count()) === 50, String(await page.locator("main tbody tr").count()));
    await page.getByRole("button", { name: /^Rows per page/ }).click();
    await page.getByRole("option", { name: "Fit to window" }).click();
    await waitFor(async () => (await page.locator("main tbody tr").count()) < 30, 5000);
    await t.check("length: until it goes by the window again", await waitFor(async () => (await look(page)).over <= 2, 3000), JSON.stringify(await look(page)));
    await page.context().close();
  });

  await t.step("a list that goes back in time", async () => {
    const { page } = await t.open("admin", "/audit", { fit: true, ctx: { viewport: { width: 1440, height: 800 } } });
    await page.locator("main tbody tr[tabindex]").first().waitFor();
    await settled(page);
    const seen = new Set();
    let pages = 0;
    for (; pages < 300; pages++) {
      for (const x of await page.locator("main tbody tr[tabindex]").allInnerTexts()) seen.add(x);
      const next = page.getByRole("button", { name: "Next page" });
      if (await next.isDisabled()) break;
      const range = await page.locator(".pager-range").innerText();
      await next.click();
      await waitFor(async () => (await page.locator(".pager-range").innerText()) !== range && !(await page.locator("main tbody.opacity-60").count()), 8000);
    }
    await t.check("log: its pages go on to the oldest of it", pages > 8 && pages < 300, `${pages} pages`);
    await page.getByRole("button", { name: "Previous page" }).click();
    await sleep(300);
    await t.check("log: and back", await page.getByRole("button", { name: "Next page" }).isEnabled());
    await page.context().close();
  });

  await t.step("one part at a time", async () => {
    const { page } = await t.open("admin", `/devices/${gpu}/hardware`, { fit: true, ctx: { viewport: { width: 1440, height: 900 } } });
    const line = page.getByRole("navigation", { name: "Parts of this page" });
    await line.getByRole("button", { name: "Show all" }).waitFor();
    await settled(page);
    const heads = () => page.locator("main h2:visible").allInnerTexts();
    const one = await heads();
    await line.getByRole("button", { name: /^GPU/ }).click();
    await waitFor(async () => /^GPU/.test((await heads())[0] ?? ""), 3000);
    const gpus = await heads();
    await t.check("parts: one of them is there, and another in its place", one.length === 1 && gpus.length === 1 && one[0] !== gpus[0], `${one} / ${gpus}`);
    // The next machine of the rack is looked at for the same.
    await page.getByRole("link", { name: /above|over/i }).first().click();
    await page.waitForURL((u) => !u.pathname.includes(`/${gpu}/`));
    await settled(page);
    await t.check("parts: the next machine shows the same part", await waitFor(async () => /^GPU/.test((await heads())[0] ?? ""), 5000), (await heads()).join());
    await line.getByRole("button", { name: "Show all" }).click();
    await t.check("parts: all of them are there when asked for", await waitFor(async () => (await heads()).length > 4, 3000), (await heads()).join());
    // An address that points at something shows the part that it is in.
    const issue = (await api.get(`/issues?device=${gpu}`)).items.find((i) => i.code === "gpu.fault" || i.code.startsWith("gpu"));
    await page.goto(`${t.base}/devices/${gpu}/hardware#feeds`);
    await settled(page);
    await t.check("parts: what an address points at is brought into sight", await waitFor(() => page.locator("#feeds").isVisible(), 6000), `${issue?.code} ${await heads()}`);
    await page.context().close();
  });

  await t.step("the drawing of a rack, asked for from another part", async () => {
    const id = (await api.get("/racks")).items.find((r) => r.name === "A07").id;
    const { page } = await t.open("admin", `/racks/${id}?part=power`, { fit: true, ctx: { viewport: { width: 1440, height: 800 } } });
    await page.getByRole("navigation", { name: "Parts of this page" }).waitFor();
    await settled(page);
    const drawing = page.locator('[data-called="drawing"]');
    const was = await drawing.isVisible();
    await page.getByRole("button", { name: /critical|with a warning/ }).first().click();
    await t.check("parts: the drawing comes when its issues are asked for", !was && (await waitFor(() => drawing.isVisible(), 4000)) && /view=issues/.test(page.url()), `${was} ${page.url()}`);
    await page.goto(`${t.base}/devices/${gpu}/network`);
    await page.getByRole("navigation", { name: "Parts of this page" }).waitFor();
    await settled(page);
    await page.goto(`${t.base}/racks/${id}?view=drift`);
    await t.check("parts: and when an address asks for it", await waitFor(() => drawing.isVisible(), 6000), page.url());
    await page.context().close();
  });

  // What somebody has begun to use stays there, though it becomes higher than the window has room for.
  await t.step("a part that grows under the hand", async () => {
    const { page } = await t.open("admin", `/devices/${gpu}/bmc`, { fit: true, ctx: { viewport: { width: 1440, height: 900 } } });
    const line = page.getByRole("navigation", { name: "Parts of this page" });
    await line.waitFor();
    await settled(page);
    await sleep(400);
    const there = () => page.evaluate(() => [...document.querySelectorAll("main h2")].filter((h) => h.offsetHeight > 0 && !h.closest("[data-aside]")).map((h) => h.textContent));
    const before = await there();
    const grow = (px) => page.evaluate((px) => { const all = [...document.querySelectorAll("main section")].filter((x) => x.offsetHeight > 0 && x.querySelector("h2")); all.at(-1).style.minHeight = `${px}px`; }, px);
    await page.locator("main h2:visible").last().click();
    await grow(1500);
    await sleep(600);
    const held = await there();
    await t.check("parts: one that somebody has pressed in stays when it grows", before.length > 1 && held.length === before.length, `${before} / ${held}`);
    await line.getByRole("button").nth(1).click();
    await sleep(600);
    await t.check("parts: and another that is picked begins anew", (await there())[0] !== before[0], (await there()).join());
    await page.context().close();
  });

  await t.step("what an issue leads to", async () => {
    const { page } = await t.open("admin", `/devices/${gpu}`, { fit: true, ctx: { viewport: { width: 1440, height: 900 } } });
    await page.locator('main a[href*="/hardware#"]').first().waitFor();
    const to = await page.evaluate(() => [...document.querySelectorAll('main a[href*="/hardware#"]')].map((a) => a.getAttribute("href")).find((h) => /gpu|dimm|drive|psu/.test(h)));
    await page.goto(t.base + to.replace("#", "?part=feeds#"));
    await settled(page);
    const marked = page.locator("main .row-marked, main [data-marked]").first();
    await t.check("parts: what an issue leads to is in sight and marked, whatever part was looked at before", (await waitFor(() => marked.isVisible(), 6000)) && page.url().endsWith(to.slice(to.indexOf("#"))), `${to} ${page.url()}`);
    await page.context().close();
  });

  await t.step("a piece that does not come", async () => {
    const { page } = await t.open("admin", "/devices", { fit: true, ctx: { viewport: { width: 1440, height: 800 } } });
    await page.locator("main tbody tr[data-row]").first().waitFor();
    await settled(page);
    const fails = (what) => page.route(what, (route) => route.fulfill({ status: 422, contentType: "application/problem+json", body: JSON.stringify({ status: 422, title: "Unprocessable Entity", detail: "no", code: "invalid" }) }));
    const older = (u) => u.pathname === "/api/v1/devices" && Number(u.searchParams.get("offset")) >= 50;
    await fails(older);
    await page.goto(`${t.base}/devices?offset=60`);
    const again = page.locator("main").getByRole("button", { name: "Try again" }).or(page.locator("main").getByRole("button", { name: "Retry" })).first();
    await t.check("length: a page that could not be asked for says so", await waitFor(() => again.isVisible(), 8000), await page.locator("main").innerText());
    await page.unroute(older);
    await again.click();
    await t.check("length: and comes when it is asked for again", await waitFor(async () => (await lines(page)) > 5, 8000));

    let asked = 0;
    const past = (u) => u.pathname === "/api/v1/audit" && u.searchParams.size > 1;
    page.on("request", (q) => past(new URL(q.url())) && asked++);
    await fails(past);
    await page.goto(`${t.base}/audit`);
    await page.locator("main tbody tr[tabindex]").first().waitFor();
    for (let i = 0; i < 12 && !(await again.isVisible()); i++) {
      const next = page.getByRole("button", { name: "Next page" });
      if (await next.isDisabled()) break;
      await next.click();
      await sleep(500);
    }
    await sleep(1500);
    await t.check("log: an older page that could not be asked for says so, and is not asked for on and on", (await again.isVisible()) && asked > 0 && asked < 8, `asked ${asked} times`);
    await page.unroute(past);
    await again.click();
    await t.check("log: and comes when it is asked for again", await waitFor(async () => !(await again.isVisible()) && (await page.locator("main tbody tr[tabindex]").count()) > 2, 8000));
    await page.context().close();
  });
}
