// A device's graphical console: opened from the console menu or the BMC tab, shown by noVNC, and
// ended. The machines of the example show a text console's screen, black with grey bars, from the
// server's memory. With LAB set and the flows on the lab's network (scripts/lab.sh), the lab's VNC
// server kvm1 behind the jump host is opened as well, which shows one blue.
import { Api, login, password, sleep, waitFor } from "./lib.mjs";

export const fresh = true;

// pixel reads one pixel of what noVNC drew, in the picture's own pixels.
const pixel = (page, x, y) =>
  page.evaluate(
    ([x, y]) => {
      const c = document.querySelector("[data-screen] canvas");
      if (!c || c.width < x + 1 || c.height < y + 1) return null;
      const d = c.getContext("2d").getImageData(x, y, 1, 1).data;
      return [d[0], d[1], d[2]];
    },
    [x, y],
  );
const near = (got, want) => !!got && got.every((v, i) => Math.abs(v - want[i]) <= 8);

export default async function (t) {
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
  await api.post("/users", { username: "vera", display_name: "", password, role: "viewer", locale: "en" });
  await api.post("/users", { username: "otto", display_name: "", password, role: "operator", locale: "en" });
  const audit = async () => (await api.get("/audit?limit=50")).items.map((e) => `${e.action} ${e.summary} ${e.actor}`);

  await t.step("opened from the console menu", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn001")}`);
    await page.getByRole("button", { name: "Console", exact: true }).click();
    await page.getByRole("menuitem", { name: "Graphical console", exact: true }).click();
    const ask = page.getByRole("alertdialog");
    await t.check("dialog: it says what it opens", (await ask.textContent()).includes("Open the graphical console of cn001"));
    await t.check("dialog: VNC is the way at first", (await ask.getByRole("radio", { name: "VNC" }).getAttribute("aria-checked")) === "true");
    await ask.getByLabel("Port").fill("70000");
    await t.check("dialog: a port out of range is refused", await ask.getByRole("button", { name: "Open", exact: true }).isDisabled());
    await ask.getByLabel("Port").fill("");
    await ask.getByRole("button", { name: "Open", exact: true }).click();
    await page.waitForURL(/\/screen\/[0-9a-f]+$/, { timeout: 15000 });
    const grey = await waitFor(async () => near(await pixel(page, 12, 12), [0xaa, 0xaa, 0xaa]), 15000);
    await t.check("page: the machine's screen is drawn", grey, JSON.stringify(await pixel(page, 12, 12)));
    await t.check("page: and black where no letters are", near(await pixel(page, 790, 590), [0, 0, 0]), JSON.stringify(await pixel(page, 790, 590)));
    await t.check("page: it is named", (await page.locator("main h1").textContent()) === "cn001");
    await t.check("page: Ctrl+Alt+Del can be sent", await page.getByRole("button", { name: "Send Ctrl+Alt+Del" }).isEnabled());
    // The screen takes every key, Tab too: Ctrl+Alt alone gives the keyboard back to the bar.
    await t.check("keys: the screen has the keyboard once it is on", await waitFor(() => page.evaluate(() => document.activeElement?.tagName === "CANVAS")));
    await t.check("keys: and says how to take it back", await page.getByText("Release the keyboard: Ctrl+Alt").isVisible());
    await page.keyboard.press("Tab");
    await t.check("keys: Tab stays with the screen", await page.evaluate(() => document.activeElement?.tagName === "CANVAS"));
    await page.keyboard.down("Control");
    await page.keyboard.down("Alt");
    await page.keyboard.up("Alt");
    await page.keyboard.up("Control");
    await t.check("keys: Ctrl+Alt hands the keyboard to the bar, at its first button", await waitFor(() => page.evaluate(() => document.activeElement?.textContent.trim() === "Special keys")), await page.evaluate(() => document.activeElement?.outerHTML.slice(0, 80)));
    await page.keyboard.press("Tab");
    await page.keyboard.press("Tab");
    await t.check("keys: from where Tab reaches Ctrl+Alt+Del", await page.evaluate(() => document.activeElement?.getAttribute("aria-label") === "Send Ctrl+Alt+Del"), await page.evaluate(() => document.activeElement?.outerHTML.slice(0, 80)));
    const named = await page.title();
    const consoleAt = page.url();
    const open = await audit();
    await t.check("audit: the opening", open.some((s) => s.startsWith("device.kvm_open cn001 admin")), open.slice(0, 4).join(" | "));
    await page.getByRole("button", { name: "End", exact: true }).click();
    await page.waitForURL(new RegExp(`/devices/${id("cn001")}/bmc$`), { timeout: 10000 });
    const ended = await waitFor(async () => (await audit()).some((s) => s.startsWith("device.kvm_close cn001 admin")));
    await t.check("audit: the end", ended);
    await t.check("page: the tab has its own name back", /cn001, Graphical/.test(named) && (await waitFor(async () => !/Graphical/.test(await page.title()), 5000)), `${named} -> ${await page.title()}`);
    await page.goBack();
    await t.check("page: going back to a console that was ended says that it is over", page.url() !== consoleAt || (await waitFor(() => page.getByText("This graphical console has ended.").isVisible(), 5000)), (await page.locator("body").innerText()).slice(0, 200));
    await t.check("page: nothing is left open", (await api.get("/kvm")).items.length === 0);
    await t.check("page: no errors", page.errors.length === 0, page.errors.join(" | "));
  });

  await t.step("the second time", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn004")}`);
    const drawn = () => waitFor(async () => near(await pixel(page, 12, 12), [0xaa, 0xaa, 0xaa]), 15000);
    await page.getByRole("button", { name: "Console", exact: true }).click();
    await page.getByRole("menuitem", { name: "Graphical console", exact: true }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Open", exact: true }).click();
    await page.waitForURL(/\/screen\//, { timeout: 15000 });
    await drawn();
    // The server ends a graphical console with its page; the page read again goes on with another.
    // The answer to the page is a slow one, as over a long line: Firefox ends the connections of a page that is left as
    // it asks for the next one, and the page that is still there took it for the end of the console.
    const before = page.url();
    await page.route("**/screen/*", async (r) => {
      if (r.request().isNavigationRequest()) await sleep(1500);
      await r.continue();
    });
    await page.reload();
    await page.unroute("**/screen/*");
    await t.check("again: a page that is read again goes on", (await drawn()) && page.url() !== before && (await waitFor(async () => (await api.get("/kvm")).items.length === 1)), page.url());
    // Every key pressed is one the server passes on: the message begins with 4, and 1 for down.
    const sent = [];
    page.on("websocket", (ws) => ws.on("framesent", (f) => typeof f.payload !== "string" && f.payload[0] === 4 && f.payload[1] === 1 && sent.push(f.payload.readUInt32BE(4).toString(16))));
    await page.reload();
    await drawn();
    await page.getByRole("button", { name: "Special keys" }).click();
    const row = page.getByRole("group", { name: "Special keys" });
    await row.getByRole("button", { name: "F2", exact: true }).click();
    await row.getByRole("button", { name: "Del", exact: true }).click();
    await t.check("again: the keys that have buttons go to the machine", await waitFor(() => sent.join(" ") === "ffbf ffff"), sent.join(" "));
    await page.getByRole("button", { name: "End", exact: true }).click();
    await page.waitForURL(/\/bmc$/);
    await page.goto(t.base + `/devices/${id("cn004")}`);
    await page.getByRole("button", { name: "Graphical console", exact: true }).click();
    await t.check("again: one press opens it the way it was opened before", (await drawn()) && (await page.getByRole("alertdialog").count()) === 0);
    await page.getByRole("button", { name: "End", exact: true }).click();
    await page.waitForURL(/\/bmc$/);
    await page.getByRole("button", { name: "Open in another way" }).click();
    await t.check("again: and another way is asked for apart", await page.getByRole("alertdialog").isVisible());
    await page.context().close();
  });

  await t.step("the BMC tab", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn002")}/bmc`);
    const link = page.getByRole("link", { name: "Open the BMC's console page" });
    await link.waitFor({ timeout: 10000 });
    const row = page.locator("dl > div", { has: link });
    await t.check("bmc tab: the BMC's own console page", (await link.getAttribute("href"))?.startsWith("https://"), await link.getAttribute("href"));
    await row.getByRole("button", { name: "Open in dcimsum" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Open", exact: true }).click();
    await page.waitForURL(/\/screen\//, { timeout: 15000 });
    await t.check("bmc tab: it opens", await waitFor(async () => near(await pixel(page, 12, 12), [0xaa, 0xaa, 0xaa]), 15000));
    // The page is closed: the console ends with it.
    await page.close();
    await t.check("closed: it ends with the page", await waitFor(async () => (await audit()).some((s) => s.startsWith("device.kvm_close cn002")), 8000));
  });

  await t.step("who may", async () => {
    const { page } = await t.open("vera", `/devices/${id("cn001")}/bmc`);
    await page.getByRole("link", { name: "Open the BMC's console page" }).waitFor({ timeout: 10000 });
    await t.check("viewer: no console menu", (await page.getByRole("button", { name: "Console", exact: true }).count()) === 0);
    await t.check("viewer: the BMC's page, and nothing of dcimsum's", (await page.getByRole("button", { name: "Open in dcimsum" }).count()) === 0 && (await page.getByRole("link", { name: "Open the BMC's console page" }).count()) === 1);
    for (const who of ["vera", "otto"]) {
      const as = await login(t.base, who);
      const r = await as.req("POST", `/devices/${id("cn001")}/kvm`, { way: "vnc" });
      await t.check(`${who}: the server refuses`, r.status === 403, `${r.status}`);
    }
    // Another person's console is not there for an operator who may open consoles.
    const s = await api.post(`/devices/${id("cn003")}/kvm`, { way: "vnc" });
    await api.put("/settings", { values: { "console.role": "operator" } }, (await api.get("/settings")).version);
    const otto = await t.open("otto", `/screen/${s.id}`);
    await t.check("operator: another person's is gone", await waitFor(async () => (await otto.page.getByText("This graphical console has ended.").count()) === 1, 8000));
    await api.del(`/kvm/${s.id}`);
    // VNC on another port than 5900 is for admins: an operator's dialog has no port for it, and the
    // server refuses one.
    await otto.page.goto(`${t.base}/devices/${id("cn001")}`);
    await otto.page.getByRole("button", { name: "Console", exact: true }).click();
    await otto.page.getByRole("menuitem", { name: "Graphical console", exact: true }).click();
    const ask = otto.page.getByRole("alertdialog");
    await ask.waitFor({ timeout: 10000 });
    await t.check("operator: no port for VNC", (await ask.getByLabel("Port").count()) === 0);
    await ask.getByRole("radio", { name: "OpenBMC KVM" }).click();
    await t.check("operator: a port for the OpenBMC KVM", (await ask.getByLabel("Port").count()) === 1);
    await ask.getByRole("button", { name: "Cancel", exact: true }).click();
    const r = await (await login(t.base, "otto")).req("POST", `/devices/${id("cn001")}/kvm`, { way: "vnc", port: 5901 });
    await t.check("operator: the server refuses another VNC port", r.status === 403, `${r.status}`);
  });

  if (!process.env.LAB) return;
  await t.step("the lab's VNC behind the jump host", async () => {
    const jump = await api.post("/credentials", { name: "jump", kind: "ssh_password", username: "jump", secret: "Lab-Jump-Pass1" });
    const path = await api.post("/access-paths", { name: "lab jump", hops: [{ host: "jump", port: 22, credential_id: jump.id }] });
    const vnc = await api.post("/credentials", { name: "kvm1", kind: "bmc", username: "admin", secret: "Lab-Kvm-Pass1" });
    const d = await api.post("/devices", { name: "kvm1", kind: "server", bmc_address: "kvm1", bmc_protocol: "redfish", bmc_access_path_id: path.id });
    await api.put(`/devices/${d.id}/credentials/bmc`, { credential_id: vnc.id });
    const { page } = await t.open("admin", `/devices/${d.id}/bmc`);
    await page.getByRole("button", { name: "Open in dcimsum" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Open", exact: true }).click();
    await page.waitForURL(/\/screen\//, { timeout: 30000 });
    const blue = await waitFor(async () => near(await pixel(page, 400, 300), [0x2f, 0x6f, 0x9f]), 20000);
    await t.check("lab: x11vnc's screen through the jump host", blue, JSON.stringify(await pixel(page, 400, 300)));
    await page.getByRole("button", { name: "End", exact: true }).click();
    // A wrong VNC password of one's own is refused on the page.
    await page.waitForURL(/\/bmc$/);
    await page.getByRole("button", { name: "Open in another way" }).click();
    const ask = page.getByRole("alertdialog");
    await ask.getByRole("switch").click();
    await ask.getByLabel("VNC password", { exact: true }).fill("Not-The-Pass");
    await ask.getByRole("button", { name: "Open", exact: true }).click();
    const said = await waitFor(async () => (await ask.getByRole("alert").count()) === 1, 20000);
    const alert = said ? await ask.getByRole("alert").textContent() : "";
    await t.check("lab: a wrong password is said", said && alert === "The BMC refused the password of its graphical console.", alert);
    await ask.getByRole("button", { name: "Cancel", exact: true }).click();
    // That try is not what the next press opens it with.
    await page.getByRole("button", { name: "Open in dcimsum" }).click();
    await page.waitForURL(/\/screen\//, { timeout: 30000 });
    await t.check("lab: the way that worked opens it again without a question", await waitFor(async () => near(await pixel(page, 400, 300), [0x2f, 0x6f, 0x9f]), 20000));
  });
}
