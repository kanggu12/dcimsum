// The firmware of the models: which versions there are and how many devices have each, a version that is made the baseline
// with a press on it, the devices off it with their issues, and the marks at the parts of a device.
import { Api, password, user, waitFor } from "./lib.mjs";

// The example's machines answer for themselves, and some of them were passed over by an update.
export const fresh = true;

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
  await user(api, "vera", "viewer");
  const devices = (await api.get("/devices?limit=500&sort=name")).items;
  await api.post("/collect", { device_ids: devices.filter((d) => d.host_ip || d.bmc_address).map((d) => d.id) });

  const model = async (part) => (await api.get(`/firmware?part=${part}&q=EX-2200`)).items.find((m) => m.model === "EX-2200");
  // Every machine of the model was read: the counts stand still from then on.
  let seen = -1;
  const settled = await waitFor(async () => {
    const n = ((await model("bios"))?.devices ?? 0) + ((await model("bmc"))?.devices ?? 0);
    const same = n > 40 && n === seen;
    seen = n;
    if (!same) await new Promise((go) => setTimeout(go, 1500));
    return same;
  }, 60000);
  await t.check("the versions are there once the devices were read", settled, String(seen));

  const wide = { ctx: { viewport: { width: 1440, height: 1000 } } };
  const rowOf = (page, part) => page.locator("table tbody tr").filter({ has: page.getByText("EX-2200", { exact: true }) }).filter({ has: page.locator("td", { hasText: new RegExp(`^${part}$`) }) });
  const sheetOf = (page) => page.locator("aside[role=dialog]");
  const said = async (l) => (await l.innerText()).replace(/\s+/g, " ");

  await t.step("the list of versions", async () => {
    const { page } = await t.open("admin", "/models", wide);
    await page.getByRole("link", { name: "Firmware", exact: true }).click();
    const bmc = rowOf(page, "BMC");
    await bmc.waitFor();
    const now = await model("bmc");
    const text = await said(bmc);
    await t.check("a row has every version with how many devices have it, the oldest first", now.versions.length > 1 && now.versions.every((v) => text.includes(`${v.version} ${v.devices}`)) && now.versions.map((v) => text.indexOf(v.version)).every((x, i, all) => !i || x > all[i - 1]), text);
    await t.check("and the baseline of the example with how many are off it", text.includes("1.21.4 or later") && now.differ > 0 && text.includes(`${now.differ} devices`), text);
    // The strips of all rows begin and end at the same places, to a slat.
    const ends = await page.locator("table tbody [data-drawing]").evaluateAll((all) =>
      all.filter((e) => e.offsetWidth && e.children.length).map((e) => [Math.round(e.firstElementChild.getBoundingClientRect().left), Math.round(e.lastElementChild.getBoundingClientRect().right)]),
    );
    const [a, b] = [ends.map((e) => e[0]), ends.map((e) => e[1])];
    await t.check("the strips of all models begin and end under each other", ends.length > 3 && new Set(a).size === 1 && Math.max(...b) - Math.min(...b) <= 5, JSON.stringify(ends));
    // The words of the head lead to those that are off, wherever in the pages of the list they stand.
    await page.locator("main").getByRole("button", { name: /off (its|their) baseline$/ }).click();
    await t.check("the head leads to the models that are off", await waitFor(async () => new URL(page.url()).searchParams.get("differ") === "1" && (await page.locator("main table tbody tr").count()) === 1), page.url());
    await bmc.getByRole("button", { name: `${now.differ} devices`, exact: true }).click();
    const first = sheetOf(page).locator("tbody a").first();
    await first.click();
    // The mark is on the tab that the version is on.
    await t.check("a device that is off opens where its version stands", (await waitFor(() => /\/devices\/\d+\/bmc$/.test(page.url()))) && (await waitFor(() => page.locator("main").getByText("1.21.4 or later").first().isVisible())), page.url());
    await page.context().close();
  });

  await t.step("a version is made the baseline with a press on it", async () => {
    const { page } = await t.open("admin", "/models/firmware", wide);
    const bios = rowOf(page, "BIOS");
    await bios.waitFor();
    const newest = (await model("bios")).versions.at(-1);
    // The piece itself, not its name: the last of the strip.
    await bios.locator("[data-drawing] > span").last().click();
    const sheet = sheetOf(page);
    await sheet.getByRole("heading", { name: `${newest.version}: ${newest.devices} devices` }).waitFor();
    await t.check("a piece opens the devices that have the version", await waitFor(async () => (await sheet.locator("tbody tr").count()) === Math.min(200, newest.devices)), String(await sheet.locator("tbody tr").count()));
    await t.check("which the address keeps", new URL(page.url()).searchParams.get("at")?.endsWith(`version\n${newest.version}`), page.url());
    await sheet.getByRole("button", { name: `Make ${newest.version} the baseline` }).click();
    await t.check("one press makes it the baseline, a newer one is as good, and nobody is told", await waitFor(async () => {
      const w = (await model("bios")).want;
      return w?.firmware === newest.version && w.rule === "least" && !w.tell;
    }), JSON.stringify((await model("bios")).want));
    await sheet.getByRole("button", { name: `Make ${newest.version} the baseline` }).waitFor({ state: "detached" });
    await page.keyboard.press("Escape");
    await sheet.waitFor({ state: "detached" });
    const now = await model("bios");
    await t.check("the row says it, and how many have another one", await waitFor(async () => { const s = await said(bios); return s.includes(`${newest.version} or later`) && s.includes(`${now.differ} devices`); }), await said(bios));

    // The devices off it, and the mark at the part of one.
    await bios.getByRole("button", { name: `${now.differ} devices`, exact: true }).click();
    const lines = sheet.locator("tbody tr");
    await t.check("the number opens the devices that have another version", await waitFor(async () => (await lines.count()) === now.differ) && !(await said(sheet.locator("tbody"))).includes(newest.version), await said(sheet.locator("tbody")));
    await lines.first().getByRole("link").click();
    const mark = page.getByRole("link", { name: `baseline ${newest.version} or later` });
    await t.check("the device has the mark at its BIOS", await waitFor(() => mark.isVisible()), page.url());
    await mark.click();
    await t.check("which leads back to all that are off", await waitFor(async () => (await sheet.locator("tbody tr").count()) === now.differ));
    await page.context().close();
  });

  await t.step("the baseline is changed, tells and is removed", async () => {
    const { page } = await t.open("admin", "/models/firmware?kind=bios&q=ex-2200", wide);
    const bios = rowOf(page, "BIOS");
    await bios.getByRole("button", { name: "Change the baseline of EX-2200" }).click();
    const sheet = sheetOf(page);
    await sheet.getByRole("radio", { name: "Only this version" }).click();
    await sheet.getByRole("switch").click();
    await sheet.getByRole("textbox", { name: "Link" }).fill("example.com/bios");
    await sheet.getByRole("button", { name: "Save", exact: true }).click();
    await t.check("a link without its beginning is refused at its field", await waitFor(() => sheet.getByText("Enter a link that begins with https:// or http://.").isVisible()));
    await sheet.getByRole("textbox", { name: "Link" }).fill("https://example.com/bios");
    await sheet.getByRole("button", { name: "Save", exact: true }).click();
    await sheet.waitFor({ state: "detached" });
    const now = await model("bios");
    const told = async () => (await api.get("/issues?code=life.firmware&limit=500")).total;
    await t.check("every device off it has an issue", now.want.rule === "exact" && now.want.tell && now.differ > 0 && (await waitFor(async () => (await told()) === now.differ)), `${await told()} of ${now.differ}`);
    await t.check("the row says that it is this version alone", await waitFor(async () => (await said(bios)).includes(`${now.want.firmware} only`)), await said(bios));

    // Somebody else wants one that no device has yet: the open list has it by itself.
    await api.put(`/firmware/wants/${now.want.id}`, { part: "bios", manufacturer: now.want.manufacturer, model: "EX-2200", firmware: "9.9.9", rule: "least", tell: true }, now.want.version);
    await t.check("a version that none has yet stands in the strip with none", await waitFor(async () => (await said(bios)).includes("9.9.9 0") && (await said(bios)).includes(`${now.devices} devices`)), await said(bios));

    await bios.getByRole("button", { name: "Change the baseline of EX-2200" }).click();
    await sheet.getByRole("button", { name: "Remove the baseline" }).click();
    await page.getByRole("alertdialog").or(page.locator("[role=dialog]").last()).getByRole("button", { name: "Remove the baseline" }).last().click();
    await sheet.waitFor({ state: "detached" });
    await t.check("without a baseline nothing differs, and its issues end", await waitFor(async () => !(await model("bios")).want && (await told()) === 0), String(await told()));
    await t.check("and the row offers to set one", await waitFor(() => bios.getByRole("button", { name: "Set a baseline for EX-2200" }).isVisible()));
    await page.context().close();
  });

  await t.step("the filters", async () => {
    const { page } = await t.open("admin", "/models/firmware", wide);
    const rows = page.locator("table tbody tr");
    await rowOf(page, "BMC").waitFor();
    const all = await rows.count();
    await page.getByRole("switch").click();
    await t.check("what is off the baseline alone", await waitFor(async () => (await rows.count()) === 1 && (await said(rows)).includes("EX-2200")), `${await rows.count()} of ${all}`);
    await page.reload();
    await t.check("is kept in the address", await waitFor(async () => (await rows.count()) === 1), page.url());
    await page.getByLabel("Manufacturer, model").fill("nothing of this name");
    await page.getByText("No models match these filters.").waitFor();
    await page.locator("table ~ div").getByRole("button", { name: "Clear filters" }).click();
    await t.check("and all of it comes back", await waitFor(async () => (await rows.count()) === all), String(await rows.count()));
    await page.context().close();
  });

  await t.step("somebody who only looks, on a phone", async () => {
    const { page } = await t.open("vera", "/models/firmware", { ctx: { viewport: { width: 390, height: 844 } } });
    const row = page.locator("table tbody tr", { hasText: "EX-2200" }).first();
    await row.waitFor();
    await t.check("nothing sets a baseline", (await page.getByRole("button", { name: /baseline of|baseline for/ }).count()) === 0);
    const at = await page.evaluate(() => ({ over: document.documentElement.scrollWidth - innerWidth, strip: [...document.querySelectorAll("table tbody [data-drawing]")].filter((e) => e.offsetWidth).map((e) => e.offsetWidth)[0] }));
    await t.check("the strip has the width of the page, and the page no more than that", at.over <= 0 && at.strip > 280, JSON.stringify(at));
    await row.locator("[data-drawing] > span").locator("visible=true").first().click();
    const sheet = sheetOf(page);
    await sheet.locator("tbody tr").first().waitFor();
    await t.check("the devices of a version are there to look at, without the button", (await sheet.getByRole("button", { name: /the baseline$/ }).count()) === 0);
    await page.context().close();
  });
}
