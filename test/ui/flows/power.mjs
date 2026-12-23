// Turning devices on and off from their pages, on the machines of the example: they exist in the
// server's memory and answer as BMCs do, so the whole way of an order is walked and nothing is
// sent to anyone.
import { Api, login, password, waitFor } from "./lib.mjs";

export const fresh = true;

export default async function (t) {
  // Orders are given by collection, so the server starts again with it. Every device here is one of
  // the example's.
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

  const menu = (page) => page.getByRole("button", { name: "Power", exact: true });
  const pick = async (page, item) => {
    await menu(page).click();
    await page.getByRole("menuitem", { name: item, exact: true }).click();
    return page.getByRole("alertdialog");
  };
  const orders = async (query) => (await api.get("/power/actions?" + query)).items;

  await t.step("shut down", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn001")}`);
    const ask = await pick(page, "Shut down");
    const said = await ask.innerText();
    await t.check("shut down: the window names the device and says what happens", said.includes("Shut down cn001?") && said.includes("Asks the operating system"), said.replaceAll("\n", " "));
    await ask.getByRole("button", { name: "Cancel" }).click();
    await t.check("shut down: nothing is sent when it is canceled", (await orders(`device_id=${id("cn001")}`)).length === 0);
    await (await pick(page, "Shut down")).getByRole("button", { name: "Shut down" }).click();
    const going = page.getByRole("button", { name: "Shut down in progress" });
    await t.check("shut down: the button says what is under way and cannot be pressed", (await waitFor(() => going.isVisible(), 5000)) && (await going.isDisabled()));
    const told = await waitFor(() => page.getByText("cn001: Shut down. Done, confirmed by the BMC").first().isVisible(), 40000);
    await t.check("shut down: its end is told once the BMC shows it", told);
    await t.check("shut down: the head says who turned it off", await waitFor(() => page.getByText(/Powered off by admin/).isVisible(), 10000));
    const issues = (await api.get(`/issues?device=${id("cn001")}`)).items.map((i) => i.code);
    await t.check("shut down: being off on purpose is no issue", !issues.includes("power_off"), issues.join(", "));
  });

  await t.step("force off", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn002")}`);
    const ask = await pick(page, "Force power off");
    const go = ask.getByRole("button", { name: "Force power off" });
    const before = await go.isDisabled();
    // The name field by its class: a node's window has a field of minutes too.
    await ask.locator("input.mono").fill("cn00");
    const half = await go.isDisabled();
    await ask.locator("input.mono").fill("cn002");
    await t.check("force off: the button works once the name is typed", before && half && (await go.isEnabled()));
    // cn002 is a node of the example's Slurm, whose jobs take a while: this is about the switch alone.
    await ask.getByRole("radiogroup", { name: "The nodes" }).getByRole("radio", { name: "Go ahead now" }).click();
    await go.click();
    await t.check("force off: done", await waitFor(async () => (await orders(`device_id=${id("cn002")}`))[0]?.state === "confirmed", 30000));
  });

  await t.step("already so", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn003")}`);
    await (await pick(page, "Power on")).getByRole("button", { name: "Power on" }).click();
    await t.check("power on: a device that is on says so, and gets nothing", await waitFor(() => page.getByText("cn003: Power on. Already in that state").first().isVisible(), 20000));
    await t.check("power on: nothing was sent", (await orders(`device_id=${id("cn003")}`))[0]?.sent_at == null);
  });

  await t.step("bmc tab", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn003")}/bmc`);
    const control = page.locator("main section", { has: page.getByRole("heading", { name: "Remote control" }) });
    await control.getByRole("button", { name: "Change" }).click();
    const ask = page.getByRole("alertdialog");
    await ask.locator("button[aria-haspopup=listbox]").click();
    await page.getByRole("option", { name: "Network" }).click();
    await ask.getByRole("button", { name: "Change" }).click();
    await t.check("bmc tab: the boot device set is read back from the BMC", await waitFor(async () => /Next boot device\s+Network, once/.test(await control.innerText()), 20000), (await control.innerText()).replaceAll("\n", " "));
    await control.getByRole("button", { name: "Turn on identify LED" }).click();
    await t.check("bmc tab: the light is on, and can be turned off", await waitFor(() => control.getByRole("button", { name: "Turn off identify LED" }).isEnabled(), 20000));
    const link = control.getByRole("link", { name: "Open the BMC web page" });
    await t.check("bmc tab: the link to the BMC opens apart", /^https:\/\//.test(await link.getAttribute("href")) && (await link.getAttribute("target")) === "_blank");
    const log = page.locator("main section", { has: page.getByRole("heading", { name: "Command history" }) });
    await t.check("bmc tab: the orders are listed with what became of them", await waitFor(async () => /Next boot device: Network, once[\s\S]*Done, confirmed by the BMC/.test(await log.innerText()), 5000));
    // A BMC that does not answer.
    await page.route("**/api/v1/devices/*/power", (route) =>
      route.fulfill({ json: { device_id: 1, source: "", power: "", boot_device: "", boot_always: false, boot_devices: [], identify: "", actions: [], error_class: "unreachable", error_detail: "no answer" } }),
    );
    await page.reload();
    await t.check("bmc tab: a BMC that does not answer is said so, with a way to try again", await waitFor(async () => /could not be read[\s\S]*Connection failed|could not be read[\s\S]*no response/.test(await control.innerText()), 10000) && (await control.getByRole("button", { name: "Try again" }).isVisible()));
  });

  await t.step("several", async () => {
    const { page } = await t.open("admin", "/devices?q=cn00");
    for (const n of ["cn001", "cn002", "cn003"]) await page.locator("main tbody tr", { hasText: n }).getByRole("checkbox").click();
    const ask = await pick(page, "Power on");
    const named = await waitFor(async () => /Power on 3 devices\?[\s\S]*cn001, cn002, cn003[\s\S]*one after another, 2 s apart/.test(await ask.innerText()));
    await t.check("several: the window counts and names them, and says how they start", named, (await ask.innerText()).replaceAll("\n", " "));
    const go = ask.getByRole("button", { name: "Power on" });
    const held = await go.isDisabled();
    await ask.getByRole("textbox").fill("3");
    await go.click();
    await t.check("several: how many there are is typed first", held);
    await page.getByRole("button", { name: "Open" }).first().click();
    await page.waitForURL(/\/jobs\/\d+/);
    const rows = page.locator("main tbody");
    await t.check(
      "several: the job's page says what became of each",
      await waitFor(async () => {
        const text = await rows.innerText();
        return (text.match(/Done, confirmed by the BMC/g) ?? []).length === 2 && text.includes("Already in that state");
      }, 60000),
      (await rows.innerText()).replaceAll("\n", " "),
    );
  });

  await t.step("an overlap", async () => {
    await api.post("/power", { device_ids: [id("cn004")], action: "shutdown" });
    const second = await api.req("POST", "/power", { device_ids: [id("cn004")], action: "force_off" });
    await t.check("overlap: a second order to a device is refused", second.status === 409 && second.data.code === "power_busy", `${second.status} ${second.data?.code}`);
  });

  await t.step("who may", async () => {
    const operator = await t.open("olga", `/devices/${id("cn005")}`);
    await operator.page.getByRole("button", { name: "Edit" }).first().waitFor();
    await t.check("who may: an operator has no power button at first", !(await menu(operator.page).isVisible()));
    const { page } = await t.open("admin", "/settings/power");
    await page.getByRole("dialog").locator("button[aria-haspopup=listbox]").click();
    await page.getByRole("option", { name: "Admins and operators" }).click();
    await page.getByRole("button", { name: "Save" }).click();
    await t.check("who may: the setting gives it to operators on the page that is open", await waitFor(() => menu(operator.page).isVisible(), 10000));
    const viewer = await t.open("vera", `/devices/${id("cn003")}/bmc`);
    await viewer.page.getByRole("heading", { name: "Remote control" }).waitFor();
    await viewer.page.getByRole("heading", { name: "Command history" }).waitFor();
    await t.check("who may: a viewer sees the orders and can give none", !(await menu(viewer.page).isVisible()) && (await viewer.page.getByRole("button", { name: "Change" }).count()) === 0 && (await viewer.page.getByRole("heading", { name: "Command history" }).isVisible()));
    const vera = await login(t.base, "vera");
    await t.check("who may: the server refuses a viewer as well", (await vera.req("POST", "/power", { device_ids: [id("cn005")], action: "force_off" })).status === 403);
  });

  await t.step("the audit log", async () => {
    const list = (await api.get("/audit?limit=200")).items.map((e) => `${e.action} ${e.summary}`);
    await t.check("audit: each order is there with its device", list.some((s) => s.startsWith("device.power_shutdown cn001")) && list.some((s) => s.startsWith("device.power_force_off cn002")));
  });
}
