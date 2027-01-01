// How dependable the devices were, from end to end: the example's year is opened from the menu, a time, a month, a place
// and a kind of device are picked, the tables below go with them, the target of everything and one of a room are set, what
// they let be is said while they are typed, and the report goes on paper and into a workbook. What an operator and somebody
// who only reads may do of it, and what a new installation shows.
import { Api, password, waitFor } from "./lib.mjs";

export const fresh = true;

const first = async (t, start) => {
  const r = await fetch(t.base + "/api/v1/setup/admin", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code: t.server.setupCode(), username: "admin", display_name: "Avery Admin", password, locale: "en" }),
  });
  if (!r.ok) throw new Error(`setup admin: ${r.status}`);
  const api = new Api(t.base, r.headers.getSetCookie()[0].split(";")[0], (await r.json()).csrf);
  await api.put("/setup/install", { name: "Test", timezone: "UTC" });
  await api.post("/setup/finish", { start });
  return api;
};
// A share of the time as the page writes it: cut, and not rounded.
const share = (v) => (v === 100 ? "100%" : `${(Math.floor(v * 1000 + 1e-6) / 1000).toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 3 })}%`);

export default async function (t) {
  const api = await first(t, "example");
  const report = await api.get("/reliability?days=30");
  const hallB = report.places.find((p) => p.name === "Hall B");
  const { page } = await t.open("admin", "/issues");
  const figure = (key) => page.locator(`[data-figure="${key}"]`);
  // is waits for a number as it stands, and says for words that are somewhere in the figure.
  const is = (key, text) => waitFor(async () => (await figure(key).locator(".readout").innerText()).trim() === text);
  const says = (key, text) => waitFor(async () => (await figure(key).innerText()).includes(text));
  const sheet = page.locator('[role="dialog"]').last();
  const param = (name) => new URL(page.url()).searchParams.get(name);

  await t.step("the numbers, from the menu", async () => {
    await page.getByRole("button", { name: "Manage", exact: true }).click();
    await page.getByRole("dialog", { name: "Manage" }).getByRole("button", { name: "Reliability", exact: true }).click();
    await figure("availability").waitFor();
    await t.check("reliability: the last thirty days come first", (await is("availability", share(report.all.availability))) && (await is("issues", String(report.all.issues))), await page.locator("dl").first().innerText());
    await t.check("reliability: what is left of what may be down stands beside it", /\d/.test(await figure("left").innerText()) && (await figure("left").innerText()).includes("of 43 min 12 s"), await figure("left").innerText());
    const months = page.getByRole("group", { name: "Downtime by month" }).getByRole("button");
    await t.check("reliability: twelve months are there", (await months.count()) === 12, String(await months.count()));
    const places = page.getByRole("region", { name: "By place" });
    await t.check("reliability: every room and team has a row", await waitFor(async () => ["Everything", "Hall A", "Hall B", "Team Platform"].every((w) => places.innerText().then((x) => x.includes(w)))), await places.innerText());
    await t.check("reliability: a strip has a slat for each day", (await places.getByRole("row", { name: /Hall A/ }).getByRole("img").locator("span").count()) === 30);

    const third = report.months[2];
    await months.nth(2).click();
    await t.check("reliability: a month picked in the graph is what the figures are of", (await waitFor(() => param("month") === third.month)) && (await is("availability", share(third.availability))), await figure("availability").innerText());
    await page.keyboard.press("ArrowRight");
    await t.check("reliability: the arrows go from month to month", await waitFor(() => param("month") === report.months[3].month), page.url());
    await page.getByRole("button", { name: "The month before" }).click();
    await t.check("reliability: and so do the buttons", await waitFor(() => param("month") === third.month), page.url());
    await page.getByRole("radio", { name: "12 months" }).click();
    const year = await api.get(`/reliability?months=12&month=${new Date().toISOString().slice(0, 7)}`);
    await t.check("reliability: a year has a slat for each month", (await is("issues", String(year.all.issues))) && (await waitFor(async () => (await places.getByRole("row", { name: /Hall A/ }).getByRole("img").locator("span").count()) === 12)), await figure("issues").innerText());
  });

  await t.step("a place, a kind and the warnings", async () => {
    const places = page.getByRole("region", { name: "By place" });
    await page.getByRole("radio", { name: "90 days" }).click();
    await places.getByRole("row", { name: /Hall B/ }).click();
    const b = await api.get(`/reliability?days=90&room=${hallB.id}`);
    await t.check("reliability: a row picked is what the page is of", (await waitFor(() => param("room") === String(hallB.id))) && (await is("issues", String(b.all.issues))) && (await waitFor(async () => (await page.getByRole("button", { name: "Room or team" }).innerText()).includes("Hall B"))), await figure("issues").innerText());
    await t.check("reliability: the others stay in the table", (await places.innerText()).includes("Hall A"), await places.innerText());
    await places.getByRole("row", { name: /Hall B/ }).click();
    await t.check("reliability: pressed again it is everything", await waitFor(() => param("room") === null), page.url());
    await page.getByRole("switch", { name: "Include warnings" }).or(page.getByLabel("Include warnings")).first().click();
    const all = await api.get("/reliability?days=90&level=all");
    await t.check("reliability: with the warnings there are more issues", all.all.issues > report.all.issues && (await is("issues", String(all.all.issues))), await figure("issues").innerText());
    await page.getByRole("button", { name: "Kind of device" }).click();
    await page.getByRole("option", { name: "Switch", exact: true }).click();
    const switches = await api.get("/reliability?days=90&level=all&kind=switch");
    await t.check("reliability: of one kind of device alone", (await is("issues", String(switches.all.issues))) && param("kind") === "switch", await figure("issues").innerText());
    await page.goto(`${t.base}/reliability?span=90`);
    await figure("availability").waitFor();
  });

  await t.step("what it was made of", async () => {
    const details = page.getByRole("region", { name: "Details" });
    const ninety = await api.get("/reliability?days=90");
    await t.check("details: the longest time down leads, with its device", await waitFor(async () => (await details.locator("tbody tr").first().innerText()).includes(ninety.outages[0].device)), await details.innerText());
    const shown = await details.locator("tbody tr").count();
    await details.getByRole("button", { name: /^Show \d+ more$/ }).click();
    await t.check("details: the rest comes when it is asked for", shown === 8 && (await waitFor(async () => (await details.locator("tbody tr").count()) === ninety.outages.length)), `${shown}, then ${await details.locator("tbody tr").count()} of ${ninety.outages.length}`);
    for (const [tab, word] of [["Devices", ninety.devices[0].name], ["Models", "Example Systems"], ["Issue types", "SSH"]]) {
      await details.getByRole("radio", { name: tab, exact: true }).click();
      await t.check(`details: ${tab}`, await waitFor(async () => (await details.locator("tbody").innerText()).includes(word)), await details.innerText());
    }
    await details.getByRole("radio", { name: "Devices", exact: true }).click();
    await details.getByRole("link", { name: ninety.devices[0].name, exact: true }).click();
    await t.check("details: a device leads to its page", await waitFor(() => page.url().includes(`/devices/${ninety.devices[0].id}`)), page.url());
    await page.goBack();
    await t.check("details: and back to the table it was in", await waitFor(async () => param("list") === "devices" && (await figure("availability").isVisible())), page.url());
  });

  await t.step("the targets", async () => {
    await page.goto(`${t.base}/reliability`);
    await figure("availability").waitFor();
    await page.getByRole("button", { name: "Targets" }).click();
    const target = sheet.getByLabel("Target availability");
    const save = sheet.getByRole("button", { name: "Save" });
    await target.waitFor();
    await t.check("targets: nothing changed, nothing to save", await save.isDisabled());
    await t.check("targets: what one lets be is said", (await sheet.innerText()).includes("Allows 43 min 12 s of downtime in 30 days, 8 h 45 min in a year."), await sheet.innerText());
    await sheet.getByRole("radio", { name: "99.99%" }).click();
    await t.check("targets: a usual one is one press", (await target.inputValue()) === "99.99" && (await sheet.innerText()).includes("4 min 19 s"), await sheet.innerText());
    for (const wrong of ["100", "0", "high", "99.99999", ""]) {
      await target.fill(wrong);
      await t.check(`targets: "${wrong}" is none`, (await save.isDisabled()) && (await target.getAttribute("aria-invalid")) === "true");
    }
    await target.fill("99.95");
    await sheet.getByRole("radio", { name: "Working hours" }).click();
    await t.check("targets: with the hours of work it lets less be", (await sheet.innerText()).includes("5 min 47 s"), await sheet.innerText());
    await sheet.getByRole("button", { name: "Saturday" }).click();
    await sheet.getByLabel("From", { exact: true }).fill("8");
    await t.check("targets: an hour that is none is not saved", await save.isDisabled());
    await sheet.getByLabel("From", { exact: true }).fill("08:00");
    await sheet.getByLabel("Short issues").fill("10");
    await sheet.getByRole("button", { name: "Add a place or team" }).click();
    await page.getByRole("option", { name: /Hall B/ }).click();
    await sheet.getByLabel("Target, Hall B").fill("99.5");
    await save.click();
    await page.getByText("Targets saved.").waitFor();
    const after = await api.get("/reliability?days=30");
    await t.check("targets: all of it is stored", after.rules.target === 99.95 && after.rules.hours === "work" && after.rules.work_days === "mon,tue,wed,thu,fri,sat" && after.rules.work_from === "08:00" && after.rules.brief_minutes === 10, JSON.stringify(after.rules));
    await t.check("targets: the room has its own", after.places.find((p) => p.name === "Hall B").target === 99.5 && after.places.find((p) => p.name === "Hall A").target === 99.95);
    await t.check("targets: the page goes by them at once", (await says("availability", "Target 99.95%")) && (await waitFor(async () => (await page.getByRole("region", { name: "By place" }).getByRole("row", { name: /Hall B/ }).innerText()).includes("99.5%"))), await figure("availability").innerText());

    // Opened from the settings it is the same sheet, and a place that is taken out follows the others again.
    await page.goto(`${t.base}/settings/reliability`);
    await sheet.getByRole("button", { name: "Clear, Hall B" }).click();
    await sheet.getByRole("radio", { name: "All hours" }).click();
    await save.click();
    await page.getByText("Targets saved.").waitFor();
    await t.check("targets: taken away it has none", (await api.get("/reliability/targets")).items.length === 0 && (await api.get("/reliability")).rules.hours === "always");
    // Two people give one room a target at once: the second is asked, and is not told that all is well.
    await page.goto(`${t.base}/settings/reliability`);
    await sheet.getByRole("button", { name: "Add a place or team" }).click();
    await page.getByRole("option", { name: /Hall B/ }).click();
    await sheet.getByLabel("Target, Hall B").fill("99.5");
    const hall = (await api.get("/rooms")).items.find((r) => r.name === "Hall B");
    const room = async () => (await api.get("/reliability/targets")).items.find((x) => x.room_id === hall.id)?.target;
    await api.put("/reliability/targets", { room_id: hall.id, target: 99 });
    await save.click();
    const both = page.getByRole("alertdialog");
    await t.check("targets: of a place that somebody else gave one meanwhile it is asked", (await both.waitFor().then(() => true, () => false)) && (await room()) === 99, String(await room()));
    await both.getByRole("button", { name: "Keep my changes" }).click();
    await page.getByText("Targets saved.").waitFor();
    await t.check("targets: and it is the one that was kept", (await room()) === 99.5, String(await room()));
    await api.put("/reliability/targets", { room_id: hall.id, target: 0 });
    await t.check("targets: the tile says what counts", await waitFor(async () => /Target availability\s*99.95%/.test(await page.locator('a[href$="/settings/reliability"]').innerText())), await page.locator('a[href$="/settings/reliability"]').innerText());
  });

  await t.step("on paper, and as a file", async () => {
    const month = report.months[10];
    await page.goto(`${t.base}/reliability?month=${month.month}`);
    await figure("availability").waitFor();
    await page.evaluate(() => {
      window.printed = 0;
      window.print = () => window.printed++;
    });
    await page.getByRole("button", { name: "Print" }).click();
    await waitFor(() => page.evaluate(() => window.printed > 0));
    await page.emulateMedia({ media: "print" });
    const paper = page.locator(".energy-paper");
    const text = await paper.innerText();
    await t.check("paper: the month, the figures and every place", ["Reliability report", new Intl.DateTimeFormat("en-US", { month: "long", year: "numeric", timeZone: "UTC" }).format(new Date(month.month + "-01T00:00:00Z")), share(month.availability), "Hall A", "Team Network", "MTBF"].every((w) => text.includes(w)), text);
    if (t.browser.browserType().name() === "chromium") {
      const pdf = await page.pdf({ format: "A4", margin: { top: "10mm", bottom: "10mm", left: "10mm", right: "10mm" } });
      const pages = pdf.toString("latin1").match(/\/Type\s*\/Page\b/g)?.length;
      await t.check("paper: it is one sheet", pages === 1, String(pages));
    }
    await page.evaluate(() => window.dispatchEvent(new Event("afterprint")));
    await page.emulateMedia({ media: "screen" });
    await t.check("paper: it goes when the print window closes", await waitFor(async () => (await paper.count()) === 0));
    await page.getByRole("button", { name: "Export" }).click();
    const [file] = await Promise.all([page.waitForEvent("download"), page.getByRole("menuitem", { name: /Excel/ }).or(page.getByRole("button", { name: /Excel/ })).first().click()]);
    await t.check("file: a workbook is named by its month", file.suggestedFilename() === `reliability-${month.month}.xlsx`, file.suggestedFilename());
  });

  await t.step("on a phone", async () => {
    for (const width of [360, 390, 768]) {
      const { page } = await t.open("admin", "/reliability", { ctx: { viewport: { width, height: 844 } } });
      await page.locator('[data-figure="availability"] .readout').waitFor();
      await page.locator("main svg[data-drawing] text", { hasText: /^\d\d\.\d+$/ }).first().waitFor();
      const at = await page.evaluate(() => [...document.querySelectorAll("main svg[data-drawing] text")].filter((e) => /^\d\d\.\d+$/.test(e.textContent)).map((e) => e.getBoundingClientRect()).map((b) => [b.left, b.right, b.top]));
      const gaps = at.slice(1).filter((b, i) => Math.abs(b[2] - at[i][2]) < 12).length ? at.slice(1).map((b, i) => (Math.abs(b[2] - at[i][2]) < 12 ? Math.round(b[0] - at[i][1]) : 99)) : [99];
      await t.check(`reliability at ${width}: the numbers over the months stand clear of each other`, at.length >= 5 && gaps.every((g) => g >= 3), `${at.length} numbers, ${gaps.join(" ")} px apart`);
      await t.check(`reliability at ${width}: nothing is wider than the window`, await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth));
      await page.context().close();
    }
  });

  await t.step("somebody who works in one room, and somebody who only reads", async () => {
    await api.post("/users", { username: "vera", display_name: "", password, role: "viewer", locale: "en" });
    const { page: hers } = await t.open("vera", "/reliability");
    const print = await waitFor(() => hers.getByRole("button", { name: "Print" }).isVisible());
    await t.check("viewer: the numbers and the paper, but no targets", print && (await hers.getByRole("button", { name: "Targets" }).count()) === 0);
    await api.post("/users", { username: "omar", display_name: "", password, role: "operator", locale: "en" });
    const { page: his } = await t.open("omar", "/reliability");
    await his.getByRole("button", { name: "Targets" }).click();
    const sheet = his.locator('[role="dialog"]').last();
    await sheet.getByRole("button", { name: "Add a place or team" }).click();
    await his.getByRole("option", { name: /Hall A/ }).click();
    await t.check("operator: the targets of places, and not what counts", (await sheet.getByLabel("Target availability").count()) === 0 && (await sheet.getByLabel("Target, Hall A").isVisible()));
    await sheet.getByRole("button", { name: "Save" }).click();
    await t.check("operator: theirs is stored", await waitFor(async () => (await api.get("/reliability/targets")).items.length === 1));
  });
}
