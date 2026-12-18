// A drawing left behind: two tabs of one room, a save whose answer is lost, someone else signing
// in, another installation at the same address. What was drawn is stored once, offered to the one
// who drew it, and never put on other racks.
import { place, setup, sleep, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { site } = await place(api);
  await user(api, "bob", "operator");
  let n = 0;
  const size = { width_mm: 18000, depth_mm: 12000, tile_mm: 600 };
  const hall = async () => {
    const room = await api.post("/rooms", { site_id: site.id, name: `Left ${++n}`, ...size });
    await api.post("/racks", { room_id: room.id, name: "A01", x_mm: 3000, y_mm: 1800, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" });
    return room;
  };
  // Open tabs are asked before anything is offered, which takes a moment.
  const ready = async (page) => {
    await page.locator("[data-paper]").waitFor();
    await sleep(900);
  };
  const another = async (ctx, room) => {
    const p = await ctx.newPage();
    await p.goto(`${t.base}/plan/${room}`);
    await ready(p);
    return p;
  };
  const at = async (page, x, y) => {
    const p = await page.locator("[data-paper]").boundingBox();
    return [p.x + (x * p.width) / size.width_mm, p.y + (y * p.width) / size.width_mm];
  };
  const wall = async (page) => {
    await page.keyboard.press("2");
    await page.mouse.move(...(await at(page, 3000, 8000)));
    await page.mouse.down();
    await page.mouse.move(...(await at(page, 9000, 8000)), { steps: 5 });
    await page.mouse.up();
    await page.keyboard.press("Escape");
    await sleep(150);
  };
  const walls = async (room) => (await api.get(`/room-objects?room_id=${room.id}&limit=100`)).items.length;
  const offered = (page) => page.getByText("Go on with what you were drawing?").count();
  const unsaved = async (page) => (await page.getByText(/not saved/).allTextContents()).join(" ");
  const begin = async (path = "?edit=1") => {
    const room = await hall();
    const { page, ctx } = await t.open("admin", `/plan/${room.id}${path}`);
    await ready(page);
    await wall(page);
    return { room, page, ctx };
  };

  await t.step("an answer that never came", async () => {
    const { room, page } = await begin();
    // The first save is made, and its answer dropped on the way back.
    let first = true;
    await page.route("**/layout", async (r) => {
      if (!first) return r.continue();
      first = false;
      await r.fetch();
      await r.abort();
    });
    await page.keyboard.press("Control+s");
    const settled = await waitFor(async () => (await unsaved(page)) === "");
    await page.keyboard.press("Control+s");
    await sleep(800);
    await t.check("left: a save whose answer was lost is told as saved, and not made twice", settled && (await walls(room)) === 1, `${settled} ${await walls(room)} ${await unsaved(page)}`);
  });

  await t.step("an answer that came late", async () => {
    const { room, page } = await begin();
    // Neither the save's answer nor the plan can be read: the next press finds out first.
    let down = true;
    await page.route("**/layout", async (r) => {
      if (!down) return r.continue();
      await r.fetch();
      await r.abort();
    });
    await page.route(/\/(racks|room-objects)\?/, (r) => (down ? r.abort() : r.continue()));
    await page.keyboard.press("Control+s");
    await sleep(1200);
    down = false;
    await page.keyboard.press("Control+s");
    const settled = await waitFor(async () => (await unsaved(page)) === "");
    await t.check("left: a save tried again looks at the plan first", settled && (await walls(room)) === 1, `${settled} ${await walls(room)}`);
  });

  await t.step("two tabs", async () => {
    const { room, page, ctx } = await begin();
    const b = await another(ctx, room.id);
    await t.check("left: a drawing open in one tab is not offered in another", (await offered(b)) === 0);
    await page.bringToFront();
    await page.close({ runBeforeUnload: false });
    const c = await another(ctx, room.id);
    await t.check("left: once that tab is closed it is", (await offered(c)) === 1);
    await c.getByRole("button", { name: "Go on drawing" }).click();
    await sleep(300);
    // Nothing that another tab saves or leaves takes it away.
    await b.bringToFront();
    await b.reload();
    await ready(b);
    const none = (await offered(b)) === 0;
    await c.bringToFront();
    await c.close({ runBeforeUnload: false });
    const d = await another(ctx, room.id);
    await t.check("left: taken up and left again, it is offered again", none && (await offered(d)) === 1, `${none}`);
    await d.getByRole("button", { name: "Go on drawing" }).click();
    await sleep(300);
    await d.keyboard.press("Control+s");
    await waitFor(async () => (await unsaved(d)) === "");
    const e = await another(ctx, room.id);
    await t.check("left: once saved it is on the plan once, and offered no more", (await walls(room)) === 1 && (await offered(e)) === 0, `${await walls(room)}`);
  });

  await t.step("a tab that does not answer", async () => {
    const { room, page, ctx } = await begin();
    // Too busy to say that it has the drawing open, as one put to sleep is.
    const busy = page.evaluate(() => {
      const until = Date.now() + 4000;
      while (Date.now() < until);
    });
    const b = await another(ctx, room.id);
    const was = await offered(b);
    await b.getByRole("button", { name: "Go on drawing" }).click();
    await sleep(200);
    await b.keyboard.press("Control+s");
    await waitFor(async () => (await unsaved(b)) === "");
    await busy;
    await page.bringToFront();
    await page.keyboard.press("Control+s");
    const settled = await waitFor(async () => (await unsaved(page)) === "");
    await sleep(500);
    await t.check("left: a drawing taken over from a tab that was asleep is stored once", was === 1 && settled && (await walls(room)) === 1, `${was} ${settled} ${await walls(room)}`);
  });

  await t.step("someone else in the same browser", async () => {
    const { room, page, ctx } = await begin();
    await ctx.request.post(`${t.base}/api/v1/auth/login`, { data: { username: "bob", password: t.password } });
    // The line drops and comes back, and the page asks who is signed in.
    await t.server.stop();
    await t.server.start();
    await waitFor(async () => (await page.getByRole("button", { name: "Your account" }).innerText()).toLowerCase().includes("bob"), 12000);
    await sleep(800);
    const keys = await page.evaluate(() => Object.keys(localStorage).filter((k) => k.includes("plan.draft")).map((k) => k.split(".").slice(3, 4).join()));
    await t.check("left: the next person to sign in is not given the drawing", keys.length === 1 && (await offered(page)) === 0 && (await unsaved(page)) === "", `${keys} ${await unsaved(page)} room ${room.id}`);
  });

  await t.step("signed out while hidden", async () => {
    const { page, ctx } = await t.open("admin", "/devices");
    await ctx.addInitScript(() => Object.defineProperty(document, "visibilityState", { get: () => (window.shown ? "visible" : "hidden") }));
    const p = await ctx.newPage();
    await p.goto(`${t.base}/devices`);
    await p.locator("main").first().waitFor();
    await sleep(500);
    await page.bringToFront();
    await page.getByRole("button", { name: "Your account" }).click();
    await page.getByRole("button", { name: "Sign out" }).click();
    await page.getByRole("heading", { name: "Sign in" }).waitFor();
    await p.evaluate(() => ((window.shown = true), document.dispatchEvent(new Event("visibilitychange"))));
    await t.check("left: a tab woken after signing out elsewhere shows the sign-in page", await waitFor(() => p.getByRole("heading", { name: "Sign in" }).isVisible(), 8000));
  });

  // The last step, as the server is another one after it.
  await t.step("another installation", async () => {
    const { room, page, ctx } = await begin();
    await page.close({ runBeforeUnload: false });
    await t.server.stop();
    t.server.data += "-new";
    await t.server.start();
    const fresh = await setup(t.server);
    const s = await fresh.post("/sites", { name: "Other" });
    let r;
    for (let i = 0; i < room.id; i++) r = await fresh.post("/rooms", { site_id: s.id, name: `New ${i}`, ...size });
    await ctx.request.post(`${t.base}/api/v1/auth/login`, { data: { username: "admin", password: t.password } });
    const b = await another(ctx, r.id);
    await t.check("left: a room of the same number in another installation is offered nothing", r.id === room.id && (await offered(b)) === 0, `${r.id} ${room.id}`);
  });
}
