// A gateway, from the page to a program that runs: it is added, started with the command that the page gives, connected,
// used as the beginning of a path, cut off, given another token and deleted. The program is the real one, beside the
// server, so there is no device to reach: what a gateway may go to is never the machine that it runs on.
import { spawn } from "node:child_process";
import { device, sleep, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  await user(api, "olive", "operator");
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
    const { page } = await t.open("admin", "/access/gateways");
    let first;
    await t.step("added and started", async () => {
      await t.check("empty: it says what a gateway is for", await said(page, "The firewall needs no way in."));
      await page.getByRole("button", { name: "Add gateway" }).first().click();
      const s = sheet(page);
      await s.getByLabel("Name", { exact: true }).fill("Plant 2");
      await s.getByRole("button", { name: "Create" }).click();
      await s.getByText("Waiting for the connection").waitFor();
      const docker = await codeOf(page);
      await t.check("start: the command has the token, the server and what it takes without TLS", /-e DCIMSUM_GATEWAY_TOKEN=dcg_\S+/.test(docker) && docker.includes(`gateway --server ${t.base} --insecure`), docker);
      await s.getByRole("radio", { name: "Linux service" }).click();
      const service = await codeOf(page);
      await t.check("start: as a service of a machine", service.includes("sudo dcimsum gateway install --server") && service.includes("--token-file gateway.token"), service);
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

    await t.step("on the list and in the path", async () => {
      await page.goto(`${t.base}/access/gateways`);
      await row(page, "Plant 2").waitFor();
      const text = (await row(page, "Plant 2").innerText()).replace(/\s+/g, " ");
      await t.check("list: it is connected, from where, and goes to the private networks", /Connected/.test(text) && text.includes("127.0.0.1") && text.includes("10.0.0.0/8"), text);
      await page.goto(`${t.base}/access/paths`);
      await t.check("paths: the path begins at it and goes on to the device", /Plant 2[\s\S]*device/.test(await row(page, "Plant 2").innerText()));
      await row(page, "Plant 2").click();
      const s = sheet(page);
      await s.getByRole("button", { name: "Add a host" }).click();
      await t.check("path: a host after the gateway has to be whole", await s.getByRole("button", { name: "Save" }).isDisabled());
      await s.getByRole("button", { name: "Remove" }).click();
      await t.check("path: and none at all is a path too", (await s.getByRole("button", { name: "Remove" }).count()) === 0 && await s.getByRole("button", { name: "Save" }).isEnabled());
      await page.keyboard.press("Escape");
      if (await box(page).count()) await box(page).getByRole("button", { name: /Leave/ }).click();
      await s.waitFor({ state: "detached" });
    });

    await t.step("a device behind it", async () => {
      await page.goto(`${t.base}/devices/${far.id}`);
      await page.getByRole("button", { name: "Test the connection" }).click().catch(async () => page.getByRole("button", { name: /^Test/ }).first().click());
      await t.check("test: an address that the gateway does not go to is said to be one", await said(page, "Not allowed by the gateway") && await said(page, "The gateway Plant 2 does not go to this address."));
      await t.check("device: nothing is said of the gateway while it is connected", (await page.getByText("lost its connection").count()) === 0);
      await end(first);
      await t.check("device: it says that it is not read once the gateway is gone, without being read again", await said(page, /Not read: the gateway Plant 2 lost its connection/));
      await page.getByRole("link", { name: "Gateways" }).click();
      await row(page, "Plant 2").waitFor();
      const text = (await row(page, "Plant 2").innerText()).replace(/\s+/g, " ");
      await t.check("list: it is not connected, and why", /Not connected program stopped/.test(text), text);
      await t.check("tabs: one that devices need is counted in red", (await page.getByRole("link", { name: /Gateways/ }).first().locator(".tag-bad").innerText()) === "1");
    });

    await t.step("another token", async () => {
      await row(page, "Plant 2").click();
      const s = sheet(page);
      await s.getByRole("button", { name: "Make a new token" }).click();
      await box(page).getByRole("button", { name: "Make a new token" }).click();
      await s.getByText("Waiting for the connection").waitFor();
      const command = await codeOf(page);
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
      await remove();
      await t.check("delete: not while a path begins at it", await waitFor(async () => /access path/i.test(await box(page).innerText()), 5000) && (await api.get("/gateways")).items.length === 1);
      await box(page).getByRole("button", { name: /Cancel|Close/ }).first().click();
      await page.keyboard.press("Escape");
      await sheet(page).waitFor({ state: "detached" });
      const d = await api.get(`/devices/${far.id}`);
      await api.put(`/devices/${far.id}`, { ...device("pdu-far", { kind: "pdu", host_ip: "203.0.113.9" }), access_path_id: null }, d.version);
      await api.del(`/access-paths/${path.id}`, path.version);
      await sleep(600);
      await remove();
      await t.check("delete: and then it is gone, and its program is let go", await waitFor(async () => (await api.get("/gateways")).items.length === 0, 8000) && await said(page, "No gateways yet."));
    });

    await t.step("an operator", async () => {
      await api.post("/gateways", { name: "Annex" });
      const { page: hers } = await t.open("olive", "/access/gateways");
      await row(hers, "Annex").waitFor();
      await t.check("operator: reads the list and changes nothing", (await hers.getByRole("button", { name: "Add gateway" }).count()) === 0 && (await row(hers, "Annex").innerText()).includes("Never connected"));
    });
  } finally {
    for (const p of programs) if (!p.over) p.proc.kill("SIGKILL");
  }
}
