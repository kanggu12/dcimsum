// The devices of the first run, against machines that answer (test/pretend): the networks offered, a look with the accounts given
// a step before, a BMC that lets nobody in and is left out until its password is right, all of it recorded and collected from
// with one press, and the way on from there into the racks. Every address is of 127.0.0.0/8: nothing leaves the container.
import { spawn } from "node:child_process";
import { login, password, sleep, waitFor } from "./lib.mjs";

export const fresh = true;

// Six machines. The BMC of the third has a password of its own.
const machines = [1, 2, 3, 4, 5, 6].map((n) => ({
  ssh: `127.0.4.${n}:22`,
  redfish: `127.0.4.${100 + n}:443`,
  user: "root",
  password: "right for nodes",
  bmc_user: "ADMIN",
  bmc_password: n === 3 ? "another" : "right for bmcs",
  hostname: `gpu0${n}`,
  manufacturer: "Example",
  model: "EX-1",
  serial: `EX-WIZ-${n}`,
  uuid: `4c4c4544-0031-4a10-8054-b0000000010${n}`,
  mac: `02:00:5e:10:01:0${n}`,
}));

export default async function (t) {
  await t.server.stop();
  await t.server.start({ collect: true });
  const proc = spawn("./pretend", [], { cwd: "/w", stdio: ["pipe", "pipe", "inherit"] });
  proc.stdin.write(JSON.stringify(machines) + "\n");
  await new Promise((up, fail) => {
    proc.stdout.once("data", up);
    proc.once("exit", (code) => fail(new Error(`the pretended machines ended with ${code}`)));
  });
  try {
    await flow(t);
  } finally {
    proc.stdin.end();
  }
}

async function flow(t) {
  const { page } = await t.open(null, `/setup?code=${t.server.setupCode()}`);
  const press = (name) => page.getByRole("button", { name }).last().click();
  const row = (name) => page.locator("tbody tr", { hasText: name });
  const targets = page.getByLabel("Targets", { exact: true });
  let api;

  await t.step("to the accounts", async () => {
    // What the server says of its own networks: in a container it has none to say.
    await page.route("**/api/v1/scan/networks", (r) => r.fulfill({ json: { items: ["127.0.4.0/25", "127.0.5.0/24"] } }));
    await page.getByLabel("Password", { exact: true }).fill(password);
    await page.getByLabel("Confirm password").fill(password);
    await press("Create admin");
    await page.getByLabel("Name of this installation").waitFor();
    api = await login(t.base, "admin");
    await press("Next");
    await page.getByRole("radio", { name: /Draw a new server room/ }).waitFor();
    await press("Next");
    await page.getByRole("button", { name: "Create room" }).and(page.locator(":enabled")).click();
    await page.getByRole("button", { name: "Create power" }).waitFor();
    await press("Skip");
    await page.getByLabel("User name").first().fill("root");
    await page.getByLabel("Password", { exact: true }).first().fill("right for nodes");
    await page.getByLabel("User name").last().fill("ADMIN");
    await page.getByLabel("Password", { exact: true }).last().fill("not this one");
    await press("Save and continue");
    await targets.waitFor();
  });

  await t.step("networks offered", async () => {
    const chip = (cidr) => page.getByRole("group", { name: "Networks nearby" }).getByRole("button", { name: cidr });
    await chip("127.0.5.0/24").waitFor();
    const at = await targets.inputValue();
    await chip("127.0.5.0/24").click();
    const both = await targets.inputValue();
    await chip("127.0.4.0/25").click();
    const other = await targets.inputValue();
    await t.check("wizard: the server's own networks are offered, and put into the range with a press", at === "127.0.4.0/25" && /127\.0\.5\.0\/24/.test(both) && other === "127.0.5.0/24", `"${at}", "${both}", "${other}"`);
  });

  await t.step("a password that is refused", async () => {
    await targets.fill("127.0.4.1-6, 127.0.4.101-106");
    let asked = 0;
    page.on("request", (r) => void (asked += r.method() === "POST" && r.url().endsWith("/api/v1/scan") ? 1 : 0));
    // Twice, before the first look is seen at work.
    await page.route("**/api/v1/scan", async (r) => (r.request().method() === "GET" && (await sleep(400)), r.fallback()));
    await targets.press("Enter");
    await sleep(150);
    await targets.press("Enter");
    // Six servers that let one in, and six BMCs that do not, the last of them not tried any more: whose they are nobody
    // knows yet.
    const six = await waitFor(async () => (await page.getByRole("button", { name: /Add 6 devices and collect/ }).count()) === 1, 30_000);
    const held = (await api.get("/scan")).machines.filter((m) => m.bmc?.sign_in === "held").length;
    await page.unroute("**/api/v1/scan");
    await t.check("wizard: Enter pressed twice looks once", asked === 1, `${asked} asked for`);
    // On a phone the four buttons go into more lines than one.
    const was = page.viewportSize();
    await page.setViewportSize({ width: 390, height: 844 });
    const out = await page.locator(".panel .btn").evaluateAll((all) => all.map((b) => b.getBoundingClientRect()).filter((b) => b.width && (b.left < 0 || b.right > innerWidth)).length);
    await page.setViewportSize(was);
    await t.check("wizard: on a phone every button of the step is in the window", out === 0, `${out} outside`);
    const typing = await targets.evaluate((el) => el === document.activeElement);
    await t.check("wizard: the BMCs that were not tried any more are not ticked either", !!six && held > 0, `six=${!!six}, ${held} not tried`);
    await t.check("wizard: the keyboard stays in the range while it is looked through", typing);
    const first = await page.locator("tbody tr").first().innerText();
    const ticked = await page.locator("tbody input:checked").count();
    await t.check("wizard: what let nobody in stands first and is not ticked, for it may be a server's own BMC", /Refused/i.test(first) && ticked >= 1, `${first.replace(/\s+/g, " ")}, ${ticked} ticked in view`);
    await press("Change the accounts");
    await page.getByRole("button", { name: "Change", exact: true }).last().click();
    await page.getByLabel("Password", { exact: true }).last().fill("right for bmcs");
    await press("Save and continue");
    await targets.waitFor();
    const kept = await targets.inputValue();
    await page.getByRole("button", { name: "Scan again" }).click();
    await waitFor(async () => (await page.getByRole("progressbar").count()) === 0 && (await row("gpu01").innerText()).includes("127.0.4.101"), 30_000);
    const rows = await page.locator("tbody tr").count();
    await t.check("wizard: with the right password each BMC is with its server, and the range is still there", kept === "127.0.4.1-6, 127.0.4.101-106" && rows === 7, `"${kept}", ${rows} rows`);
  });

  await t.step("a tick taken out", async () => {
    const one = page.getByRole("checkbox", { name: /gpu02/ });
    await one.click();
    const five = await waitFor(async () => (await page.getByRole("button", { name: /Add 5 devices and collect/ }).count()) === 1, 5000);
    const step = (n) => page.locator("ol li").nth(n).getByRole("button");
    await step(5).click();
    await page.getByRole("button", { name: "Change", exact: true }).first().waitFor();
    await step(6).click();
    await one.waitFor();
    const kept = !(await one.isChecked());
    await one.click();
    await t.check("wizard: a tick taken out stays out while another step is looked at", !!five && kept, `five=${!!five}, kept=${kept}`);
  });

  await t.step("added and collected", async () => {
    await press(/Add 6 devices and collect/);
    await waitFor(async () => (await api.get("/devices?limit=1")).total === 6, 10_000);
    const next = page.getByRole("button", { name: "Next" });
    await next.waitFor();
    const stays = (await page.getByLabel("Recorded").count()) === 6;
    const on = await waitFor(() => next.evaluate((b) => b === document.activeElement), 3000);
    await t.check("wizard: with a refused one left the keyboard goes on to Next", !!on);
    // On the narrowest phone it has no room beside the others, and stands at the right under them.
    const was = page.viewportSize();
    await page.setViewportSize({ width: 360, height: 780 });
    const [end, edge] = [await next.evaluate((b) => b.getBoundingClientRect().right), await targets.evaluate((i) => i.getBoundingClientRect().right)];
    await page.setViewportSize(was);
    await t.check("wizard: on a narrow phone the way on ends at the edge of the fields", Math.abs(end - edge) <= 1, `${end} and ${edge}`);
    await next.click();
    await page.getByRole("button", { name: "Open dcimsum" }).waitFor();
    const said = await waitFor(async () => /6 devices/.test(await page.locator("dl").innerText()) && (await page.getByText("Collected", { exact: true }).count()) === 1, 30_000);
    await t.check("wizard: one press records them and has them collected from", stays && !!said, `kept here=${stays}, ${(await page.locator("dl").innerText()).replace(/\s+/g, " ")}`);
  });

  await t.step("on into the racks", async () => {
    await page.getByRole("button", { name: /Put devices into racks/ }).click();
    await page.getByRole("heading", { name: "Find a place" }).first().waitFor();
    const ids = new URL(page.url()).searchParams.get("device")?.split(",").length;
    const named = await waitFor(async () => /gpu01[\s\S]*gpu06/.test(await page.locator("main").innerText()), 5000);
    await t.check("wizard: the devices are taken along to where they find a place", ids === 6 && !!named, page.url());
  });

  await t.step("the same networks later", async () => {
    await api.post("/prefixes", { cidr: "127.0.9.0/24", name: "BMC" });
    await page.goto(t.base + "/devices/find");
    const near = page.getByRole("group", { name: "Networks nearby" });
    await near.waitFor();
    const said = (await near.innerText()).replace(/\s+/g, " ");
    await t.check("find: networks on record are offered first, and then the server's own", /127\.0\.9\.0\/24.*127\.0\.4\.0\/25.*127\.0\.5\.0\/24/.test(said), said);
    await t.check("wizard: no error in the page while looking", page.errors.length === 0, page.errors.join(" | "));
  });
}
