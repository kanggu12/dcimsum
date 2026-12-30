// The plan by hand and by keys: a rack dragged on a phone and a tablet with the panel out of its way,
// two fingers on a trackpad, two fingers on the 3D view, the wheel there at what it points at, and
// racks picked by the arrows while editing.
import { place, sleep, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { site } = await place(api);
  const room = await api.post("/rooms", { site_id: site.id, name: "Hall", width_mm: 14400, depth_mm: 12000, tile_mm: 600 });
  const racks = {};
  for (const [r, row] of [..."ABC"].entries())
    for (let i = 0; i < 20; i++) {
      const name = `${row}${String(i + 1).padStart(2, "0")}`;
      racks[name] = await api.post("/racks", { room_id: room.id, name, x_mm: 1200 + i * 600, y_mm: 1800 + r * 3600, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" });
    }
  const drawn = (page, r) => page.locator(`svg [data-key="rack:${r.id}"]`).first();
  const paper = (page) => page.locator("[data-paper]").boundingBox();
  const near = (a, b, by = 3) => Math.abs(a - b) <= by;
  const fingers = async (page) => {
    const cdp = await page.context().newCDPSession(page);
    const send = (type, pts) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: pts.map(([x, y], id) => ({ x, y, id })) });
    return async (from, to, held) => {
      await send("touchStart", [from[0]]);
      if (from.length > 1) await send("touchStart", from);
      const at = (i) => from.map((p, n) => [p[0] + ((to[n][0] - p[0]) * i) / 8, p[1] + ((to[n][1] - p[1]) * i) / 8]);
      for (let i = 1; i <= 8; i++) (await send("touchMove", at(i)), await sleep(20));
      await held?.();
      await send("touchEnd", []);
      await sleep(300);
    };
  };

  for (const [name, width, height] of [["a phone", 360, 740], ["a tablet", 820, 1180]]) {
    await t.step(`a rack dragged on ${name}`, async () => {
      const { page } = await t.open("admin", `/plan/${room.id}?edit=1`, { ctx: { viewport: { width, height }, hasTouch: true, isMobile: true } });
      await drawn(page, racks.C05).waitFor();
      await sleep(900);
      const drag = await fingers(page);
      const b = await drawn(page, racks.C05).boundingBox();
      const s = (await paper(page)).width / 14400;
      const [x, y] = [b.x + b.width / 2, b.y + b.height / 2];
      // In sight: what is drawn at its middle is the rack, and not a panel over it.
      const inSight = async () => {
        const c = await drawn(page, racks.C05).boundingBox();
        return page.evaluate(([x, y]) => document.elementFromPoint(x, y)?.closest("[data-key]")?.getAttribute("data-key"), [c.x + c.width / 2, c.y + c.height / 2]);
      };
      let during;
      await drag([[x, y]], [[x, y + 1500 * s]], async () => (during = await inSight()));
      const after = await inSight();
      await t.check(`touch: a rack dragged on ${name} is seen as it goes and where it comes to`, during === `rack:${racks.C05.id}` && after === during, `during ${during}, after ${after}`);
      const save = page.getByRole("button", { name: "Save", exact: true });
      await t.check(`touch: and the save is there, on ${name}`, await save.isVisible());
      const low = (await page.locator("aside").last().boundingBox()).height;
      await page.getByRole("button", { name: "Show details" }).tap();
      const high = await waitFor(async () => (await page.locator("aside").last().boundingBox()).height > low * 2 && page.getByLabel("From the left wall").isVisible());
      await t.check(`touch: the rest of the panel comes when it is asked for, on ${name}`, high, `${low} px high before`);
      await page.getByRole("button", { name: "Close" }).tap();
      await save.tap();
      await t.check(`touch: what was dragged is stored, on ${name}`, await waitFor(async () => (await api.get(`/racks/${racks.C05.id}`)).y_mm > 9000 || (await api.get(`/racks/${racks.C05.id}`)).y_mm !== racks.C05.y_mm));
      // A press that goes nowhere opens it, as ever.
      const a = await drawn(page, racks.A05).boundingBox();
      await page.touchscreen.tap(a.x + a.width / 2, a.y + a.height / 2);
      await t.check(`touch: a press opens the panel, on ${name}`, await waitFor(() => page.getByLabel("From the left wall").isVisible()));
      const back = await api.get(`/racks/${racks.C05.id}`);
      await api.post(`/rooms/${room.id}/layout`, { moves: [{ entity: "rack", id: back.id, version: back.version, x_mm: racks.C05.x_mm, y_mm: racks.C05.y_mm, rotation: 0 }] });
    });
  }

  await t.step("two fingers on a trackpad", async () => {
    const { page } = await t.open("admin", `/plan/${room.id}`);
    await drawn(page, racks.A01).waitFor();
    await sleep(600);
    await page.mouse.move(640, 420);
    for (let i = 0; i < 5; i++) await page.mouse.wheel(0, -120);
    await sleep(900);
    const a = await paper(page);
    for (let i = 0; i < 10; i++) await page.mouse.wheel(8, 0);
    await sleep(300);
    const b = await paper(page);
    await t.check("trackpad: two fingers sideways move the plan", near(b.x, a.x - 80) && near(b.width, a.width), `${a.x} to ${b.x}, wide ${a.width} to ${b.width}`);
    for (let i = 0; i < 10; i++) await page.mouse.wheel(0, 8);
    await sleep(300);
    const c = await paper(page);
    await t.check("trackpad: and then up and down too", near(c.y, b.y - 80) && near(c.width, b.width), `${b.y} to ${c.y}`);
    await page.keyboard.down("Control");
    await page.mouse.wheel(0, -40);
    await page.keyboard.up("Control");
    await t.check("trackpad: drawn apart they zoom", await waitFor(async () => (await paper(page)).width > c.width * 1.15, 3000));
    await sleep(300);
    // The notch of a mouse's wheel zooms again.
    await page.evaluate(() => {
      const e = new WheelEvent("wheel", { deltaY: -100, clientX: 640, clientY: 420, bubbles: true, cancelable: true });
      Object.defineProperty(e, "wheelDeltaY", { value: 120 });
      document.elementFromPoint(640, 420).dispatchEvent(e);
    });
    await sleep(600);
    const d = await paper(page);
    await t.check("trackpad: the wheel of a mouse zooms after it", d.width > c.width * 1.3, `${c.width} to ${d.width}`);
  });

  // A notch of the wheel is a step that is seen on its way: no frame has more than a small part of it, none goes back, and
  // what the pointer is on stays under it.
  await t.step("a zoom is soft", async () => {
    const { page } = await t.open("admin", `/plan/${room.id}`);
    await drawn(page, racks.A01).waitFor();
    await sleep(900);
    // watch gives how big the drawing was in each frame of the next ms, and where a rack was.
    const watch = (ms) =>
      page.evaluate(
        ({ ms, key }) =>
          new Promise((done) => {
            const seen = [];
            const t0 = performance.now();
            let last = t0;
            const f = () => {
              const now = performance.now();
              const el = document.querySelector(`svg [data-key="${key}"]`);
              const b = el.getBoundingClientRect();
              // The size by the paper: a rack's box has its lines in it, which are as thin at any size.
              seen.push({ w: document.querySelector("[data-paper]").getBoundingClientRect().width, ms: now - last, x: b.x + b.width / 2, y: b.y + b.height / 2 });
              last = now;
              if (now - t0 < ms) requestAnimationFrame(f);
              else done(seen);
            };
            requestAnimationFrame(f);
          }),
        { ms, key: `rack:${racks.A05.id}` },
      );
    const b = await drawn(page, racks.A05).boundingBox();
    await page.mouse.move(b.x + b.width / 2, b.y + b.height / 2);
    const soft = async (name, act, most) => {
      // From where the one before has come to its end: pressed late on a busy machine it was still on its way.
      const wide = () => page.evaluate(() => document.querySelector("[data-paper]").getBoundingClientRect().width);
      await waitFor(async () => { const w = await wide(); await sleep(150); return w === (await wide()); });
      const looks = watch(1100);
      await sleep(60);
      await act();
      const s = await looks;
      const leaps = s.slice(1).map((v, i) => Math.abs(Math.log(v.w / s[i].w)));
      // A frame that a busy machine draws late has as much of it as it took time.
      // What is seen with a frame was worked out in the one before.
      const largest = Math.max(...leaps.filter((_, i) => s[i].ms < 40 && s[i + 1].ms < 40));
      const all = Math.abs(Math.log(s.at(-1).w / s[0].w));
      const up = s.at(-1).w > s[0].w;
      const back = s.slice(1).filter((v, i) => (up ? v.w < s[i].w * 0.997 : v.w > s[i].w * 1.003)).length;
      const steps = leaps.filter((x) => x > 0.0005).length;
      await t.check(`zoom: ${name} is soft`, all > 0.03 && all < most && steps >= 4 && largest < all * 0.6 && back === 0, `by ${Math.exp(all).toFixed(3)} in ${steps} frames, the largest ${(largest / all).toFixed(2)} of it, ${back} back`);
      return s;
    };
    const s = await soft("a notch of the wheel", () => page.mouse.wheel(0, -120), 0.16);
    await t.check("zoom: what the pointer is on stays under it", Math.hypot(s.at(-1).x - s[0].x, s.at(-1).y - s[0].y) < 1.5, JSON.stringify([s[0], s.at(-1)]));
    await soft("a notch back", () => page.mouse.wheel(0, 120), 0.16);
    await page.keyboard.down("Control");
    await soft("a notch with Ctrl held", () => page.mouse.wheel(0, -120), 0.23);
    await page.keyboard.up("Control");
    await soft("the button", () => page.getByRole("button", { name: "Zoom in" }).click(), 0.24);
    await page.mouse.move(b.x + b.width / 2, b.y + b.height / 2);
    await soft("the way back to all of the room", () => page.keyboard.press("f"), 2);
    // A frame is told when it began, which is before the key was pressed on a machine that has much to do: the plan went
    // the other way for that one.
    await page.getByRole("button", { name: "Zoom in" }).click();
    await page.evaluate(() => {
      const ask = window.requestAnimationFrame.bind(window);
      window.requestAnimationFrame = (f) => ask((now) => f(now - 60));
    });
    await soft("the way back with frames that began before the key", () => page.keyboard.press("f"), 2);
    await page.context().close();
  });

  // What stands on the floor beside the racks may come last on a slow line, and the drawing with it: it moves by
  // the wheel all the same.
  await t.step("the wheel on a slow line", async () => {
    const { page } = await t.open("admin", "/plan");
    let held = 0;
    await page.route(/\/api\/v1\/room-objects\?/, async (r) => (held++, await sleep(900), r.continue()));
    await page.goto(`${t.base}/plan/${room.id}`);
    await drawn(page, racks.A01).waitFor();
    await sleep(600);
    const before = (await paper(page)).width;
    await page.mouse.move(640, 420);
    await page.mouse.wheel(0, -240);
    const after = await waitFor(async () => { const w = (await paper(page)).width; return w > before * 1.1 && w; });
    await t.check("slow line: the wheel zooms a plan that came late", held > 0 && !!after, `${held} held, ${before} to ${after}`);
  });

  const scene = (page) => page.getByRole("img", { name: "3D view of Hall" });
  const tagOf = (page, key) => page.locator(`[data-drawing] [data-key="${key}"]`);
  await t.step("the wheel in 3D", async () => {
    const { page } = await t.open("admin", `/plan/${room.id}`);
    await drawn(page, racks.A01).waitFor();
    await page.keyboard.press("v");
    await scene(page).waitFor();
    // Near enough for the racks' names, about the middle of the view, then at a rack away from it.
    for (let i = 0; i < 4; i++) await page.keyboard.press("+");
    await sleep(900);
    let mine;
    for (const e of await page.locator("[data-drawing] [data-key^='rack:']").all()) {
      const b = await e.boundingBox();
      if (b && b.x > 250 && b.x < 480 && b.y > 200 && b.y < 560) mine = { key: await e.getAttribute("data-key"), name: await e.innerText(), b };
    }
    const { key, name, b } = mine;
    const [x, y] = [b.x + b.width / 2, b.y + b.height / 2];
    await page.mouse.move(x, y);
    for (let i = 0; i < 5; i++) await page.mouse.wheel(0, -120);
    await sleep(900);
    const c = await tagOf(page, key).boundingBox();
    await page.mouse.move(x + 1, y);
    const over = await scene(page).getAttribute("data-over");
    await t.check("plan 3D: the wheel zooms at the rack it points at", over === name && c && near(c.x + c.width / 2, x, 12) && near(c.y + c.height / 2, y, 12), `${name}, over ${over}, from ${Math.round(x)},${Math.round(y)} to ${c && Math.round(c.x + c.width / 2)},${c && Math.round(c.y + c.height / 2)}`);
    // By as much as the fingers, or a little more for what is nearer to the eye.
    for (let i = 0; i < 10; i++) await page.mouse.wheel(6, 0);
    await sleep(700);
    const d = await tagOf(page, key).boundingBox();
    await t.check("plan 3D: two fingers on a trackpad move it", d && near(d.x - c.x, -65, 20) && near(d.y, c.y, 6), `${c.x} to ${d?.x}`);
  });

  await t.step("two fingers on the 3D view of a phone", async () => {
    const { page } = await t.open("admin", `/plan/${room.id}`, { ctx: { viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true } });
    await drawn(page, racks.A01).waitFor();
    await sleep(500);
    await page.getByRole("button", { name: "3D", exact: true }).tap();
    await scene(page).waitFor();
    await sleep(1200);
    const drag = await fingers(page);
    // Apart, about the middle of the room, until no whole row is in sight.
    await drag([[150, 330], [210, 390]], [[40, 220], [320, 500]]);
    await sleep(500);
    const names = () => page.locator("[data-drawing] span[data-key]").evaluateAll((e) => e.map((x) => [x.getAttribute("data-key"), x.getBoundingClientRect().x, x.getBoundingClientRect().y]));
    const before = await names();
    await t.check("plan 3D: zoomed in on a phone the rows keep their names in sight", before.length > 0, before.map((n) => n[0]).join(" "));
    // They stand over the racks, black in light too, so each has a ground of its own.
    const bare = await page.locator("[data-drawing] span[data-key]").evaluateAll((e) => e.filter((x) => /rgba|\/|transparent/.test(getComputedStyle(x).backgroundColor)).map((x) => x.textContent));
    await t.check("plan 3D: the names have a ground of their own", bare.length === 0, bare.join(" "));
    await drag([[120, 300], [220, 300]], [[180, 400], [280, 400]]);
    await sleep(500);
    const after = await names();
    // The same name stands where the fingers took it: down and to the right.
    const moved = before.map(([k, x, y]) => [k, x, y, after.find((a) => a[0] === k)]).filter((m) => m[3]);
    const ok = moved.some(([k, x, y, to]) => (k.startsWith("rack:") ? near(to[1] - x, 60, 16) && near(to[2] - y, 100, 24) : Math.hypot(to[1] - x, to[2] - y) > 30));
    await t.check("plan 3D: two fingers move the view", ok, JSON.stringify(moved.slice(0, 3)));
  });

  await t.step("the arrows while editing", async () => {
    const { page } = await t.open("admin", `/plan/${room.id}?edit=1`);
    await drawn(page, racks.A01).waitFor();
    await sleep(700);
    const picked = () => new URL(page.url()).searchParams.get("rack");
    const said = page.locator("[data-said]");
    await page.keyboard.press("ArrowRight");
    await t.check("keys: with nothing picked an arrow picks a rack while editing", await waitFor(() => picked() === String(racks.A01.id)), String(picked()));
    await t.check("keys: and it is said, with its tile", await waitFor(async () => (await said.textContent()) === "A01, C5"), await said.textContent());
    await page.keyboard.press("Control+ArrowRight");
    await t.check("keys: with Ctrl the arrows go on to the next", await waitFor(() => picked() === String(racks.A02.id)), String(picked()));
    await page.keyboard.press("ArrowDown");
    await t.check("keys: without it they move the rack", await waitFor(() => page.getByText("1 unsaved change").first().isVisible()));
    await page.keyboard.press("Escape");
    await waitFor(() => picked() === null);
    await page.keyboard.press("ArrowRight");
    await t.check("keys: after Escape they go on from the rack picked last", await waitFor(() => picked() === String(racks.A03.id)), String(picked()));
    await t.check("keys: no error on the page", page.errors.length === 0, page.errors.join(" | "));
  });
}
