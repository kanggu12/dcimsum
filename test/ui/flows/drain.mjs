// Taking a device's nodes out of work before it is turned off, and putting them back after, on the
// machines and clusters of the example: they exist in the server's memory, the Slurm lets dcimsum drain
// its nodes and the Kubernetes is let to on the page, so the whole way of an order is walked and
// nothing is sent to anyone.
import { Api, login, password, waitFor } from "./lib.mjs";

export const fresh = true;

export default async function (t) {
  // Orders are given by collection, and the clusters are read with it.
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
  // The nodes are known once the clusters were read the first time.
  const known = await waitFor(async () => (await api.post("/power/nodes", { device_ids: [id("cn002"), id("gpu02")] })).items.length === 2, 30000);
  if (!known) throw new Error("the example's clusters were not read");

  const menu = (page) => page.getByRole("button", { name: "Power", exact: true });
  const pick = async (page, item) => {
    await menu(page).click();
    await page.getByRole("menuitem", { name: item, exact: true }).click();
    return page.getByRole("alertdialog");
  };
  const last = async (name) => (await api.get(`/power/actions?device_id=${id(name)}&limit=1`)).items[0];
  const nodes = page => page.locator("main section", { has: page.getByRole("heading", { name: "Cluster nodes" }) });

  await t.step("taken out first", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn002")}`);
    const ask = await pick(page, "Shut down");
    await ask.getByText("In the clusters").waitFor();
    const said = await ask.innerText();
    await t.check("drain: the window says what the node is doing in its cluster, and since when", /slurm-cn cn002, [A-Za-z ]+(, \d+ jobs?)?, as of/.test(said), said.replaceAll("\n", " "));
    const choice = ask.getByRole("radiogroup", { name: "The nodes" });
    await t.check("drain: taking the node out of work first is what it offers", (await choice.getByRole("radio", { name: "Take out of work first" }).getAttribute("aria-checked")) === "true");
    const minutes = ask.getByLabel("Minutes to wait for the nodes to empty");
    await minutes.fill("0");
    await t.check("drain: a time it cannot wait is said so at the field", await ask.getByText("Enter whole minutes from 1 to 1440.").isVisible());
    await minutes.fill("2");
    await ask.getByRole("button", { name: "Shut down" }).click();
    const told = await waitFor(() => page.getByText("cn002: Shut down. Done, confirmed by the BMC").first().isVisible(), 90000);
    await t.check("drain: the device is turned off once its node is empty", told);
    const a = await last("cn002");
    await t.check("drain: the order keeps what was asked", a.drain === true && a.drain_wait === 120, JSON.stringify(a));
    // Off, it does nothing now: what was read before that is no state of now.
    const now = page.locator("main section", { has: page.getByRole("heading", { name: "Current state" }) });
    const quiet = await waitFor(async () => /It is off\. Earlier values are on the Trends tab\./.test(await now.innerText()), 20000);
    const says = (await now.innerText()).replace(/\s+/g, " ");
    await t.check("drain: off, the page shows no load of before as now", quiet && !/Load \d|CPU|Network/.test(says), says);
    // Its job is called by what was asked, and of which device.
    await page.goto(`${t.base}/jobs`);
    await t.check("drain: the list of jobs names the order and its device", await waitFor(() => page.getByRole("link", { name: "Shut down, cn002", exact: true }).first().isVisible()));
    await page.goto(`${t.base}/jobs/${a.job_id}`);
    await t.check("drain: and so does the job's page", await waitFor(async () => /Shut down, cn002/.test(await page.locator("main h1").innerText())), await page.locator("main h1").innerText());
    await page.goto(`${t.base}/devices/${id("cn002")}/bmc`);
    const section = nodes(page);
    const steps = await waitFor(async () => /Out of work slurm-cn\/cn002, done[\s\S]*Waited for the nodes to empty slurm-cn\/cn002, done/.test(await section.innerText()), 10000);
    await t.check("drain: the device's page lists the steps of the order", steps, (await section.innerText()).replaceAll("\n", " "));
    const out = await waitFor(() => section.getByText("Taken out of work by dcimsum: slurm-cn cn002").isVisible(), 10000);
    await t.check("drain: the node dcimsum took out of work is said so, with a way to put it back", out && (await section.getByRole("button", { name: "Put back into work" }).isVisible()));
    const audit = (await api.get("/audit?limit=100")).items.map((e) => `${e.action} ${e.summary}`);
    await t.check("drain: each step is in the audit log", audit.some((s) => s.startsWith("device.power_drain cn002")) && audit.some((s) => s.startsWith("device.power_wait cn002")), audit.slice(0, 6).join(" | "));
  });

  await t.step("put back after", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn002")}`);
    const ask = await pick(page, "Power on");
    const back = ask.getByRole("switch", { name: "Put the nodes back into work once the device is on" });
    await t.check("put back: turning it on offers to put the node back", (await back.getAttribute("aria-checked")) === "true");
    await ask.getByRole("button", { name: "Power on" }).click();
    await t.check("put back: the device is on", await waitFor(() => page.getByText("cn002: Power on. Done, confirmed by the BMC").first().isVisible(), 60000));
    await page.goto(`${t.base}/devices/${id("cn002")}/bmc`);
    const section = nodes(page);
    const done = await waitFor(async () => /Back into work slurm-cn\/cn002, done/.test(await section.innerText()), 20000);
    await t.check("put back: the node takes work again, and the page says so", done, (await section.innerText()).replaceAll("\n", " "));
    const gone = await waitFor(async () => (await section.getByText("Taken out of work by dcimsum").count()) === 0, 15000);
    await t.check("put back: nothing is left to put back", gone);
  });

  await t.step("the cluster's setting", async () => {
    const { page } = await t.open("admin", `/devices/${id("gpu02")}`);
    let ask = await pick(page, "Restart");
    await ask.getByText("In the clusters").waitFor();
    await t.check("setting: a Kubernetes that does not let dcimsum gets no question", (await ask.getByRole("radiogroup", { name: "The nodes" }).count()) === 0, (await ask.innerText()).replaceAll("\n", " "));
    await ask.getByRole("button", { name: "Cancel" }).click();
    await page.goto(`${t.base}/clusters`);
    await page.locator("main li", { hasText: "k8s-gpu" }).getByRole("button", { name: "Edit k8s-gpu" }).click();
    const sheet = page.locator("aside[role=dialog]");
    const toggle = sheet.getByRole("switch", { name: "Take nodes out of work before their devices are turned off" });
    await t.check("setting: it is off unless someone turns it on, and says what it needs", (await toggle.getAttribute("aria-checked")) === "false" && /cordons the node, evicts its pods/.test(await sheet.innerText()));
    await toggle.click();
    // The example's Kubernetes was added without a token, which a Kubernetes cannot be saved without.
    await sheet.getByLabel("Token", { exact: true }).fill("made-up-token-of-a-drainer");
    await sheet.getByRole("button", { name: "Save" }).click();
    await sheet.waitFor({ state: "hidden" });
    await page.goto(`${t.base}/devices/${id("gpu02")}`);
    ask = await pick(page, "Restart");
    const choice = ask.getByRole("radiogroup", { name: "The nodes" });
    await t.check("setting: once on, the window asks", await waitFor(() => choice.isVisible(), 10000));
    await choice.getByRole("radio", { name: "Go ahead now" }).click();
    await t.check("now: switching at once says what becomes of the work", await ask.getByText("Jobs and pods on the nodes end with the device.").isVisible());
    await ask.getByRole("button", { name: "Restart" }).click();
    await t.check("now: the order goes without taking the node out", await waitFor(async () => (await last("gpu02"))?.drain === false, 10000), JSON.stringify(await last("gpu02")));
  });

  await t.step("while it waits", async () => {
    // A GPU server always has pods on it, which take half a minute to go.
    const { page } = await t.open("vera", `/devices/${id("gpu01")}`);
    await page.locator("main h1").first().waitFor();
    const { job_id } = await api.post("/power", { device_ids: [id("gpu01")], action: "shutdown", drain: true, drain_wait_min: 5 });
    const waits = page.getByRole("link", { name: /^Shut down: waiting for its nodes to empty, [45] min left at most$/ });
    await t.check("waits: the device's page says what it waits for, and how long at most", await waitFor(() => waits.isVisible(), 20000), (await page.locator("main header, main").first().innerText()).replace(/\s+/g, " ").slice(0, 300));
    const to = await waits.getAttribute("href", { timeout: 3000 }).catch(() => "");
    await t.check("waits: and leads to the job", to === `/jobs/${job_id}`, to);
    await t.check("waits: the word goes with the wait", await waitFor(async () => (await waits.count()) === 0, 90000));
    await waitFor(async () => (await last("gpu01"))?.finished_at, 90000);
  });

  await t.step("asked again", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn003")}/bmc`);
    // An order whose nodes did not empty in time, as the server keeps it.
    const failed = { id: 999, device_id: id("cn003"), device_name: "cn003", job_id: null, action: "shutdown", boot_device: "", boot_always: false, state: "failed", source: "", power_before: "on", power_after: "on", error_class: "not_empty", error_detail: "after 1 min, slurm-cn/cn003: 2 jobs; nothing was switched", actor: "admin", created_at: Date.now() - 60000, sent_at: null, finished_at: Date.now(), via: "bmc", outlet: "", drain: true, drain_wait: 60, put_back: false };
    await page.route(/\/api\/v1\/power\/actions\?(?!.*open=).*limit=1/, (route) => route.fulfill({ json: { items: [failed], total: 1 } }));
    await page.reload();
    const section = nodes(page);
    const asked = await waitFor(() => section.getByText("Shut down was not sent: the nodes still had jobs or pods after 1 minute.").isVisible(), 10000);
    await t.check("again: an order that waited in vain asks again", asked, await section.innerText().catch(() => ""));
    const isOrder = (q) => q.url().endsWith("/api/v1/power") && q.method() === "POST";
    let orders = 0;
    const count = (q) => void (isOrder(q) && orders++);
    page.on("request", count);
    const sent = page.waitForRequest(isOrder);
    // A double tap sends one order.
    await section.getByRole("button", { name: "Wait again" }).dblclick();
    const body = JSON.parse((await sent).postData());
    await t.check("again: waiting again gives the same order with the same time", body.drain === true && body.drain_wait_min === 1 && body.action === "shutdown" && body.via === undefined, JSON.stringify(body));
    await t.check("again: that order is done, and the node goes back by hand", await waitFor(async () => (await last("cn003"))?.state === "confirmed", 90000));
    page.off("request", count);
    await t.check("again: a double tap sent the order once", orders === 1, String(orders));
    await page.unroute(/\/api\/v1\/power\/actions\?(?!.*open=).*limit=1/);
    await page.reload();
    await nodes(page).getByRole("button", { name: "Put back into work" }).click();
    // The job is short: its end may take the place of the note that it began.
    const told = page.getByText("Putting the nodes back into work.").or(page.getByText("The nodes of cn003 were put back into work."));
    await t.check("by hand: putting back is started and told", await waitFor(() => told.first().isVisible(), 5000));
    await t.check("by hand: its end says what it did", await waitFor(() => page.getByText("The nodes of cn003 were put back into work.").first().isVisible(), 15000));
    await t.check("by hand: the node takes work again", await waitFor(async () => (await nodes(page).getByText("Taken out of work by dcimsum").count()) === 0, 20000));
  });

  await t.step("who may", async () => {
    await api.post("/power", { device_ids: [id("cn004")], action: "shutdown", drain: true });
    const off = await waitFor(async () => (await last("cn004"))?.state === "confirmed", 90000);
    const viewer = await t.open("vera", `/devices/${id("cn004")}/bmc`);
    const section = nodes(viewer.page);
    await t.check("who may: a viewer sees what was taken out, and cannot put it back", off && (await waitFor(() => section.getByText("Taken out of work by dcimsum: slurm-cn cn004").isVisible(), 15000)) && (await section.getByRole("button").count()) === 0);
    const vera = await login(t.base, "vera");
    await t.check("who may: the server refuses a viewer as well", (await vera.req("POST", "/power/put-back", { device_ids: [id("cn004")] })).status === 403);
    await t.check("who may: a viewer reads the nodes as the cluster pages show them", (await vera.req("POST", "/power/nodes", { device_ids: [id("cn004")] })).status === 200);
  });
}
