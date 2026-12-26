// Following a NetBox from end to end: one is read before it is added, its first run goes by itself, and
// what changes there and here after that is seen in a preview, taken in by a run and told in its
// results. The NetBox is a server of this test on the loopback of the container (test/ui/netbox.mjs).
import { machine, netbox, netboxToken } from "../netbox.mjs";
import { user, waitFor } from "./lib.mjs";

export default async function (t) {
  // The runs on the schedule are a part of it, and the NetBox is on this container's loopback.
  await t.server.stop();
  await t.server.start({ collect: true, env: { DCIMSUM_ALLOW_THIS_HOST: "1" } });
  const api = t.api;
  const nb = await netbox();
  await user(api, "olive", "operator");
  const devices = async () => (await api.get("/devices?limit=100")).items;
  const named = async (name) => (await devices()).find((d) => d.name === name);
  const said = (where, text, ms = 15000) => where.getByText(text).first().waitFor({ timeout: ms }).then(() => true, () => false);
  const { page } = await t.open("admin", "/import");
  const sheet = page.locator("aside[role=dialog]");
  const row = page.locator("main li", { hasText: "Main" });
  const closed = () => sheet.waitFor({ state: "detached" });

  await t.step("add a NetBox", async () => {
    await t.check("none: the page says what following one does", await said(page, "No NetBox is followed."));
    await page.getByRole("button", { name: "Follow a NetBox" }).click();
    await sheet.waitFor();
    await sheet.getByLabel("Name").fill("Main");
    await sheet.getByLabel("NetBox address", { exact: true }).fill(nb.url);
    await sheet.getByLabel("API token", { exact: true }).fill("nbt_somebody.else");
    await sheet.getByRole("button", { name: "Next" }).click();
    await t.check("add: a token that NetBox refuses is said under its field", await said(sheet, /^NetBox refused this token\.$/));
    await sheet.getByLabel("API token", { exact: true }).fill(netboxToken);
    await sheet.getByRole("button", { name: "Next" }).click();
    const table = sheet.locator("table").first();
    await table.waitFor();
    const counts = await table.locator("tr", { hasText: "Devices" }).textContent();
    await t.check("add: before it is stored, the sheet says what would come in", counts === "Devices4" && (await said(sheet, "NetBox 4.7.7 has 1 site, 1 room, 2 racks, 5 devices, 1 cable, 1 network.")), counts);
    await t.check("add: and what would not, with why", (await said(sheet, "Not imported")) && (await said(sheet, "The name is empty in NetBox.")));
    await t.check("add: so far nothing is stored", (await api.get("/netboxes")).total === 0 && (await devices()).length === 0);
    await sheet.getByRole("button", { name: "Start" }).click();
    await closed();
    // Its first run begins within seconds, and the page hears how it went.
    // The device type its devices are of is among them, as a model.
    await t.check("add: the first run goes by itself, and the line says what it did", await waitFor(async () => /Added 14/.test((await row.textContent()) ?? "") && /Not imported 1/.test((await row.textContent()) ?? ""), 20000), await row.textContent());
    const nb01 = await named("nb01");
    await t.check("run: the devices are in their racks", nb01?.rack_name === "N01" && nb01.position_u === 10 && nb01.host_ip === "198.51.100.11" && (await devices()).length === 4, JSON.stringify(nb01));
    await t.check("run: a custom field comes in with its value", nb01?.fields?.cost_center === "CC-4711" && (await api.get("/fields")).items.map((f) => f.name).join() === "Cost center", JSON.stringify(nb01?.fields));
    const n02 = (await api.get("/racks")).items.find((x) => x.name === "N02");
    await t.check("run: a tenant comes in as a team, with its rack and what is in it", n02?.team?.name === "Storage" && (await named("nb04"))?.team?.inherited === true && !nb01.team, JSON.stringify(n02?.team));
    await t.check("run: the addresses wait for an admin, and who entered them is named", nb01.reach_unconfirmed && nb01.reach_changed_by === "NetBox Main", nb01.reach_changed_by);
    const kept = JSON.stringify(await api.get("/netboxes")) + JSON.stringify(await api.get("/audit?limit=200"));
    await t.check("add: the token does not come back, nor is it in the audit log", kept.includes('"Main"') && !kept.includes(netboxToken));
  });

  const nb01 = await named("nb01");
  await t.step("what changes there and here", async () => {
    // A person puts a serial right, and NetBox changes the same one, adds a word and loses a device.
    await page.goto(`${t.base}/devices/${nb01.id}`);
    await page.getByRole("button", { name: "Edit", exact: true }).first().click();
    await sheet.getByLabel("Serial", { exact: true }).fill("SEEN-ON-THE-LABEL");
    await sheet.getByRole("button", { name: "Save" }).click();
    await closed();
    Object.assign(nb.device("nb01"), { serial: "NB-NEW", description: "from NetBox" });
    nb.data["dcim/devices"] = nb.data["dcim/devices"].filter((d) => d.name !== "nb04");
    nb.data["dcim/devices"].push(machine(16, "nb05", 2, 20));
    await page.goto(t.base + "/import");
    await row.getByRole("button", { name: "Preview: Main" }).click();
    const kept = sheet.locator("section", { hasText: "Values kept in dcimsum" });
    await kept.waitFor();
    const text = await sheet.innerText();
    await t.check("preview: the serial from here stays, and both are shown", /SEEN-ON-THE-LABEL\s+NB-NEW/.test(await kept.innerText()), await kept.innerText());
    await t.check("preview: what is new, what is changed and what is gone are told", /nb05\s+Device\s+Added/.test(text) && text.includes("from NetBox") && /Gone from NetBox[\s\S]*nb04/.test(text), text.replace(/\n+/g, " | ").slice(-400));
    await t.check("preview: nothing of it is stored", (await named("nb01")).description === undefined && !(await named("nb05")));
    await page.keyboard.press("Escape");
    await closed();
    await row.getByRole("button", { name: "Run now: Main" }).click();
    await t.check("run: the line says what was done", await waitFor(async () => /Added 1\s*Changed 1\s*Not imported 1\s*Kept 1\s*Gone from NetBox 1/.test((await row.innerText()) ?? ""), 15000), (await row.innerText()).replace(/\n+/g, " | "));
    const now = await named("nb01");
    await t.check("run: NetBox's word is in, the person's stays, and nothing is deleted", now.description === "from NetBox" && now.recorded_serial === "SEEN-ON-THE-LABEL" && !!(await named("nb04")) && !!(await named("nb05")), JSON.stringify(now));
    await row.getByRole("button", { name: /Added 1/ }).click();
    await sheet.getByRole("link", { name: "nb04" }).waitFor();
    await sheet.getByLabel("Run").click();
    const runs = await page.getByRole("option").allTextContents();
    await page.keyboard.press("Escape");
    await t.check("results: earlier runs are there too, with who asked for them", runs.length === 2 && /Avery Admin/.test(runs[0]) && /by schedule/.test(runs[1]), runs.join(" | "));
    await sheet.getByRole("link", { name: "nb04" }).click();
    await t.check("results: what is named leads to it", await waitFor(() => /\/devices\/\d+$/.test(page.url()), 6000), page.url());
  });

  await t.step("which side wins", async () => {
    await page.goto(t.base + "/import");
    await row.getByRole("button", { name: "Edit Main" }).click();
    await sheet.getByLabel("Values changed in dcimsum").click();
    await page.getByRole("option", { name: "Replace with the value of NetBox" }).click();
    await sheet.getByRole("switch", { name: /without confirmation/ }).click();
    await sheet.getByRole("button", { name: "Preview" }).click();
    const changes = sheet.locator("section", { hasText: "Added and changed" });
    await changes.waitFor();
    await t.check("edit: a preview goes by what stands in the form, with the token that is stored", /SEEN-ON-THE-LABEL/.test(await changes.innerText()) && /NB-NEW/.test(await changes.innerText()), await changes.innerText());
    await sheet.getByRole("button", { name: "Save" }).click();
    await closed();
    nb.data["dcim/devices"].push(machine(17, "nb06", 2, 21));
    await row.getByRole("button", { name: "Run now: Main" }).click();
    await t.check("run: NetBox's serial is in", await waitFor(async () => (await named("nb01")).recorded_serial === "NB-NEW", 15000));
    await t.check("run: a device that is new then does not wait", !(await named("nb06"))?.reach_unconfirmed && !!(await named("nb06")));
    await row.getByRole("button", { name: "Edit Main" }).click();
    await sheet.getByLabel("NetBox address", { exact: true }).fill("https://netbox.example.net");
    await t.check("edit: for another address the token is asked for again", await waitFor(() => sheet.getByRole("button", { name: "Save" }).isDisabled(), 3000));
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: /Discard|Leave/ }).click();
    await closed();
  });

  await t.step("one that cannot be read", async () => {
    nb.answer.token = "another";
    await row.getByRole("button", { name: "Run now: Main" }).click();
    await t.check("failing: the line says why", await said(row, "NetBox refused the token"), (await row.innerText()).replace(/\n+/g, " | "));
    await page.goto(t.base + "/");
    await t.check("failing: the overview has it among what needs a look", await said(page, "NetBoxes that are not imported"));
    const { page: other } = await t.open("olive", "/import");
    await other.getByRole("button", { name: "Import a spreadsheet" }).waitFor();
    await t.check("roles: an operator is shown no NetBox", (await other.getByText("Followed NetBoxes").count()) === 0);
  });

  await t.step("stop following", async () => {
    await page.goto(t.base + "/import");
    await row.getByRole("button", { name: "Edit Main" }).click();
    await sheet.getByRole("button", { name: "Stop following" }).click();
    await page.getByRole("alertdialog").or(page.getByRole("dialog")).last().getByRole("button", { name: "Stop following" }).click();
    await t.check("stop: the NetBox is gone, and what came from it stays", (await said(page, "No NetBox is followed.")) && (await devices()).length === 6);
  });
  nb.close();
}
