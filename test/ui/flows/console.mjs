// Consoles: a shell, a serial port and a BMC's command line in the browser, on the machines of the
// example, which answer a few commands and show themselves start.
import { readFileSync } from "node:fs";
import { Api, password, sleep, waitFor } from "./lib.mjs";

export const fresh = true;

export default async function (t) {
  // Consoles are the collector's, so the server starts again with it.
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
  const devices = (await api.get("/devices?limit=500")).items;
  const id = (name) => devices.find((d) => d.name === name).id;
  for (const [name, role] of [["olga", "operator"], ["vera", "viewer"]]) await api.post("/users", { username: name, display_name: "", password, role, locale: "en" });

  const menu = (page) => page.getByRole("button", { name: "Console", exact: true });
  const dock = (page) => page.getByRole("region", { name: "Consoles" });
  const shown = (page) => page.locator(".dock-pane:not(.hidden) .xterm-rows").innerText().then((s) => s.replaceAll("\u00a0", " "), () => "");
  const says = (page, want, ms = 10000) => waitFor(async () => (want instanceof RegExp ? want.test(await shown(page)) : (await shown(page)).includes(want)), ms);
  const open = async (page, item) => {
    await menu(page).click();
    await page.getByRole("menuitem", { name: item }).click();
  };
  const list = async () => (await api.get("/consoles")).items;
  const tabs = (page) => dock(page).getByRole("tab");

  // The first console as it was before its dock was drawn higher.
  let size;

  await t.step("a shell", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn001")}`);
    await open(page, "SSH");
    await t.check("shell: it opens, and the keyboard is in it", (await says(page, "admin@cn001")) && (await page.evaluate(() => !!document.activeElement.closest(".term"))), await shown(page));
    await page.keyboard.type("hostname\n");
    await t.check("shell: what is typed is answered", await says(page, /hostname\s+cn001/), await shown(page));
    // Keys that the app has for itself go to the device while the keyboard is in a console.
    await page.keyboard.press("Control+k");
    await page.keyboard.type("echo a/b?\n");
    await t.check("shell: the app's own keys are the device's in here", (await says(page, /\na\/b\?/)) && (await page.getByRole("dialog").count()) === 0 && (await page.getByRole("combobox").count()) === 0);
    size = (await list())[0];
    await t.check("shell: it is as wide as the dock", size.cols > 120 && size.rows > 10, `${size.cols}x${size.rows}`);

    // The other pages keep it at their foot.
    await page.getByRole("navigation").getByRole("link", { name: "Racks" }).first().click();
    await page.waitForURL(/\/racks/);
    await t.check("shell: it stays when the page changes", await says(page, "a/b?"));
    const foot = await page.evaluate(() => {
      window.scrollTo(0, document.body.scrollHeight);
      const last = [...document.querySelectorAll("main *")].reduce((m, e) => Math.max(m, e.getBoundingClientRect().bottom), 0);
      return [last, document.querySelector(".dock").getBoundingClientRect().top];
    });
    await t.check("shell: a page scrolled to its end is not under the dock", foot[0] <= foot[1], foot.join(" "));

    await page.reload();
    await t.check("shell: a page that is read again has it as it was", (await says(page, "a/b?")) && (await tabs(page).count()) === 1);
    await page.locator(".dock-pane:not(.hidden) .xterm").click();
    await page.keyboard.type("whoami\n");
    await t.check("shell: and it goes on", await says(page, /whoami\s+admin/), await shown(page));
  });

  await t.step("the dock", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn001")}`);
    await open(page, /^SSH, opened by admin/);
    await t.check("dock: a console that is open can be looked at from elsewhere", await says(page, "whoami"));
    const box = () => dock(page).boundingBox();
    const before = (await box()).height;
    await dock(page).getByRole("separator").focus();
    await page.keyboard.press("ArrowUp");
    const { x, y, width } = await box();
    await page.mouse.move(x + width / 2, y);
    await page.mouse.down();
    await page.mouse.move(x + width / 2, y - 60);
    await page.mouse.up();
    const after = (await box()).height;
    await t.check("dock: its height is drawn, by keys too", after >= before + 80 && after <= before + 90, `${before} ${after}`);
    await t.check("dock: the console follows its height", await waitFor(async () => (await list())[0].rows > size.rows), String((await list())[0].rows));
    await dock(page).getByRole("button", { name: "Maximize" }).click();
    await t.check("dock: it fills the window under the bar", (await box()).y === 48);
    await dock(page).getByRole("button", { name: "Restore size" }).click();
    await dock(page).getByRole("button", { name: "Minimize" }).click();
    await t.check("dock: it shrinks to its bar", (await box()).height === 40);
    await tabs(page).first().click();
    await t.check("dock: a press on the tab brings it back", (await box()).height === after && (await says(page, "whoami")));

    await page.keyboard.press("Control+Shift+F");
    const find = dock(page).getByRole("search").getByRole("textbox");
    await find.fill("hostname");
    await t.check("dock: the text is searched", await waitFor(async () => /1 \/ 1/.test(await dock(page).getByRole("search").innerText())), await dock(page).getByRole("search").innerText());
    await page.keyboard.press("Escape");
    await t.check("dock: Escape gives the keyboard back to the console", (await find.count()) === 0 && (await page.evaluate(() => !!document.activeElement.closest(".term"))));

    const more = () => dock(page).getByRole("button", { name: "More", exact: true });
    await more().click();
    const [file] = await Promise.all([page.waitForEvent("download"), page.getByRole("menuitem", { name: "Save as a file" }).click()]);
    const text = readFileSync(await file.path(), "utf8");
    await t.check("dock: what it said is saved as a file", /^cn001-ssh-\d{4}-\d\d-\d\d-\d{6}\.txt$/.test(file.suggestedFilename()) && text.includes("hostname\ncn001\n"), file.suggestedFilename());

    const [own] = await Promise.all([page.context().waitForEvent("page"), more().click().then(() => page.getByRole("menuitem", { name: "Open in a new window" }).click())]);
    await own.waitForURL(/\/console\//);
    await t.check("dock: it goes into a window of its own", (await says(own, "whoami")) && (await dock(page).count()) === 0);
    await t.check("dock: that window is named after it", await waitFor(async () => (await own.title()) === "cn001, SSH"), await own.title());
    await own.locator(".xterm").click();
    await own.keyboard.type("exit\n");
    await t.check("dock: a shell that is left is said to be over", await waitFor(() => own.getByText("The device ended the console.").isVisible()));
    await t.check("dock: and is gone from the server", await waitFor(async () => (await list()).length === 0));
  });

  await t.step("two people", async () => {
    await api.put("/settings", { values: { "console.role": "operator" } }, (await api.get("/settings")).version);
    const a = await t.open("admin", `/devices/${id("cn004")}`);
    await open(a.page, "SSH");
    await says(a.page, "admin@cn004");
    const o = await t.open("olga", `/devices/${id("cn004")}`);
    await open(o.page, /^SSH, opened by admin/);
    await t.check("two: the second sees it and who types", (await says(o.page, "admin@cn004")) && (await waitFor(() => o.page.getByText("admin is typing.").isVisible())));
    await o.page.locator(".dock-pane:not(.hidden) .xterm").click();
    await o.page.keyboard.type("nope");
    await sleep(300);
    await t.check("two: the one who looks types nothing", !(await shown(a.page)).includes("nope"));
    await o.page.getByRole("button", { name: "Take over" }).click();
    await o.page.keyboard.type("echo mine\n");
    await t.check("two: taken over, it is typed into and seen by both", (await says(o.page, /\nmine/)) && (await says(a.page, /\nmine/)) && (await waitFor(() => a.page.getByText("olga is typing.").isVisible())));
    await dock(o.page).getByRole("button", { name: "Stop watching: cn004" }).click();
    await t.check("two: one leaves, and it goes on for the other", (await waitFor(async () => !(await a.page.getByText("is typing.").isVisible()))) && (await list()).length === 1);
    await dock(a.page).getByRole("button", { name: "End the console: cn004" }).click();
    await t.check("two: closed by the last, it ends", await waitFor(async () => (await list()).length === 0));
    const log = (await api.get("/audit?limit=20")).items.map((e) => e.action);
    await t.check("two: the audit log has each of it", ["device.console_open", "device.console_join", "device.console_take", "device.console_close"].every((x) => log.includes(x)), log.join(" "));
  });

  await t.step("a serial port", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn006")}`);
    await open(page, "Serial port");
    await t.check("serial: the machine asks who it is", await says(page, "cn006 login:"), await shown(page));
    // The power is at hand beside it: restarted, the machine is seen to start.
    await dock(page).getByRole("button", { name: "Power", exact: true }).click();
    await page.getByRole("menuitem", { name: "Force restart" }).click();
    // The name typed to confirm; the minutes to wait for its Slurm node stand beside it.
    await page.getByRole("alertdialog").locator("input.mono").fill("cn006");
    await page.getByRole("alertdialog").getByRole("button", { name: "Force restart" }).click();
    await t.check("serial: the machine is seen to start", (await says(page, "Booting from disk", 60000)) && (await says(page, /Started OpenBSD|ssh\.service/, 90000)), await shown(page));
    await menu(page).click();
    await page.getByRole("menuitem", { name: "Serial port", exact: true }).click();
    await t.check("serial: a port has one console", (await waitFor(async () => (await tabs(page).count()) === 1)) && (await list()).length === 1);
    await dock(page).getByRole("button", { name: "More", exact: true }).click();
    await page.getByRole("menuitem", { name: /Send a break/ }).waitFor();
    await page.getByRole("menuitem", { name: "End the console" }).click();
    await t.check("serial: ended from the menu", await waitFor(async () => (await list()).length === 0 && (await dock(page).count()) === 0));
    await open(page, "BMC command line");
    await says(page, "bmc>");
    await page.keyboard.type("power\n");
    await t.check("bmc: its command line answers", await says(page, /Power is on/), await shown(page));
  });

  await t.step("a console that has printed nothing", async () => {
    // A serial port at rest is quiet until somebody presses Enter. The server's part is played here,
    // as no machine of the example is as quiet.
    const { page } = await t.open("admin", `/devices/${id("cn003")}`);
    const got = [];
    let end;
    await page.routeWebSocket(/\/consoles\/[^/]+\/stream$/, (ws) => {
      end = ws;
      ws.onMessage((m) => typeof m === "string" || got.push(Buffer.from(m).toString()));
      ws.send(JSON.stringify({ type: "state", typing: "admin", mine: true, watching: 1, cols: 80, rows: 24 }));
    });
    // Only what a page opens after it was read is led here.
    await page.reload();
    await open(page, "SSH");
    await waitFor(() => !!end);
    await page.locator(".dock-pane:not(.hidden) .xterm").click();
    // What was printed before: the terminal's answer to it was typed into the shell.
    end.send(Buffer.from("\x1b[c"));
    await sleep(300);
    await t.check("quiet: the terminal does not answer what was asked before it came", got.length === 0, JSON.stringify(got));
    end.send(JSON.stringify({ type: "live" }));
    await sleep(100);
    await page.keyboard.press("Enter");
    await t.check("quiet: Enter reaches a console that has printed nothing", await waitFor(() => got.join("") === "\r"), JSON.stringify(got));
    end.send(Buffer.from("\x1b[c"));
    await t.check("quiet: and what is asked now is answered", await waitFor(() => /^\r\x1b\[\?[\d;]+c$/.test(got.join(""))), JSON.stringify(got));
    end.send(JSON.stringify({ type: "end", why: "off" }));
    await t.check("quiet: consoles that are turned off are said to be", await waitFor(() => page.getByText("The console ended because consoles were turned off in the settings.").isVisible()));
    for (const c of await list()) await api.del(`/consoles/${c.id}`);
    await page.context().close();
  });

  await t.step("an account of one's own", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn007")}`);
    await open(page, "SSH");
    await t.check("own: a device that does not answer is said so", await waitFor(() => dock(page).getByText("Could not open the console").isVisible(), 20000));
    await dock(page).getByRole("button", { name: "Sign in with another account" }).click();
    const ask = page.getByRole("alertdialog");
    await ask.getByLabel("User name").fill("lee");
    await ask.getByLabel("Password", { exact: true }).fill("secret");
    await page.keyboard.press("Escape");
    await t.check("own: Escape closes the question alone", (await waitFor(async () => (await ask.count()) === 0)) && (await dock(page).isVisible()));
    await dock(page).getByRole("button", { name: "Close", exact: true }).click();
    await page.goto(t.base + `/devices/${id("cn005")}`);
    await open(page, "Sign in with another account");
    await ask.getByLabel("User name").fill("lee");
    await ask.getByLabel("Password", { exact: true }).fill("secret");
    await page.keyboard.press("Enter");
    await t.check("own: signed in as that account", await says(page, "lee@cn005"), await shown(page));
    const o = await t.open("olga", `/devices/${id("cn005")}`);
    await menu(o.page).click();
    await t.check("own: nobody else sees it", (await o.page.getByRole("menuitem").count()) >= 3 && (await o.page.getByRole("menuitem", { name: /opened by/ }).count()) === 0);
  });

  await t.step("a lost connection", async () => {
    const { page, ctx } = await t.open("admin", `/devices/${id("cn008")}`);
    await open(page, "SSH");
    await says(page, "admin@cn008");
    await page.keyboard.type("echo before\n");
    await says(page, /\nbefore/);
    await t.server.stop();
    await t.check("lost: it says so", await waitFor(() => dock(page).getByText(/Reconnecting|server is stopping/).isVisible(), 10000), await dock(page).innerText());
    await t.server.start({ collect: true });
    await ctx.close();
  });

  await t.step("who may", async () => {
    const v = await t.open("vera", `/devices/${id("cn003")}`);
    await v.page.getByRole("heading", { name: "cn003" }).first().waitFor();
    await t.check("who: a viewer has no consoles", (await menu(v.page).count()) === 0);
    const o = await t.open("olga", `/devices/${id("cn003")}`);
    await menu(o.page).waitFor();
    const { page } = await t.open("admin", "/settings/console");
    await page.getByRole("dialog").locator("button[aria-haspopup=listbox]").first().click();
    await page.getByRole("option", { name: "Nobody" }).click();
    await page.getByRole("button", { name: "Save" }).click();
    await t.check("who: turned off, the button goes from pages that are open", await waitFor(async () => (await menu(o.page).count()) === 0, 10000));
    await page.goto(t.base + "/audit");
    await t.check("who: the audit log says it in words", await waitFor(async () => /Opened a console/.test(await page.locator("main").innerText()) && /Took over a console/.test(await page.locator("main").innerText()), 10000));
  });

  await t.step("on a phone", async () => {
    const { page } = await t.open("admin", `/settings/console`);
    await page.getByRole("dialog").locator("button[aria-haspopup=listbox]").first().click();
    await page.getByRole("option", { name: "Admins", exact: true }).click();
    await page.getByRole("button", { name: "Save" }).click();
    await waitFor(async () => (await page.getByRole("dialog").count()) === 0);
    const p = await t.open("admin", `/devices/${id("cn009")}`, { ctx: { viewport: { width: 390, height: 780 }, hasTouch: true, isMobile: true } });
    await open(p.page, "SSH");
    await t.check("phone: it fills the window under the bar", (await says(p.page, "admin@cn009")) && (await dock(p.page).boundingBox()).y === 48);
    await p.page.keyboard.type("ech");
    await dock(p.page).getByRole("button", { name: "Ctrl" }).tap();
    await p.page.keyboard.type("c");
    await t.check("phone: Ctrl is held for one key", await says(p.page, "^C"), await shown(p.page));
    await t.check("phone: nothing runs out of the window", await p.page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth));
  });
  for (const p of t.browser.contexts().flatMap((c) => c.pages())) await t.check(`no errors on ${new URL(p.url()).pathname}`, (p.errors ?? []).length === 0, (p.errors ?? []).join(" | "));
}
