// Records what the demo's server answers to the pages: every page of the menu, and every page that one of those has
// a link to, is opened, and what it asked is kept. A new page is found by itself.
import { chromium } from "playwright";

// How many pages are opened at once: all of them ask one server, which has one thread.
const AT_ONCE = 6;

// How long an answer may take, in ms, before a visitor has the recorded one for as long as they changed nothing: in
// Firefox it takes several times as long as here.
const SLOW = 1000;

// How many pages of a list are turned: a visitor who turns one before the server is there waited for it.
const TURNS = 15;

// record gives the answers by path, the pages with what each asked first, when that was, what takes long, what is
// sent, and the devices that were read. header is the source of the header, whose menu has the pages (components/Header.tsx).
export async function record(address, header) {
  const started = Date.now();
  const browser = await chromium.launch();
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: "en-US", timezoneId: "UTC" });
  await context.addInitScript(() => {
    window.heardHere = [];
    window.waitsHere = 0;
    window.readsHere = [];
    let since = 0;
    window.dcimsumRecorder = {
      asked: (sent) => {
        window.waitsHere++;
        // Kept with the first page, as some of it is sent when this one goes.
        const first = window.opener ?? window;
        if (sent) (first.sentHere ??= new Set()).add(sent);
      },
      heard: (path, status, type, body) => {
        const b = new Uint8Array(body);
        let text = "";
        for (let i = 0; i < b.length; i += 0x8000) text += String.fromCharCode(...b.subarray(i, i + 0x8000));
        window.heardHere.push({ path, status, type, body: btoa(text) });
        window.waitsHere--;
      },
      // The first page alone keeps them, from the moment it hears of the server.
      told: (data) => {
        const e = JSON.parse(data);
        since ||= performance.now();
        const ms = Math.round(performance.now() - since);
        if (e.read && ms < 30_000) window.readsHere.push([ms, e.id]);
      },
    };
  });
  // The page that has the server; the others are windows of it.
  const first = await context.newPage();
  first.on("console", (m) => m.type() === "error" && console.error("record:", m.text()));
  await first.goto(address + "/");
  await first.waitForFunction(() => ["whole", "failed"].includes(window.dcimsumDemo.state().at), undefined, { timeout: 180_000 });
  const state = await first.evaluate(() => window.dcimsumDemo.state());
  if (state.at === "failed") throw new Error(`the server did not start: ${state.why}`);

  const answers = new Map();
  const visited = new Map();
  const base = new URL(address).pathname;
  const menu = [...header.matchAll(/\bto: "(\/[^"]*)"/g)].map((m) => m[1]);
  const read = async (page, path) => {
    await page.goto(address + path);
    // Until every question has its answer, nothing waits to be drawn, and nothing more is asked for a while.
    const settle = async () => {
      let had = -1;
      for (let quiet = 0, i = 0; quiet < 3; i++) {
        if (i > 240) throw new Error(`${path} is still waiting for something after a minute`);
        await page.waitForTimeout(250);
        const n = await page.evaluate(() => (window.waitsHere || document.querySelector(".splash, .skeleton") ? -1 : window.heardHere.length));
        quiet = n >= 0 && n === had ? quiet + 1 : 0;
        had = n;
      }
    };
    await settle();
    // What the page asks as it is opened, and then what the next pages of its list do.
    const asks = await page.evaluate(() => window.heardHere.map((a) => a.path));
    const links = await page.evaluate((b) => [...document.querySelectorAll("a[href]")].filter((a) => a.origin === location.origin && !a.hasAttribute("download")).map((a) => a.pathname).filter((p) => p.startsWith(b + "/") && !p.startsWith(b + "/api/")).map((p) => p.slice(b.length)), base);
    for (let i = 0; i < TURNS; i++) {
      const next = page.locator(".list-foot .pager-step").last();
      if (!(await next.count()) || (await next.isDisabled())) break;
      await next.click();
      await settle();
    }
    const heard = await page.evaluate(() => window.heardHere);
    for (const a of heard) if (a.status === 200 && !answers.has(a.path)) answers.set(a.path, { type: a.type, body: Buffer.from(a.body, "base64") });
    visited.set(path, [...new Set(asks)]);
    return links;
  };
  // Each of these goes from page to page. It is a window of the first one, and has its server.
  const windows = [];
  for (let i = 0; i < AT_ONCE; i++) windows.push((await Promise.all([context.waitForEvent("page"), first.evaluate(() => void window.open("about:blank"))]))[0]);
  // The menu leads to all but the screen on a wall, whose views ask for things of their own.
  let left = ["/", ...menu, "/display", ...["rooms", "monitor", "power"].map((v) => `/display?show=${v}`)];
  for (const last of [false, true]) {
    const found = new Set();
    const queue = [...new Set(left)].filter((p) => !visited.has(p));
    await Promise.all(
      windows.map(async (w) => {
        for (let p = queue.shift(); p !== undefined; p = queue.shift()) for (const l of await read(w, p)) found.add(l);
      }),
    );
    if (!last) left = [...found];
  }
  const at = Date.now();
  // What takes the server long is found by asking it once more, one after the other.
  const slow = [];
  for (const path of answers.keys()) {
    // One with a time in it is asked for in another way, and so is one that is sent.
    if (/=-?\d+h/.test(path) || !path.startsWith("/")) continue;
    const took = await first.evaluate(async (to) => {
      const from = performance.now();
      await (await fetch(to)).arrayBuffer();
      return performance.now() - from;
    }, `${base}/api/v1${path}`);
    if (took > SLOW) slow.push(path);
  }
  console.log(`record: the server takes long for ${slow.join(" ") || "nothing"}`);
  const reads = await first.evaluate(() => window.readsHere);
  console.log(`record: ${reads.length} devices read in the first half minute`);
  const sent = await first.evaluate(() => [...(window.sentHere ?? [])].sort());
  console.log(`record: ${visited.size} pages in ${Math.round((at - started) / 1000)} s`);
  await browser.close();
  return { answers, visited, at, slow, sent, reads };
}
