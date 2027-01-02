// The flow tests: what a person does on the pages, in a real browser against a real server,
// with the result read back from the server. Each file in this folder (but lib.mjs and this one)
// is one area; it gets a server of its own with a fresh data folder, set up through the API
// unless the file says `export const fresh = true` (the first run itself is tested there).
//
// A file exports `default async function (t)`. t.check(name, ok, detail) records one check and
// goes on, so that one run shows every failure at once; t.step(name, fn) runs a part and turns
// what it throws into a failed check of that name. A failed check leaves a picture of the page
// it was on in /w/out.
//
// Run by scripts/flows.sh; FLOWS=forms,layers runs only the files whose names contain those, and
// PART=1/2 every second one of what is left, from the first. SLOW=1 has every answer of the API come late and
// in another order than it was asked for, as on a bad line: what a page takes once and too early is found so.
// Another number is another order. CPU=4 has Chromium compute four times slower, as the machines of the CI do at times:
// a check that asks too early fails then, and here rather than there. BROWSER=firefox or webkit (what Safari is made
// of) takes that one, not Chromium.
// AGAIN=1 runs an area with a failed check once more, from an empty folder: what passes then is told as ONCE and
// does not fail the run. That is for the CI alone, whose machines are slow. Here a ONCE is read like a FAIL: the
// rack that was put down short of where it had been dragged was one.
import { mkdirSync, readdirSync, writeFileSync } from "node:fs";
import * as playwright from "playwright";
import { Server, cutOff, setup, sleep, password } from "./lib.mjs";

const out = "/w/out";
mkdirSync(out, { recursive: true });
const only = (process.env.FLOWS || "").split(",").filter(Boolean);
const [part, parts] = (process.env.PART || "1/1").split("/").map(Number);
if (!(part >= 1 && part <= parts)) throw new Error(`PART=${process.env.PART} is not one such as 1/2`);
const files = readdirSync(new URL(".", import.meta.url))
  .filter((f) => f.endsWith(".mjs") && f !== "lib.mjs" && f !== "run.mjs")
  .filter((f) => !only.length || only.some((o) => f.includes(o)))
  .sort()
  .filter((_, i) => i % parts === part - 1);

// late is by how much an answer comes late: the same for one address in one run, up to 700 ms.
const slow = Number(process.env.SLOW || 0);
const late = (url) => {
  let h = 2166136261 ^ slow;
  for (const c of url.replace(/^https?:\/\/[^/]+/, "")) h = Math.imul(h ^ c.charCodeAt(0), 16777619);
  return (h >>> 0) % 700;
};

const kind = process.env.BROWSER || "chromium";
const cpu = Number(process.env.CPU || 1);
if (!(cpu >= 1) || (cpu > 1 && kind !== "chromium")) throw new Error(`CPU=${process.env.CPU} is not one such as 4, or not for ${kind}`);
// With the scroll bars that a person has: hidden, as they are by default, one that should not be there was seen by nobody.
// Each area has a browser of its own: one that ends by itself takes nothing with it but the area it was in, which is run
// again in another.
const launch = () => playwright[kind].launch(kind === "chromium" ? { ignoreDefaultArgs: ["--hide-scrollbars"] } : {});
const results = [];
const once = [];
const started = Date.now();

for (const [i, file] of files.entries()) {
  let mine = await run(file, i, "");
  if (process.env.AGAIN === "1" && mine.some((r) => !r.ok)) {
    const second = await run(file, i + files.length, "-again");
    const still = new Set(second.filter((r) => !r.ok).map((r) => r.name));
    once.push(...mine.filter((r) => !r.ok && !still.has(r.name)));
    mine = second;
  }
  results.push(...mine);
}

// run runs one area on a server of its own, and gives what it checked.
// scrollsPromise has the methods that scroll give a promise back, as Chrome does from 150 on and the others are to: React
// took what an effect gave back for what undoes it, and called the promise.
function scrollsPromise() {
  for (const [on, names] of [[Element.prototype, ["scroll", "scrollTo", "scrollBy", "scrollIntoView"]], [window, ["scroll", "scrollTo", "scrollBy"]]])
    for (const name of names) {
      const was = on[name];
      on[name] = function (...asked) {
        return Promise.resolve(was.apply(this, asked));
      };
    }
}

async function run(file, i, turn) {
  const area = file.replace(/\.mjs$/, "");
  const results = [];
  const mod = await import(`./${file}`);
  // A port of its own as well: a server still stopping cannot hold the next one's.
  const server = new Server(area + turn, 8741 + i);
  const browser = await launch();
  const pages = [];
  const t = {
    area,
    base: server.base,
    server,
    browser,
    pages,
    kind,
    password,
    api: null,
    // open signs a browser context in and opens path; the page's own errors are kept on it. The lists have fifty rows on a
    // page and the long pages all of their parts, whatever the window; with fit they are as they are at first: a page of a
    // list as long as the window has room for, and one part at a time.
    async open(username, path = "/", opts = {}) {
      // In Safari the scroll bar is no part of the width that the styles ask for: 1280 there is as 1268 in the others.
      const asked = { viewport: { width: kind === "webkit" ? 1292 : 1280, height: 800 }, locale: "en-US", colorScheme: "light", timezoneId: "UTC", ...opts.ctx };
      // Firefox has no phone to pretend to be: there it is a small window with a touch screen.
      if (kind === "firefox") delete asked.isMobile;
      const ctx = await browser.newContext(asked);
      // A test that reads an answer on its way may be at it as the page is closed, and is then not to stop the run.
      const close = ctx.close.bind(ctx);
      ctx.close = async (...how) => {
        for (const from of [...ctx.pages(), ctx]) await from.unrouteAll({ behavior: "ignoreErrors" });
        return close(...how);
      };
      await ctx.addInitScript(scrollsPromise);
      if (!opts.fit)
        await ctx.addInitScript(() => {
          try {
            if (localStorage.getItem("dcimsum.rows") === null) localStorage.setItem("dcimsum.rows", "50");
            if (localStorage.getItem("dcimsum.parts") === null) localStorage.setItem("dcimsum.parts", "all");
          } catch {}
        });
      if (username) {
        const r = await ctx.request.post(server.base + "/api/v1/auth/login", { data: { username, password: opts.password ?? password } });
        if (!r.ok()) throw new Error(`browser login ${username}: ${r.status()}`);
      }
      if (slow) {
        // Not the stream of events, which has no end to wait for.
        await ctx.route((url) => url.pathname.includes("/api/v1/") && !url.pathname.endsWith("/events"), async (route) => {
          if (route.request().method() !== "GET") return route.fallback();
          await new Promise((r) => setTimeout(r, late(route.request().url())));
          await route.fallback().catch(() => {});
        });
      }
      const page = await ctx.newPage();
      if (cpu > 1) await (await ctx.newCDPSession(page)).send("Emulation.setCPUThrottlingRate", { rate: cpu });
      // Firefox gives up on an address that is asked for while the page is still going to another.
      const goto = page.goto.bind(page);
      page.goto = async (url, o) => {
        for (let left = 3; ; left--) {
          try {
            return await goto(url, o);
          } catch (e) {
            if (!left || !/NS_BINDING_ABORTED|NS_ERROR_FAILURE/.test(e.message)) throw e;
            await sleep(300);
          }
        }
      };
      page.errors = [];
      page.on("pageerror", (e) => cutOff(e) || page.errors.push(e.message));
      pages.push(page);
      await page.goto(server.base + path);
      return { ctx, page };
    },
    async check(name, ok, detail = "") {
      results.push({ area, name, ok: !!ok, detail });
      console.log(`${ok ? "PASS" : "FAIL"} ${area}: ${name}${detail ? ` (${detail})` : ""}`);
      if (!ok) await picture(name);
    },
    async step(name, fn) {
      const before = pages.length;
      try {
        await fn();
      } catch (e) {
        // Fingers and paper are Playwright's in Chromium only.
        if (kind !== "chromium" && /only (available|supported) (in|for) (Headless )?Chromium/.test(e.message)) return console.log(`SKIP ${area}: ${name}, which only Chromium can be told to do`);
        // With where it was, when it is a fault of the flow itself and not of the page.
        const at = /flows\/([a-z0-9]+\.mjs:\d+)/.exec(e.stack ?? "")?.[1];
        await t.check(name, false, `threw${at ? ` at ${at}` : ""}: ${String(e.message || e).split("\n")[0]}`);
      }
      // A page that fell over catches its own fault and says so, and no error of it reaches the window.
      for (const p of pages.filter((p) => !p.isClosed())) {
        const why = await p.evaluate(() => document.querySelector("[data-broken]")?.textContent).catch(() => undefined);
        if (why && !p.fell) await t.check(`${name}: no page falls over`, !(p.fell = true), `${p.url()}: ${why.slice(0, 200)}`);
      }
      // Firefox takes some 160 MB for a window where nothing but the processor draws. Where the steps share no window
      // (export const apart), those of a step are closed with it: twenty of them were more than the container has.
      if (mod.apart) for (const p of pages.slice(before)) await p.context().close().catch(() => {});
    },
  };
  // picture keeps what the last page opened looked like when a check failed.
  async function picture(name) {
    const page = pages.filter((p) => !p.isClosed()).at(-1);
    if (!page) return;
    await page.screenshot({ path: `${out}/${area}${turn}-${name.replace(/[^a-z0-9]+/gi, "-")}.png` }).catch(() => {});
  }
  const t0 = Date.now();
  try {
    await server.start();
    if (!mod.fresh) t.api = await setup(server);
    await mod.default(t);
  } catch (e) {
    await t.check("file ran to its end", false, String(e.stack || e).split("\n").slice(0, 3).join(" | "));
  } finally {
    for (const p of pages) await p.context().close().catch(() => {});
    await browser.close().catch(() => {});
    await server.stop();
  }
  console.log(`---- ${area}: ${((Date.now() - t0) / 1000).toFixed(1)} s`);
  return results;
}

const failed = results.filter((r) => !r.ok);
writeFileSync(`${out}/results.json`, JSON.stringify(results, null, 2));
console.log(`flows: ${results.length - failed.length} passed, ${failed.length} failed, in ${((Date.now() - started) / 1000).toFixed(0)} s`);
for (const f of once) console.log(`  ONCE ${f.area}: ${f.name}${f.detail ? ` (${f.detail})` : ""}`);
for (const f of failed) console.log(`  FAIL ${f.area}: ${f.name}${f.detail ? ` (${f.detail})` : ""}`);
process.exit(failed.length || !results.length ? 1 : 0);
