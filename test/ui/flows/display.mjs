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
        const m = 28 * (innerWidth > innerHeight ? Math.min(innerWidth / 1920, innerHeight / 1080) : Math.min(innerWidth / 1080, innerHeight / 1920));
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
    for (const name of ["Rooms", "Monitoring", "Power", "Overall"]) {
      await page.mouse.move(600, 500);
      await page.mouse.move(640, 520);
      await bar(page).getByRole("radio", { name }).or(bar(page).getByRole("button", { name, exact: true })).first().click();
      const key = { Rooms: "rooms", Monitoring: "monitor", Power: "power", Overall: "all" }[name];
      await waitFor(async () => (await scene(page)) === key, 3000);
      await sleep(1500);
      const over = await cut(page);
      await t.check(`display: ${name.toLowerCase()} is whole on a screen of 1920 by 1080, clear of its edges`, over.length === 0 && (name === "Overall" ? !page.url().includes("show=") : page.url().includes(`show=${key}`)), `${page.url()} ${over.join("; ")}`);
    }
    // The controls go, and so does the pointer.
    await waitFor(() => page.evaluate(() => getComputedStyle(document.querySelector("[data-display]")).cursor === "none"), 6000);
    await t.check("display: the controls and the pointer go once nobody is at it", (await page.evaluate(() => getComputedStyle(document.querySelector("[role=toolbar]").parentElement).opacity)) === "0" || (await waitFor(() => page.evaluate(() => getComputedStyle(document.querySelector("[role=toolbar]").parentElement).opacity === "0"), 2000)));
    await page.keyboard.press("ArrowRight");
    await t.check("display: the arrow keys go through the views", await waitFor(async () => (await scene(page)) === "rooms", 3000), await scene(page));
    if (await page.evaluate(() => !!document.fullscreenElement)) await page.evaluate(() => document.exitFullscreen());
    await sleep(200);
    await page.keyboard.press("Escape");
    await t.check("display: Escape leads back to the dashboard", await waitFor(() => new URL(page.url()).pathname === "/", 4000), page.url());
    await page.context().close();
  });

  await t.step("other screens", async () => {
    for (const [width, height] of [[3840, 2160], [1080, 1920], [1366, 768]]) {
      const { page } = await t.open("wall", "/display", { fit: true, ctx: { viewport: { width, height } } });
      await page.locator("[data-display] h2").first().waitFor();
      for (const show of ["all", "monitor", "power"]) {
        await page.goto(`${t.base}/display?show=${show}`);
        await page.locator("[data-display] h2").first().waitFor();
        await sleep(1500);
        const over = await cut(page);
        const wide = await page.evaluate(() => [document.documentElement.scrollWidth - innerWidth, document.documentElement.scrollHeight - innerHeight]);
        await t.check(`display: ${show} for a viewer on ${width} by ${height}`, over.length === 0 && wide.every((x) => x <= 0), `${over.join("; ")} ${wide}`);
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
    await t.check("display: it goes round by itself, each room in its turn", seen.join() === "all,rooms,rooms,monitor,power,all", seen.join());
    await page.context().close();
  });

  await t.step("what is new", async () => {
    const { page } = await t.open("wall", "/display?show=power&sound=1", { fit: true, ctx: { viewport: { width: 1920, height: 1080 } } });
    await page.locator("[data-display=power] h2").first().waitFor();
    await sleep(2000);
    // The example's own may still be coming in.
    const quiet = await waitFor(async () => (await page.getByRole("alert").count()) === 0, 40000);
    await page.goto(`${t.base}/display?show=power&sound=1`);
    await page.locator("[data-display=power] h2").first().waitFor();
    await sleep(800);
    let more = null;
    await page.route(/\/api\/v1\/issues\?/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      more = { ...body.items.find((i) => i.level === "critical"), id: 9_000_001, device_name: "cn777", rack_name: "A07" };
      await route.fulfill({ response: res, json: { ...body, items: [more, ...body.items], total: body.total + 1 } });
    });
    // Anything that changes an issue has it asked for again.
    const known = (await api.get("/issues?acked=no&level=warning")).items[0];
    await api.post(`/issues/${known.id}/ack`, { acked: true, note: "" });
    const card = page.getByRole("alert").filter({ hasText: "New critical issue" });
    await t.check("display: a critical issue that comes in is shown over all of it", quiet && (await waitFor(() => card.isVisible(), 15000)) && (await card.innerText()).includes("cn777"), more ? await card.innerText().catch(() => "") : "not asked");
    await t.check("display: with the whole behind it", (await scene(page)) === "all", await scene(page));
    await t.check("display: for a while", await waitFor(async () => (await card.count()) === 0, 17000));
    await page.context().close();
  });

  await t.step("without the server", async () => {
    const { page } = await t.open("wall", "/display", { fit: true, ctx: { viewport: { width: 1920, height: 1080 } } });
    await page.locator("[data-display] h2").first().waitFor();
    await sleep(800);
    await t.server.stop();
    const said = page.getByRole("alert").filter({ hasText: "No connection to the server since" });
    await t.check("display: it says that what it shows is no longer now, and since when", await waitFor(() => said.isVisible(), 20000), await page.locator("[data-display] header").innerText());
    await t.server.start();
    await t.check("display: until the server is back", await waitFor(async () => (await said.count()) === 0, 30000));
    await page.context().close();
  });
}
