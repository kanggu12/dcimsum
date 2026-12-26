// The page is alive: a device lights up where it is drawn as it is read and the head of the page counts it, figures and
// pictures come in as they are first seen, and whoever wants none of it turns it off in this browser.
import { Api, password, sleep, waitFor } from "./lib.mjs";

// The example's machines answer for themselves, so that reading one is a press of a button.
export const fresh = true;

export default async function (t) {
  await t.server.stop();
  await t.server.start({ collect: true });
  const r = await fetch(t.base + "/api/v1/setup/admin", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code: t.server.setupCode(), username: "admin", display_name: "", password, locale: "en" }),
  });
  if (!r.ok) throw new Error(`setup admin: ${r.status}`);
  const api = new Api(t.base, r.headers.getSetCookie()[0].split(";")[0], (await r.json()).csrf);
  await api.put("/setup/install", { name: "Test", timezone: "UTC" });
  await api.post("/setup/finish", { start: "example" });
  const devices = (await api.get("/devices?limit=500&sort=name")).items;
  // One that answers and stands in a rack of the first room.
  const one = devices.find((d) => d.kind === "server" && d.position_u && d.health === "ok" && d.host_ip);
  const read = (ids) => api.post("/collect", { device_ids: ids });
  const wide = { ctx: { viewport: { width: 1440, height: 1000 } } };

  // lights has the page note where a light passes, from now on: what is under its middle.
  const lights = (page) =>
    page.evaluate(() => {
      window.__lit = [];
      window.__most = 0;
      new MutationObserver((list) => {
        for (const m of list)
          for (const n of m.addedNodes)
            if (n instanceof HTMLElement && n.parentElement?.matches(".sky")) {
              const b = n.getBoundingClientRect();
              const under = document.elementsFromPoint(b.x + b.width / 2, b.y + b.height / 2).map((e) => e.closest("[data-id], [data-plate]")).find(Boolean);
              window.__lit.push(under?.dataset.id ?? under?.dataset.plate ?? "?");
              window.__most = Math.max(window.__most, document.querySelectorAll(".sky > div").length);
            }
      }).observe(document.querySelector("main"), { childList: true, subtree: true });
    });
  const lit = (page, id) => waitFor(() => page.evaluate((id) => window.__lit.includes(id), String(id)), 8000);

  await t.step("a device that is read", async () => {
    const { page } = await t.open("admin", "/", wide);
    await page.locator(`main svg [data-id="${one.id}"]`).waitFor();
    await sleep(1500);
    await lights(page);
    await read([one.id]);
    await t.check("lights up on the wall", await lit(page, one.id), await page.evaluate(() => window.__lit.join()));
    const pulse = page.locator("main [data-pulse]");
    await t.check("is counted in the head of the page", await waitFor(async () => /^[1-9]\d* devices? read in the last minute$/.test((await pulse.getAttribute("aria-label")) ?? ""), 3000), await pulse.getAttribute("aria-label"));
    await t.check("and named there", await waitFor(() => page.locator("main a", { hasText: `${one.name}read` }).isVisible(), 3000));
    await t.check("nothing of the light is left", await waitFor(() => page.evaluate(() => !document.querySelector(".sky > div")), 3000));
    // An edit is no read.
    const d = await api.get(`/devices/${one.id}`);
    await page.evaluate(() => (window.__lit.length = 0));
    await sleep(500);
    const quiet = devices.find((x) => x.status === "planned") ?? d;
    await api.put(`/devices/${quiet.id}`, { ...(await api.get(`/devices/${quiet.id}`)), description: "changed" }, (await api.get(`/devices/${quiet.id}`)).version).catch(() => {});
    await sleep(1200);
    await t.check("a change by hand lights nothing", !(await page.evaluate((id) => window.__lit.includes(id), String(quiet.id))));
    // All of them at once: sixteen lights at the most.
    await page.evaluate(() => (window.__most = 0));
    await read(devices.filter((x) => x.host_ip).map((x) => x.id));
    await waitFor(() => page.evaluate(() => window.__most > 3), 8000);
    await sleep(1500);
    const most = await page.evaluate(() => window.__most);
    await t.check("of many at once sixteen light up at the most", most > 3 && most <= 16, String(most));
    await page.context().close();
  });

  await t.step("in its rack, on the plan and in monitoring", async () => {
    for (const [name, path, there] of [["its rack", `/racks/${one.rack_id}`, `[data-plate="${one.id}"]`], ["monitoring", "/monitor/os", `main [data-id="${one.id}"]`]]) {
      const { page } = await t.open("admin", path, wide);
      await page.locator(there).first().waitFor();
      await sleep(1000);
      await lights(page);
      await read([one.id]);
      await t.check(`lights up in ${name}`, await lit(page, one.id), await page.evaluate(() => window.__lit.join()));
      await page.context().close();
    }
    const rack = await api.get(`/racks/${one.rack_id}`);
    const { page } = await t.open("admin", `/plan/${rack.room_id}`, wide);
    const drawn = page.locator(`svg [data-key="rack:${rack.id}"]`).first();
    await drawn.waitFor();
    await sleep(1500);
    // Its light lies within its rack.
    await page.evaluate(() => {
      window.__at = [];
      new MutationObserver((list) => list.forEach((m) => m.addedNodes.forEach((n) => n instanceof HTMLElement && n.parentElement?.matches(".sky") && window.__at.push(n.getBoundingClientRect().toJSON())))).observe(document.querySelector("main"), { childList: true, subtree: true });
    });
    await read([one.id]);
    const at = await waitFor(() => page.evaluate(() => window.__at[0]), 8000);
    const b = await drawn.boundingBox();
    await t.check("lights up on the plan, in its rack", at && at.left >= b.x - 1 && at.right <= b.x + b.width + 1 && at.top >= b.y - 1 && at.bottom <= b.y + b.height + 1, JSON.stringify([at, b]));
    await page.context().close();
  });

  await t.step("what comes in", async () => {
    const { page } = await t.open("admin", "/", { ctx: { viewport: { width: 1440, height: 700 } } });
    await page.locator("main [data-id]").first().waitFor();
    // What is further down waits until it is seen.
    const waits = () => page.evaluate(() => [...document.querySelectorAll("main [data-held]")].filter((e) => (e.closest("svg") ?? e.parentElement).getBoundingClientRect().top < innerHeight - 1).length);
    const below = await waitFor(() => page.evaluate(() => document.querySelectorAll("main [data-held]").length), 3000);
    await t.check("the pictures below the window wait to be seen", below > 0, String(below));
    await t.check("and none that is in sight does", await waitFor(async () => (await waits()) === 0, 3000), String(await waits()));
    for (let i = 0; i < 12; i++) {
      await page.mouse.move(700, 400);
      await page.mouse.wheel(0, 300);
      await sleep(80);
    }
    await t.check("they come as the page is scrolled to them", await waitFor(async () => (await waits()) === 0 && (await page.evaluate(() => document.querySelectorAll("main [data-held]").length)) === 0, 4000));
    // The figure is read as one number by everything but the eye.
    const said = await page.locator("main .readout").first().evaluate((e) => e.textContent);
    await t.check("a figure is written once", /^[\d,]+$/.test(said), said);
    const wheels = await page.locator("main .readout").first().evaluate((e) => [...e.querySelectorAll(".digit")].map((d) => getComputedStyle(d, "::before").content.replaceAll('"', "")).join(""));
    await t.check("and shows the same", wheels === said.replaceAll(",", ""), `${wheels} for ${said}`);
    await page.context().close();
  });

  await t.step("motion is this browser's to choose", async () => {
    const { page } = await t.open("admin", "/", { ctx: { viewport: { width: 1440, height: 900 } } });
    const calm = () => page.evaluate(() => document.documentElement.dataset.calm !== undefined);
    const pick = async (word) => {
      await page.getByRole("button", { name: "Account" }).click();
      await page.getByRole("radiogroup", { name: "Motion" }).getByRole("radio", { name: word, exact: true }).click();
      await page.keyboard.press("Escape");
      await sleep(300);
    };
    await page.locator("main [data-id]").first().waitFor();
    await t.check("it moves unless told otherwise", !(await calm()));
    await pick("Off");
    await t.check("off is off", await calm());
    await page.reload();
    await page.locator("main [data-id]").first().waitFor();
    await t.check("and stays so", await calm());
    await t.check("everything is there at once", await page.evaluate(() => !document.querySelector("[data-held]") && !document.getAnimations().some((a) => a.playState === "running" && a.effect.getComputedTiming().endTime > 50 && !a.effect.pseudoElement)));
    await lights(page);
    await read([one.id]);
    await sleep(2500);
    await t.check("and nothing lights up", !(await page.evaluate(() => window.__lit.length)));
    await page.emulateMedia({ reducedMotion: "reduce" });
    await pick("On");
    await t.check("on is on, whatever the system asks for", !(await calm()));
    await pick("System");
    await t.check("and else it is as the system has it", await calm());
    await page.emulateMedia({ reducedMotion: "no-preference" });
    await t.check("from one moment to the next", await waitFor(async () => !(await calm()), 2000));
    await page.context().close();
  });
}
