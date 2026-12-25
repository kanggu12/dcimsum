// What is tried again after it was refused, what two people have open at once, and what comes late: each
// goes on from where things are, and not from where they were when the form was opened.
import { device, place, sleep, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const api = t.api;
  const sheet = (page) => page.locator("aside[role=dialog]").last();
  const box = (page) => page.getByRole("alertdialog").last();

  // A first room whose width is no width: the site that was made on the way is the one it goes in.
  await t.step("the first room", async () => {
    const { page } = await t.open("admin", "/plan");
    const form = page.locator("form");
    await form.getByLabel("Site", { exact: true }).fill("Seoul");
    await form.getByLabel("Server room", { exact: true }).fill("Hall 1");
    await form.getByLabel("Width").fill("12000");
    await t.check("first room: millimetres typed for metres are said before anything is made", (await form.getByText("Enter 1 to 1000 m.").count()) === 1 && (await form.locator("button.btn-primary").isDisabled()));
    await form.getByLabel("Width").fill("12");
    // Refused by the server all the same, as by a name that somebody was quicker to give.
    let first = true;
    await page.route("**/api/v1/rooms", (r) => {
      if (r.request().method() !== "POST" || !first) return r.fallback();
      first = false;
      return r.fulfill({ status: 503, contentType: "application/problem+json", body: JSON.stringify({ status: 503, title: "Service Unavailable", code: "busy", detail: "Busy." }) });
    });
    await form.locator("button.btn-primary").click();
    await waitFor(async () => (await api.get("/sites")).items.length === 1);
    await form.locator("button.field", { hasText: "Seoul" }).waitFor();
    await form.locator("button.btn-primary").click();
    await t.check("first room: made at the second press, in the site that was there", await waitFor(async () => (await api.get("/rooms")).items.length === 1), JSON.stringify((await api.get("/sites")).items.map((s) => s.name)));
  });

  const p = await place(api);
  const mk = (n, u, more) => api.post("/devices", device(n, { rack_id: p.rack.id, position_u: u, ...more }));

  await t.step("settings of two", async () => {
    const all = await api.get("/settings");
    const at = (k, of = all) => of.items.find((s) => s.key === k).value;
    const { page } = await t.open("admin", "/settings/health");
    await sheet(page).getByLabel("Disk usage, warning").fill("80");
    // A warning stands beside its critical one.
    const boxes = await Promise.all(["Disk usage, warning", "Disk usage, critical"].map((l) => sheet(page).getByLabel(l).boundingBox()));
    await t.check("settings: a warning stands beside its critical limit", Math.abs(boxes[0].y - boxes[1].y) < 1 && boxes[1].x > boxes[0].x, JSON.stringify(boxes));
    await api.put("/settings", { values: { "health.inlet_critical_c": at("health.inlet_critical_c") + 3 } }, all.version);
    // The page behind the sheet has read them again by then.
    await sleep(1500);
    await sheet(page).getByRole("button", { name: "Save" }).click();
    await box(page).getByRole("button", { name: "Keep my changes" }).click();
    await page.getByText("Settings saved.").waitFor();
    const now = await api.get("/settings");
    await t.check("settings: what the other one changed stays", at("health.inlet_critical_c", now) === at("health.inlet_critical_c") + 3, String(at("health.inlet_critical_c", now)));
    await t.check("settings: and what was changed here is saved", at("health.disk_warning_percent", now) === 80);
  });

  await t.step("limits of two", async () => {
    const { page } = await t.open("admin", `/devices/${(await mk("own", 40)).id}`);
    const id = Number(page.url().match(/devices\/(\d+)/)[1]);
    await page.goto(`${t.base}/settings/health`);
    await api.put(`/limits/devices/${id}`, { limits: { inlet_warning_c: 28 } });
    await sheet(page).getByRole("button", { name: "Edit" }).first().click();
    await sheet(page).getByLabel("Memory usage, Warning").or(sheet(page).getByLabel(/^Memory.*Warning$/)).first().fill("77");
    await api.put(`/limits/devices/${id}`, { limits: { inlet_warning_c: 28, inlet_critical_c: 41 } });
    await sheet(page).getByRole("button", { name: "Save" }).click();
    await box(page).getByRole("button", { name: "Keep my changes" }).click();
    const own = async () => (await api.get("/limits")).items.find((x) => x.scope === "device" && x.id === id).limits;
    await t.check("limits: both people's stay", await waitFor(async () => (await own()).memory_warning_percent === 77 && (await own()).inlet_critical_c === 41 && (await own()).inlet_warning_c === 28), JSON.stringify(await own()));
  });

  // Steps that the page itself leads to the end of.
  const [a, b, c, d] = [await mk("srv1", 10), await mk("srv2", 12), await mk("srv3", 14), await mk("srv4", 16)];
  const order = async (title, steps) => {
    const w = await api.post("/work-orders", { title, kind: "move", state: "planned" });
    for (const s of steps) await api.post(`/work-orders/${w.id}/steps`, { face: "front", text: "", ...s });
    return w;
  };
  const step = async (w, n) => (await api.get(`/work-orders/${w.id}`)).steps[n - 1];

  await t.step("two that change places", async () => {
    const w = await order("Swap", [
      { kind: "move", device_id: a.id, rack_id: p.rack.id, position_u: 12 },
      { kind: "move", device_id: b.id, rack_id: p.rack.id, position_u: 10 },
    ]);
    const { page } = await t.open("admin", `/work/${w.id}`);
    await page.locator('button[data-mark="1"]').click();
    await box(page).getByText(/^Still at \S+ U12: srv2$/).waitFor();
    await page.screenshot({ path: "/w/out/swap.png" });
    await box(page).getByRole("button", { name: "Do it anyway" }).click();
    await t.check("swap: the first goes over the other", await waitFor(async () => !!(await step(w, 1)).done_at));
    await page.locator('button[data-mark="2"]').click();
    await t.check("swap: and the second takes the place that is free", await waitFor(async () => !!(await step(w, 2)).done_at));
    const at = async (x) => (await api.get(`/devices/${x.id}`)).position_u;
    await t.check("swap: both are where they were to go", (await at(a)) === 12 && (await at(b)) === 10);
  });

  await t.step("a port that is taken", async () => {
    const w = await order("Port", [{ kind: "connect", cable: { kind: "copper", a: { device_id: c.id, port: "eth1" }, b: { device_id: d.id, port: "eth1" } } }]);
    await api.post("/cables", { kind: "copper", a: { device_id: a.id, port: "eth1" }, b: { device_id: d.id, port: "eth1" } });
    const { page } = await t.open("admin", `/work/${w.id}`);
    await page.locator('button[data-mark="1"]').click();
    await box(page).waitFor();
    await t.check("port: no way is offered that would be refused", (await box(page).getByRole("button", { name: "Do it as planned" }).count()) === 0, await box(page).innerText());
    await box(page).getByRole("button", { name: "Change the step" }).click();
    const ports = sheet(page).getByLabel("Port", { exact: true });
    await ports.last().fill("eth2");
    await page.keyboard.press("Tab");
    await sheet(page).getByRole("button", { name: "Save" }).click();
    await t.check("port: changed, the step goes to the other port", await waitFor(async () => (await step(w, 1)).cable.b.port === "eth2"));
    // The page hears of it a moment after the server has it.
    await sheet(page).waitFor({ state: "detached" });
    await page.getByText("eth2").first().waitFor();
    await page.locator('button[data-mark="1"]').click();
    await t.check("port: and is done", await waitFor(async () => !!(await step(w, 1)).done_at));
  });

  // Who made the BMC comes from its facts, which can come after the question was opened.
  await t.step("a graphical console", async () => {
    const it = await mk("node1", 20, { bmc_address: "10.9.9.9", bmc_protocol: "redfish" });
    const { page } = await t.open("admin", "/");
    let wait = 0;
    await page.route(`**/api/v1/devices/${it.id}/facts*`, async (route) => {
      await sleep(wait);
      const r = await route.fetch();
      const body = await r.json();
      body.facts = [...(body.facts ?? []), { key: "bmc.vendor", value: "OpenBMC", source: "bmc", observed_at: new Date().toISOString() }];
      await route.fulfill({ response: r, json: body });
    });
    const picked = () => waitFor(async () => (await box(page).getByRole("radio", { name: "OpenBMC KVM" }).getAttribute("aria-checked")) === "true", 5000);
    wait = 1500;
    await page.goto(`${t.base}/devices/${it.id}`);
    await page.getByRole("button", { name: "Console", exact: true }).click();
    await page.getByRole("menuitem", { name: "Graphical console" }).click();
    await t.check("screen: the way follows the maker, also when it comes late", await picked());
    await page.keyboard.press("Escape");
    // By the button alone, on the quick look of the list, which reads no facts of its own.
    wait = 0;
    await page.evaluate(() => {
      for (const k of Object.keys(localStorage)) if (k.includes("screen.")) localStorage.removeItem(k);
    });
    await page.goto(`${t.base}/devices?q=node1`);
    await page.locator("tbody tr").first().click();
    await page.getByRole("button", { name: "Graphical console", exact: true }).click();
    await t.check("screen: and from the quick look of the list", await picked());
  });

  // Four nodes in one chassis are told apart by their bay.
  await t.step("a check of a chassis", async () => {
    for (const bay of [1, 2, 3, 4]) await mk(`node-${bay}`, 30, { height_u: 2, bays: 4, bay });
    const check = await api.post("/rack-checks", { rack_id: p.rack.id });
    const { page } = await t.open("admin", `/checks/${check.id}`);
    const units = async () => (await page.locator("main").innerText()).match(/U30-U31 \d\/4/g) ?? [];
    await t.check("check: each node is at its bay, from the left", await waitFor(async () => (await units()).slice(0, 4).join() === [1, 2, 3, 4].map((n) => `U30-U31 ${n}/4`).join()), (await units()).join());
  });

  await t.step("a cable just added", async () => {
    const { page } = await t.open("admin", "/cables");
    await page.getByRole("button", { name: "Add cable" }).first().click();
    await sheet(page).locator("button.field").first().click();
    await page.getByRole("option").filter({ hasText: "srv1" }).click();
    await sheet(page).getByLabel("Port", { exact: true }).first().fill("eth7");
    await page.keyboard.press("Tab");
    await sheet(page).getByRole("button", { name: "Create", exact: true }).click();
    await page.getByRole("button", { name: "Show", exact: true }).click();
    await t.check("cables: the note of one just added leads to it", await waitFor(async () => /\?cable=\d+/.test(page.url()) && (await page.locator("tbody tr").count()) === 1 && (await page.locator("tbody").innerText()).includes("eth7")), page.url());
  });

  // The words of each language are a file of their own, and one that did not come is asked for again: a
  // browser itself never does. Both when the page opens and when another language is picked.
  await t.step("words that do not come", async () => {
    const lang = (page) => page.evaluate(() => document.documentElement.lang);
    const lose = async (page, times) => {
      let asked = 0;
      await page.route(/\/assets\/ko-[^/]*\.js/, (r) => (asked++ < times ? r.abort() : r.fallback()));
      return () => asked;
    };
    const first = await t.open(null, "/api/v1/info", { ctx: { locale: "ko-KR" } });
    // One time for the file asked for ahead, one for the script's own.
    const n = await lose(first.page, 2);
    await first.page.goto(t.base + "/");
    await t.check("words: the page opens once they come", await waitFor(async () => (await first.page.getByRole("button", { name: "로그인" }).count()) === 1, 8000), `asked ${n()} times`);
    await user(api, "kim", "viewer");
    const { page } = await t.open("kim", "/account");
    const m = await lose(page, 1);
    await page.getByRole("radio", { name: "한국어" }).or(page.getByRole("button", { name: "한국어" })).first().click();
    await t.check("words: and another language is there once its words are", await waitFor(async () => (await lang(page)) === "ko" && (await page.locator("main h1").innerText()) !== "Account", 8000), `asked ${m()} times, in ${await lang(page)}`);
  });

  // Every column that a sheet can have is named on the page.
  await t.step("the fields of a sheet", async () => {
    const { page } = await t.open("admin", "/import");
    await page.getByRole("button", { name: "Import a spreadsheet" }).click();
    await sheet(page).locator("input[type=file]").setInputFiles({ name: "l.csv", mimeType: "text/csv", buffer: Buffer.from("name,x\nsrv1,1\n") });
    // The column that was not known is given its field by hand.
    await sheet(page).locator("button.field").last().click();
    await page.getByRole("option").first().waitFor();
    const said = (await page.getByRole("option").allInnerTexts()).join(" | ");
    await t.check("sheet: no field is named by its key", said.length > 0 && !said.includes("transfer.field."), said.slice(0, 400));
  });
}
