// The demo in Safari itself, on macOS or in the simulator of an iPhone, by the driver that comes with it. The other checks
// run in Safari's engine as Playwright builds it for Linux, which draws words in another way and has not all of its faults.
//
//   node test/ui/safari.mjs mac|iphone SITE OUT      SITE is the folder that scripts/demo.sh filled
//
// A page fails that does not come, has an error on it, scrolls sideways, or has a field or a button of which one line was
// not drawn. On the Mac so does one whose list has a head that shows what an earlier drawing left there: the page is
// photographed as it stands, drawn anew as a whole, and photographed again.
import { execFileSync, spawn } from "node:child_process";
import { mkdirSync, writeFileSync } from "node:fs";
import { serve } from "../../web/demo/serve.mjs";

const pages = ["", "plan/1", "racks", "racks/1", "power", "power?tab=racks", "devices", "devices/1", "monitor/os", "monitor/bmc", "issues", "cables", "ip", "drift", "clusters", "work", "alerts", "models", "spares", "users", "teams", "access", "settings", "audit", "account", "display"];

const [kind, folder, out] = process.argv.slice(2);
mkdirSync(out, { recursive: true });
const site = await serve(folder, "/dcimsum");
const port = 4599;
const drive = () => spawn("safaridriver", ["-p", String(port)], { stdio: ["ignore", "inherit", "inherit"] });
let driver = drive();
process.on("exit", () => driver.kill());
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

const ask = async (method, path, body) => {
  const r = await fetch(`http://127.0.0.1:${port}${path}`, { method, headers: { "Content-Type": "application/json" }, body: body === undefined ? undefined : JSON.stringify(body) });
  const { value } = await r.json();
  if (!r.ok) throw new Error(`${path.split("/").pop()}: ${value?.error} ${value?.message}`);
  return value;
};

// A simulator that is new has a balloon of Safari's own over the first page, once: its first session is only for that.
const phone = kind === "iphone";
const asked = phone ? { browserName: "Safari", platformName: "iOS", "safari:useSimulator": true, "safari:deviceType": "iPhone" } : { browserName: "Safari" };
let session;
let fresh = phone;
for (let i = 0; !session; i++) {
  try {
    const v = await ask("POST", "/session", { capabilities: { alwaysMatch: asked } });
    if (fresh) {
      fresh = false;
      await ask("POST", `/session/${v.sessionId}/url`, { url: site.address });
      await sleep(12000);
      await ask("DELETE", `/session/${v.sessionId}`);
      execFileSync("xcrun", ["simctl", "terminate", "booted", "com.apple.mobilesafari"], { stdio: "ignore" });
      await sleep(3000);
      continue;
    }
    session = `/session/${v.sessionId}`;
    console.log(kind, v.capabilities.browserVersion, v.capabilities.platformName, v.capabilities["safari:platformVersion"], v.capabilities["safari:deviceName"] ?? "");
  } catch (e) {
    // The simulator starts with the first session, and is not always up in the time that the driver gives it.
    if (i > 8) throw e;
    console.log(`no session yet: ${e.message}`);
    // On a machine that is slow it may have given up altogether.
    if (driver.exitCode !== null || driver.signalCode) driver = drive();
    await sleep(10000);
  }
}
const at = (path) => session + path;
await ask("POST", at("/timeouts"), { script: 30000, pageLoad: 120000 });
if (!phone) await ask("POST", at("/window/rect"), { x: 0, y: 0, width: 1440, height: 900 });
const run = (fn, ...args) => ask("POST", at("/execute/sync"), { script: `return (${fn}).apply(null, arguments)`, args });
const later = (fn, ...args) => ask("POST", at("/execute/async"), { script: `const done = arguments[arguments.length - 1]; (${fn}).apply(null, arguments).then(done, (e) => done(String(e)))`, args });
const photo = async (name) => {
  const png = await ask("GET", at("/screenshot"));
  writeFileSync(`${out}/${name}.png`, Buffer.from(png, "base64"));
  return png;
};
// The simulator takes minutes for what a Mac does in seconds: the demo's server runs in the page.
const until = async (fn, why, ms = phone ? 300000 : 90000) => {
  for (const end = Date.now() + ms; !(await run(fn).catch(() => false)); await sleep(150)) if (Date.now() > end) throw new Error(`waited for ${why}`);
};

// redraw has everything on the page drawn anew, where the window was scrolled to.
const redraw = () => {
  const root = document.getElementById("root");
  const y = scrollY;
  root.style.display = "none";
  root.offsetHeight;
  setTimeout(() => {
    root.style.display = "";
    scrollTo(0, y);
  }, 100);
};

// apart is how many points of the lists' heads differ between two photographs of the page. The browser has all that it takes
// to read them.
const apart = async (one, two) => {
  const read = async (png) => {
    const img = new Image();
    img.src = `data:image/png;base64,${png}`;
    await img.decode();
    const c = Object.assign(document.createElement("canvas"), { width: img.width, height: img.height });
    c.getContext("2d").drawImage(img, 0, 0);
    return c;
  };
  const [a, b] = [await read(one), await read(two)];
  const k = a.width / innerWidth;
  let n = 0;
  for (const head of document.querySelectorAll("main thead")) {
    const r = head.getBoundingClientRect();
    const [x, y, w, h] = [r.left, r.top, Math.min(r.right, innerWidth) - r.left, Math.min(r.bottom, innerHeight) - r.top].map((v) => Math.round(v * k));
    if (w <= 0 || h <= 0) continue;
    const [p, q] = [a, b].map((c) => c.getContext("2d").getImageData(x, y, w, h).data);
    for (let i = 0; i < p.length; i += 4) if (Math.abs(p[i] - q[i]) + Math.abs(p[i + 1] - q[i + 1]) + Math.abs(p[i + 2] - q[i + 2]) > 120) n++;
  }
  return n;
};

// cut is the fields and buttons of which a photograph has the upper line and not the lower one, or the other way round. The
// photograph of a phone has the phone's own bar over the page, as high as a mark in the page's corner tells.
const cut = async (png, bar) => {
  const img = new Image();
  img.src = `data:image/png;base64,${png}`;
  await img.decode();
  const c = Object.assign(document.createElement("canvas"), { width: img.width, height: img.height }).getContext("2d", { willReadFrequently: true });
  c.drawImage(img, 0, 0);
  const k = img.width / innerWidth;
  const point = (x, y) => c.getImageData(Math.round(x * k), Math.floor(y * k) + bar, 1, 1).data;
  // How far a line stands out from what is beside it, at the clearest of some places along it.
  const line = (r, y, beside) =>
    Math.max(
      ...[0.2, 0.35, 0.5, 0.65, 0.8].map((f) => {
        const [p, q] = [y, beside].map((v) => point(r.left + r.width * f, v));
        return Math.abs(p[0] - q[0]) + Math.abs(p[1] - q[1]) + Math.abs(p[2] - q[2]);
      }),
    );
  const out = [];
  for (const e of document.querySelectorAll("main .field, main .btn")) {
    const [r, s] = [e.getBoundingClientRect(), getComputedStyle(e)];
    if (s.borderTopStyle !== "solid" || s.borderBottomStyle !== "solid" || s.borderTopColor !== s.borderBottomColor || /^rgba.*, 0\)$|\/ 0\)$/.test(s.borderTopColor) || r.width < 20 || r.top < 60 || r.bottom > innerHeight - 90 || r.left < 0 || r.right > innerWidth) continue;
    const seen = (y) => e.contains(document.elementFromPoint(r.left + r.width / 2, y));
    if (!seen(r.top + 3) || !seen(r.bottom - 3)) continue;
    const [over, under] = [line(r, r.top + 0.5, r.top - 1.5), line(r, r.bottom - 0.5, r.bottom + 1.5)];
    if (Math.max(over, under) > 24 && Math.min(over, under) < Math.max(over, under) / 4) out.push(`${e.placeholder || e.getAttribute("aria-label") || e.textContent} (${over}, ${under})`);
  }
  return out;
};
const mark = (on) => {
  document.getElementById("corner")?.remove();
  if (on) document.body.append(Object.assign(document.createElement("i"), { id: "corner", style: "position:fixed;top:0;left:0;width:20px;height:20px;background:#f0f;z-index:9999" }));
};
const barOf = async (png) => {
  const img = new Image();
  img.src = `data:image/png;base64,${png}`;
  await img.decode();
  const c = Object.assign(document.createElement("canvas"), { width: 1, height: img.height }).getContext("2d");
  c.drawImage(img, -12, 0);
  const d = c.getImageData(0, 0, 1, img.height).data;
  for (let y = 0; y < img.height; y++) if (d[4 * y] > 200 && d[4 * y + 1] < 60 && d[4 * y + 2] > 200) return y;
  return -1;
};

let bad = 0;
let bar = -1;
for (const page of pages) {
  const name = page.replace(/\W+/g, "-") || "dashboard";
  const wrong = [];
  try {
    await ask("POST", at("/url"), { url: `${site.address}/${page}` });
    await until(() => document.querySelector("main h1, main svg"), "the page");
    await run(() => {
      window.wrongs = [];
      addEventListener("error", (e) => window.wrongs.push(e.message));
      addEventListener("unhandledrejection", (e) => window.wrongs.push(String(e.reason)));
    });
    await until(() => !document.querySelector(".skeleton, [aria-busy=true]"), "its data");
    await sleep(1500);
    if (bar < 0) {
      await run(mark, true);
      await sleep(500);
      bar = await later(barOf, await ask("GET", at("/screenshot")));
      if (bar < 0) throw new Error("the page's corner is not in its photograph");
      await run(mark, false);
      await sleep(500);
    }
    const one = await photo(name);
    const half = await later(cut, one, bar);
    if (half.length) wrong.push(`a line of these was not drawn: ${half}`);
    if (!phone) {
      await run(redraw);
      await sleep(1800);
      const left = await later(apart, one, await photo(`${name}-anew`));
      if (left !== 0) wrong.push(`the head of its list was not drawn right: ${left} points`);
    }
    const wide = await run(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    if (wide > 0) wrong.push(`wider than the window by ${wide} px`);
    wrong.push(...(await run(() => window.wrongs)));
  } catch (e) {
    wrong.push(e.message);
    await photo(`${name}-stopped`).catch(() => {});
  }
  if (wrong.length) bad++;
  console.log(`${wrong.length ? "FAIL" : "ok  "} ${name} ${wrong.join("; ")}`);
}
await ask("DELETE", session).catch(() => {});
console.log(`${pages.length - bad} of ${pages.length} pages are right`);
process.exit(bad ? 1 : 0);
