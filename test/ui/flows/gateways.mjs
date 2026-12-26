// A gateway, from the page to a program that runs: it is added, started with the command that the page gives, connected,
// used as the beginning of a path, cut off, given another token and deleted. The program is the real one, beside the
// server, so there is no device to reach: what a gateway may go to is never the machine that it runs on.
import { spawn } from "node:child_process";
import { device, sleep, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  await user(api, "olive", "operator");
  await user(api, "vera", "viewer");
  // Only a server that collects takes gateways.
  await t.server.stop();
  await t.server.start({ collect: true });
  const sheet = (page) => page.locator("aside[role=dialog]");
  const box = (page) => page.getByRole("alertdialog");
  const row = (page, name) => page.locator("main tbody tr", { hasText: name }).first();
  const said = (page, text) => page.getByText(text).first().waitFor({ timeout: 20_000 }).then(() => true, () => false);
  const programs = [];
  // run starts the program with what stands on the page, but for its folder, and keeps what it says.
  const run = (command, folder) => {
    const token = /DCIMSUM_GATEWAY_TOKEN=(\S+)/.exec(command)?.[1] ?? "";
    const args = /\bgateway (--server .*)$/.exec(command.replaceAll("\\\n", " "))?.[1].trim().split(/\s+/) ?? [];
    const proc = spawn("./dcimsum", ["gateway", ...args, "--data", `/w/data/${t.area}-${folder}`], { cwd: "/w", env: { ...process.env, DCIMSUM_GATEWAY_TOKEN: token }, stdio: ["ignore", "pipe", "pipe"] });
    const p = { proc, token, out: "", over: false };
    for (const s of [proc.stdout, proc.stderr]) s.on("data", (b) => (p.out += b));
    proc.once("exit", () => (p.over = true));
    programs.push(p);
    return p;
  };
  const end = async (p) => (p.proc.kill("SIGTERM"), await waitFor(() => p.over, 15_000));
  const codeOf = (page) => sheet(page).locator(".code-block pre").innerText();

  try {
    // Wide enough for all of the columns in Safari as well, which leaves the scroll bar out of the width.
    const { page } = await t.open("admin", "/access/gateways", { ctx: { viewport: { width: 1320, height: 800 } } });
    let first;
    await t.step("added and started", async () => {
      await t.check("empty: it says what a gateway is for", await said(page, "The firewall needs no way in."));
      await page.getByRole("button", { name: "Add gateway" }).first().click();
      const s = sheet(page);
      await s.getByLabel("Name", { exact: true }).fill("Plant 2");
      // The gateway is made, and its token is refused once: a second press goes on from there.
      await page.route("**/api/v1/gateways/*/token", (route) => route.fulfill({ status: 503, contentType: "application/problem+json", body: '{"status":503,"title":"Service Unavailable","code":"not_running"}' }), { times: 1 });
      await s.getByRole("button", { name: "Create" }).click();
      await waitFor(async () => (await api.get("/gateways")).items.length === 1, 8000);
      await sleep(500);
      await s.getByRole("button", { name: "Create" }).click();
      await s.getByText("Waiting for the connection").waitFor();
      await t.check("add: pressed again after half of it failed, it makes one gateway with its path", (await api.get("/gateways")).items.length === 1 && (await api.get("/access-paths")).items.filter((p) => p.gateway_id).length === 1);
      const docker = await codeOf(page);
      await t.check("start: the command has the token, the server and what it takes without TLS", /-e DCIMSUM_GATEWAY_TOKEN=dcg_\S+/.test(docker) && docker.includes(`gateway --server ${t.base} --insecure`), docker);
      await s.getByRole("radio", { name: "Linux service" }).click();
      const service = await codeOf(page);
      await t.check("start: as a service of a machine", service.includes("sudo /usr/local/bin/dcimsum gateway install --server") && service.includes("--token-file gateway.token"), service);
      await t.check("start: it says where the reason is when it does not connect", await said(s, "sudo journalctl -u dcimsum-gateway"));
      await t.check("start: an address that no other machine reaches is said to be one", await said(s, "This address works only on this machine."));
      await s.getByLabel(/^Networks to connect to/).fill("10.40.0.0/16, 10.41.0.0/16");
      await t.check("start: the networks go into the command", (await codeOf(page)).includes("--allow 10.40.0.0/16 --allow 10.41.0.0/16"), await codeOf(page));
      await s.getByLabel(/^Networks to connect to/).fill("plant");
      await t.check("start: what is no network does not", await said(s, "Enter networks like") && !(await codeOf(page)).includes("--allow") && await s.locator(".code-block button").isDisabled(), await codeOf(page));
      await s.getByLabel(/^Networks to connect to/).fill("");
      // The token is not shown again, so a press of Escape does not end it.
      await page.keyboard.press("Escape");
      await t.check("start: closing it before there is a connection is asked about", await waitFor(async () => /cannot be shown again/.test(await box(page).innerText().catch(() => "")), 5000));
      await t.check("start: and a second key does not answer that", (await page.evaluate(() => document.activeElement?.textContent)) === "Cancel");
      await box(page).getByRole("button", { name: "Cancel" }).click();
      first = run(docker, "one");
      await t.check("start: the page says that it is connected, without being read again", await said(s, "Connected") && await waitFor(async () => (await s.getByText("Waiting for the connection").count()) === 0, 10_000), first.out.slice(-300));
      await t.check("start: the token is not in what the program says", !first.out.includes(first.token.slice(8)), first.out.slice(0, 300));
      await s.getByRole("link", { name: "Find devices there" }).click();
      await page.waitForURL(/\/devices\/find\?path=\d+/);
      await t.check("find: the search begins at the gateway", await waitFor(async () => /Plant 2/.test(await page.getByRole("main").getByLabel("Access path").innerText().catch(() => "")) || (await page.getByRole("main").getByLabel("Access path").inputValue().catch(() => "")) === "Plant 2", 8000));
    });

    const gateway = (await api.get("/gateways")).items[0];
    const path = (await api.get("/access-paths")).items.find((p) => p.gateway_id === gateway.id);
    const far = await api.post("/devices", device("pdu-far", { kind: "pdu", host_ip: "203.0.113.9", access_path_id: path.id }));
    await api.post("/devices", device("pdu-near", { kind: "pdu", host_ip: "203.0.113.10" }));

    await t.step("on the list and in the path", async () => {
      await page.goto(`${t.base}/access/gateways`);
      await row(page, "Plant 2").waitFor();
      const text = (await row(page, "Plant 2").innerText()).replace(/\s+/g, " ");
      await t.check("list: it is connected, from where, and goes to the private networks", /Connected/.test(text) && text.includes("127.0.0.1") && text.includes("10.0.0.0/8"), text);
      await row(page, "Plant 2").getByRole("link", { name: "1", exact: true }).click();
      await page.waitForURL(/\/devices\?gateway=\d+/);
      await t.check("list: the count of devices leads to them", await said(page, "pdu-far") && await said(page, "Gateway Plant 2") && (await page.locator("main tbody tr").count()) === 1);
      await page.getByRole("button", { name: "Show the devices of every access path" }).click();
      await t.check("list: and one press leads to all of them", await waitFor(async () => (await page.locator("main tbody tr").count()) > 1, 8000));
      await page.goto(`${t.base}/access/paths`);
      await t.check("paths: the path begins at it and goes on to the device", /Plant 2[\s\S]*device/.test(await row(page, "Plant 2").innerText()));
      await row(page, "Plant 2").click();
      const s = sheet(page);
      await s.getByRole("button", { name: "Add a host" }).click();
      await t.check("path: a host after the gateway has to be whole", await s.getByRole("button", { name: "Save" }).isDisabled());
      await s.getByRole("button", { name: "Remove" }).click();
      // With the host gone again there is nothing to save, until something else is changed.
      await t.check("path: put back as it was, there is nothing to save", (await s.getByRole("button", { name: "Remove" }).count()) === 0 && await s.getByRole("button", { name: "Save" }).isDisabled());
      await s.getByLabel("Name", { exact: true }).fill("Into plant 2");
      await t.check("path: and none at all is a path too", await s.getByRole("button", { name: "Save" }).isEnabled());
      await page.keyboard.press("Escape");
      if (await box(page).count()) await box(page).getByRole("button", { name: /Leave/ }).click();
      await s.waitFor({ state: "detached" });
    });

    await t.step("a device behind it", async () => {
      await page.goto(`${t.base}/devices/${far.id}`);
      await page.getByRole("button", { name: "Test the connection" }).click().catch(async () => page.getByRole("button", { name: /^Test/ }).first().click());
      await t.check("test: an address that the gateway does not go to is said to be one", await said(page, "Not allowed by the gateway") && await said(page, "The gateway Plant 2 may not go to this address."));
      // No command for a terminal of one's own, to which the address leads nowhere, and the path in its place.
      await t.check("device: its address says what it is behind", await said(page, "through Plant 2") && (await page.getByRole("button", { name: "Copy the SSH command" }).count()) === 0);
      await t.check("device: nothing is said of the gateway while it is connected", (await page.getByText("lost its connection").count()) === 0);
      await end(first);
      await t.check("device: it says that it is not read once the gateway is gone, without being read again", await said(page, /Nothing new comes in: the gateway Plant 2 lost its connection/));
      await page.goto(`${t.base}/devices`);
      await t.check("devices: those behind one that is away have its sign", await waitFor(async () => (await row(page, "pdu-far").getByRole("img", { name: "The gateway Plant 2 is not connected" }).count()) === 1, 8000) && (await page.getByRole("img", { name: /^The gateway/ }).count()) === 1);
      await page.goto(`${t.base}/devices/${far.id}`);
      await page.getByRole("link", { name: "Gateways" }).click();
      // The page of the device names it in a row as well.
      await page.locator("main h1", { hasText: "Access" }).waitFor();
      await row(page, "Plant 2").waitFor();
      const text = (await row(page, "Plant 2").innerText()).replace(/\s+/g, " ");
      await t.check("list: it is not connected, and why", /Not connected program stopped/.test(text), text);
      await t.check("tabs: one that devices need is counted in red", (await page.getByRole("link", { name: /Gateways/ }).first().locator(".tag-bad").innerText()) === "1");
    });

    await t.step("another token", async () => {
      await row(page, "Plant 2").click();
      const s = sheet(page);
      await s.getByRole("textbox", { name: /^Notes/ }).fill("In the cage");
      await s.getByRole("button", { name: "Make a new token" }).click();
      await box(page).getByRole("button", { name: "Make a new token" }).click();
      await s.getByText("Waiting for the connection").waitFor();
      await t.check("token: what was changed in the sheet is saved with it", (await api.get("/gateways")).items[0].description === "In the cage");
      const command = await codeOf(page);
      await t.check("token: the container of the one before is taken away first", command.startsWith("docker rm -f dcimsum-gateway\ndocker run "), command);
      const old = run(command.replace(/DCIMSUM_GATEWAY_TOKEN=\S+/, `DCIMSUM_GATEWAY_TOKEN=${first.token}`), "two");
      await waitFor(() => /token/i.test(old.out), 10_000);
      await t.check("token: the one before is good for nothing", !(await api.get("/gateways")).items[0].linked && /token/i.test(old.out), old.out.slice(-240));
      await end(old);
      const now = run(command, "one");
      await t.check("token: the new one connects it", await said(s, "Connected"), now.out.slice(-240));
      await s.getByRole("button", { name: "Done" }).click();
      await s.waitFor({ state: "detached" });
      // The same command once more, as on a second machine that goes to fewer networks.
      const second = run(`${command} --allow 10.40.0.0/16`, "three");
      await waitFor(async () => (await api.get("/gateways")).items[0].links === 2, 10_000);
      await row(page, "Plant 2").click();
      const both = await waitFor(async () => (await s.innerText()).split("127.0.0.1").length === 3, 10_000);
      await t.check("two: both are named, and the networks of the one that goes elsewhere", both && (await s.innerText()).includes("10.40.0.0/16"), await s.innerText());
      await page.keyboard.press("Escape");
      await s.waitFor({ state: "detached" });
      await end(second);
      await waitFor(async () => (await api.get("/gateways")).items[0].links === 1, 10_000);
    });

    await t.step("deleted", async () => {
      const remove = async () => {
        await row(page, "Plant 2").click();
        await sheet(page).getByRole("button", { name: "Delete" }).click();
        await box(page).getByRole("textbox").fill("Plant 2");
        await box(page).getByRole("button", { name: "Delete" }).click();
      };
      // While a device is reached through it there is no question to answer, and the way to that device.
      await row(page, "Plant 2").click();
      await sheet(page).getByRole("button", { name: "Delete" }).click();
      await t.check("delete: not while devices are reached through it, which it leads to", await waitFor(async () => /Devices are reached through Plant 2[\s\S]*another access path first/.test(await box(page).innerText()), 5000) && (await box(page).getByRole("textbox").count()) === 0 && (await box(page).getByRole("link", { name: "Show the device" }).getAttribute("href")) === `/devices?gateway=${gateway.id}`, await box(page).innerText());
      await box(page).getByRole("button", { name: "Close" }).click();
      await page.keyboard.press("Escape");
      await sheet(page).waitFor({ state: "detached" });
      const d = await api.get(`/devices/${far.id}`);
      await api.put(`/devices/${far.id}`, { ...device("pdu-far", { kind: "pdu", host_ip: "203.0.113.9" }), access_path_id: null }, d.version);
      await api.del(`/access-paths/${path.id}`, path.version);
      await sleep(600);
      await remove();
      await t.check("delete: and then it is gone, and its program is let go", await waitFor(async () => (await api.get("/gateways")).items.length === 0, 8000) && await said(page, "No gateways yet."));
    });

    await t.step("a way for several at once", async () => {
      const annex = await api.post("/gateways", { name: "Annex" });
      const way = await api.post("/access-paths", { name: "Into the annex", gateway_id: annex.id, hops: [] });
      const two = [];
      for (const [i, name] of ["annex-1", "annex-2"].entries()) two.push(await api.post("/devices", device(name, { host_ip: `10.40.0.${i + 1}`, bmc_address: `10.41.0.${i + 1}`, bmc_protocol: "auto" })));
      await page.goto(`${t.base}/devices?q=annex-`);
      await page.getByRole("checkbox", { name: "Select annex-1" }).check();
      await page.getByRole("checkbox", { name: "Select annex-2" }).check();
      await page.getByRole("button", { name: "Change", exact: true }).click();
      const d = box(page);
      for (const label of ["Access path", "BMC access path"]) {
        await d.getByLabel(label, { exact: true }).click();
        await page.getByRole("option", { name: /Into the annex/ }).click();
      }
      await d.getByRole("button", { name: "Apply" }).click();
      const got = async () => Promise.all(two.map((x) => api.get(`/devices/${x.id}`)));
      await t.check("several: both ways of both devices begin at the gateway", await waitFor(async () => (await got()).every((x) => x.access_path_id === way.id && x.bmc_access_path_id === way.id), 8000), JSON.stringify((await got()).map((x) => [x.access_path_id, x.bmc_access_path_id])));
    });

    await t.step("only the BMC behind one", async () => {
      const id = (await api.get("/devices?q=annex-1")).items[0].id;
      const d = await api.get(`/devices/${id}`);
      await api.put(`/devices/${id}`, { ...device("annex-1", { host_ip: d.host_ip, bmc_address: d.bmc_address, bmc_protocol: "auto" }), access_path_id: null, bmc_access_path_id: d.bmc_access_path_id }, d.version);
      await page.goto(`${t.base}/devices/${id}`);
      await t.check("bmc: it is said of the BMC alone", await said(page, "Nothing comes in of the BMC: the gateway Annex was never connected."));
      // A form with something typed into it is not lost to a key that reads the page again.
      await page.getByRole("button", { name: "Edit" }).click();
      await sheet(page).getByLabel("Host address").fill("10.40.0.77");
      let asked = "";
      page.once("dialog", (x) => ((asked = x.type()), void x.dismiss()));
      await page.evaluate(() => void setTimeout(() => location.reload(), 0));
      await t.check("reload: the browser asks first, and the form stays", await waitFor(async () => asked === "beforeunload", 5000) && (await sheet(page).getByLabel("Host address").inputValue()) === "10.40.0.77");
      await page.keyboard.press("Escape");
      await box(page).getByRole("button", { name: /Leave/ }).click();
      await sheet(page).waitFor({ state: "detached" });
      await api.put(`/devices/${id}`, { ...device("annex-1", { host_ip: d.host_ip, bmc_address: d.bmc_address, bmc_protocol: "auto" }), access_path_id: d.access_path_id, bmc_access_path_id: d.bmc_access_path_id }, (await api.get(`/devices/${id}`)).version);
    });

    await t.step("an operator, and somebody who only looks", async () => {
      const { page: hers } = await t.open("olive", "/access/gateways");
      await row(hers, "Annex").waitFor();
      await t.check("operator: reads the list and changes nothing", (await hers.getByRole("button", { name: "Add gateway" }).count()) === 0 && (await row(hers, "Annex").innerText()).includes("Never connected"));
      await row(hers, "Annex").click();
      await t.check("operator: a gateway opens to be read", (await sheet(hers).innerText()).includes("Never connected") && (await sheet(hers).getByRole("textbox").count()) === 0 && (await sheet(hers).getByRole("button", { name: /Save|Delete|token/ }).count()) === 0);
      const { page: his } = await t.open("vera", "/devices?q=annex-1");
      await his.getByRole("link", { name: "annex-1" }).click();
      await t.check("viewer: the device says that its gateway is away, and leads to no page that they do not have", await said(his, /Nothing comes in: the gateway Annex was never connected/) && (await his.getByRole("main").getByRole("link", { name: "Gateways" }).count()) === 0);
    });
  } finally {
    for (const p of programs) if (!p.over) p.proc.kill("SIGKILL");
  }
}
