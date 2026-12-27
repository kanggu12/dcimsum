// Clusters from end to end: the example's are there with their nodes, a Kubernetes is tried and
// added on the page, what it says of a node is seen with the device, in the list and on the plan, and
// a node that no device was found for is given one. The Kubernetes is a server of this test, on the
// loopback of the container, which answers as scripts/clustertest.sh saw a real one answer.
import { createServer } from "node:http";
import { Api, password, user, waitFor } from "./lib.mjs";

// The first run is made through the API here, with the example as the start.
export const fresh = true;

const token = "made-up-token-of-a-reader";

// kube answers for the nodes it is given, [name, address, ready, cordoned], to one token.
async function kube(nodes) {
  const item = ([name, address, ready, cordoned]) => ({
    metadata: { name, labels: { "node-role.kubernetes.io/worker": "" } },
    spec: cordoned ? { unschedulable: true } : {},
    status: {
      addresses: [{ type: "InternalIP", address }, { type: "Hostname", address: name }],
      conditions: [{ type: "Ready", status: ready ? "True" : "Unknown", reason: ready ? "KubeletReady" : "NodeStatusUnknown", message: ready ? "kubelet is posting ready status" : "Kubelet stopped posting node status.", lastTransitionTime: "2026-12-20T16:10:00Z" }],
      nodeInfo: { kubeletVersion: "v1.33.1" },
    },
  });
  const server = createServer((req, res) => {
    const say = (status, body) => res.writeHead(status, { "Content-Type": "application/json" }).end(JSON.stringify(body));
    if (req.headers.authorization !== `Bearer ${token}`) return say(401, { kind: "Status", status: "Failure", message: "Unauthorized", reason: "Unauthorized", code: 401 });
    if (req.url.startsWith("/version")) return say(200, { gitVersion: "v1.33.1" });
    if (req.url.startsWith("/api/v1/nodes")) return say(200, { kind: "NodeList", metadata: {}, items: nodes.map(item) });
    if (req.url.startsWith("/api/v1/pods")) return say(200, { kind: "PodList", metadata: {}, items: [] });
    return say(404, { kind: "Status", code: 404 });
  });
  await new Promise((r) => server.listen(0, "127.0.0.1", r));
  return { url: `http://127.0.0.1:${server.address().port}`, close: () => server.close() };
}

export default async function (t) {
  // This server reads clusters, unlike those of the other files. The example's machines and clusters
  // exist in its memory, and the one added here is on this container's loopback.
  await t.server.stop();
  await t.server.start({ collect: true, env: { DCIMSUM_ALLOW_THIS_HOST: "1" } });
  const r = await fetch(t.base + "/api/v1/setup/admin", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code: t.server.setupCode(), username: "admin", display_name: "", password, locale: "en" }),
  });
  if (!r.ok) throw new Error(`setup admin: ${r.status}`);
  const api = new Api(t.base, r.headers.getSetCookie()[0].split(";")[0], (await r.json()).csrf);
  await api.put("/setup/install", { name: "Test", timezone: "UTC" });
  await api.post("/setup/finish", { start: "example" });
  await user(api, "olive", "operator");
  await user(api, "vera", "viewer");
  const named = async (name) => (await api.get(`/devices?q=${name}&limit=50`)).items.find((d) => d.name === name);
  const sheet = (page) => page.locator("aside[role=dialog]");
  const said = (where, text) => where.getByText(text).first().waitFor({ timeout: 15000 }).then(() => true, () => false);

  await t.step("the example's clusters", async () => {
    const { page } = await t.open("vera", "/clusters");
    const rows = page.locator("main tbody tr[tabindex]");
    await rows.first().waitFor();
    const down = await rows.first().textContent();
    const buttons = await page.getByRole("button", { name: /Add cluster|Read now|Edit|Choose device/ }).count();
    await t.check("example: its Slurm and Kubernetes are there, the nodes that are down first, with why", (await page.locator("main li", { hasText: "slurm-cn" }).count()) === 1 && (await page.locator("main li", { hasText: "k8s-gpu" }).count()) === 1 && /Down/.test(down), down);
    await t.check("example: a viewer reads them and is offered nothing to change", buttons === 0, `${buttons} buttons`);
    // A viewer reads the work at the racks, the spare parts, the labels and the clusters, so they stand under Manage.
    await page.locator("header nav").getByRole("button", { name: "Manage" }).click();
    const sheet = page.locator('[role=dialog][aria-modal="true"]');
    await sheet.waitFor();
    // Its rows are buttons that lead to the pages.
    const under = (await sheet.getByRole("button").allTextContents()).map((s) => s.trim());
    await page.keyboard.press("Escape");
    await sheet.waitFor({ state: "detached" }).catch(() => {});
    await t.check("menu: a viewer finds the clusters under Manage, with no page of an operator", under.includes("Clusters") && !under.some((s) => /Access|Audit|Import|Alerts|Users/.test(s)), under.join(", "));
    await page.locator("main li", { hasText: "slurm-cn" }).getByRole("button", { name: /Drained/ }).click();
    const only = await waitFor(async () => (await rows.count()) === 2 && !/Down|Ready/.test((await rows.allTextContents()).join(" ")), 6000);
    await t.check("clusters: a state pressed in a cluster's line narrows the nodes to it, in the address too", only && /cluster=\d+/.test(page.url()) && /state=drained/.test(page.url()), page.url());
  });

  const k = await kube([
    ["cn001", "198.51.100.11", false, false],
    ["cn002", "198.51.100.12", true, true],
    ["ip-10-0-0-7", "10.0.0.7", true, false],
  ]);
  const { page } = await t.open("admin", "/clusters");
  await t.step("add a cluster", async () => {
    await page.getByRole("button", { name: "Add cluster" }).click();
    const s = sheet(page);
    await s.waitFor();
    await s.getByLabel("Name").fill("lab");
    await s.getByLabel("Address of the API").fill("http://169.254.169.254");
    await s.getByLabel("Token", { exact: true }).fill(token);
    await s.getByRole("button", { name: "Create" }).click();
    await t.check("add: an address inside a cloud machine is refused under its field", await waitFor(() => s.locator("input[type=url][aria-invalid=true]").count(), 6000));
    await s.getByLabel("Address of the API").fill(k.url);
    await s.getByLabel("Token", { exact: true }).fill("of-somebody-else");
    await s.getByRole("button", { name: "Test" }).click();
    await t.check("test: a refused token is said in words", await said(s, "The sign-in was refused."));
    await s.getByLabel("Token", { exact: true }).fill(token);
    const gone = await waitFor(async () => !(await s.getByText("The sign-in was refused.").isVisible()), 3000);
    await s.getByRole("button", { name: "Test" }).click();
    await t.check("test: one that works says what is there and how much of it is on record", gone && (await said(s, "Kubernetes v1.33.1: 3 nodes, 2 found among the devices")), await s.locator("[role=status]").textContent());
    await t.check("test: it stores nothing", (await api.get("/clusters")).total === 2);
    await s.getByRole("button", { name: "Create" }).click();
    const row = page.locator("main li", { hasText: "lab" });
    await row.waitFor();
    // It is read within seconds, and the page hears of it by itself.
    await t.check("add: it is read at once, and the page shows its nodes without a reload", await waitFor(async () => /Down\s*1/.test((await row.textContent()) ?? "") && /Drained\s*1/.test((await row.textContent()) ?? ""), 15000), await row.textContent());
    const kept = JSON.stringify(await api.get("/clusters")) + JSON.stringify(await api.get("/audit?entity=cluster"));
    await t.check("add: the token does not come back, nor is it in the audit log", kept.includes('"lab"') && !kept.includes(token));
  });

  const cn001 = await named("cn001");
  await t.step("where it shows", async () => {
    await page.goto(`${t.base}/devices/${cn001.id}`);
    const line = page.locator("#nodes li", { hasText: "lab" });
    await line.waitFor();
    await t.check("device: its page has the cluster, the state and why", /Down/.test(await line.textContent()) && /Kubelet stopped posting node status/.test(await line.textContent()), await line.textContent());
    await t.check("device: the node that is down is an issue of it", await said(page.getByRole("list", { name: /issue/i }), "Cluster node fault"));
    await page.goto(`${t.base}/devices`);
    await page.locator("main tbody tr").first().waitFor();
    await page.getByRole("button", { name: "Any cluster" }).click();
    await page.getByRole("option", { name: "lab" }).click();
    const rows = page.locator("main tbody tr");
    await t.check("list: the filter has the cluster, and leaves its two devices", await waitFor(async () => (await rows.count()) === 2, 6000), `${await rows.count()} rows`);
    const lights = await rows.locator("td span[role=img]").evaluateAll((all) => all.map((x) => x.getAttribute("aria-label")));
    await t.check("list: each has its state", lights.includes("Down") && lights.includes("Drained"), lights.join(", "));
    await page.goto(`${t.base}/plan/${cn001.room_id}`);
    await page.getByRole("button", { name: "Color by" }).click();
    await page.getByRole("option", { name: "Cluster state" }).click();
    const key = page.getByText("Number: nodes in that state");
    await t.check("plan: it is painted by what the clusters say, with a legend", (await said(page, "No cluster nodes")) && (await key.count()) > 0);
    const drawn = await (await fetch(`${t.base}/api/v1/rooms/${cn001.room_id}/plan.svg?paint=cluster`, { headers: { Cookie: api.cookie } })).text();
    await t.check("plan: the drawing to take along has it too", drawn.startsWith("<svg") && drawn.includes("No cluster nodes"), drawn.slice(0, 60));
    await page.goto(t.base + "/");
    await t.check("overview: the nodes are counted there", await said(page, /Unmatched nodes|Cluster node/));
  });

  await t.step("a node with no device", async () => {
    const { page } = await t.open("olive", "/clusters?state=unmatched");
    const row = page.locator("main tbody tr[tabindex]", { hasText: "ip-10-0-0-7" });
    await row.getByRole("button", { name: "Choose device" }).click();
    // The list of devices is open with the sheet: nothing is pressed between.
    const find = page.getByPlaceholder("Find a device").last();
    await find.waitFor();
    await page.keyboard.type("cn003");
    await page.getByRole("option", { name: /cn003/ }).first().click();
    await t.check("match: the device picked is saved at once, and said", await said(page, "ip-10-0-0-7 is now cn003."));
    await t.check("match: the node leaves the ones without a device", await waitFor(async () => (await row.count()) === 0, 6000));
    const cn003 = await named("cn003");
    await t.check("match: the device has the cluster's state from then on", cn003.nodes.some((n) => n.cluster === "lab" && n.node === "ip-10-0-0-7" && n.state === "ready"), JSON.stringify(cn003.nodes));
    // What it is called by the cluster finds it.
    await page.keyboard.press("/");
    await page.keyboard.type("ip-10-0-0-7");
    await t.check("search: the name the cluster has for it finds the device", await waitFor(async () => /cn003/.test((await page.getByRole("option").allTextContents()).join(" ")), 6000));
    await page.keyboard.press("Escape");
    // And back to what the names say.
    await page.goto(`${t.base}/clusters?q=ip-10-0-0-7`);
    await row.click();
    await sheet(page).getByRole("button", { name: "Find by name again" }).click();
    await t.check("match: taken back, it is looked for by its name again", (await said(page, "No device was found for ip-10-0-0-7.")) && (await named("cn003")).nodes.every((n) => n.cluster !== "lab"));
  });

  await t.step("one that stops answering", async () => {
    k.close();
    await page.goto(`${t.base}/clusters`);
    const row = page.locator("main li", { hasText: "lab" });
    await row.getByRole("button", { name: /Read now/ }).click();
    await t.check("failing: the page says why, and keeps the states with their age", (await said(page, "lab could not be read. There was no response from the address.")) && (await said(row, /States as of/)) && /Down\s*1/.test(await row.textContent()), await row.textContent());
    await row.getByRole("button", { name: "Edit lab" }).click();
    await sheet(page).getByRole("button", { name: "Delete" }).click();
    await page.getByRole("alertdialog").or(page.getByRole("dialog")).last().getByRole("button", { name: "Delete" }).click();
    await t.check("delete: the cluster goes, and the device stays without its state", (await waitFor(async () => (await row.count()) === 0, 6000)) && (await named("cn001")).nodes.every((n) => n.cluster !== "lab"));
  });
}
