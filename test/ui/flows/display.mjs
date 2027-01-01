// The dashboard on a screen that nobody sits at: all of the window, one view after the other, what is new over all of it, and
// what it says when the server is gone.
import { Api, password, sleep, waitFor } from "./lib.mjs";

export const fresh = true;

export default async function flow(t) {
  const r = await fetch(`${t.base}/api/v1/setup/admin`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ code: t.server.setupCode(), username: "admin", password, locale: "en" }) });
  const api = new Api(t.base, r.headers.getSetCookie()[0].split(";")[0], (await r.json()).csrf);
  await api.put("/setup/install", { name: "North hall", timezone: "Asia/Seoul" });
  await api.post("/setup/finish", { start: "example" });
  await waitFor(async () => (await api.get("/issues?acked=no")).total > 5, 20000);
  await api.post("/users", { username: "wall", display_name: "", password, role: "viewer", locale: "en" });
  const scene = (page) => page.locator("[data-display]").getAttribute("data-display");
  const bar = (page) => page.getByRole("toolbar", { name: "Display mode" });
  // What is cut off: panes past the window's edge, or that hold more than they show.
  const cut = (page) =>
    page.evaluate(() => {
      const out = [];
      for (const e of document.querySelectorAll("[data-display] main .panel")) {
        const b = e.getBoundingClientRect();
        const m = 28 * (Math.min(innerWidth, innerHeight) / 1080) ** 0.6;
        if (b.left < m || b.top < m || b.right > innerWidth - m || b.bottom > innerHeight - m) out.push(`${e.querySelector("h2")?.textContent ?? e.className.slice(0, 30)} ${[b.left, b.top, b.right, b.bottom].map(Math.round)}`);
        if (e.scrollHeight > e.clientHeight + 3) out.push(`${e.querySelector("h2")?.textContent ?? "a pane"} holds ${e.scrollHeight} in ${e.clientHeight}`);
      }
      // And none lies on another.
      const all = [...document.querySelectorAll("[data-display] main .panel")].map((e) => [e, e.getBoundingClientRect()]);
      for (const [a, x] of all) for (const [b, y] of all) if (a !== b && !a.contains(b) && x.left < y.right - 1 && y.left < x.right - 1 && x.top <= y.top && y.top < x.bottom + 8) out.push(`${a.querySelector("h2")?.textContent} ends at ${Math.round(x.bottom)}, ${b.querySelector("h2")?.textContent} begins at ${Math.round(y.top)}`);
      return out;
    });

  await t.step("from the dashboard and back", async () => {
    const { page } = await t.open("admin", "/", { fit: true, ctx: { viewport: { width: 1920, height: 1080 } } });
    await page.getByRole("link", { name: "Display mode" }).click();
    await page.waitForURL("**/display");
    await page.locator("[data-display] h2", { hasText: "Open issues" }).waitFor();
    await sleep(800);
    const head = await page.locator("[data-display] header").innerText();
    await t.check("display: it says whose it is, how it is doing and the time where that is", /North hall/.test(head) && /Critical\s*\d/.test(head) && head.includes(new Intl.DateTimeFormat("en-GB", { timeZone: "Asia/Seoul", hour: "2-digit", minute: "2-digit" }).format(new Date())), head.replace(/\s+/g, " "));
    await t.check("display: nothing of the app is round it, and nothing of it is pressed", (await page.locator("header nav").count()) === 0 && (await page.locator("[data-display] main a:not([inert] a)").count()) === 0);
    for (const name of ["Racks", "Monitoring", "Power", "Overall"]) {
      await page.mouse.move(600, 500);
      await page.mouse.move(640, 520);
      await bar(page).getByRole("radio", { name }).or(bar(page).getByRole("button", { name, exact: true })).first().click();
      const key = { Racks: "racks", Monitoring: "monitor", Power: "power", Overall: "all" }[name];
      await waitFor(async () => (await scene(page)) === key, 3000);
      await sleep(1500);
      const over = await cut(page);
      await t.check(`display: ${name.toLowerCase()} is whole on a screen of 1920 by 1080, clear of its edges`, over.length === 0 && (name === "Overall" ? !page.url().includes("show=") : page.url().includes(`show=${key}`)), `${page.url()} ${over.join("; ")}`);
    }
    // The controls go, and so does the pointer.
    await waitFor(() => page.evaluate(() => getComputedStyle(document.querySelector("[data-display]")).cursor === "none"), 6000);
    await t.check("display: the controls and the pointer go once nobody is at it", (await page.evaluate(() => getComputedStyle(document.querySelector("[role=toolbar]").parentElement).opacity)) === "0" || (await waitFor(() => page.evaluate(() => getComputedStyle(document.querySelector("[role=toolbar]").parentElement).opacity === "0"), 2000)));
    await page.keyboard.press("ArrowRight");
    await t.check("display: the arrow keys go through the views", await waitFor(async () => (await scene(page)) === "racks", 3000), await scene(page));
    if (await page.evaluate(() => !!document.fullscreenElement)) await page.evaluate(() => document.exitFullscreen());
    // Until it has left it, which takes WebKit a while: Escape is of the full screen for as long.
    await waitFor(() => page.evaluate(() => !document.fullscreenElement), 5000);
    await sleep(400);
    await page.keyboard.press("Escape");
    await t.check("display: Escape leads back to the dashboard", await waitFor(() => new URL(page.url()).pathname === "/", 4000), page.url());
    await page.context().close();
  });

  await t.step("other screens", async () => {
    for (const [width, height, kind] of [[3840, 2160, "wide"], [3440, 1440, "ultra"], [1080, 1920, "tall"], [1366, 768, "small"], [1024, 768, "small"], [800, 480, "small"], [768, 1024, "tall"]]) {
      const { page } = await t.open("wall", "/display", { fit: true, ctx: { viewport: { width, height } } });
      await page.locator("[data-display] h2").first().waitFor();
      for (const show of ["all", "racks", "monitor", "power"]) {
        await page.goto(`${t.base}/display?show=${show}`);
        await page.locator("[data-display] h2").first().waitFor();
        await sleep(1500);
        const over = await cut(page);
        const wide = await page.evaluate(() => [document.documentElement.scrollWidth - innerWidth, document.documentElement.scrollHeight - innerHeight]);
        await t.check(`display: ${show} for a viewer on ${width} by ${height}`, over.length === 0 && wide.every((x) => x <= 0), `${over.join("; ")} ${wide}`);
        if (show !== "all") continue;
        const [is, rooms, lines] = await page.evaluate(() => [document.querySelector("[data-display]").dataset.frame, document.querySelectorAll("[data-hall]").length, document.querySelectorAll(".display-fault").length]);
        await t.check(`display: what it shows goes by the size of ${width} by ${height}`, is === kind && rooms === (kind === "ultra" ? 2 : 1) && lines >= (height > 2000 ? 10 : 3), `${is}, ${rooms} rooms, ${lines} issues`);
        // What is said of a fault is there with its first ten letters or not at all, and no figure runs into the edge of its place.
        const tight = await page.evaluate(() => [
          ...[...document.querySelectorAll("li .display-fault > *")].flatMap((line) => {
            const last = line.children.length > 1 ? line.lastElementChild : null;
            if (!last) return [];
            const r = last.getBoundingClientRect();
            const shown = r.top < line.getBoundingClientRect().bottom - 2;
            return shown && last.scrollWidth > last.clientWidth && last.clientWidth < 5 * parseFloat(getComputedStyle(last).fontSize) ? [`"${last.textContent}" has ${last.clientWidth} px`] : [];
          }),
          ...[...document.querySelectorAll("[data-cell]")].flatMap((cell) => {
            const own = cell.lastElementChild.firstElementChild.firstElementChild;
            const gap = (cell.getBoundingClientRect().right - own.getBoundingClientRect().right) / (cell.getBoundingClientRect().width / cell.offsetWidth);
            return gap < 12 ? [`"${own.textContent}" is ${Math.round(gap)} px from the edge`] : [];
          }),
        ]);
        await t.check(`display: no single letter is left of a fault, and the figures stand free on ${width} by ${height}`, tight.length === 0, tight.join("; "));
      }
      // Larger letters are for a screen that is farther away, and it shows less for them.
      if (kind === "wide") {
        const lines = () => page.locator(".display-fault").count();
        await page.goto(`${t.base}/display`);
        await page.locator(".display-fault").first().waitFor();
        await sleep(1000);
        const was = await lines();
        await page.mouse.move(600, 500);
        await page.mouse.move(640, 520);
        await bar(page).getByRole("radio", { name: "Large" }).or(bar(page).getByRole("button", { name: "Large", exact: true })).first().click();
        await sleep(1500);
        const over = await cut(page);
        await t.check("display: larger letters show less, and nothing is cut off", (await lines()) < was && page.url().includes("letters=large") && over.length === 0, `${was}, then ${await lines()}; ${over.join("; ")}`);
      }
      await page.context().close();
    }
  });

  await t.step("one after the other", async () => {
    const { page } = await t.open("wall", "/display", { fit: true, ctx: { viewport: { width: 1600, height: 900 } } });
    await page.clock.install();
    await page.goto(`${t.base}/display?every=15`);
    await page.locator("[data-display] h2").first().waitFor();
    const seen = [await scene(page)];
    for (let i = 0; i < 5; i++) {
      await page.clock.fastForward(15_100);
      await sleep(400);
      seen.push(await scene(page));
    }
    await t.check("display: it goes round by itself", seen.join() === "all,racks,monitor,power,all,racks", seen.join());
    await page.context().close();
  });

  await t.step("what is new", async () => {
    const { page } = await t.open("wall", "/display?show=power&sound=1", { fit: true, ctx: { viewport: { width: 1920, height: 1080 } } });
    await page.locator("[data-display=power] h2").first().waitFor();
    await sleep(2000);
    // The example's own may still be coming in.
    const quiet = await waitFor(async () => (await page.getByRole("alert").count()) === 0, 40000);
    // What is heard is counted, as nobody listens here.
    await page.addInitScript(() => {
      window.notes = 0;
      const start = OscillatorNode.prototype.start;
      OscillatorNode.prototype.start = function (...a) {
        window.notes++;
        return start.apply(this, a);
      };
    });
    // What is in the room comes a while after the room, as on a slow line: the way to the rack is known before there is a view.
    await page.route(/\/api\/v1\/devices\?/, async (route) => (await sleep(1500), route.continue()));
    await page.goto(`${t.base}/display?show=power&sound=1`);
    await page.locator("[data-display=power] h2").first().waitFor();
    await sleep(800);
    await page.mouse.click(900, 500);
    let more = null;
    await page.route(/\/api\/v1\/issues\?/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      more = { ...body.items.find((i) => i.level === "critical"), id: 9_000_001, opened_at: new Date().toISOString(), device_name: "cn777", rack_name: "A07" };
      await route.fulfill({ response: res, json: { ...body, items: [more, ...body.items], total: body.total + 1 } });
    });
    // Anything that changes an issue has it asked for again.
    const known = (await api.get("/issues?acked=no&level=warning")).items[0];
    await api.post(`/issues/${known.id}/ack`, { acked: true, note: "" });
    const card = page.getByRole("alert").filter({ hasText: "New critical issue" });
    await t.check("display: a critical issue that comes in is shown over all of it", quiet && (await waitFor(() => card.isVisible(), 15000)) && (await card.innerText()).includes("cn777"), more ? await card.innerText().catch(() => "") : "not asked");
    await t.check("display: with the whole behind it", (await scene(page)) === "all", await scene(page));
    const at = page.locator(".display-sign[data-at]");
    await t.check("display: and the view at the rack that it is in, with what is in the way seen through", (await waitFor(async () => (await at.count()) === 1 && (await page.locator(".display-stage[data-near]").count()) === 1, 12000)) && (await page.locator(".display-sign").count()) === 1, `${await at.count()} of ${await page.locator(".display-sign").count()}`);
    const [sign, over] = await Promise.all([at.locator(".display-sign-plate").boundingBox(), card.locator(".display-news").boundingBox()]);
    await t.check("display: which its notice is not over", sign.y + sign.height < over.y, `${JSON.stringify(sign)} ${JSON.stringify(over)}`);
    const line = await card.locator(".display-fault > *").evaluate((e) => [e.clientHeight, e.scrollHeight, parseFloat(getComputedStyle(e).lineHeight)]);
    await t.check("display: with all of what it is", line[0] >= line[2] - 1 && line[1] <= line[0] + 1, line.join());
    // A browser without a way to any sound, as one in a container may be, plays nothing.
    const plays = await page.evaluate(async () => {
      const a = new AudioContext();
      await Promise.race([a.resume(), new Promise((ok) => setTimeout(ok, 1500))]);
      return a.state === "running";
    });
    await t.check("display: and heard", !plays || (await page.evaluate(() => window.notes)) === 4, String(await page.evaluate(() => window.notes)));
    await t.check("display: for a while", await waitFor(async () => (await card.count()) === 0, 17000));
    await t.check("display: then the view it stays with comes back", await waitFor(async () => (await scene(page)) === "power", 45000), await scene(page));
    await page.context().close();
  });

  // What turns the room is a graphics card: here the program that draws in its place says that it is one.
  await t.step("the room that turns", async () => {
    for (const still of [false, true]) {
      const { page } = await t.open("wall", "/", { fit: true, ctx: { viewport: { width: 1600, height: 900 }, reducedMotion: still ? "reduce" : "no-preference" } });
      await page.addInitScript(() => {
        const was = WebGL2RenderingContext.prototype.getParameter;
        WebGL2RenderingContext.prototype.getParameter = function (p) {
          return p === 37446 || p === 7937 ? "A card" : was.call(this, p);
        };
      });
      await page.goto(`${t.base}/display`);
      await page.locator("[data-display] h2").first().waitFor();
      const lit = await waitFor(async () => (await page.locator("[data-hall] [data-lit]").count()) > 0, 8000);
      await waitFor(async () => (await page.locator(".display-sign").count()) > 2, 8000);
      const signs = () => page.evaluate(() => [...document.querySelectorAll(".display-sign")].map((e) => e.style.transform).join());
      const over = () =>
        page.evaluate(() => {
          const all = [...document.querySelectorAll(".display-sign-plate")].map((e) => e.getBoundingClientRect());
          return all.filter((a, i) => all.some((b, j) => i < j && a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom)).length;
        });
      await sleep(800);
      const was = await signs();
      const lie = [];
      for (let i = 0; i < 5; i++) (await sleep(800), lie.push(await over()));
      const is = await signs();
      await t.check(still ? "display: the room stands still for who wants nothing to move" : "display: the room turns, and its signs with it", !lit || (was === is) === still, `${was}\n${is}`);
      await t.check(`display: no sign is over another${still ? " as it stands" : " as it turns"}`, still ? lie.at(-1) === 0 : lie.filter((n) => n > 0).length <= 1, lie.join());
      await page.context().close();
    }
  });

  // One that was critical, then a warning, and is critical once more is told of again; and the view that it stays with comes back though
  // it was away meanwhile, as when the network of the machines fails.
  await t.step("critical once more, with the view away", async () => {
    const { page } = await t.open("wall", "/display?show=monitor", { fit: true, ctx: { viewport: { width: 1920, height: 1080 } } });
    await page.clock.install();
    let [dead, level, asked] = [false, null, 0];
    const c = (await api.get("/issues?acked=no&level=critical")).items[0];
    await page.route(/\/api\/v1\/monitoring\/systems/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      await route.fulfill({ response: res, json: dead ? { ...body, items: body.items.map((x) => ({ ...x, answers: false })) } : body });
    });
    await page.route(/\/api\/v1\/issues\?/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      asked++;
      const x = { ...c, id: 9_000_002, opened_at: new Date(Date.now() - 3600e3).toISOString(), device_name: "cn778", level };
      await route.fulfill({ response: res, json: level ? { ...body, items: level === "critical" ? [x, ...body.items] : [...body.items, x], total: body.total + 1 } : body });
    });
    await page.goto(`${t.base}/display?show=monitor`);
    await page.locator("[data-display=monitor] h2").first().waitFor();
    await sleep(800);
    const warnings = (await api.get("/issues?acked=no&level=warning")).items;
    const card = page.getByRole("alert").filter({ hasText: "New critical issue" });
    const told = [];
    for (const to of ["critical", "warning", "critical"]) {
      level = to;
      dead = true;
      const was = asked;
      await api.post(`/issues/${warnings.pop().id}/ack`, { acked: true, note: "" });
      await waitFor(() => asked > was, 15000);
      told.push(await waitFor(() => card.isVisible(), to === "critical" ? 6000 : 1500));
      for (let i = 0; i < 2; i++) (await page.clock.fastForward(15_500), await sleep(400));
    }
    await t.check("display: one that is critical once more is told of again", told.join() === "true,false,true", told.join());
    for (let i = 0; i < 3; i++) (await page.clock.fastForward(15_500), await sleep(500));
    const without = await scene(page);
    dead = false;
    for (let i = 0; i < 3; i++) (await page.clock.fastForward(15_500), await sleep(600));
    await t.check("display: a view that was away for a while comes back", without === "all" && (await scene(page)) === "monitor", `${without}, then ${await scene(page)}`);
    await page.context().close();
  });

  // An old one that only moves up as another is acknowledged is no news, and a view that somebody stays with stays when a room comes.
  await t.step("what is no news", async () => {
    const { page } = await t.open("wall", "/display?show=monitor", { fit: true, ctx: { viewport: { width: 1920, height: 1080 } } });
    await page.locator("[data-display=monitor] h2").first().waitFor();
    await sleep(800);
    const site = (await api.get("/rooms")).items[0].site_id;
    const room = await api.post("/rooms", { site_id: site, name: "Annex", width_mm: 6000, depth_mm: 6000, tile_mm: 600 });
    await api.post("/racks", { room_id: room.id, name: "Z01", x_mm: 3000, y_mm: 600, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" });
    await sleep(3500);
    await t.check("display: a view that it stays with stays when a room comes", (await scene(page)) === "monitor", await scene(page));
    await page.context().close();
  });

  // Many rooms: the wall says how many it leaves out, and nothing of it is over another pane.
  await t.step("more rooms than go in", async () => {
    const { page } = await t.open("wall", "/", { fit: true, ctx: { viewport: { width: 1920, height: 1080 } } });
    const many = (path, more) =>
      page.route((u) => u.pathname === `/api/v1${path}`, async (route) => {
        const res = await route.fetch();
        const body = await res.json();
        const items = [...body.items];
        for (let n = 1; n < 12; n++) items.push(...body.items.slice(0, more).map((x) => ({ ...x, id: x.id + n * 10000, name: x.name, ...(x.room_id ? { room_id: x.room_id + n * 10000 } : {}) })));
        await route.fulfill({ response: res, json: { ...body, items, total: items.length } });
      });
    await many("/rooms", 50);
    await many("/racks", 50);
    await page.goto(`${t.base}/display?show=racks`);
    await page.getByText(/more rooms/).waitFor({ timeout: 10000 }).catch(() => {});
    await sleep(1500);
    const over = await cut(page);
    await t.check("display: of many rooms it shows those that go in, and says how many others there are", (await page.getByText(/^\d+ more rooms$/).count()) === 1 && over.length === 0, over.join("; "));
    await page.context().close();
  });

  // Looked at on a phone the views are small, and what is wrong with a device is on one line there too: the number of a part
  // ran into the words after it.
  await t.step("on a phone", async () => {
    const { page } = await t.open("wall", "/display", { fit: true, ctx: { viewport: { width: 390, height: 664 } } });
    await page.locator("[data-display] .display-fault").first().waitFor();
    await sleep(800);
    const lines = await page.evaluate(() =>
      [...document.querySelectorAll("[data-display] main .display-fault")].map((line) => {
        const words = [...line.querySelectorAll("span")].filter((e) => e.childElementCount === 0 && e.textContent).map((e) => ({ says: e.textContent, box: e.getBoundingClientRect(), over: getComputedStyle(e).overflowX === "visible" ? e.scrollWidth - e.clientWidth : 0 }));
        const end = line.getBoundingClientRect().right;
        return { n: words.length, bad: words.filter((w, i) => w.over > 1 || w.box.right > end + 1 || (i > 0 && w.box.left < words[i - 1].box.right)).map((w) => w.says) };
      }),
    );
    await t.check("display: on a phone the words of a fault stand beside each other", lines.length > 3 && lines.some((l) => l.n === 3) && lines.every((l) => !l.bad.length), JSON.stringify(lines));
    await page.context().close();
  });

  await t.step("a session that ends", async () => {
    const { page } = await t.open("wall", "/display", { fit: true, ctx: { viewport: { width: 1920, height: 1080 } } });
    await page.locator("[data-display] h2").first().waitFor();
    await sleep(800);
    await page.context().clearCookies();
    const form = page.locator("[role=dialog], [role=alertdialog]").filter({ hasText: "Sign in" });
    await t.check("display: a session that ends is asked for over what is there", (await waitFor(() => form.isVisible(), 40000)) && (await page.locator("[data-display] h2").count()) > 0, page.url());
    await form.getByLabel("Password", { exact: true }).fill(password);
    await form.getByRole("button", { name: "Sign in" }).click();
    await t.check("display: and goes on once somebody signed in", await waitFor(async () => (await form.count()) === 0 && (await page.locator("[data-display] h2").count()) > 0, 10000));
    await page.context().close();
  });

  await t.step("without the server", async () => {
    const { page } = await t.open("wall", "/display", { fit: true, ctx: { viewport: { width: 1920, height: 1080 } } });
    await page.locator("[data-display] h2").first().waitFor();
    await sleep(800);
    await t.server.stop();
    const said = page.getByRole("alert").filter({ hasText: "No connection to the server since" });
    await t.check("display: it says that what it shows is no longer now, and since when", await waitFor(() => said.isVisible(), 20000), await page.locator("[data-display] header").innerText());
    // On a screen that stands upright it has a line of its own, or the time went out of the window.
    await page.setViewportSize({ width: 1080, height: 1920 });
    await sleep(500);
    const right = await page.locator("[data-display] header time").evaluate((e) => innerWidth - e.getBoundingClientRect().right);
    await t.check("display: also on one that stands upright, with the time beside it", (await said.isVisible()) && right >= 20, String(right));
    await t.server.start();
    await t.check("display: until the server is back", await waitFor(async () => (await said.count()) === 0, 30000));
    await page.context().close();
  });

  await t.step("not calm yet", async () => {
    // Somebody knows of all of them, and not one is over.
    const all = (await api.get("/issues?state=open&level=critical&limit=500")).items;
    await api.post("/issues/ack", { ids: all.map((i) => i.id), acked: true, note: "" });
    const { page } = await t.open("admin", "/display");
    await t.check("display: critical issues that somebody knows of go on all the same", await page.getByText("Critical for", { exact: true }).waitFor().then(() => true, () => false));
    await page.context().close();
  });
}
