// Helpers for the flow tests: a fresh server for each file, a small API client beside the
// browser, and pages opened signed in. Run by run.mjs in a throwaway container (scripts/flows.sh);
// nothing here is meant for a machine anyone works on.
import { crc32, deflateSync } from "node:zlib";
import { spawn } from "node:child_process";
import { mkdirSync, openSync, readFileSync } from "node:fs";

export const password = "correct horse battery";
// cutOff is what WebKit makes an error of the page and no other browser does: a request that the page was
// left in the middle of.
export const cutOff = (e) => / due to access control checks\.$/.test(e.message);
export const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// Server is one dcimsum with a data folder of its own, so that one file's data and sessions
// never reach the next file's checks.
export class Server {
  constructor(name, port) {
    this.name = name;
    this.port = port;
    this.base = `http://127.0.0.1:${port}`;
    this.data = `/w/data/${name}`;
    this.proc = null;
  }
  // With collect it also sends alerts, for the flow that has a receiver of its own; env is what
  // that server is told besides.
  start({ collect = false, env = {} } = {}) {
    mkdirSync(this.data, { recursive: true });
    // No collection: the made-up devices cannot be reached, and a scheduled run that fails
    // halfway would change what a check reads.
    // Its output goes to a file of its own beside the pictures: the setup link it prints would
    // only clutter the test log, and a server error is looked for there.
    const log = openSync(`/w/out/server-${this.name}.log`, "a");
    this.proc = spawn("./dcimsum", ["serve", "--data", this.data, "--listen", `127.0.0.1:${this.port}`, "--log-level", "warn", ...(collect ? [] : ["--no-collect"])], {
      cwd: "/w",
      env: { ...process.env, ...env },
      stdio: ["ignore", log, log],
    });
    return this.up();
  }
  // up waits until the server answers: up to 20 s, as a cold container starts slowly.
  async up() {
    for (let i = 0; i < 200; i++) {
      try {
        if ((await fetch(this.base + "/api/v1/info")).ok) return;
      } catch {}
      await sleep(100);
    }
    throw new Error(`the server of ${this.name} did not start`);
  }
  async stop() {
    if (!this.proc || this.proc.exitCode !== null) return;
    const done = new Promise((r) => this.proc.once("exit", r));
    this.proc.kill("SIGTERM");
    // A server that does not stop in 10 s is killed: the next file must not wait on it.
    const timer = setTimeout(() => this.proc.kill("SIGKILL"), 10000);
    await done;
    clearTimeout(timer);
  }
  setupCode() {
    return readFileSync(`${this.data}/setup-code`, "utf8").trim();
  }
}

// Api is a client with a session cookie, for setting data up and reading what the server holds
// beside what the page shows.
export class Api {
  constructor(base, cookie, csrf) {
    this.base = base;
    this.cookie = cookie;
    this.csrf = csrf;
  }
  async req(method, path, body, headers = {}) {
    const r = await fetch(this.base + "/api/v1" + path, {
      method,
      headers: { Cookie: this.cookie, "X-CSRF-Token": this.csrf, "Content-Type": "application/json", ...headers },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    const text = await r.text();
    let data = null;
    try {
      data = text ? JSON.parse(text) : null;
    } catch {
      data = text;
    }
    return { status: r.status, data };
  }
  async ok(method, path, body, headers) {
    const r = await this.req(method, path, body, headers);
    if (r.status >= 300) throw new Error(`${method} ${path}: ${r.status} ${JSON.stringify(r.data)}`);
    return r.data;
  }
  get(p) {
    return this.ok("GET", p);
  }
  post(p, b) {
    return this.ok("POST", p, b ?? {});
  }
  put(p, b, version) {
    return this.ok("PUT", p, b, version ? { "If-Match": `"${version}"` } : {});
  }
  del(p, version) {
    return this.ok("DELETE", p, undefined, version ? { "If-Match": `"${version}"` } : {});
  }
}

// login signs in over the API and gives a client with that session.
export async function login(base, username, pw = password) {
  const r = await fetch(base + "/api/v1/auth/login", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ username, password: pw }) });
  if (!r.ok) throw new Error(`login ${username}: ${r.status}`);
  const cookie = r.headers.getSetCookie()[0].split(";")[0];
  return new Api(base, cookie, (await r.json()).csrf);
}

// setup walks the first run through the API: the admin "admin", an installation, empty data.
export async function setup(server) {
  const r = await fetch(server.base + "/api/v1/setup/admin", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code: server.setupCode(), username: "admin", display_name: "Avery Admin", password, locale: "en" }),
  });
  if (!r.ok) throw new Error(`setup admin: ${r.status} ${await r.text()}`);
  const api = new Api(server.base, r.headers.getSetCookie()[0].split(";")[0], (await r.json()).csrf);
  await api.put("/setup/install", { name: "Test", timezone: "UTC" });
  await api.post("/setup/finish", { start: "empty" });
  return api;
}

// user makes a person of a role and signs them in over the API.
export async function user(api, username, role) {
  await api.post("/users", { username, display_name: "", password, role, locale: "en" });
  return login(api.base, username);
}

// device is a device as the API takes it, every field given, for the made-up rows of a test.
export function device(name, extra = {}) {
  return {
    name,
    kind: "server",
    status: "active",
    role_id: null,
    tags: [],
    description: "",
    rack_id: null,
    position_u: null,
    height_u: 1,
    face: "front",
    full_depth: true,
    bays: 1,
    bay: 1,
    host_ip: null,
    ssh_port: 22,
    access_path_id: null,
    bmc_address: null,
    bmc_protocol: "none",
    bmc_tls: "pin",
    bmc_access_path_id: null,
    collect_enabled: true,
    collect_interval_min: null,
    recorded_manufacturer: "",
    recorded_model: "",
    recorded_serial: "",
    recorded_hostname: "",
    asset_tag: "",
    ...extra,
  };
}

// place makes a site, a room and a rack, which most device checks need.
export async function place(api) {
  const site = await api.post("/sites", { name: "S1" });
  const room = await api.post("/rooms", { site_id: site.id, name: "R1", width_mm: 6000, depth_mm: 6000, tile_mm: 600 });
  const rack = await api.post("/racks", { room_id: room.id, name: "RK1", x_mm: 600, y_mm: 600, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" });
  return { site, room, rack };
}

// png is a picture as a PNG file: white paper with a black line round it and a cross in it, as a
// drawing of a room has, or with paint(x, y) giving the [red, green, blue] of each point.
export function png(w, h, paint) {
  const line = Math.max(2, Math.round(w / 200));
  const on = (v, at) => Math.abs(v - at) < line;
  paint ??= (x, y) => (x < line || y < line || x >= w - line || y >= h - line || on(x, w / 4) || on(y, h / 2) ? [0, 0, 0] : [255, 255, 255]);
  const rows = Buffer.alloc(h * (1 + w * 3));
  for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) rows.set(paint(x, y), y * (1 + w * 3) + 1 + x * 3);
  const chunk = (type, data) => {
    const body = Buffer.concat([Buffer.from(type, "latin1"), data]);
    const out = Buffer.alloc(body.length + 8);
    out.writeUInt32BE(data.length, 0);
    body.copy(out, 4);
    out.writeUInt32BE(crc32(body), body.length + 4);
    return out;
  };
  const head = Buffer.alloc(13);
  head.writeUInt32BE(w, 0);
  head.writeUInt32BE(h, 4);
  // Eight bits each of red, green and blue.
  head.set([8, 2, 0, 0, 0], 8);
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk("IHDR", head), chunk("IDAT", deflateSync(rows)), chunk("IEND", Buffer.alloc(0))]);
}

// focusInfo says where the keyboard focus is: a short description of the element, and whether
// it is inside sel.
export async function focusInfo(page, sel) {
  return page.evaluate((sel) => {
    const a = document.activeElement;
    const box = sel ? document.querySelector(sel) : null;
    const label = a?.getAttribute("aria-label");
    const desc = a ? `${a.tagName.toLowerCase()}${label ? `[${label}]` : ""} "${(a.textContent || a.value || "").trim().slice(0, 30)}"` : "none";
    return { desc, inside: box ? box.contains(a) : null, tag: a?.tagName.toLowerCase() ?? "" };
  }, sel);
}

// waitFor polls fn until it gives a true value or ms pass, and gives the last value: checks of
// what a page shows after an event or an answer wait for it without a fixed sleep.
export async function waitFor(fn, ms = 10000) {
  const end = Date.now() + ms;
  let v;
  do {
    v = await fn();
    if (v) return v;
    await sleep(100);
  } while (Date.now() < end);
  return v;
}

// still is where a thing stands once it stands: the same place at three looks one after the other. A busy machine draws
// so few frames of a glide that it is where it was at two.
export async function still(locator, ms = 4000) {
  let was = "";
  let times = 0;
  return waitFor(async () => {
    const box = await locator.boundingBox();
    const now = JSON.stringify(box);
    times = box && now === was ? times + 1 : 0;
    was = now;
    return times > 1 && box;
  }, ms);
}

// press is the mouse on the middle of a thing, once nothing lies over it. A click of Playwright that finds something there
// tries again and moves the window for it, so what is asked where the window stands takes this one.
export async function press(page, locator) {
  await waitFor(() =>
    locator.evaluate((e) => {
      const b = e.getBoundingClientRect();
      return e.contains(document.elementFromPoint(b.left + b.width / 2, b.top + b.height / 2));
    }),
  );
  const b = await locator.boundingBox();
  await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
}

// flick drags from one point to another and lets go in the same breath as the last step, as a quick hand does on a
// busy machine: nothing is drawn in between, and what is held has to end where the hand did all the same.
export async function flick(page, from, to) {
  await page.evaluate(() => addEventListener("pointerdown", (e) => (window.heldBy = [e.target, e.pointerId]), { capture: true, once: true }));
  await page.mouse.move(...from);
  await page.mouse.down();
  await page.mouse.move((from[0] + to[0]) / 2, (from[1] + to[1]) / 2, { steps: 4 });
  await sleep(100);
  await page.evaluate(([clientX, clientY]) => {
    const [el, pointerId] = window.heldBy;
    const at = { pointerId, pointerType: "mouse", isPrimary: true, bubbles: true, cancelable: true, clientX, clientY };
    el.dispatchEvent(new PointerEvent("pointermove", { ...at, buttons: 1 }));
    el.dispatchEvent(new PointerEvent("pointerup", at));
  }, to);
  await page.mouse.move(...to);
  await page.mouse.up();
}

// keepMine answers the question of a save that somebody else was before, where it is asked: what each of the two changed of
// something else goes together by itself.
export async function keepMine(page) {
  const mine = page.getByRole("alertdialog").getByRole("button", { name: "Keep my changes" });
  if (await waitFor(() => mine.isVisible(), 1500)) await mine.click();
}
