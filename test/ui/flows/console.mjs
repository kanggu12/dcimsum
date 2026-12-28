// Consoles: a shell, a serial port and a BMC's command line in the browser, on the machines of the
// example, which answer a few commands and show themselves start.
import { readFileSync } from "node:fs";
import { Api, password, sleep, still, waitFor } from "./lib.mjs";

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
    // A page that is still being filled grows after it was scrolled.
    await page.locator("main tbody tr").first().waitFor();
    await still(page.locator("main"));
    const foot = await page.evaluate(() => {
      window.scrollTo(0, document.body.scrollHeight);
      return [document.querySelector(".shell > footer").getBoundingClientRect().bottom, document.querySelector(".dock").getBoundingClientRect().top];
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
    await t.check("dock: it fills the window under the bar, clear of its edges", (await box()).y === 60 && (await box()).x === 12, JSON.stringify(await box()));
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
    // Closed by the last it ends, after the time there is to take that back.
    await dock(a.page).getByRole("button", { name: "End the console: cn004" }).click();
    await a.page.getByRole("button", { name: "Undo" }).click();
    await t.check("two: a tab that was closed comes back, with its console", (await says(a.page, /\nmine/)) && (await list()).length === 1);
    await a.page.locator(".dock-pane:not(.hidden) .xterm").click();
    await a.page.keyboard.type("echo still\n");
    await t.check("two: and it goes on", await says(a.page, /\nstill/), await shown(a.page));
    await dock(a.page).getByRole("button", { name: "End the console: cn004" }).click();
    await sleep(1000);
    await t.check("two: closed, it waits for a moment", (await tabs(a.page).count()) === 0 && (await list()).length === 1);
    await t.check("two: and then ends", await waitFor(async () => (await list()).length === 0, 15000));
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
    await waitFor(async () => (await page.getByRole("alertdialog").count()) === 0);
    // Past the moment the button is turned off, on which the keyboard went to the page.
    await sleep(2000);
    await t.check("serial: the keyboard is back in the console, for the key that opens the setup", await page.evaluate(() => !!document.activeElement.closest(".term")));
    await t.check("serial: the machine is seen to start", (await says(page, "Booting from disk", 60000)) && (await says(page, /Started OpenBSD|ssh\.service/, 90000)), await shown(page));
    await menu(page).click();
    await page.getByRole("menuitem", { name: "Serial port (IPMI SOL)", exact: true }).click();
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

  // play has the page's consoles answered here and not by the server: what they print, and what the
  // server says of them. It gives what was sent to each.
  const play = async (page, begin) => {
    const lines = [];
    await page.routeWebSocket(/\/consoles\/[^/]+\/stream$/, (ws) => {
      const line = { ws, typed: "", said: [], tell: (m) => ws.send(JSON.stringify(m)), print: (s) => ws.send(Buffer.from(s)) };
      lines.push(line);
      ws.onMessage((m) => (typeof m === "string" ? line.said.push(JSON.parse(m)) : (line.typed += Buffer.from(m).toString())));
      line.state = (more = {}) => line.tell({ type: "state", typing: "admin", mine: true, watching: 1, waiting: false, cols: 80, rows: 24, ...more });
      line.state();
      line.tell({ type: "live" });
      begin?.(line, lines.length);
    });
    await page.reload();
    return lines;
  };
  const drop = async (page) => {
    for (const c of await list()) await api.del(`/consoles/${c.id}`);
    await page.context().close();
  };
  // A setup page of firmware: 80 by 25, each line put where it belongs.
  const setup = Array.from({ length: 25 }, (_, i) => `\x1b[${i + 1};1H\x1b[44;37m${(i === 0 ? "Setup Utility" : `line ${i + 1}`).padEnd(i === 24 ? 79 : 80)}`).join("") + "\x1b[0m";
  const rows = (page) => page.locator(".dock-pane:not(.hidden) .xterm-rows > div").allInnerTexts().then((all) => all.map((s) => s.replaceAll("\u00a0", " ").trimEnd()));
  const whole = async (page) => {
    const all = await rows(page);
    return all.length === 25 && all[0] === "Setup Utility" && all[1] === "line 2" && all[24] === "line 25";
  };
  // seen tells whether all of the terminal is in its pane, with nothing to scroll.
  const seen = (page) =>
    page.evaluate(() => {
      const el = document.querySelector(".dock-pane:not(.hidden) .term");
      const s = el.querySelector(".xterm-screen").getBoundingClientRect();
      const r = el.getBoundingClientRect();
      return s.right <= r.right && s.bottom <= r.bottom && s.top >= r.top && el.scrollWidth <= el.clientWidth + 1;
    });

  await t.step("a serial port stands whole", async () => {
    for (const [name, ctx] of [["a laptop", { viewport: { width: 1280, height: 800 } }], ["a low window", { viewport: { width: 1280, height: 640 } }], ["a phone", { viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true }]]) {
      const { page } = await t.open("admin", `/devices/${id("cn003")}`, { ctx });
      const lines = await play(page, (l) => l.print(setup));
      await open(page, "Serial port (IPMI SOL)");
      await waitFor(() => whole(page), 5000);
      await t.check(`size: firmware's page is whole on ${name}`, (await whole(page)) && (await seen(page)), JSON.stringify((await rows(page)).slice(0, 2)) + ` of ${(await rows(page)).length}`);
      await t.check(`size: the server is told 80 by 25 on ${name}`, lines[0].said.some((m) => m.type === "resize" && m.cols === 80 && m.rows === 25), JSON.stringify(lines[0].said));
      if (name === "a laptop") {
        // The dock opens as high as letters that can be read need it, and not only as the smallest do.
        // They are made to fit a moment after it has grown.
        const size = () => page.locator(".dock-pane:not(.hidden) .xterm-rows").evaluate((e) => parseFloat(getComputedStyle(e).fontSize));
        await waitFor(async () => (await size()) >= 12, 5000);
        const letters = await size();
        const share = await dock(page).evaluate((e) => e.offsetHeight / innerHeight);
        await t.check("size: its letters are as large as those of a shell, or nearly, with the page still over it", letters >= 12 && share <= 0.61, `${letters} px in ${share.toFixed(2)} of the window`);
        const more = dock(page).getByRole("button", { name: "More", exact: true });
        await more.click();
        await t.check("size: the menu says which it is", (await page.getByRole("menuitemradio", { name: "Screen of 80 x 25" }).getAttribute("aria-checked")) === "true");
        await page.getByRole("menuitemradio", { name: "Screen of 100 x 31" }).click();
        await t.check("size: another is picked", (await waitFor(async () => (await rows(page)).length === 31)) && (await seen(page)) && lines[0].said.at(-1).cols === 100, JSON.stringify(lines[0].said.at(-1)));
        await more.click();
        await page.getByRole("menuitem", { name: "Larger text" }).click();
        const larger = await page.locator(".dock-pane:not(.hidden) .xterm-rows").evaluate((e) => parseFloat(getComputedStyle(e).fontSize));
        await more.click();
        await page.getByRole("menuitem", { name: "Larger text" }).click();
        await t.check("size: the text grows from what is seen", (await page.locator(".dock-pane:not(.hidden) .xterm-rows").evaluate((e) => parseFloat(getComputedStyle(e).fontSize))) === larger + 1);
        await page.reload();
        await t.check("size: what was picked is kept", await waitFor(async () => (await rows(page)).length === 31));
        await more.click();
        await page.getByRole("menuitemradio", { name: "Screen of 80 x 25" }).click();
      }
      await drop(page);
    }
  });

  await t.step("the keys that have buttons", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn003")}`);
    const lines = await play(page);
    await open(page, "Serial port (IPMI SOL)");
    await t.check("keys: a quiet port says that it is open", await waitFor(() => page.getByText("Connected to the serial port. Press Enter if the screen is empty.").isVisible()));
    await dock(page).getByRole("button", { name: "Special keys", exact: true }).click();
    const row = page.getByRole("group", { name: "Special keys" });
    await row.getByRole("button", { name: "F2", exact: true }).click();
    await row.getByRole("button", { name: "Del", exact: true }).click();
    await t.check("keys: a button sends its key", await waitFor(() => lines[0].typed === "\x1bOQ\x1b[3~"), JSON.stringify(lines[0].typed));
    await row.getByRole("button", { name: "F keys as Esc + number" }).click();
    lines[0].typed = "";
    await row.getByRole("button", { name: "F2", exact: true }).click();
    await page.keyboard.press("F10");
    await page.keyboard.press("ArrowUp");
    await t.check("keys: as firmware set to VT100+ reads them, from the keyboard too", await waitFor(() => lines[0].typed === "\x1b2\x1b0\x1b[A"), JSON.stringify(lines[0].typed));
    await row.getByRole("button", { name: "F keys as Esc + number" }).click();
    await dock(page).getByRole("button", { name: "Special keys", exact: true }).click();
    await t.check("keys: the row goes, and the keyboard stays in the console", (await row.isHidden()) && (await page.evaluate(() => !!document.activeElement.closest(".term"))));
    lines[0].print("login: ");
    await t.check("keys: once something is printed nothing is said over it", await waitFor(async () => (await page.getByText("Connected to the serial port.").count()) === 0));
    await drop(page);
  });

  await t.step("a line that goes quiet, a BMC that does, and a port that is taken", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn003")}`);
    const lines = await play(page, (l) => l.tell({ type: "alive", run: "a", typed: 0 }));
    await open(page, "Serial port (IPMI SOL)");
    await waitFor(() => lines.length === 1);
    lines[0].print("before the silence\r\n");
    await says(page, "before the silence");
    await t.check("silence: the page answers that it is there", await waitFor(() => lines[0].said.some((m) => m.type === "alive")));
    await page.keyboard.type("abc");
    await t.check("silence: a line on which nothing is heard is said to be lost, with what was not sent", await waitFor(() => page.getByText("Connection to the server lost. Reconnecting. 3 keys you typed were not sent.").isVisible(), 16000), await dock(page).innerText());
    await t.check("silence: another is made", (await waitFor(() => lines.length === 2, 5000)) && (await waitFor(() => page.getByText("3 keys you typed were not sent.").isVisible())) && lines[1].typed === "");
    await dock(page).locator(".dock-pane:not(.hidden)").getByRole("button", { name: "Close", exact: true }).click();
    await t.check("silence: what was read goes", await waitFor(async () => (await page.getByText("were not sent.").count()) === 0));
    const alive = setInterval(() => lines.at(-1).tell({ type: "alive", run: "a", typed: lines.at(-1).typed.length }), 3000);
    lines[1].print("kernel panic\r\n");
    lines[1].state({ waiting: true });
    await t.check("waiting: a BMC that does not answer is waited for, in words", await waitFor(() => page.getByText("Waiting for the BMC to answer. What you type now is not sent.").isVisible()));
    await page.keyboard.type("x");
    await sleep(300);
    await t.check("waiting: nothing typed is sent, and what was printed stays", lines[1].typed === "" && (await says(page, "kernel panic")));
    lines[1].state();
    await t.check("waiting: and it goes on", await waitFor(async () => (await page.getByText("Waiting for the BMC").count()) === 0));
    lines[1].tell({ type: "end", why: "taken", detail: "192.0.2.7" });
    await t.check("taken: it is said from where", await waitFor(() => page.getByText("The serial port was taken from 192.0.2.7.").isVisible()));
    await t.check("taken: and it is taken back only when that is asked for", (await dock(page).getByRole("button", { name: "End the other session" }).isVisible()) && (await dock(page).getByRole("button", { name: "Open again" }).count()) === 0);
    await dock(page).getByRole("button", { name: "End the other session" }).click();
    await t.check("again: another console stands under what the one before printed", (await waitFor(() => lines.length === 3)) && (await says(page, /kernel panic[\s\S]*Opened again, /)), await shown(page));
    lines[2].print("login: ");
    await t.check("again: and prints there", await says(page, /Opened again, [^\n]*\nlogin: /), await shown(page));
    clearInterval(alive);
    await drop(page);
  });

  await t.step("one press, the list, and two beside each other", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn003")}`, { ctx: { viewport: { width: 1600, height: 900 } } });
    await open(page, "BMC command line");
    await says(page, "bmc>");
    await page.goto(t.base + `/devices/${id("cn001")}`);
    await page.getByRole("button", { name: "BMC console", exact: true }).click();
    await t.check("press: the button opens the kind that was opened last", (await waitFor(async () => (await tabs(page).count()) === 2)) && (await says(page, "bmc>")));
    await dock(page).getByRole("button", { name: "Side by side" }).click();
    const panes = page.locator(".dock-pane:not(.hidden)");
    await t.check("beside: two consoles are seen", (await panes.count()) === 2);
    const wide = await panes.evaluateAll((all) => all.map((e) => Math.round(e.getBoundingClientRect().width)));
    await t.check("beside: as wide as each other", Math.abs(wide[0] - wide[1]) <= 1, wide.join(" "));
    await panes.first().locator(".xterm").click();
    await page.keyboard.type("power\n");
    await t.check("beside: a press into one gives it the keyboard", (await waitFor(async () => /Power is/.test((await panes.first().locator(".xterm-rows").innerText()).replaceAll("\u00a0", " ")))) && !(await panes.last().locator(".xterm-rows").innerText()).includes("power"));
    await page.goto(t.base + "/consoles");
    const table = page.locator("main table");
    await t.check("list: it has both, with who opened them", await waitFor(async () => /cn001[\s\S]*cn003|cn003[\s\S]*cn001/.test(await table.innerText()) && /BMC command line/.test(await table.innerText()) && /admin/.test(await table.innerText())), await table.innerText());
    await page.getByRole("row", { name: /cn003/ }).getByRole("button", { name: "End" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "End" }).click();
    await t.check("list: one is ended from there", (await waitFor(async () => (await list()).length === 1)) && (await waitFor(async () => (await table.locator("tbody tr").count()) === 1)));
    await drop(page);
  });

  await t.step("two beside each other stand at one height", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn003")}`, { ctx: { viewport: { width: 1440, height: 900 } } });
    await open(page, "Serial port (IPMI SOL)");
    await says(page, "cn003 login:");
    await open(page, "SSH");
    await says(page, "admin@cn003");
    await dock(page).getByRole("button", { name: "Side by side" }).click();
    // Where the two terminals begin and end, and how high a line of each is.
    const level = () =>
      page.evaluate(() =>
        [...document.querySelectorAll(".dock-pane:not(.hidden)")].map((p) => {
          const r = p.querySelector(".term").getBoundingClientRect();
          const s = p.querySelector(".xterm-screen").getBoundingClientRect();
          return [r.top, r.bottom, s.top, Math.round((10 * s.height) / p.querySelectorAll(".xterm-rows > div").length) / 10].join(" ");
        }),
      );
    const same = async () => (await waitFor(async () => { const [a, b] = await level(); return a && a === b; }, 5000)) || (await level()).join(" | ");
    const check = async (name) => { const r = await same(); await t.check(`level: ${name}`, r === true, r === true ? "" : r); };
    await check("the two, with a serial port whose letters are smaller");
    await dock(page).getByRole("button", { name: "Special keys", exact: true }).click();
    await t.check("level: one row of keys for both", (await page.getByRole("group", { name: "Special keys" }).count()) === 1);
    await check("with the row of keys");
    await page.keyboard.press("Control+Shift+F");
    await check("with the search open in one");
    await page.keyboard.press("Escape");
    await api.del(`/consoles/${(await list()).find((c) => c.kind === "serial").id}`);
    await dock(page).getByRole("button", { name: "Open again" }).waitFor();
    await check("with one that has ended");
    // The letters are made to fit anew a moment after the lines over them have changed.
    let tall = "";
    let still = 0;
    await waitFor(async () => { const was = tall; await sleep(400); tall = (await level())[0]; still = tall === was ? still + 1 : 0; return still === 3; }, 10000);
    await page.locator(".dock-pane:not(.hidden) .xterm").first().click();
    await sleep(300);
    await t.check("level: nothing moves when the other one is picked", (await level())[0] === tall, `${tall} | ${(await level())[0]}`);
    await dock(page).getByRole("button", { name: "Special keys", exact: true }).count().then((n) => n && dock(page).getByRole("button", { name: "Special keys", exact: true }).click());
    await drop(page);
  });

  // Opened from a device's sheet over a list: the sheet gives way, and the keyboard is in the console.
  await t.step("from the sheet of a device", async () => {
    for (const c of await list()) await api.del(`/consoles/${c.id}`);
    for (const [name, ctx] of [["a window", {}], ["a phone", { viewport: { width: 390, height: 800 }, hasTouch: true, isMobile: true }]]) {
      const { page } = await t.open("admin", "/devices?q=cn010", { ctx });
      const row = page.locator("main tbody tr", { hasText: "cn010" }).first();
      await row.waitFor();
      await row.click({ position: { x: 200, y: 8 } });
      const sheet = page.locator("aside[role=dialog]");
      if (!(await sheet.isVisible().catch(() => false))) await sheet.waitFor();
      await sheet.getByRole("button", { name: "SSH console", exact: true }).click();
      await t.check(`sheet: it gives way to the console, in ${name}`, (await says(page, "admin@cn010")) && (await waitFor(async () => (await sheet.count()) === 0, 1000)), `${await sheet.count()} open: ${await shown(page)}`);
      await page.keyboard.type("hostname\n");
      await t.check(`sheet: and what is typed goes there, in ${name}`, await says(page, /hostname\s+cn010/), await shown(page));
      for (const c of await list()) await api.del(`/consoles/${c.id}`);
      await page.context().close();
    }
  });

  await t.step("what is typed while it opens", async () => {
    for (const c of await list()) await api.del(`/consoles/${c.id}`);
    const { page } = await t.open("admin", `/devices/${id("cn008")}`);
    const button = page.getByRole("button", { name: "SSH console", exact: true });
    const inside = () => page.evaluate(() => !!document.activeElement.closest(".dock"));
    let asked = 0;
    // The device takes as long as there is to type and to press in between.
    let opens;
    const held = new Promise((r) => (opens = r));
    await page.route("**/api/v1/devices/*/consoles", async (route) => {
      if (route.request().method() !== "POST") return route.continue();
      asked++;
      await held;
      await route.continue();
    });
    await button.click();
    await t.check("early: the keyboard leaves the button at once", await inside());
    // A space and an Enter press the button that they are typed on, and a / opens the search of the app.
    await page.keyboard.type("ls /tmp\n");
    // Pressed again before it is there, it is the same one.
    await button.click();
    opens();
    await says(page, "admin@cn008");
    await t.check("early: one press is one console", asked === 1 && (await tabs(page).count()) === 1 && (await list()).length === 1 && (await page.getByRole("combobox").count()) === 0, `${asked} asked, ${await tabs(page).count()} tabs`);
    await t.check("early: and the keyboard is in it", await waitFor(() => page.evaluate(() => !!document.activeElement.closest(".xterm"))));
    await button.click();
    await t.check("early: with one there, another press opens a second", (await waitFor(async () => (await list()).length === 2)) && (await tabs(page).count()) === 2);
    await page.context().close();

    const p = (await t.open("admin", `/devices/${id("cn009")}`)).page;
    asked = 0;
    await p.route("**/api/v1/devices/*/consoles", async (route) => {
      if (route.request().method() !== "POST") return route.continue();
      asked++;
      await sleep(300);
      await route.fulfill({ status: 502, contentType: "application/problem+json", body: '{"status":502,"title":"Bad Gateway","detail":"No console was opened: the device refused the credential.","code":"console_failed","class":"auth"}' });
    });
    const again = p.getByRole("button", { name: "SSH console", exact: true });
    await again.click();
    await dock(p).getByText("Could not open the console").waitFor();
    await p.keyboard.type("ls -l\n");
    await sleep(600);
    await t.check("early: what is typed at a console that did not open signs in to nothing", asked === 1 && (await tabs(p).count()) === 1, `${asked} asked, ${await tabs(p).count()} tabs`);
    await p.keyboard.press("Tab");
    await t.check("early: Tab goes on to what can be done", (await p.evaluate(() => document.activeElement.textContent)) === "Try again", await p.evaluate(() => document.activeElement.textContent));
    await again.click();
    await waitFor(() => asked === 2);
    await t.check("early: pressed again it is tried again where it was", asked === 2 && (await tabs(p).count()) === 1);
    await p.context().close();
    for (const c of await list()) await api.del(`/consoles/${c.id}`);
  });

  await t.step("an account of one's own", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn007")}`);
    await open(page, "SSH");
    await t.check("own: a device that does not answer is said so", await waitFor(() => dock(page).getByText("Could not open the console").isVisible(), 20000));
    // Another account would get no further there, and the ways of its BMC would.
    await t.check("own: where the shell does not answer the ways of the BMC are offered", (await waitFor(() => dock(page).getByRole("button", { name: "Serial port", exact: true }).isVisible(), 5000)) && (await dock(page).getByRole("button", { name: "Graphical console" }).isVisible()) && !(await dock(page).getByRole("button", { name: "Sign in with another account" }).count()));
    await dock(page).getByRole("button", { name: "Close", exact: true }).click();
    await page.goto(t.base + `/devices/${id("cn005")}`);
    await open(page, "Sign in with another account");
    const ask = page.getByRole("alertdialog");
    await ask.getByLabel("User name").fill("lee");
    await ask.getByLabel("Password", { exact: true }).fill("secret");
    await page.keyboard.press("Escape");
    await t.check("own: Escape closes the question alone", await waitFor(async () => (await ask.count()) === 0));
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
    await page.evaluate(() => localStorage.setItem("dcimsum.rows", "100"));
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

  // What a machine prints while nobody looks: kept once it is turned on, read on its BMC tab, and the same port
  // for whoever opens a console on it.
  await t.step("serial output is kept", async () => {
    const at = `/devices/${id("cn010")}/bmc`;
    const { page } = await t.open("admin", at);
    const part = page.locator("section", { has: page.getByRole("heading", { name: "Serial output" }) });
    await part.getByRole("button", { name: "Start recording" }).click();
    await t.check("kept: it says that it records", await waitFor(async () => (await part.innerText()).includes("Recording"), 40000), await part.innerText());
    const log = part.getByRole("log");
    await t.check("kept: what the machine printed stands there with its time", await waitFor(async () => /\d\d:\d\d[\s\S]*cn010/.test(await log.innerText().catch(() => "")), 40000), await part.innerText());
    const ports = async () => (await list()).filter((c) => c.device === "cn010" && c.kind === "serial");
    const open = await ports();
    await t.check("kept: it holds the port open by itself", open.length === 1 && open[0].recorded && open[0].watching === 0, JSON.stringify(open));
    await part.getByLabel("Search the output").fill("no such words");
    await t.check("kept: a search that finds nothing says so", await waitFor(async () => (await log.innerText()).includes("No matching lines.")));
    await part.getByLabel("Search the output").fill("CN010");
    await t.check("kept: a search finds the lines with the words", await waitFor(async () => { const all = (await log.locator("[data-line]").allInnerTexts()); return all.length > 0 && all.every((l) => /cn010/i.test(l)); }), await log.innerText());
    const [file] = await Promise.all([page.waitForEvent("download"), part.getByRole("link", { name: "Download" }).click()]);
    await t.check("kept: all of it is a file", file.suggestedFilename() === "cn010-serial.txt" && /Z .*cn010/.test(readFileSync(await file.path(), "utf8")), file.suggestedFilename());
    // Nobody else is asked for the port: a console joins what is there.
    await api.post(`/devices/${id("cn010")}/consoles`, { kind: "serial" });
    await t.check("kept: a console on it is the same one", (await ports()).length === 1);
    await part.getByRole("button", { name: "Stop recording" }).click();
    await t.check("kept: turned off, it lets the port go and keeps what it has", await waitFor(async () => (await ports()).length === 0, 40000) && (await part.innerText()).includes("Not recorded") && (await part.getByRole("link", { name: "Download" }).count()) === 1, await part.innerText());
    const v = await t.open("vera", at);
    await v.page.getByRole("heading", { name: "Settings" }).first().waitFor({ timeout: 3000 }).catch(() => {});
    await t.check("kept: who may not open consoles does not see it", (await v.page.getByRole("heading", { name: "Serial output" }).count()) === 0);
  });
}
