// Finding machines on the network, against machines that answer: an admin looks through a few
// loopback addresses of this container, leaves the page and comes back, adds what was found,
// puts a moved one right, and stops a look; and what the others see of it. Every address is of
// 127.0.0.0/8, so nothing leaves the container.
import { spawn } from "node:child_process";
import { createServer } from "node:net";
import { device, sleep, user, waitFor } from "./lib.mjs";

// Four machines: two with both sides, one with only an operating system, and one whose record
// has another address.
const serial = (n) => `EX-FLOW-${n}`;
const machines = [1, 2, 3, 4].map((n) => ({
  ssh: `127.0.1.${n}:22`,
  redfish: n < 3 ? `127.0.1.10${n}:443` : "",
  user: "dcimsum",
  password: "right for nodes",
  bmc_user: "operator",
  bmc_password: "right for bmcs",
  hostname: `cn0${n}`,
  manufacturer: "Example",
  model: "EX-1",
  serial: serial(n),
  uuid: `4c4c4544-0031-4a10-8054-b0000000000${n}`,
  mac: `02:00:5e:10:00:0${n}`,
}));
// And one address that takes the connection and never says a word: the scan waits for it, so the
// page is left before the scan is over.
const quiet = "127.0.3.1";
const targets = `127.0.1.1-5, 127.0.1.101-102, ${quiet}`;

// pretend runs the machines (test/pretend), and gives what stops them.
async function pretend() {
  const proc = spawn("./pretend", [], { cwd: "/w", stdio: ["pipe", "pipe", "inherit"] });
  proc.stdin.write(JSON.stringify(machines) + "\n");
  await new Promise((up, fail) => {
    proc.stdout.once("data", up);
    proc.once("exit", (code) => fail(new Error(`the pretended machines ended with ${code}`)));
  });
  return () => proc.stdin.end();
}

export default async function (t) {
  const { api, server } = t;
  // A server that collects nothing looks for nothing either.
  await server.stop();
  await server.start({ collect: true });
  const stop = await pretend();
  // An SSH port that takes the connection and never says a word: each address costs its wait, so
  // a look through many of them is still at work when it is stopped.
  const mute = [createServer(() => {}).listen(2222), createServer(() => {}).listen(22, quiet)];
  try {
    await flow(t, api, server);
  } finally {
    stop();
    for (const m of mute) m.close();
  }
}

async function flow(t, api, server) {
  const row = (page, name) => page.locator("tbody tr", { hasText: name });
  const rows = (page) => page.locator("table tbody tr").count();
  const scan = () => api.get("/scan");

  await t.step("the way in", async () => {
    // Wide enough for all of the columns in Safari as well, which leaves the scroll bar out of the width.
    const { page } = await t.open("admin", "/", { ctx: { viewport: { width: 1320, height: 800 } } });
    await page.getByRole("link", { name: "Discover devices" }).click();
    await page.waitForURL("**/devices/find");
    await page.getByText("Devices that respond are listed here.").waitFor();
    await t.check("the overview of an empty installation leads to it", true);
    await page.goto(t.base + "/devices");
    const link = page.getByRole("link", { name: "Discover devices" });
    await link.waitFor();
    await t.check("so does the empty list of devices, once", (await link.count()) === 1);
  });

  // What the records say before: the fourth machine at an address it no longer has, and a name
  // that is taken.
  const rack = { kind: "server" };
  const moved = await api.post("/devices", device("old-cn04", { ...rack, host_ip: "127.0.1.44", recorded_serial: serial(4), collect_enabled: false }));
  await api.post("/devices", device("web02", { ...rack, collect_enabled: false }));
  await api.post("/credentials", { name: "node password", kind: "ssh_password", username: "dcimsum", secret: "right for nodes" });
  await api.post("/credentials", { name: "bmc password", kind: "bmc", username: "operator", secret: "right for bmcs" });
  const elsewhere = await api.post("/credentials", { name: "of another site", kind: "ssh_password", username: "root", secret: "wrong for nodes" });
  await api.post("/credential-rules", { purpose: "ssh", match: "all", value: "", credential_id: elsewhere.id, priority: 0 });

  const { page } = await t.open("admin", "/devices/find", { ctx: { viewport: { width: 1320, height: 800 } } });
  const addresses = page.getByLabel("Targets", { exact: true });

  await t.step("what is typed", async () => {
    await addresses.fill("127.0.1.1/99");
    await page.locator("form .error-text").waitFor();
    await t.check("a word that is no address is said under the field, before a scan", /Enter a network/.test(await page.locator("form .error-text").innerText()));
    await addresses.fill(targets);
    await page.getByText("8 addresses", { exact: true }).waitFor();
    await t.check("the addresses are counted as they are typed", true);
  });

  await t.step("scan", async () => {
    await page.getByLabel("SSH servers").click();
    await page.getByRole("option", { name: "Sign in with node password" }).click();
    await page.getByLabel("BMCs").click();
    await page.getByRole("option", { name: "Sign in with bmc password" }).click();
    await page.getByRole("button", { name: "Scan", exact: true }).click();
    // The two sides of a machine are two machines until both are signed in to: added now they would stay so.
    await waitFor(async () => (await rows(page)) >= 2, 15_000);
    const early = await page.locator("table tbody").innerText();
    await t.check("while it works what was found waits for the sign-in and is not to be added", /Waiting/.test(early) && (await page.locator("tbody input[type=checkbox]").count()) === 0 && (await page.getByRole("progressbar").isVisible()), early.replace(/\s+/g, " "));
    // Left while it works, and come back to.
    await page.getByRole("button", { name: "Manage", exact: true }).click();
    await page.getByRole("dialog", { name: "Manage" }).getByRole("button", { name: "Job history", exact: true }).click();
    await page.locator("main h1", { hasText: "Job history" }).waitFor();
    const told = page.getByText("Network scan finished: 4 devices found.");
    await told.waitFor({ timeout: 30000 });
    await t.check("its end is told on another page", true);
    await page.getByRole("button", { name: "Open", exact: true }).click();
    await page.waitForURL("**/devices/find");
    await row(page, "cn01").waitFor();
    await t.check("the four machines are there, the two sides of one in a row", (await rows(page)) === 4, `${await rows(page)} rows`);
    const one = await row(page, "cn01").innerText();
    await t.check("a row has both addresses, the serial and that it is new", ["127.0.1.1", "127.0.1.101", serial(1), "New", "Signed in"].every((x) => one.includes(x)), one.replace(/\s+/g, " "));
    const four = await row(page, "old-cn04").innerText();
    await t.check("one on record elsewhere is told by its serial", /recorded at 127\.0\.1\.44/.test(four), four.replace(/\s+/g, " "));
    await t.check("the form has what was asked", (await addresses.inputValue()) === targets && /node password/.test(await page.getByLabel("SSH servers").innerText()));
  });

  await t.step("details", async () => {
    await row(page, "cn02").getByRole("button").click();
    const sheet = page.getByRole("dialog");
    await sheet.waitFor();
    const text = await sheet.innerText();
    await t.check("a machine's sheet has its key, certificate and OS", /SHA256:/.test(text) && /Example Linux 9/.test(text) && /Redfish 1\.15\.0/.test(text));
    await page.keyboard.press("Escape");
    await sheet.waitFor({ state: "detached" });
  });

  await t.step("move", async () => {
    await page.getByRole("radio", { name: /^Address changed/ }).click();
    await t.check("the filter leaves the moved one", (await waitFor(async () => (await rows(page)) === 1)) === true);
    await page.getByRole("checkbox", { name: "Select cn04" }).check();
    await page.getByRole("button", { name: "Update 1 address" }).click();
    const box = page.getByRole("alertdialog");
    await box.waitFor();
    await t.check("the box names the device and both addresses", /old-cn04\s+127\.0\.1\.44 to 127\.0\.1\.4/.test(await box.innerText()), (await box.innerText()).replace(/\s+/g, " "));
    await box.getByRole("button", { name: "Update", exact: true }).click();
    await box.waitFor({ state: "detached" });
    const now = await api.get(`/devices/${moved.id}`);
    await t.check("the record has the new address", now.host_ip === "127.0.1.4", `${now.host_ip}`);
    await page.getByRole("radio", { name: /^All/ }).click();
    await waitFor(async () => !/recorded at/.test(await row(page, "old-cn04").innerText()));
    await t.check("and the row no longer says it moved", !/recorded at/.test(await row(page, "old-cn04").innerText()));
  });

  await t.step("add", async () => {
    await page.getByRole("checkbox", { name: "Select all devices that can be added or updated" }).check();
    await page.getByRole("button", { name: "Add 3 devices" }).click();
    const sheet = page.getByRole("dialog");
    const names = sheet.getByRole("textbox", { name: "Name", exact: true });
    await names.first().waitFor();
    const list = () => names.evaluateAll((xs) => xs.map((x) => x.value).join(","));
    await t.check("the names are the hostnames", (await list()) === "cn01,cn02,cn03", await list());
    // Each keeps what signed in to it, though a rule has another for every device.
    await t.check("each says the credential it gets", /node password/.test(await sheet.locator("tbody tr").first().innerText()) && /bmc password/.test(await sheet.locator("tbody tr").first().innerText()));
    const own = sheet.getByRole("switch", { name: "Assign the credential that signed in" });
    await own.click();
    await t.check("left to the rules, each has the one of the rule", await waitFor(async () => /of another site\s+by a rule/.test(await sheet.locator("tbody tr").first().innerText())), await sheet.locator("tbody tr").first().innerText());
    await own.click();
    await waitFor(async () => /node password/.test(await sheet.locator("tbody tr").first().innerText()));
    await sheet.getByRole("radio", { name: "Prefix and number" }).click();
    await sheet.getByLabel("Prefix", { exact: true }).fill("web");
    await waitFor(async () => (await list()) === "web03,web04,web05");
    await t.check("numbers go on after the highest there is", (await list()) === "web03,web04,web05", await list());
    await sheet.getByLabel("Start number").fill("1");
    await waitFor(async () => (await list()) === "web01,web03,web04");
    await t.check("from a first number, a name that is taken is passed over", (await list()) === "web01,web03,web04", await list());
    await names.nth(1).fill("web02");
    await sheet.getByText("Another device already has this name.").waitFor();
    await t.check("a name that is taken is said before anything is saved", await sheet.getByRole("button", { name: "Add 2 devices" }).isVisible());
    await sheet.getByLabel("Tags").fill("found");
    await page.keyboard.press("Enter");
    await waitFor(() => sheet.getByRole("button", { name: "Add 2 devices" }).isEnabled());
    await sheet.getByRole("button", { name: "Add 2 devices" }).click();
    await waitFor(async () => (await names.count()) === 1);
    await t.check("the one that could not be added stays, with the reason", (await names.count()) === 1 && (await sheet.getByText("Another device already has this name.").isVisible()));
    await names.first().fill("web05");
    await waitFor(() => sheet.getByRole("button", { name: "Add 1 device" }).isEnabled());
    await sheet.getByRole("button", { name: "Add 1 device" }).click();
    await sheet.waitFor({ state: "detached" });
    const made = (await api.get("/devices?tag=found&limit=10")).items;
    const one = made.find((d) => d.name === "web01");
    await t.check("all three are devices, with the tag", made.length === 3, made.map((d) => d.name).join(","));
    const runs = async () => (await api.get(`/devices/${one.id}/runs?limit=10`)).items ?? [];
    await t.check("and read with what signed in", await waitFor(async () => (await runs()).some((r) => r.source === "ssh" && r.outcome === "ok"), 15_000), JSON.stringify((await runs()).map((r) => [r.source, r.outcome, r.error_class])));
    await t.check("and with both addresses", one?.host_ip === "127.0.1.1" && one?.bmc_address === "127.0.1.101", JSON.stringify([one?.host_ip, one?.bmc_address]));
    await waitFor(async () => (await scan()).machines.every((m) => m.state === "recorded"));
    await t.check("nothing found is new any more", (await scan()).machines.every((m) => m.state === "recorded"));
    const jobs = (await api.get("/jobs?limit=10")).items.filter((j) => j.kind === "collect");
    await t.check("they are collected from at once", jobs.length >= 1, `${jobs.length} jobs`);
  });

  await t.step("stop", async () => {
    await page.goto(t.base + "/devices/find?targets=127.0.2.0%2F23");
    await page.getByText("510 addresses", { exact: true }).waitFor();
    await t.check("a link can name the network", (await addresses.inputValue()) === "127.0.2.0/23");
    await page.getByLabel("BMCs").click();
    await page.getByRole("option", { name: "Do not scan" }).click();
    await page.getByLabel("SSH port").fill("2222");
    await page.getByRole("button", { name: "Scan", exact: true }).click();
    await page.getByRole("progressbar").waitFor();
    const second = await api.req("POST", "/scan", { targets: "127.0.1.1" });
    await t.check("a second scan is refused while one is at work", second.status === 409 && second.data.code === "scan_running", `${second.status} ${second.data.code}`);
    await page.getByRole("button", { name: "Stop" }).click();
    await page.getByText(/^Stopped after \d+ of 510 addresses\./).waitFor({ timeout: 20000 });
    await t.check("stopped, it says how far it came, and can start again", await page.getByRole("button", { name: "Scan", exact: true }).isEnabled());
  });

  await t.step("restart", async () => {
    await page.getByRole("button", { name: "Scan", exact: true }).click();
    await page.getByRole("progressbar").waitFor();
    // Killed, as by a crash or a power cut: stopped in order, it would end the scan itself.
    const gone = new Promise((r) => server.proc.once("exit", r));
    server.proc.kill("SIGKILL");
    await gone;
    await server.start({ collect: true });
    await page.goto(t.base + "/devices/find");
    await page.getByText(/^The server restarted after \d+ of 510 addresses\./).waitFor({ timeout: 20000 });
    await t.check("a restart in the middle is said on the page", true);
  });

  await t.step("others", async () => {
    await user(api, "olive", "operator");
    await user(api, "vera", "viewer");
    const o = (await t.open("olive", "/devices/find")).page;
    await o.locator("main h1").waitFor();
    await sleep(500);
    await t.check("an operator sees what was found and no form", (await o.locator("main form").count()) === 0 && (await o.getByText(/^The server restarted/).isVisible()));
    const v = (await t.open("vera", "/devices/find")).page;
    await t.check("a viewer is told that it is not theirs, at its address", await waitFor(async () => (await v.locator("main").getByText("Your account does not have access to this page.").count()) === 1 && new URL(v.url()).pathname === "/devices/find"));
    await v.goto(t.base + "/devices");
    await v.locator("main h1").waitFor();
    await t.check("and the list has no way in", (await v.getByRole("link", { name: "Discover devices" }).count()) === 0);
    await t.check("no page broke", o.errors.length + v.errors.length + page.errors.length === 0, [...o.errors, ...v.errors, ...page.errors].join("; "));
  });
}
