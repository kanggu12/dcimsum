// What a visitor of the demo does, on the site as scripts/demo.sh built it and as GitHub Pages serves it: below a
// path, with no headers of its own and no server but for files. Run by scripts/demotest.sh in a throwaway container.
//
// Every page that the site was recorded with is opened twice: with the recorded answers alone, which is what a
// visitor sees at first, and with the server in the browser. So a page or an operation that no longer works there
// fails here, and none has to be named.
import { existsSync, mkdirSync, readFileSync, readdirSync, writeFileSync } from "node:fs";
import * as playwright from "playwright";
import { cutOff, sleep, waitFor as within } from "./flows/lib.mjs";
import { serve } from "./serve.mjs";

const out = "/w/out";
mkdirSync(out, { recursive: true });
const kind = process.env.BROWSER || "chromium";
// Firefox runs the server five times slower than the others, and by far more where it has two processors.
const waitFor = (fn, ms = 4000) => within(fn, kind === "firefox" ? 6 * ms : ms);
const site = process.env.SITE || "site";
const base = "/dcimsum";
const pages = await serve(site, base);
const browser = await playwright[kind].launch();
const results = [];
const only = (process.env.ONLY || "").split(",").filter(Boolean);
let last;

async function check(name, ok, detail = "") {
  results.push({ name, ok: !!ok, detail });
  console.log(`${ok ? "PASS" : "FAIL"} ${name}${detail ? ` (${detail})` : ""}`);
  if (!ok) await last?.screenshot({ path: `${out}/${name.replace(/[^a-z0-9]+/gi, "-").slice(0, 80)}.png` }).catch(() => {});
}
async function step(name, fn) {
  if (only.length && !only.some((o) => name.includes(o))) return;
  try {
    await fn();
  } catch (e) {
    const at = /demo\.mjs:\d+/.exec(e.stack ?? "")?.[0];
    await check(name, false, `threw at ${at}: ${String(e.message || e).split("\n")[0]}`);
  }
}

// visit is a browser that was never here. What goes wrong on its pages is kept, and so is every request that is not
// for a file of the site: of the server's, or to anywhere else.
async function visit({ server = true, ...ctx } = {}) {
  const asked = { viewport: { width: 1280, height: 800 }, locale: "en-US", colorScheme: "dark", timezoneId: "Asia/Seoul", acceptDownloads: true, ...ctx };
  if (kind === "firefox") delete asked.isMobile;
  const c = await browser.newContext(asked);
  const wrong = [];
  c.on("request", (r) => {
    const u = new URL(r.url());
    if (["data:", "blob:"].includes(u.protocol)) return;
    if (u.origin !== new URL(pages.address).origin || u.pathname.startsWith(`${base}/api/`)) wrong.push(`asked for ${r.url()}`);
  });
  c.on("page", (p) => {
    last = p;
    p.on("pageerror", (e) => cutOff(e) || wrong.push(e.message));
    // An address without a file is answered with a 404 and the app. The others are of a page that was left while it
    // still loaded something: a font in Firefox, and where the server is not to come, that and what belongs to it. How a
    // page makes room for the keys of a phone is a word that WebKit does not know yet, and says so.
    const known = server ? /status of 404|download failed .* status=2152398850|^Viewport argument key/ : /status of 404|download failed .* status=2152398850|^Viewport argument key|^the demo's server:|access control checks|NS_BINDING_ABORTED/;
    p.on("console", (m) => (m.type() === "error" || /Content.Security.Policy|level=(WARN|ERROR)/.test(m.text())) && !known.test(m.text()) && wrong.push(m.text()));
  });
  // Without its file the server never comes, and the pages have the recorded answers alone.
  if (!server) await c.route("**/server.wasm.xz", () => {});
  const page = await c.newPage();
  const open = (path) => page.goto(pages.address + path);
  // drawn is whether the page is there, with nothing that waits and no failure on it.
  const drawn = (p = page, ms = 20000) => waitFor(() => p.evaluate(() => !!document.querySelector("main h1, main [data-screen], .dock-pane") && !document.querySelector(".splash, .skeleton")).catch(() => false), ms);
  // The weeks before take Firefox a minute, and several on a machine with two processors; the pages have the recorded
  // answers until then.
  const up = (at = "whole") => page.waitForFunction((a) => [a, "whole", "failed"].includes(window.dcimsumDemo.state().at), at, { timeout: 900_000 });
  const ask = (path, init) => page.evaluate(([p, i]) => fetch(p, i).then(async (r) => ({ status: r.status, body: await r.text() })), [`${base}/api/v1${path}`, init]);
  return { c, page, open, drawn, up, ask, wrong };
}

// The pages the site has a file for.
const files = (readdirSync(site, { recursive: true })).filter((f) => f.endsWith(".html") && f !== "404.html").sort();
const paths = files.map((f) => (f === "index.html" ? "/" : `/${f.slice(0, -5)}`));
// Chromium opens all of them; the others one of each kind, as they share all but the engine.
const some = kind === "chromium" ? paths : [...new Map(paths.map((p) => [p.replace(/\d+/, "N"), p])).values()];
const failure = (p) => p.evaluate(() => [...document.querySelectorAll("main .dot-bad + *, main [role=alert]")].map((e) => e.textContent).filter((x) => /not responding|internal error|not found|went wrong/i.test(x)).join(" | "));

await step("the first page", async () => {
  const v = await visit({ server: false });
  const t0 = Date.now();
  const res = await v.open("/");
  await check("first: the page is there with the example before the server is", (await v.drawn()) && res.status() === 200, `${Date.now() - t0} ms`);
  const text = await v.page.locator("main").innerText();
  await check("first: it has the racks and the devices of the example", /110|devices/i.test(text) && (await v.page.locator('main a[href*="/racks/"]').count()) > 5);
  // What the site was recorded with is as old as the site; to the page it is of now.
  const seen = JSON.parse((await v.ask("/devices?sort=name&limit=50&offset=0")).body).items;
  const newest = Math.max(...seen.map((d) => Date.parse(d.observed?.ssh_seen_at ?? 0)));
  await check("first: the times are near now", Math.abs(Date.now() - newest) < 15 * 60_000, new Date(newest).toISOString());
  const bar = await v.page.evaluate(() => [...document.querySelector("header > div:last-of-type").children].map((e) => `${e.tagName} ${Math.round(e.getBoundingClientRect().width)}`).join(", "));
  await check("first: the name is whole beside the demo's own button", await v.page.locator("header a .truncate").first().evaluate((e) => {
    // To a part of a pixel, as a browser ends a line in "..." for less than one.
    const r = document.createRange();
    r.selectNodeContents(e);
    return r.getBoundingClientRect().width <= e.getBoundingClientRect().width + 0.01;
  }), bar);
  await v.page.screenshot({ path: `${out}/first.png` });
  await check("first: it says that it is the demo", await v.page.getByRole("button", { name: "Demo", exact: true }).isVisible());
  await v.page.getByRole("button", { name: "Demo", exact: true }).click();
  await check("first: with the way to install it", (await v.page.getByRole("link", { name: "Install dcimsum" }).getAttribute("href")) === "https://github.com/kanggu12/dcimsum#quick-start");
  // What a chat shows of a link to it, by an address that leads there from anywhere.
  const card = await v.page.locator('meta[property="og:image"]').getAttribute("content");
  const drawnCard = await v.page.evaluate(async (path) => { const i = new Image(); i.src = path; await i.decode().catch(() => {}); return [i.naturalWidth, i.naturalHeight]; }, new URL(card).pathname);
  await check("first: a link to it has a picture", card === `https://kanggu12.github.io${base}/card.png` && drawnCard.join() === "1280,640", `${card} ${drawnCard}`);
  await check("first: and that the server is still coming", await v.page.getByText(/server is still loading/).isVisible());
  await check("first: nothing goes wrong and nothing is asked of anywhere else", !v.wrong.length, v.wrong.join(" | "));
  await v.c.close();
});

await step("every page without the server", async () => {
  const v = await visit({ server: false });
  const bad = [];
  for (const p of some) {
    const res = await v.open(p);
    const ok = await v.drawn(v.page, 8000);
    const said = await failure(v.page);
    if (!ok || res.status() !== 200 || said) {
      bad.push(`${p}: ${ok ? "" : "waits for something that was not recorded "}${res.status()} ${said}`);
      await v.page.screenshot({ path: `${out}/recorded${p.replaceAll("/", "-")}.png` });
    }
  }
  await check(`recorded: ${some.length} pages are whole without the server`, !bad.length && some.length > 40, bad.join(" | "));
  await check("recorded: nothing goes wrong on them", !v.wrong.length, [...new Set(v.wrong)].slice(0, 8).join(" | "));
  await v.c.close();
});

await step("every page with the server", async () => {
  const v = await visit();
  await v.open("/");
  await v.up();
  await check("server: it starts in the browser", (await v.page.evaluate(() => window.dcimsumDemo.state().at)) === "whole", await v.page.evaluate(() => window.dcimsumDemo.state().why ?? ""));
  // The recorded answers are of the same things: a link that was pressed before the server came leads to the same after.
  const folder = readdirSync(site).find((f) => f.startsWith("demo-"));
  const recorded = JSON.parse(/RECORDED = (\{.*\});/.exec(readFileSync(`${site}/${folder}/page.js`, "utf8"))[1]).asked;
  const ids = (body) => JSON.stringify((JSON.parse(body).items ?? []).map((i) => [i.id, i.name]).sort());
  const other = [];
  for (const path of ["/racks", "/rooms", "/devices?sort=name&limit=50&offset=0", "/cables?limit=50&offset=0", "/clusters", "/users", "/spares?limit=5000"]) {
    const i = recorded.indexOf(path);
    const [was, is] = [i < 0 ? "" : readFileSync(`${site}/${folder}/answers/${i}.json`, "utf8"), await v.ask(path)];
    if (i < 0 || is.status !== 200 || ids(was) !== ids(is.body)) other.push(path);
  }
  await check("server: it has what was recorded, under the same ids", !other.length, other.join(" "));
  const bad = [];
  // A window of the first page has its server, so that it is not started for each.
  const [w] = await Promise.all([v.c.waitForEvent("page"), v.page.evaluate(() => void window.open("about:blank"))]);
  for (const p of some) {
    await w.goto(pages.address + p);
    // Firefox runs the server several times slower than the others.
    const ok = await v.drawn(w, 40000);
    const said = ok ? await failure(w) : "";
    if (!ok || said) {
      bad.push(`${p}: ${said || "not drawn"}`);
      await w.screenshot({ path: `${out}/live${p.replaceAll("/", "-")}.png` });
    }
  }
  await check(`server: ${some.length} pages are whole`, !bad.length, bad.join(" | "));
  // A day is asked for in steps of five minutes: with fewer readings than that every line was a row of dots.
  const cn = JSON.parse((await v.ask("/devices?q=cn001&limit=1")).body).items[0];
  const day = JSON.parse((await v.ask(`/devices/${cn.id}/graph?hours=24&metric=cpu.busy,memory.used`)).body);
  const lines = day.lines ?? [];
  const gaps = lines.map((x) => x.avg.filter((v) => v === null).length / x.avg.length);
  await check("server: a day's graph has no gaps between its readings", lines.length === 2 && Math.max(...gaps) < 0.1, `${lines.length} lines of ${cn.name}, ${gaps.map((g) => g.toFixed(2)).join(" ")}`);
  await check("server: looking at them changes nothing", !(await v.page.evaluate(() => window.dcimsumDemo.changed())));
  await check("server: nothing goes wrong on them", !v.wrong.length, [...new Set(v.wrong)].slice(0, 8).join(" | "));
  await v.c.close();
});

// The overview is at the path of the site with a stroke at its end or without, by how it was come to: it is one page.
await step("back on the front page", async () => {
  const v = await visit({ server: false });
  await v.page.goto(pages.address + "/");
  await v.drawn();
  await sleep(1500);
  await v.page.locator("header nav a", { hasText: "Power" }).first().click();
  await v.page.getByRole("heading", { name: "Power", exact: true }).waitFor();
  await sleep(800);
  await v.page.evaluate(() => {
    window.__held = 0;
    const look = () => ((window.__held += document.querySelectorAll("main .figure[data-held]").length), requestAnimationFrame(look));
    look();
  });
  await v.page.locator("header nav a", { hasText: "Dashboard" }).first().click();
  await v.page.locator("main .figure").first().waitFor();
  await sleep(600);
  await check("back: its figures can be read at once", (await v.page.evaluate(() => window.__held)) === 0, String(await v.page.evaluate(() => window.__held)));
  await v.page.context().close();
});

await step("a change", async () => {
  const other = await visit();
  await other.open("/racks");
  await other.drawn();
  // Asked for at once: it waits until the server is there.
  const racks = JSON.parse((await other.ask("/racks")).body).items;
  const rack = JSON.parse((await other.ask(`/racks/${racks[0].id}`)).body);
  await other.c.close();
  // A visitor whose line is slow: the server's file is seconds away when something is changed.
  const v = await visit();
  await v.c.route("**/server.wasm.xz", async (r) => {
    await new Promise((ok) => setTimeout(ok, 8000));
    await r.continue().catch(() => {});
  });
  await v.open(`/racks/${rack.id}`);
  await v.drawn();
  await v.page.getByRole("button", { name: "Edit rack" }).click();
  const name = v.page.getByRole("dialog").getByLabel("Name", { exact: true });
  await name.fill("DEMO-1");
  await v.page.getByRole("dialog").getByRole("button", { name: "Save", exact: true }).click();
  // Over the form whose buttons are grey until then.
  const waits = v.page.getByRole("status").filter({ hasText: /demo's server is (still loading|starting)/ });
  await check("change: what it waits for is said over the page", await waitFor(() => waits.isVisible(), 5000));
  await v.page.waitForTimeout(600);
  await v.page.screenshot({ path: `${out}/change-waits.png` });
  await check("change: one made before the server is there is saved once it is", await waitFor(() => v.page.getByRole("heading", { name: "DEMO-1" }).isVisible(), 90_000));
  await check("change: and the note is gone with it", await waitFor(async () => !(await waits.count()), 5000));
  await v.page.locator('a[href$="/racks"]').first().click();
  await check("change: the other pages have it", await waitFor(() => v.page.getByText("DEMO-1").first().isVisible(), 10_000));
  await v.up("ready");
  await v.page.reload();
  await v.drawn();
  await check("change: it is gone after a reload", !(await v.page.getByText("DEMO-1").count()) && (await v.page.getByText(rack.name, { exact: true }).count()) > 0);
  await check("change: nothing goes wrong", !v.wrong.length, v.wrong.join(" | "));
  await v.c.close();
});

await step("it is alive", async () => {
  const v = await visit();
  await v.open("/");
  // The recorded answers stand still; from here on it is the server that is asked.
  await v.up();
  const overview = async () => (await v.ask("/overview")).body;
  const before = await overview();
  // The schedule reads the made-up machines, some of them every few seconds.
  const heard = await v.page.evaluate(
    (b) =>
      new Promise((ok) => {
        const es = new EventSource(`${b}/api/v1/events`);
        es.onmessage = (m) => /"device"/.test(m.data) && (es.close(), ok(true));
        setTimeout(() => ok(false), 120_000);
      }),
    base,
  );
  await check("alive: the machines are read by themselves, and the pages hear of it", heard);
  await check("alive: and the sums on the front page move", await waitFor(async () => (await overview()) !== before, 60_000));
  await v.c.close();
});

await step("consoles", async () => {
  const v = await visit();
  await v.open("/devices");
  await v.drawn();
  const id = JSON.parse((await v.ask("/devices?sort=name&limit=50&offset=0")).body).items.find((d) => d.name === "cn001").id;
  await v.open(`/devices/${id}`);
  await v.drawn();
  await v.up("ready");
  const shown = (p) => p.locator(".xterm-rows").first().innerText().then((s) => s.replaceAll("\u00a0", " "), () => "");
  await v.page.getByRole("button", { name: "Console", exact: true }).click();
  await v.page.getByRole("menuitem", { name: "SSH" }).click();
  await check("console: a shell of a machine of the example opens", await waitFor(async () => /@cn001/.test(await shown(v.page)), 90_000), await shown(v.page));
  await v.page.keyboard.type("hostname\n");
  await check("console: and answers", await waitFor(async () => /hostname\s+cn001/.test(await shown(v.page)), 40_000), await shown(v.page));
  const [w] = await Promise.all([v.c.waitForEvent("page"), v.page.getByRole("region", { name: "Consoles" }).getByRole("button", { name: "More" }).click().then(() => v.page.getByRole("menuitem", { name: "Open in a new window" }).click())]);
  await check("console: it goes on in a window of its own", await waitFor(async () => /hostname\s+cn001/.test(await shown(w)), 90_000), await shown(w));
  await w.close();
  last = v.page;
  await v.page.getByRole("button", { name: "Console", exact: true }).click();
  await v.page.getByRole("menuitem", { name: "Graphical console", exact: true }).click();
  await v.page.getByRole("alertdialog").getByRole("button", { name: "Open", exact: true }).click();
  const grey = () =>
    v.page.evaluate(() => {
      const c = document.querySelector("[data-screen] canvas");
      return !!c && c.width > 12 && c.getContext("2d").getImageData(12, 12, 1, 1).data[0] > 100;
    }).catch(() => false);
  await check("console: the screen of a machine is drawn", await waitFor(grey, 20_000));
  await check("console: nothing goes wrong", !v.wrong.length, v.wrong.join(" | "));
  await v.c.close();
});

await step("addresses", async () => {
  const v = await visit();
  const device = paths.find((p) => /^\/devices\/\d+$/.test(p));
  const res = await v.open(device);
  await check("address: a link to a device opens it", res.status() === 200 && (await v.drawn()) && v.page.url().endsWith(device), `${res.status()}`);
  // One that was not recorded is answered as Pages answers it, with the page of what is not there: the app.
  const more = ["network", "trends", "history"].map((tab) => `${device}/${tab}`).find((p) => !paths.includes(p)) + "?x=1";
  const other = await v.open(more);
  await check("address: one that has no file of its own is the app as well", other.status() === 404 && (await v.drawn(v.page, 90_000)) && v.page.url().endsWith(more), `${other.status()} ${v.page.url()}`);
  await v.page.reload();
  await check("address: also after a reload", (await v.drawn(v.page, 90_000)) && v.page.url().endsWith(more));
  await v.page.goto(pages.address);
  await check("address: without the slash at its end", await v.drawn());
  await v.c.close();
});

await step("files", async () => {
  const v = await visit();
  await v.open("/import");
  await v.drawn();
  const [d] = await Promise.all([v.page.waitForEvent("download", { timeout: 90_000 }), v.page.locator('a[href*="/api/v1/export"]').first().click()]);
  const doc = JSON.parse(readFileSync(await d.path(), "utf8"));
  await check("files: the export is saved, with all devices", doc.devices?.length > 100 && /\.json$/.test(d.suggestedFilename()), d.suggestedFilename());
  await v.c.close();
});

// What a device answered, masked for a report: the server in the browser makes the text, and it is saved from the page.
await step("masked file", async () => {
  const v = await visit();
  await v.open("/devices");
  await v.drawn();
  const [d] = JSON.parse((await v.ask("/devices?q=gpu01&limit=1")).body).items;
  await v.open(`/devices/${d.id}/raw`);
  await v.page.getByRole("button", { name: "Masked file" }).click();
  const text = v.page.locator("aside[role=dialog]").getByRole("region", { name: "Preview" });
  await text.getByText("What a device answered to dcimsum").waitFor({ timeout: 90_000 });
  const [got] = await Promise.all([v.page.waitForEvent("download"), v.page.locator("aside[role=dialog]").getByRole("button", { name: "Download" }).click()]);
  const file = readFileSync(await got.path(), "utf8");
  await check("masked file: is downloaded without the name of the device", file.length > 5000 && !file.includes(d.name), `${got.suggestedFilename()}, ${file.length} characters`);
  await v.c.close();
});

await step("what is not there", async () => {
  const v = await visit();
  await v.open("/settings/backup");
  await v.drawn();
  await v.up("ready");
  // On the page, in the words of the product.
  await v.page.getByRole("button", { name: "Back up now" }).click();
  await check("not there: a backup says on the page that it is not in the demo", await waitFor(() => v.page.getByText("This is not in the demo, which runs in your browser and connects to nothing outside it.").isVisible(), 20_000));
  const csrf = JSON.parse((await v.ask("/auth/me")).body).csrf;
  const send = (path, body, method = "POST") => v.ask(path, { method, headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf }, body: body && JSON.stringify(body) });
  const said = [];
  const refused = async (what, path, body) => {
    const r = await send(path, body);
    if (r.status !== 501 || JSON.parse(r.body).code !== "demo") said.push(`${what}: ${r.status} ${r.body.slice(0, 200)}`);
  };
  const made = async (path, body) => JSON.parse((await send(path, body)).body).id;
  const own = await made("/devices", { name: "mine", kind: "server", host_ip: "10.0.0.5" });
  const provider = await made("/identity-providers", { enabled: true, kind: "oidc", name: "Ours", issuer: "https://id.example.com/realms/x", client_id: "dcimsum", secret: "x" });
  await refused("a webhook", "/alert-channels/test", { enabled: true, kind: "webhook", name: "hook", tell_ended: true, address: "https://hooks.example.com/x" });
  await refused("a mail", "/alert-channels/test", { enabled: true, kind: "email", name: "mail", tell_ended: true, mail_host: "mail.example.com", mail_port: 587, mail_from: "a@example.com", mail_to: ["b@example.com"], mail_security: "starttls" });
  await refused("a sign-in provider", `/identity-providers/${provider}/test`, {});
  await refused("a cluster", "/clusters/test", { enabled: true, issues: true, kind: "prometheus", name: "p", url: "https://prometheus.example.com" });
  await refused("a secret store", "/secret-stores/test", { auth: "token", name: "v", url: "https://vault.example.com", secret: "x" });
  await refused("a NetBox", "/netboxes/preview", { name: "n", partly: false, url: "https://netbox.example.com", token: "x" });
  await refused("an openDCIM", "/opendcims/try", { name: "o", url: "https://opendcim.example.com", user: "dcim", secret: "x" });
  await refused("a machine of the visitor's", `/devices/${own}/check`);
  await refused("a look around a network", "/scan", { targets: "192.0.2.0/28" });
  await check("not there: whatever needs a network says the same", !said.length, said.join(" | "));
  // On the pages: a ticket of the example, whose Jira is nowhere, and a Jira of the visitor's own.
  const words = v.page.getByText("This is not in the demo, which runs in your browser and connects to nothing outside it.");
  await v.open("/issues");
  await v.drawn();
  const tabs = v.c.pages().length;
  await v.page.getByRole("link", { name: /^Open OPS-/ }).first().click();
  await check("not there: the link of a ticket says so, and opens nothing", (await waitFor(() => words.first().isVisible(), 5000)) && v.c.pages().length === tabs, `${v.c.pages().length - tabs} more pages`);
  await v.open("/alerts");
  await v.drawn();
  await v.page.getByRole("button", { name: "Add channel" }).click();
  const sheet = v.page.locator("aside[role=dialog]");
  await sheet.getByLabel("Type", { exact: true }).click();
  await v.page.getByRole("option", { name: "Jira" }).click();
  await sheet.getByLabel("Server address").fill("acme.atlassian.net");
  await sheet.getByLabel("Email of the account").fill("me@example.com");
  await sheet.getByLabel("API token").fill("anything");
  await sheet.getByLabel("Name").click();
  // The server starts again with each page that is opened by its address, and takes its time for it on a small machine.
  await check("not there: and so does the form of a Jira", await waitFor(() => sheet.getByText("This is not in the demo").isVisible(), 90_000));
  await check("not there: and nothing was sent", !v.wrong.filter((w) => !/ 501 /.test(w)).length, v.wrong.join(" | "));
  await v.c.close();
});

await step("in Korean", async () => {
  const v = await visit({ locale: "ko-KR", colorScheme: "light", server: false });
  await v.open("/");
  await v.drawn();
  await check("language and theme: those of the browser", (await v.page.getByRole("button", { name: "데모", exact: true }).isVisible()) && (await v.page.evaluate(() => document.documentElement.lang + document.documentElement.dataset.theme)) === "kolight");
  await v.c.close();
});

await step("signing out", async () => {
  const v = await visit();
  await v.open("/");
  await v.up("ready");
  await v.page.getByRole("button", { name: "Account", exact: false }).first().click();
  await v.page.getByRole("button", { name: "Sign out" }).click();
  const into = v.page.getByRole("button", { name: "Sign in", exact: true });
  await into.waitFor();
  await into.click();
  await check("signed out: the visitor comes in again with a press", await v.drawn());
  await v.c.close();
});

await browser.close();
pages.close();
const failed = results.filter((r) => !r.ok);
writeFileSync(`${out}/results.json`, JSON.stringify(results, null, 2));
console.log(`demo: ${results.length - failed.length} passed, ${failed.length} failed in ${kind}`);
process.exit(failed.length || !results.length || !existsSync(site) ? 1 : 0);
