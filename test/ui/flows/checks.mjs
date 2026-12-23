// Checks of racks from end to end: what the example's checks found on the drift page and when each
// rack was last checked, a rack checked on a phone from its page top to bottom with a device
// missing, one different and one not on record, two people at one rack, a check ended early that is
// partial, the findings settled into the records, and a check that is due as a warning of its rack.
import { Api, password, user, waitFor } from "./lib.mjs";

// The first run is made through the API here, with the example as the start.
export const fresh = true;

// freeAt is the highest unit of a rack where h units are free, or 0.
function freeAt(devices, height, h) {
  const taken = new Set();
  for (const d of devices) if (d.position_u != null) for (let u = d.position_u; u < d.position_u + d.height_u; u++) taken.add(u);
  for (let u = height - h + 1; u >= 1; u--) if (![...Array(h).keys()].some((i) => taken.has(u + i))) return u;
  return 0;
}

// topDown is the order the check goes through a rack: the highest unit first, devices in no unit last.
const topDown = (list) => [...list].sort((a, b) => (b.position_u ?? -1) + (b.height_u ?? 1) - ((a.position_u ?? -1) + (a.height_u ?? 1)) || (b.position_u ?? -1) - (a.position_u ?? -1) || a.name.localeCompare(b.name));

export default async function (t) {
  const r = await fetch(t.base + "/api/v1/setup/admin", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code: t.server.setupCode(), username: "admin", display_name: "", password, locale: "en" }),
  });
  if (!r.ok) throw new Error(`setup admin: ${r.status}`);
  const api = new Api(t.base, r.headers.getSetCookie()[0].split(";")[0], (await r.json()).csrf);
  await api.put("/setup/install", { name: "Test", timezone: "UTC" });
  await api.post("/setup/finish", { start: "example" });
  const olive = await user(api, "olive", "operator");
  await user(api, "vera", "viewer");
  const said = (where, text) => where.getByText(text).first().waitFor({ timeout: 15000 }).then(() => true, () => false);
  const racks = (await api.get("/racks?limit=500")).items;
  const a08 = racks.find((x) => x.name === "A08");
  // Racks the example did not check, with a few devices each: one for the phone, one for two people.
  const others = racks.filter((x) => !["A01", "A06", "A08"].includes(x.name) && x.devices >= 4);
  const [target, shared, half] = others;
  const phone = { ctx: { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true } };

  await t.step("what the example's checks found, for a viewer", async () => {
    const { page, ctx } = await t.open("vera", "/drift/checks", { ctx: { viewport: { width: 1440, height: 900 } } });
    const rows = page.locator("main tbody tr", { has: page.locator("a") });
    await rows.first().waitFor();
    const text = (await rows.allTextContents()).join(" | ");
    await t.check("drift: the finding of A08 is to settle, with the serial read", text.includes("A08") && text.includes("gpu05") && text.includes("Different") && text.includes("Read 7HX2K93"), text);
    const tabs = await page.getByRole("navigation", { name: "Drift" }).innerText();
    await t.check("drift: the tab says how many findings there are to settle", /Rack checks\s*1/.test(tabs), tabs);
    await t.check("drift: a viewer is offered nothing to settle", (await page.getByRole("button", { name: /Take the serial|Leave as is/ }).count()) === 0);
    await page.getByRole("radio", { name: "All checks" }).click();
    await t.check("drift: all checks, those that found nothing as clean", await waitFor(async () => (await page.locator("main tbody tr", { hasText: "Clean" }).count()) === 2), await page.locator("main tbody").innerText());
    await page.goto(`${t.base}/racks`);
    await page.locator("main tbody tr", { hasText: "A08" }).first().waitFor();
    const row = await page.locator("main tbody tr", { hasText: /^A08/ }).first().innerText();
    await t.check("racks: a column says when each rack was last checked", (await page.locator("main thead th", { hasText: "Last checked" }).count()) === 1 && /[34] days ago/.test(row), row);
    await page.goto(`${t.base}/racks/${a08.id}`);
    await t.check("rack: its page says when it was last checked and by whom", await said(page.locator("main"), /Checked [34] days ago by admin/));
    await t.check("viewer: no errors on the pages", page.errors.length === 0, page.errors.join(" | "));
    await ctx.close();
  });

  let checkID = 0;
  await t.step("check a rack on a phone", async () => {
    const { page, ctx } = await t.open("olive", `/racks/${target.id}`, phone);
    await page.getByRole("button", { name: "Check this rack" }).click();
    await page.waitForURL(/\/checks\/\d+$/);
    checkID = Number(/\/checks\/(\d+)$/.exec(page.url())[1]);
    const begun = await api.get(`/rack-checks/${checkID}`);
    const order = topDown(begun.to_check);
    await t.check("phone: the check is begun, every device of the rack to mark", !begun.ended_at && begun.to_check.length === target.devices, `${begun.to_check.length} of ${target.devices}`);
    const view = page.locator("main section[aria-live]");
    await t.check("phone: the top device is in view first", await said(view, order[0].name));
    const bar = await page.getByRole("button", { name: "Matches" }).boundingBox();
    await t.check("phone: the marks are at the foot of the screen, under the thumb", bar && bar.y > 844 - 110, JSON.stringify(bar));

    const right = await page.getByRole("button", { name: "Matches" }).evaluate((b) => b.scrollWidth <= b.clientWidth);
    await t.check("phone: the main mark's word fits its button", right);
    // The marks at the foot in Korean on a 360 px touch screen: each word inside its button, with
    // room on both sides, at the size a finger needs.
    await api.post("/users", { username: "kim", display_name: "", password, role: "operator", locale: "ko" });
    const k = await t.open("kim", `/checks/${checkID}`, { ctx: { viewport: { width: 360, height: 780 }, isMobile: true, hasTouch: true } });
    const foot = k.page.locator("div.glass-strong button");
    await foot.first().waitFor();
    const fits = await foot.evaluateAll((bs) =>
      bs.map((b) => {
        const r = document.createRange();
        r.selectNodeContents(b);
        const w = r.getBoundingClientRect();
        const o = b.getBoundingClientRect();
        return { text: b.textContent, left: Math.round(w.left - o.left), right: Math.round(o.right - w.right), h: o.height };
      }),
    );
    await t.check("ko 360 touch: each mark's word stands inside its button, with room on both sides", fits.length === 3 && fits.every((f) => f.left >= 8 && f.right >= 8 && f.h >= 40), JSON.stringify(fits));
    await k.ctx.close();
    await page.getByRole("button", { name: "Matches" }).click();
    await t.check("phone: a mark goes on to the next device", await said(view, order[1].name));
    await page.getByRole("button", { name: "Different", exact: true }).click();
    const sheet = page.locator("aside[role=dialog]");
    // What was typed is asked about before the sheet is left, and nothing is marked then.
    await sheet.getByLabel("Serial on its label").fill("SN-DROPPED");
    await sheet.getByRole("button", { name: "Cancel" }).click();
    const leave = page.getByRole("alertdialog");
    await t.check("phone: cancel with a serial typed asks first", await said(leave, "Leave without saving?"));
    await leave.getByRole("button", { name: "Leave" }).click();
    await sheet.waitFor({ state: "detached" });
    await t.check("phone: left, the device is still to mark", (await api.get(`/rack-checks/${checkID}`)).items.length === 1 && (await said(view, order[1].name)));
    await page.getByRole("button", { name: "Different", exact: true }).click();
    await sheet.getByLabel("Serial on its label").fill("SN-READ-1");
    await sheet.getByLabel("What is different").fill("Another label on the front.");
    await sheet.getByRole("button", { name: "Different", exact: true }).click();
    await t.check("phone: different, with the serial read, on to the next", await said(view, order[2].name));
    await page.getByRole("button", { name: "Missing" }).click();
    await t.check("phone: missing, on to the next", order.length < 4 || (await said(view, order[3].name)));

    // A device there that is not on record, in a free unit.
    const devices = (await api.get(`/devices?rack=${target.id}&limit=5000`)).items;
    const free = freeAt(devices, target.height_u, 1);
    await page.getByRole("button", { name: "Add a device not on record" }).click();
    await sheet.getByLabel("Position (lowest unit)").fill(String(free));
    await sheet.getByLabel("Model as read").fill("Unlabeled 1U switch");
    await sheet.getByLabel("Serial on its label").fill("FOUND-1");
    await sheet.getByRole("button", { name: "Add", exact: true }).click();
    await t.check("phone: the device not on record is added where it is", await said(page, `Added at U${free}`));

    const marked = await api.get(`/rack-checks/${checkID}`);
    const by = (v) => marked.items.filter((i) => i.verdict === v);
    await t.check(
      "phone: the marks are kept as made",
      by("as_recorded").length === 1 && by("different")[0]?.serial === "SN-READ-1" && by("missing").length === 1 && by("added")[0]?.position_u === free && by("added")[0]?.marked_by === "olive",
      JSON.stringify(marked.items.map((i) => [i.verdict, i.name, i.serial])),
    );

    await page.getByRole("button", { name: "End the check" }).click();
    const ask = page.getByRole("alertdialog");
    const leaveFirst = ask.getByRole("radio", { name: /End and leave \d+ not checked/ });
    await t.check("end: it says how many are not marked, and leaves them not checked first", (await said(ask, /devices? (is|are) not marked yet/)) && (await leaveFirst.getAttribute("aria-checked")) === "true");
    await ask.getByRole("radio", { name: /Mark them as recorded and end/ }).click();
    await ask.getByRole("button", { name: "End the check" }).click();
    await t.check("end: it says what was found", await said(page, "Check ended: 3 findings"));
    const ended = await api.get(`/rack-checks/${checkID}`);
    await t.check(
      "end: who ended it and what it found are kept",
      !!ended.ended_at && ended.ended_by === "olive" && ended.missing === 1 && ended.different === 1 && ended.added === 1 && ended.as_recorded === target.devices - 2,
      JSON.stringify({ by: ended.ended_by, m: ended.missing, d: ended.different, a: ended.added, r: ended.as_recorded }),
    );
    await t.check("end: the page leads to settling the findings", await waitFor(async () => (await page.getByRole("link", { name: "Settle the findings" }).count()) === 1));
    await t.check("end: nothing is offered to mark any more", await waitFor(async () => (await page.getByRole("button", { name: "Matches" }).count()) === 0));
    await t.check("phone: no errors on the page", page.errors.length === 0, page.errors.join(" | "));
    await ctx.close();
  });

  await t.step("two people at one rack", async () => {
    const begun = await api.req("POST", "/rack-checks", { rack_id: shared.id });
    await t.check("two: the first begins the check", begun.status === 201, String(begun.status));
    const a = await t.open("olive", `/racks/${shared.id}`, phone);
    await a.page.getByRole("button", { name: "Check this rack" }).click();
    await a.page.waitForURL(/\/checks\/\d+$/);
    await t.check("two: the second joins the check under way", a.page.url().endsWith(`/checks/${begun.data.id}`) && (await said(a.page, `You joined the check of ${shared.name}`)), a.page.url());
    const top = topDown(begun.data.to_check)[0];
    await a.page.locator("main section[aria-live]").getByText(top.name).first().waitFor();
    // The second page hears nothing more of the check, as one whose phone was in a pocket.
    await a.page.route("**/api/v1/rack-checks/**", (route) => (route.request().method() === "GET" ? route.abort() : route.continue()));
    await api.put(`/rack-checks/${begun.data.id}/marks/${top.id}`, { verdict: "missing", serial: "", note: "" });
    await a.page.getByRole("button", { name: "Matches" }).click();
    await t.check("two: the second to mark a device is told what the first said", await said(a.page, `Someone else marked ${top.name} first: Missing.`));
    const c = await api.get(`/rack-checks/${begun.data.id}`);
    const mine = c.items.find((i) => i.device_id === top.id);
    await t.check("two: the first mark stands", mine?.verdict === "missing" && c.items.length === 1, JSON.stringify(c.items));
    // Two ends at once: one ends it, the other is told it was ended.
    const [x, y] = await Promise.all([api.req("POST", `/rack-checks/${begun.data.id}/end`, { rest: "as_recorded" }), olive.req("POST", `/rack-checks/${begun.data.id}/end`, { rest: "as_recorded" })]);
    await t.check("two: of two ends at once one ends it", [x.status, y.status].sort().join() === "200,409", `${x.status} ${y.status}`);
    await a.ctx.close();
  });

  await t.step("a check ended early", async () => {
    const { page, ctx } = await t.open("olive", `/racks/${half.id}`, phone);
    await page.getByRole("button", { name: "Check this rack" }).click();
    await page.waitForURL(/\/checks\/\d+$/);
    const id = Number(/\/checks\/(\d+)$/.exec(page.url())[1]);
    await page.getByRole("button", { name: "Matches" }).click();
    await t.check("early: one device marked", await waitFor(async () => (await api.get(`/rack-checks/${id}`)).items?.length === 1, 8000));

    await page.getByRole("button", { name: "End the check" }).click();
    const rest = half.devices - 1;
    const ask = page.getByRole("alertdialog");
    await ask.getByRole("radio", { name: new RegExp(`End and leave ${rest} not checked`) }).waitFor();
    await ask.getByRole("button", { name: "End the check" }).click();
    await t.check("early: it says the check ended with the rest not checked", await said(page, `Check ended, ${rest} not checked: nothing found`));
    const c = await api.get(`/rack-checks/${id}`);
    await t.check("early: the rest stay not marked, and the check keeps how many", !!c.ended_at && c.unmarked === rest && c.items.length === 1 && c.as_recorded === 1, JSON.stringify({ u: c.unmarked, n: c.items.length, r: c.as_recorded }));
    await t.check("early: the page says it is partial", await said(page.locator("main"), `Partial, ${rest} not checked`));
    const last = (await api.get(`/rack-checks/racks?rack=${half.id}`)).items[0];
    await t.check("early: it does not count as the rack checked", last.ended_at == null && last.partial?.check_id === id && last.partial.unmarked === rest, JSON.stringify(last));
    await page.goto(`${t.base}/racks/${half.id}`);
    await t.check("early: the rack's page says it was partly checked", await said(page.locator("main"), `${rest} not checked`));
    await t.check("early: no errors on the pages", page.errors.length === 0, page.errors.join(" | "));
    await ctx.close();
  });

  await t.step("settle the findings on the drift page", async () => {
    const { page, ctx } = await t.open("olive", "/drift/checks", { ctx: { viewport: { width: 1440, height: 900 } } });
    const check = await api.get(`/rack-checks/${checkID}`);
    const diff = check.findings.find((i) => i.verdict === "different");
    const row = (name) => page.locator("main tbody tr", { hasText: name }).first();
    await row(diff.name).waitFor();
    // The tab counts what the page under it counts, the findings: it counted the checks.
    const head = await page.locator("main").innerText();
    const left = Number(/(\d+) findings? to settle/.exec(head)?.[1]);
    const tabs = await page.getByRole("navigation", { name: "Drift" }).innerText();
    await t.check("settle: the tab has the number the page says", left > 1 && new RegExp(`Rack checks\\s*${left}(?!\\d)`).test(tabs), `${left}: ${tabs.replace(/\s+/g, " ")}`);
    await row(diff.name).getByRole("button", { name: "Take the serial" }).click();
    await t.check("settle: the serial read goes into the record", await waitFor(async () => (await api.get(`/devices/${diff.device_id}`)).recorded_serial === "SN-READ-1"));
    const missing = check.findings.find((i) => i.verdict === "missing");
    await row(missing.name).getByRole("button", { name: "Leave as is" }).click();
    await page.locator("main tbody tr", { hasText: "Unlabeled 1U switch" }).getByRole("button", { name: "Add to the records" }).click();
    const sheet = page.locator("aside[role=dialog]");
    await sheet.getByLabel("Name").first().fill("sw-found-1");
    await t.check("settle: the form has what was read, and offers no next device after it", (await sheet.getByLabel("Model").first().inputValue()) === "Unlabeled 1U switch" && (await sheet.getByRole("button", { name: "Save and add another" }).count()) === 0);
    await sheet.getByRole("button", { name: "Create" }).click();
    const added = await waitFor(async () => (await api.get("/devices?q=sw-found-1&limit=5")).items.find((d) => d.name === "sw-found-1"));
    await t.check("settle: the device found is added where it was found", added?.rack_id === target.id && (await api.get(`/devices/${added.id}`)).recorded_serial === "FOUND-1", JSON.stringify(added));
    const after = await waitFor(async () => {
      const c = await api.get(`/rack-checks/${checkID}`);
      return c.open === 0 ? c : null;
    });
    await t.check("settle: every finding of the check is settled, each how it was", !!after && after.findings.map((i) => i.settled_how).sort().join() === "added,left,serial", JSON.stringify(after?.findings.map((i) => i.settled_how)));
    const audit = (await api.get("/audit?entity=rack_check&limit=100")).items.filter((e) => e.action === "rack_check.settle");
    await t.check("settle: each one is in the audit log", audit.length === 3, `${audit.length}`);
    await t.check("settle: no errors on the page", page.errors.length === 0, page.errors.join(" | "));
    await ctx.close();
  });

  await t.step("a check that is due", async () => {
    await api.put("/settings", { values: { "health.rack_check_days": 30 } }, (await api.get("/settings")).version);
    const due = (await api.get("/issues?code=check.overdue&limit=200")).items;
    const a06 = racks.find((x) => x.name === "A06");
    await t.check("due: a rack last checked longer ago is a warning of the rack", due.some((i) => i.rack_id === a06.id && i.device_id === 0 && i.level === "warning"), JSON.stringify(due.slice(0, 3)));
    await t.check("due: one checked within the days is not", !due.some((i) => i.rack_id === a08.id || i.rack_id === target.id));
    await t.check("due: one checked only partly is", due.some((i) => i.rack_id === half.id));
    const { page, ctx } = await t.open("olive", "/issues?code=check.overdue", { ctx: { viewport: { width: 1440, height: 900 } } });
    const line = page.locator("main tbody tr", { hasText: "Rack check due" }).filter({ hasText: "A06" }).first();
    await line.waitFor();
    await t.check("due: the issue names the rack and how long ago it was checked", /last checked 4\d days ago/.test(await line.innerText()), await line.innerText());
    await line.getByRole("link", { name: /Rack check due/ }).click();
    await page.waitForURL(new RegExp(`/racks/${a06.id}$`));
    await t.check("due: it leads to the rack, which says the check is due", await said(page.locator("main"), /Check due: last checked 4\d days ago/));
    await api.put("/settings", { values: { "health.rack_check_days": 0 } }, (await api.get("/settings")).version);
    const left = (await api.get("/issues?code=check.overdue&limit=200")).items;
    await t.check("due: turned off, no rack is due", left.length === 0, `${left.length}`);
    await t.check("due: no errors on the page", page.errors.length === 0, page.errors.join(" | "));
    await ctx.close();
  });
}
