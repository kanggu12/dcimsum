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
      for (const [path, least] of [["/issues", 768], ["/devices", 768], ["/power", 768], ["/labels", 768], [`/devices/${id("gpu05")}/hardware`, 1024], [`/devices/${id("cn010")}/hardware`, 1024]]) {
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
          if (o > 0) past.push(`${w}: ${o}`);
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

  await t.step("the list of a field", async () => {
    // Four fields in a row of a small tablet, each narrower than the longest of its kinds.
    const { page } = await t.open("admin", "/issues", { ctx: { viewport: { width: 800, height: 800 } } });
    await page.locator("main tbody tr").first().waitFor();
    await sleep(400);
    const field = page.locator("main button.field", { hasText: "Any type" });
    await field.click();
    await page.locator(".drop [role=option]").first().waitFor();
    await sleep(350);
    const at = await page.evaluate(() => {
      const [f, d] = [document.querySelector("main button.field[aria-expanded=true]"), document.querySelector(".drop")].map((e) => e.getBoundingClientRect());
      const cut = [...document.querySelectorAll(".drop [role=option] > span")].filter((e) => e.scrollWidth > e.clientWidth + 1).map((e) => e.textContent);
      return { field: [f.left, f.right], list: [d.left, d.right], cut };
    });
    await t.check("it is as wide as the field, and no row of it is cut", at.field.every((x, i) => Math.abs(x - at.list[i]) < 0.6) && at.cut.length === 0, JSON.stringify(at));
    // Its rows go to the edge, with the bar over them, which moves them still.
    const lit = async (pane, row) => page.evaluate(([pane, row]) => {
      const p = document.querySelector(pane);
      const s = getComputedStyle(p);
      const [box, r] = [p.getBoundingClientRect(), p.querySelector(row).getBoundingClientRect()];
      const list = p.querySelector("[role=listbox]") ?? p;
      return { short: Math.round(box.right - parseFloat(s.borderRightWidth) - r.right), long: list.scrollHeight > list.clientHeight + 20 };
    }, [pane, row]);
    const row = await lit(".drop", "[data-active]");
    await t.check("the row that is lit goes to its edge", row.long && Math.abs(row.short) <= 1, JSON.stringify(row));
    const moved = await page.evaluate(async () => {
      const bar = document.querySelector(".drop .rail");
      const list = bar?.previousElementSibling;
      if (!list) return null;
      bar.scrollTop = 120;
      await new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok)));
      const down = list.scrollTop;
      list.scrollTop = 40;
      await new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok)));
      return [down, bar.scrollTop, bar.scrollHeight - list.scrollHeight];
    });
    await t.check("its scroll bar and the list go together", moved && Math.abs(moved[0] - 120) <= 1 && Math.abs(moved[1] - 40) <= 1 && Math.abs(moved[2]) <= 1, JSON.stringify(moved));
    await page.keyboard.press("Escape");
    await page.keyboard.press("Escape");
    // The search has the same, where what it found is more than the window has room for.
    await page.setViewportSize({ width: 1280, height: 420 });
    await page.keyboard.press("Control+k");
    await page.keyboard.type("cn0");
    await waitFor(() => page.locator("[data-found=device]").count().then((n) => n > 5), 5000);
    await sleep(400);
    const found = await lit(".glass-sheet:has([role=listbox])", "[role=option][aria-selected=true]");
    await t.check("and the search has the same", found.long && Math.abs(found.short) <= 1, JSON.stringify(found));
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
}
