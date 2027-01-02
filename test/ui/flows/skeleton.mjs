// Skeletons: while a page waits for the server it shows its own shape in soft blocks, and when the
// data comes the blocks give way to it where they stood. The server's answers are held back 1.5 s,
// on a first visit and on a reload, at a wide and a phone's width: the blocks are there while it
// waits, gone once it has come, and the head and the first part of the page have not moved or
// changed height. The device list's next page keeps the rows it has, dimmed, with no blocks.
// Pictures of each page waiting and filled are kept beside the log.
import { device, place, sleep, waitFor } from "./lib.mjs";

// How long each answer is held back.
const HOLD = 1500;
// Where the pictures go: the folder that comes back from the container (run.mjs).
const out = "/w/out";

export default async function (t) {
  const { api } = t;
  const { room, rack } = await place(api);
  // A rack with devices in it, so its faces and its list have something to draw, and one device
  // with an address for a device page that reads as most do.
  for (let i = 1; i <= 8; i++) await api.post("/devices", device(`sk-${String(i).padStart(2, "0")}`, { rack_id: rack.id, position_u: i * 3, host_ip: `192.0.2.${10 + i}` }));
  const one = (await api.get("/devices?q=sk-01")).items[0];
  // More devices than a page of the list holds (50), for its next page.
  for (let i = 1; i <= 52; i++) await api.post("/devices", device(`spare-${String(i).padStart(2, "0")}`));

  // The pages, each with what stands first under its head: the part whose place must not move.
  const pages = [
    { name: "devices", path: "/devices", first: "main table" },
    { name: "overview", path: "/", first: "main .panel" },
    { name: "rack", path: `/racks/${rack.id}`, first: "main section", second: "main aside" },
    { name: "device", path: `/devices/${one.id}`, first: "main .panel" },
  ];

  for (const width of [1280, 360]) {
    await t.step(`pages at ${width}`, async () => {
      const { page } = await t.open("admin", "/", { ctx: { viewport: { width, height: 800 } } });
      await page.locator("main h1").first().waitFor();
      await hold(page);
      for (const p of pages) {
        // A first visit by the address, then a reload of it.
        await page.goto(t.base + p.path);
        await watch(t, page, p, `${p.name} at ${width}`, `${p.name}-${width}`);
        await page.reload();
        await watch(t, page, p, `${p.name} at ${width} after a reload`, `${p.name}-${width}-reload`, false);
      }
      await page.goto(`${t.base}/plan/${room.id}`);
      await planWatch(t, page, width);
      await page.reload();
      await planWatch(t, page, width, "-reload");
      await page.context().close();
    });
  }

  // A page's code comes a moment after the skeleton, and the page asks for its data at once:
  // held back for 300 ms by the skeleton drawn before it, every first opening took that longer.
  // The quickest of four, as a busy machine is slow now and then.
  await t.step("a page's code, then its data", async () => {
    const { page } = await t.open("admin", "/");
    const waits = [];
    for (let i = 0; i < 4; i++) {
      await page.goto(t.base + "/plan");
      await page.locator("main a[href^='/plan/']").first().waitFor();
      waits.push(
        await page.evaluate(() => {
          const all = performance.getEntriesByType("resource");
          const code = all.find((r) => /\/assets\/Plan-/.test(r.name));
          const data = all.find((r) => r.name.endsWith("/api/v1/rooms"));
          // The account is asked beside the code, and the page waits for both.
          const me = all.find((r) => r.name.endsWith("/api/v1/auth/me"));
          return Math.round(data.startTime - Math.max(code.responseEnd, me.responseEnd));
        }),
      );
    }
    await t.check("a page asks for its data once its code is here", Math.min(...waits) < 200, `${waits.join(", ")} ms after`);
  });

  // The next page of the device list was asked for ahead, and is there as it is turned. Another order keeps the rows it has,
  // dimmed, until it comes: the blocks are for the first wait only.
  await t.step("devices next page", async () => {
    const { page } = await t.open("admin", "/devices");
    await page.locator("main tbody tr").first().waitFor();
    await waitFor(async () => (await page.locator("main tbody tr").count()) === 50, 4000);
    await sleep(800);
    await hold(page);
    await page.getByRole("button", { name: "Next page" }).click();
    await sleep(200);
    const next = [await page.locator("main tbody tr").count(), await page.locator("main tbody.opacity-60").count()];
    await t.check("devices: the next page is there at once", next.join() === "10,0", next.join());
    await page.getByRole("columnheader", { name: "Name" }).getByRole("button").click();
    await sleep(400);
    const blocks = await page.locator("main tbody .skeleton").count();
    const dimmed = await page.locator("main tbody.opacity-60").count();
    const rows = await page.locator("main tbody tr").count();
    await t.check("devices: another order keeps the rows, dimmed, without blocks", blocks === 0 && dimmed === 1 && rows === 10, `${blocks} blocks, dimmed ${dimmed}, ${rows} rows`);
    // Once it has come, the list is not dimmed, and the fade of its first coming left it at full.
    await waitFor(async () => (await page.locator("main tbody.opacity-60").count()) === 0, 4000);
    await sleep(400);
    const opacity = await page.locator("main tbody").evaluate((e) => getComputedStyle(e).opacity);
    await t.check("devices: the next page shows at full once it has come", opacity === "1", `opacity ${opacity}`);
  });
}

// hold makes the server's answers wait, all but who is signed in and the app's own state, which
// the shell needs before any page (with those held, the splash shows, not a page).
async function hold(page) {
  await page.route(
    (url) => url.pathname.startsWith("/api/v1/") && !/^\/api\/v1\/(info|auth|setup|events)/.test(url.pathname),
    async (route) => {
      await sleep(HOLD);
      await route.continue().catch(() => {});
    },
  );
}

// geometry is where the head and the page's first parts stand, in page pixels.
async function geometry(page, first, second) {
  return page.evaluate(
    ([first, second]) => {
      const box = (sel) => {
        const e = sel && document.querySelector(sel);
        if (!e) return null;
        const r = e.getBoundingClientRect();
        return { top: Math.round(r.top + scrollY), height: Math.round(r.height) };
      };
      // The head: PageHead and the skeleton's own head share its frame.
      const head = box("main .pt-6.pb-4");
      return { head: head?.height ?? null, first: box(first), second: box(second) };
    },
    [first, second],
  );
}

// watch follows one page from waiting to filled: blocks while it waits, none once it has come,
// and the head and first parts where they were.
async function watch(t, page, p, label, picture, first = true) {
  // The blocks show at once, well before the held answer.
  const waiting = await waitFor(async () => (await page.locator("main .skeleton").count()) > 0, 1200);
  await sleep(150);
  // On a phone a rack's faces fold their empty units by where its devices stand, which the page
  // does not know while it waits: what is under them may move then, so there only the head and
  // the faces' top are held to their places.
  const wide = page.viewportSize().width >= 1024;
  const second = p.name === "rack" && !wide ? undefined : p.second;
  const before = await geometry(page, p.first, second);
  await page.screenshot({ path: `${out}/skeleton-${picture}-waiting.png` });
  // Then gone: the page has come (a tab's own data comes one hold later than its device).
  const came = await waitFor(async () => (await page.locator("main .skeleton").count()) === 0, 4 * HOLD + 2000);
  // Past the fade.
  await sleep(400);
  const after = await geometry(page, p.first, second);
  await page.screenshot({ path: `${out}/skeleton-${picture}-in.png` });
  await t.check(`${label}: blocks while it waits, then the page`, waiting && came, `blocks shown ${!!waiting}, gone ${!!came}`);
  // Nothing moved: the head as tall, the first parts at the same place.
  const same = (a, b) => a && b && Math.abs(a.top - b.top) <= 1;
  const moved = before.head !== after.head || !same(before.first, after.first) || (second && !same(before.second, after.second));
  // The rack's faces are as tall waiting as drawn (on a phone the drawing folds, so only wide).
  const tall = p.name === "rack" && wide ? Math.abs(before.first.height - after.first.height) <= 1 : true;
  await t.check(`${label}: the head and the page under it do not move when the data comes`, !moved && tall, `before ${JSON.stringify(before)}, after ${JSON.stringify(after)}`);
  // The list's rows fade in where the blocks stood, the first time.
  if (first && p.name === "devices") {
    await t.check(`${label}: the rows came in with a fade`, (await page.locator("main tbody.arrive").count()) === 1);
  }
}

// planWatch follows a room's plan: a block where the paper will be while it waits, then the
// drawing, its paper inside where the block stood, and the toolbar as tall.
async function planWatch(t, page, width, again = "") {
  const label = `plan at ${width}${again ? " after a reload" : ""}`;
  const waiting = await waitFor(async () => (await page.locator("main .skeleton").count()) > 0, 1200);
  await sleep(150);
  const read = () =>
    page.evaluate(() => {
      const r = (e) => {
        if (!e) return null;
        const b = e.getBoundingClientRect();
        return { x: Math.round(b.x), y: Math.round(b.y), w: Math.round(b.width), h: Math.round(b.height) };
      };
      // The toolbar is the highest glass box in the area; the block the biggest skeleton.
      const bar = [...document.querySelectorAll("main .glass")].map(r).sort((a, b) => a.y - b.y)[0] ?? null;
      const blocks = [...document.querySelectorAll("main .skeleton")].map(r).sort((a, b) => b.w * b.h - a.w * a.h);
      const paper = r(document.querySelector("main svg[role=img] [data-paper]"));
      return { bar, block: blocks[0] ?? null, paper };
    });
  const before = await read();
  await page.screenshot({ path: `${out}/skeleton-plan-${width}${again}-waiting.png` });
  const came = await waitFor(async () => (await page.locator("main .skeleton").count()) === 0 && (await page.locator("main svg[role=img]").count()) > 0, 4 * HOLD + 2000);
  await sleep(400);
  // A slow browser still fits the drawing to its box then: what counts is where it comes to stand.
  let after = await read();
  for (let i = 0, was = ""; i < 20 && was !== JSON.stringify(after); i++) {
    was = JSON.stringify(after);
    await sleep(250);
    after = await read();
  }
  await page.screenshot({ path: `${out}/skeleton-plan-${width}${again}-in.png` });
  await t.check(`${label}: a block where the paper will be, then the drawing`, waiting && came, `blocks shown ${!!waiting}, drawing ${!!came}`);
  // The paper lies inside the block, and fills it one way (the room is fitted to it). On a phone
  // it starts at the block's corner and is as wide: how deep the room is, the block cannot know.
  const b = before.block;
  const p = after.paper;
  const inside = b && p && p.x >= b.x - 1 && p.y >= b.y - 1 && p.x + p.w <= b.x + b.w + 1 && (p.y + p.h <= b.y + b.h + 1 || width < 1000);
  const fills = b && p && ((Math.abs(p.y - b.y) <= 1 && Math.abs(p.h - b.h) <= 2) || (Math.abs(p.x - b.x) <= 1 && Math.abs(p.w - b.w) <= 2) || (Math.abs(p.y - b.y) <= 1 && Math.abs(p.x - b.x) <= 1));
  const bar = before.bar && after.bar && before.bar.h === after.bar.h;
  await t.check(`${label}: the drawing comes where the block stood, under a toolbar as tall`, inside && fills && bar, `block ${JSON.stringify(b)}, paper ${JSON.stringify(p)}, toolbar ${JSON.stringify(before.bar)} -> ${JSON.stringify(after.bar)}`);
}
