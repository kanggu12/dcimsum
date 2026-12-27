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

  // lights has the page note where a light passes, from now on: the device that it lies over.
  const lights = (page) =>
    page.evaluate(() => {
      window.__lit = [];
      window.__most = 0;
      new MutationObserver((list) => {
        for (const { target: n } of list)
          if (n.hasAttribute("data-lit")) {
            const b = n.getBoundingClientRect();
            const near = (e) => ["x", "y", "width", "height"].every((k) => Math.abs(e.getBoundingClientRect()[k] - b[k]) < 1.5);
            const under = [...n.parentElement.parentElement.querySelectorAll("[data-id], [data-plate]")].find(near);
            window.__lit.push(under?.dataset.id ?? under?.dataset.plate ?? "?");
            window.__most = Math.max(window.__most, document.querySelectorAll(".sky > [data-lit]").length);
          }
      }).observe(document.querySelector("main"), { attributeFilter: ["data-lit"], subtree: true });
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
    await t.check("nothing of the light is left", await waitFor(() => page.evaluate(() => !document.querySelector(".sky > [data-lit]")), 3000));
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

  await t.step("the name of the one that was read last", async () => {
    const [a, b, c] = devices.filter((d) => d.host_ip && d.status === "active");
    const { page } = await t.open("admin", "/", wide);
    const pulse = page.locator("main [data-pulse]");
    const link = pulse.locator("xpath=..").locator("a");
    // The others are read as well, each at a time of its own: the one that was asked for may be named for a moment only.
    const names = async (d) => {
      for (let i = 0; i < 5; i++) {
        await read([d.id]);
        if (await waitFor(async () => (await link.count()) === 1 && (await link.getAttribute("href")).endsWith(`/devices/${d.id}`), 4000)) return true;
      }
      return false;
    };
    await pulse.waitFor();
    await t.check("is there to go to", await names(a));
    await link.focus();
    const held = await link.getAttribute("href");
    await read([b.id, c.id]);
    await sleep(3000);
    await t.check("it stays the same while the keyboard is on it", held === (await link.getAttribute("href")), `${held}, then ${await link.getAttribute("href")}`);
    await link.blur();
    await t.check("and goes on after that", await names(b), await link.getAttribute("href"));
    // The server goes while the pointer is on it, and the pointer leaves meanwhile.
    await link.hover();
    await t.server.stop();
    await t.check("without the server there is none", await waitFor(async () => (await pulse.getAttribute("data-pulse")) === "off" && !(await link.count()), 20000));
    await page.mouse.move(700, 700);
    await page.setViewportSize({ width: 800, height: 900 });
    await t.check("which is said in a narrow window as well", await pulse.locator("xpath=..").getByText("Live updates have stopped").isVisible(), await pulse.locator("xpath=..").innerText());
    await page.setViewportSize(wide.ctx.viewport);
    await t.server.start({ collect: true });
    await waitFor(async () => (await pulse.getAttribute("data-pulse")) === "on", 45000);
    await t.check("and once it is back the name goes on", await names(c), await link.getAttribute("href").catch(() => "none"));
    await page.context().close();
  });

  await t.step("the bars of the minute stand on the line of their words", async () => {
    const speaks = async (locale) => {
      const { user } = await api.get("/auth/me");
      await api.put("/auth/prefs", { display_name: user.display_name, theme: user.theme, locale }, user.version);
    };
    for (const locale of ["ko", "en"]) {
      await speaks(locale);
      // 768 and the room of a scroll bar, which is no part of the width in Safari.
      for (const width of [784, 1024, 1100, 1536, 1920]) {
        const { page } = await t.open("admin", "/", { ctx: { viewport: { width, height: 900 } } });
        for (const path of ["/", "/monitor/os"]) {
          await page.goto(t.base + path);
          const strip = page.locator("main [data-pulse]");
          await strip.waitFor();
          await sleep(400);
          const at = await strip.evaluate((e) => {
            const line = e.parentElement;
            const words = [...line.children].filter((c) => c !== e && c.offsetWidth && c.textContent.trim());
            // Where the line of the words is: at the foot of a box without height in it.
            const feet = words.map((w) => {
              const mark = document.createElement("i");
              mark.style.cssText = "display:inline-block;width:0;height:0";
              (w.tagName === "A" ? w.lastChild.parentElement : w).append(mark);
              const y = mark.getBoundingClientRect().bottom;
              mark.remove();
              return Math.round((y - e.getBoundingClientRect().bottom) * 10) / 10;
            });
            const head = line.closest("div.flex-wrap") ?? line.parentElement.parentElement;
            return { feet, high: line.getBoundingClientRect().height, over: document.documentElement.scrollWidth - innerWidth, title: Math.round(head.querySelector("h1").getBoundingClientRect().top - line.getBoundingClientRect().top) };
          });
          await t.check(`${path} at ${width} in ${locale}: with words, and on their line`, at.feet.length > 0 && at.feet.every((d) => Math.abs(d) <= 1) && at.high <= 21 && at.over <= 0 && Math.abs(at.title) < 12, JSON.stringify(at));
        }
        await page.context().close();
      }
    }
  });

  await t.step("one who signs in after another", async () => {
    const rooms = (await api.get("/rooms")).items;
    const other = rooms.find((r) => r.id !== one.room_id && r.name !== one.room_name);
    await api.post("/users", { username: "apart", display_name: "", password, role: "viewer", locale: "en", everywhere: false, places: [{ room_id: other.id, role: "viewer" }] });
    const { page } = await t.open("admin", "/", wide);
    await page.locator("main [data-pulse]").waitFor();
    await read([one.id]);
    await t.check("the first sees which one was read", await waitFor(() => page.locator("main a", { hasText: `${one.name}read` }).isVisible(), 5000));
    await page.getByRole("button", { name: "Account" }).click();
    await page.getByRole("menuitem", { name: "Sign out" }).or(page.getByRole("button", { name: "Sign out" })).first().click();
    await page.locator("input[type=password]").waitFor();
    // Every word that the page has from now on.
    await page.evaluate((name) => {
      window.__named = 0;
      const look = () => (window.__named += document.body.textContent.includes(name) ? 1 : 0);
      new MutationObserver(look).observe(document.body, { childList: true, characterData: true, subtree: true });
    }, one.name);
    await page.locator("input").first().fill("apart");
    await page.locator("input[type=password]").fill(password);
    await page.keyboard.press("Enter");
    await page.locator("main [data-pulse]").waitFor();
    await sleep(1500);
    await t.check("the next, who may not see it, is never told its name", (await page.evaluate(() => window.__named)) === 0);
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
      new MutationObserver((list) => list.forEach(({ target: n }) => n.hasAttribute("data-lit") && window.__at.push(n.getBoundingClientRect().toJSON()))).observe(document.querySelector("main"), { attributeFilter: ["data-lit"], subtree: true });
    });
    await read([one.id]);
    const at = await waitFor(() => page.evaluate(() => window.__at[0]), 8000);
    const b = await drawn.boundingBox();
    await t.check("lights up on the plan, in its rack", at && at.left >= b.x - 1 && at.right <= b.x + b.width + 1 && at.top >= b.y - 1 && at.bottom <= b.y + b.height + 1, JSON.stringify([at, b]));
    await page.context().close();
  });

  await t.step("the lights of a rack at work", async () => {
    const { page } = await t.open("admin", `/racks/${one.rack_id}`, wide);
    await page.locator("[data-front]").first().waitFor();
    await sleep(800);
    // lamps is what the lights of the front are now: how many points of the drawing are lit, and which.
    const lamps = () =>
      page.evaluate(() => {
        const c = document.querySelector("canvas[data-lamps]");
        const d = c.getContext("2d").getImageData(0, 0, c.width, c.height).data;
        let [n, sum] = [0, 0];
        for (let i = 3; i < d.length; i += 4) if (d[i]) [n, sum] = [n + 1, (sum * 31 + i * d[i]) % 1e9];
        return { n, sum };
      });
    const first = await lamps();
    await t.check("the fronts have their lights", first.n > 20, JSON.stringify(first));
    const looks = new Set();
    // A busy machine draws them less often than eight times a second.
    for (let i = 0; i < 40 && looks.size < 5; i++) {
      looks.add((await lamps()).sum);
      await sleep(150);
    }
    await t.check("and they blink", looks.size > 4, String(looks.size));
    await page.emulateMedia({ reducedMotion: "reduce" });
    await sleep(1500);
    const [a, b] = [await lamps(), (await sleep(700), await lamps())];
    await t.check("where nothing moves they stay lit", a.n > 20 && a.sum === b.sum, JSON.stringify([a, b]));
    await page.goto(`${t.base}/`);
    await page.locator("main svg [data-id]").first().waitFor();
    await t.check("the wall of the overview has none", (await page.locator("canvas[data-lamps]").count()) === 0);
    await page.goto(`${t.base}/devices/${one.id}`);
    await t.check("the front of a device has its own", await waitFor(async () => (await page.locator("canvas[data-lamps]").count()) === 1 && (await lamps()).n > 4, 6000));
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

  await t.step("the order of what comes in, and coming back", async () => {
    const { page } = await t.open("admin", "/account", wide);
    // watched is what is wrong in any frame from now on: an edge that breathes where its rack is not there yet, and a point or
    // a unit where its number is not.
    const watch = () => {
      window.__wrong = [];
      window.__shown = 0;
      const clear = (e) => Number(getComputedStyle(e).opacity);
      const look = () => {
        for (const b of document.querySelectorAll("main .breath")) {
          if (clear(b) < 0.02) continue;
          window.__shown++;
          const rack = document.querySelector(`main svg [data-id="${b.dataset.breathes}"]`)?.closest(".in-stand");
          if (rack && (rack.hasAttribute("data-held") || rack.getAnimations().length)) window.__wrong.push(`edge ${b.dataset.breathes}`);
        }
        for (const f of document.querySelectorAll("main .figure")) {
          const [first, ...rest] = [...f.children, f.nextElementSibling].filter(Boolean);
          const held = f.hasAttribute("data-held");
          for (const e of rest) if (!e.classList.contains("digit") && (held ? (f.contains(e) ? 0 : clear(e)) : clear(e)) > 0.05 && (held || clear(first) < 0.05)) window.__wrong.push(`${e.dataset.sign ?? e.textContent} without its number`);
        }
        requestAnimationFrame(look);
      };
      look();
    };
    await page.addInitScript(watch);
    await page.goto(`${t.base}/`);
    await page.locator("main [data-id]").first().waitFor();
    await waitFor(() => page.evaluate(() => window.__shown > 0), 8000);
    const [wrong, shown] = await page.evaluate(() => [[...new Set(window.__wrong)], window.__shown]);
    await t.check("an edge breathes once its rack stands, and no point or unit comes before its number", shown > 0 && !wrong.length, JSON.stringify([shown, wrong]));
    // Back on the page: what it has of figures is there from its first frame, and its pictures come together and at once.
    await page.locator("header nav a", { hasText: "Devices" }).first().click();
    await page.locator("main tbody tr[data-row]").first().waitFor();
    await sleep(500);
    await page.evaluate(() => {
      window.__late = [];
      window.__runs = [];
      const animate = Element.prototype.animate;
      Element.prototype.animate = function (frames, how) {
        const run = animate.call(this, frames, how);
        const kind = [...this.classList].find((c) => /^in-(wipe|stand|grow)$/.test(c));
        // Of the list that is left, one may still come into sight.
        if (kind && document.querySelector("main .figure")) window.__runs.push(run.effect.getComputedTiming().endTime);
        return run;
      };
      const look = () => {
        for (const e of document.querySelectorAll("main .figure, main .figure > *, main .figure + *")) if (e.closest("[data-held]") || Number(getComputedStyle(e).opacity) < 0.99) window.__late.push(e.className);
        // Those of the list that was left may still wait to be scrolled to.
        if (document.querySelector("main .figure") && document.querySelector("main [data-held]")) window.__late.push("a picture waits");
        requestAnimationFrame(look);
      };
      look();
    });
    await page.locator("header nav a", { hasText: "Dashboard" }).first().click();
    await page.locator("main [data-id]").first().waitFor();
    await sleep(900);
    const [late, runs, figures] = await page.evaluate(() => [[...new Set(window.__late)], window.__runs, document.querySelectorAll("main .figure").length]);
    await t.check("on coming back the figures can be read at once", figures > 3 && !late.length, JSON.stringify([figures, late]));
    await t.check("and the pictures come together, in a quarter of a second", runs.length > 5 && Math.max(...runs) <= 250, `${runs.length}, ${Math.max(...runs)} ms`);
    await page.context().close();
  });

  // moves has the page note what is moved by a script, from its first moment: the row it is of, and how.
  const moves = (page) =>
    page.addInitScript(() => {
      window.__moves = [];
      const animate = Element.prototype.animate;
      Element.prototype.animate = function (frames, how) {
        const row = this.closest("[data-row]")?.dataset.row;
        if (row) window.__moves.push({ row, cell: this.tagName === "TD", does: Object.keys(Array.isArray(frames) ? frames[0] : frames).join() });
        return animate.call(this, frames, how);
      };
    });

  await t.step("a list goes on by itself", async () => {
    const { page } = await t.open("admin", "/account", wide);
    await moves(page);
    await page.goto(`${t.base}/issues?acked=no`);
    await page.locator("main tbody tr[data-row]").nth(4).waitFor();
    await sleep(800);
    await t.check("nothing moves as it is opened", (await page.evaluate(() => window.__moves.length)) === 0, await page.evaluate(() => JSON.stringify(window.__moves.slice(0, 3))));
    const ids = await page.locator("main tbody tr[data-row]").evaluateAll((l) => l.map((r) => r.dataset.row));
    // Somebody else says that they know of the second one.
    await api.post(`/issues/${ids[1]}/ack`, { acked: true, note: "" });
    await t.check("a row that goes has the others close up", await waitFor(() => page.evaluate((id) => window.__moves.some((m) => m.row === id && m.does === "transform"), ids[2]), 8000));
    await t.check("and those over it stand still", !(await page.evaluate((id) => window.__moves.some((m) => m.row === id), ids[0])));
    await page.evaluate(() => (window.__moves.length = 0));
    await api.post(`/issues/${ids[1]}/ack`, { acked: false, note: "" });
    await t.check("one that comes lights up", await waitFor(() => page.evaluate((id) => window.__moves.some((m) => m.row === id && m.does === "backgroundColor") && window.__moves.some((m) => m.row === id && m.does === "opacity"), ids[1]), 8000), await page.evaluate(() => JSON.stringify(window.__moves.slice(0, 5))));
    // What somebody asks for is there at once.
    await sleep(500);
    await page.evaluate(() => (window.__moves.length = 0));
    await page.locator("main input").first().fill("cn0");
    await waitFor(async () => (await page.locator("main tbody tr[data-row]").count()) < ids.length, 4000);
    await sleep(700);
    await t.check("a filter moves nothing", (await page.evaluate(() => window.__moves.length)) === 0, await page.evaluate(() => JSON.stringify(window.__moves.slice(0, 5))));
    await page.context().close();
  });

  await t.step("what nobody knows of breathes", async () => {
    const { page } = await t.open("admin", "/issues", wide);
    await page.locator("main tbody tr[data-row]").first().waitFor();
    const breathing = () => page.locator("main .breathes").evaluateAll((l) => l.map((e) => e.closest("[data-row]")?.dataset.row));
    const some = await waitFor(async () => ((await breathing()).length ? breathing() : null), 3000);
    await t.check("some of the critical ones do, and five at the most", some?.length > 0 && some.length <= 5, JSON.stringify(some));
    // A picture of the list has one kind of mark for all of them.
    const marks = await page.locator("main tbody .hp-critical").evaluateAll((l) => l.map((e) => [e.classList.contains("breathes"), e.offsetWidth, getComputedStyle(e).backgroundColor, getComputedStyle(e, "::after").borderTopWidth, getComputedStyle(e, "::after").width].join()));
    const kinds = [...new Set(marks.map((m) => m.split(",").slice(1, -2).join()))];
    await t.check("their mark is that of the others, without an edge", marks.length > some.length && kinds.length === 1 && marks.filter((m) => m.startsWith("true")).every((m) => m.endsWith(",0px,7px")), JSON.stringify([...new Set(marks)]));
    await api.post(`/issues/${some[0]}/ack`, { acked: true, note: "" });
    await t.check("one that somebody knows of does no more", await waitFor(async () => !(await breathing()).includes(some[0]), 8000));
    await api.post(`/issues/${some[0]}/ack`, { acked: false, note: "" });
    await page.goto(`${t.base}/`);
    await page.locator("main .breath").first().waitFor();
    const all = await page.locator("main .breath, main .breathes").count();
    await t.check("on the overview they are five at the most as well", all > 0 && all <= 5, String(all));
    const off = await page.locator("main .breath").first().evaluate((e) => {
      const [a, b] = [e.getBoundingClientRect(), document.querySelector(`main svg [data-id="${e.dataset.breathes}"]`).getBoundingClientRect()];
      return Math.max(Math.abs(a.x - b.x), Math.abs(a.y - b.y), Math.abs(a.width - b.width), Math.abs(a.height - b.height));
    });
    await t.check("the edge is that of the device", off < 1, String(off));
    await page.context().close();
  });

  await t.step("the light follows the hand", async () => {
    const { page } = await t.open("admin", "/issues", wide);
    const row = page.locator("main tbody tr[data-row]");
    await row.nth(3).waitFor();
    await sleep(500);
    const lies = (what, on) =>
      waitFor(async () => {
        const a = await page.locator(what).boundingBox();
        const b = await on.boundingBox();
        return (await page.locator(`${what}[data-on]`).count()) === 1 && Math.abs(a.x - b.x) < 2 && Math.abs(a.y - b.y) < 2 && Math.abs(a.height - b.height) < 2;
      }, 2500);
    await row.nth(1).hover();
    await t.check("the edge of the pane is lit", await lies(".hand-rim", page.locator("main .panel").first()));
    await t.check("and the row under it has the line", await lies(".hand-line", row.nth(1)));
    await row.nth(3).hover();
    await t.check("which goes along to the next", await lies(".hand-line", row.nth(3)));
    // Under a pointer that rests the page scrolls: none until it stands, and then where the pointer is.
    await page.evaluate(() => {
      window.__shone = 0;
      window.addEventListener("scroll", () => requestAnimationFrame(() => (window.__shone += document.querySelectorAll(".hand-rim[data-on], .hand-line[data-on]").length)));
    });
    for (let i = 0; i < 6; i++) await page.mouse.wheel(0, 36).then(() => sleep(40));
    await t.check("while the page scrolls there is none", (await page.evaluate(() => window.__shone)) === 0 && (await page.evaluate(() => scrollY)) > 100);
    await t.check("and then it is where the pointer is", await waitFor(() => page.evaluate(() => document.querySelector(".hand-line[data-on]") && document.querySelector("main tbody tr:hover")), 2000).then(() => waitFor(async () => {
      const [a, b] = [await page.locator(".hand-line").boundingBox(), await page.locator("main tbody tr:hover").boundingBox()];
      return Math.abs(a.y - b.y) < 2 && Math.abs(a.height - b.height) < 2;
    }, 2000)));
    await page.mouse.move(700, 20);
    await t.check("off the panes there is none, and it takes no place", await waitFor(async () => (await page.locator(".hand-rim[data-on], .hand-line[data-on]").count()) === 0 && (await page.locator(".hand-rim").boundingBox()).height < 3, 2500));
    await page.context().close();
  });

  await t.step("the time goes on", async () => {
    const { page } = await t.open("admin", "/account", wide);
    await page.clock.install();
    await page.goto(`${t.base}/issues`);
    await page.locator("main tbody tr[data-row]").first().waitFor();
    const said = () => page.locator("main tbody tr[data-row] [data-goes]").evaluateAll((l) => l.map((e) => e.textContent).find((x) => /^\d+ min/.test(x)) ?? "");
    const was = parseInt(await said());
    await page.clock.fastForward(5 * 60_000);
    await t.check("what was so long ago is five minutes longer ago", await waitFor(async () => was > 0 && parseInt(await said()) === was + 5, 3000), `${was}, then ${await said()}`);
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
