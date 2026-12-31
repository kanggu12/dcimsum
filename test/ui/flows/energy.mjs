// The energy of the months from end to end: a new installation without any, and then the example's twelve months, in which a
// month and a place are picked, a year of bills is pasted from a spreadsheet, somebody else's bill is not written over
// unseen, a UPS becomes the meter of a server room, one that would count twice is refused, and a month is printed on one
// sheet.
import { Api, password, sleep, waitFor } from "./lib.mjs";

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
const step = (month, by) => {
  const [y, m] = month.split("-").map(Number);
  const n = y * 12 + m - 1 + by;
  return `${Math.floor(n / 12)}-${String((n % 12) + 1).padStart(2, "0")}`;
};
const long = (month) => new Intl.DateTimeFormat("en-US", { month: "long", year: "numeric", timeZone: "UTC" }).format(new Date(month + "-01T00:00:00Z"));
const whole = (n) => Math.round(n).toLocaleString("en-US");
const pue = (n) => n.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 });

// paste is what a copied piece of a spreadsheet does in a field.
const paste = (field, text) =>
  field.evaluate((el, text) => {
    const data = new DataTransfer();
    data.setData("text/plain", text);
    const e = new ClipboardEvent("paste", { clipboardData: data, bubbles: true, cancelable: true });
    // Firefox gives a made-up event data of its own, which is empty.
    if (!e.clipboardData?.getData("text/plain")) Object.defineProperty(e, "clipboardData", { value: data });
    el.dispatchEvent(e);
  }, text);

export default async function (t) {
  const api = await first(t, "example");
  const now = new Date().toISOString().slice(0, 7);
  const report = await api.get("/energy");
  const site = report.places.find((p) => p.kind === "site");
  const hall = (name) => report.places.find((p) => p.room_name === name);
  // The last month in which the devices were read as well as the meter, which the page opens with.
  const over = site.months[site.months.length - 2];
  const opened = over.hours > 0 ? over : site.months[site.months.length - 1];
  const { page } = await t.open("admin", "/power");
  const figure = (key) => page.locator(`[data-figure="${key}"]`);
  const says = (key, text) => waitFor(async () => (await figure(key).innerText()).includes(text));
  const sheet = page.locator('[role="dialog"]').last();

  await t.step("the months, from the page of the power", async () => {
    await page.getByRole("link", { name: "Energy", exact: true }).click();
    await figure("facility").waitFor();
    await t.check("energy: the page opens with the month that has both", (await says("facility", whole(opened.facility_kwh))) && (await says("it", whole(opened.it_kwh))) && (await says("pue", pue(opened.pue))), await page.locator("dl").first().innerText());
    const months = page.getByRole("radiogroup", { name: "Energy by month" }).getByRole("radio");
    await t.check("energy: twelve months are there", (await months.count()) === 12, String(await months.count()));
    await t.check("energy: how much of the time was measured stands beside it", /\d+% of hours measured/.test(await figure("it").innerText()), await figure("it").innerText());

    const third = site.months[2];
    await months.nth(2).click();
    await t.check("energy: a month picked in the graph has its bill", (await says("facility", whole(third.facility_kwh))) && (await figure("facility").innerText()).includes("From the bill"), await figure("facility").innerText());
    await t.check("energy: the month is in the address", new URL(page.url()).searchParams.get("month") === third.month, page.url());
    await page.keyboard.press("ArrowRight");
    await t.check("energy: the arrows go from month to month", (await waitFor(() => new URL(page.url()).searchParams.get("month") === site.months[3].month)) && (await waitFor(() => page.evaluate(() => document.activeElement?.getAttribute("aria-checked") === "true"))), page.url());
    // Further back than the graph goes, and forward again.
    await page.goto(`${t.base}/power/energy?month=${site.months[0].month}`);
    await figure("facility").waitFor();
    await page.getByRole("button", { name: "The month before" }).first().click();
    const back = step(site.months[0].month, -1);
    await t.check("energy: the graph goes on to the year before", await waitFor(async () => (await page.locator("main h1 ~ div, main h1 + div").allInnerTexts()).join(" ").includes(long(back))), await page.locator("main").innerText());
    await page.goto(`${t.base}/power/energy`);
    await figure("facility").waitFor();
    await page.getByRole("row", { name: /Hall A/ }).click();
    await t.check("energy: a place picked in the table is what the graph is of", (await waitFor(() => page.getByRole("heading", { name: "Hall A" }).isVisible())) && (await says("facility", "No bill or meter")) && (await says("it", whole(hall("Hall A").months.at(-1).month === opened.month ? hall("Hall A").months.at(-1).it_kwh : hall("Hall A").months.at(-2).it_kwh))), await page.locator("dl").first().innerText());
  });

  await t.step("the numbers over the bars", async () => {
    for (const width of [360, 390, 768, 1440]) {
      const { page } = await t.open("admin", "/power/energy", { ctx: { viewport: { width, height: 844 } } });
      await page.locator('[data-figure="facility"]').waitFor();
      await page.locator("main svg[data-drawing] text", { hasText: /^\d\.\d\d$/ }).first().waitFor();
      const over = await page.evaluate(() => [...document.querySelectorAll('main svg[data-drawing] text')].filter((e) => /^\d\.\d\d$/.test(e.textContent)).map((e) => e.getBoundingClientRect()).map((b) => [b.left, b.right]));
      const gaps = over.slice(1).map((b, i) => Math.round(b[0] - over[i][1]));
      await t.check(`energy at ${width}: the PUE of each month stands clear of the next`, over.length >= (width < 768 ? 5 : 11) && gaps.every((g) => g >= 4), `${over.length} numbers, ${gaps.join(" ")} px apart`);
      await page.context().close();
    }
  });

  await t.step("a year of bills", async () => {
    const year = Number(now.slice(0, 4)) - 1;
    await page.getByRole("button", { name: "Bills" }).click();
    await t.check("bills: the sheet is of the place that is looked at", await waitFor(async () => (await sheet.getByLabel("Place", { exact: true }).innerText()).includes("Hall A")), await sheet.innerText());
    while (!(await sheet.getByRole("group", { name: "Year" }).innerText()).includes(String(year))) await sheet.getByRole("button", { name: "The year before" }).click();
    const kwh = Array.from({ length: 12 }, (_, i) => 41000 + 100 * i);
    // With the thousands parted, the cost beside it and an empty line at the end, as they are copied out of a spreadsheet.
    await paste(sheet.getByLabel("January, Energy (kWh)"), kwh.map((k, i) => `${k.toLocaleString("en-US")}\t${i === 3 ? "" : (k * 0.2).toFixed(2)}`).join("\r\n") + "\r\n");
    await t.check("bills: a pasted column fills the year", (await sheet.getByLabel("December, Energy (kWh)").inputValue()) === "42,100" && (await sheet.getByLabel("January, Cost").inputValue()) === "8,200.00", await sheet.getByLabel("December, Energy (kWh)").inputValue());
    const save = sheet.getByRole("button", { name: "Save" });
    await sheet.getByLabel("March, Energy (kWh)").fill("a lot");
    await t.check("bills: letters are no number", (await save.isDisabled()) && (await sheet.getByLabel("March, Energy (kWh)").getAttribute("aria-invalid")) === "true");
    await sheet.getByLabel("March, Energy (kWh)").fill("");
    await t.check("bills: a cost without its energy is not saved", await save.isDisabled());
    await sheet.getByLabel("March, Energy (kWh)").fill("41200");
    await save.click();
    await page.getByText("Bills saved.").waitFor();
    const stored = (await api.get(`/energy/bills?room=${hall("Hall A").room_id}`)).items;
    await t.check("bills: twelve months are stored, and no more", stored.length === 12 && stored.every((b, i) => b.kwh === kwh[i] && b.month === `${year}-${String(i + 1).padStart(2, "0")}`) && stored[3].cost == null && stored[4].cost === kwh[4] * 0.2, JSON.stringify(stored));

    // Somebody else writes the same month while the sheet is open.
    const room_id = hall("Hall A").room_id;
    await page.getByRole("button", { name: "Bills" }).click();
    while (!(await sheet.getByRole("group", { name: "Year" }).innerText()).includes(String(year))) await sheet.getByRole("button", { name: "The year before" }).click();
    await waitFor(async () => (await sheet.getByLabel("May, Energy (kWh)").inputValue()) === "41,400");
    await sheet.getByLabel("May, Energy (kWh)").fill("50000");
    await api.put("/energy/bills", { room_id, bills: [{ month: `${year}-05`, kwh: 44444, cost: null }] });
    await sleep(400);
    await save.click();
    const mine = page.getByRole("button", { name: "Keep my changes" });
    await mine.waitFor();
    await t.check("bills: somebody else's month is not written over unseen", (await api.get(`/energy/bills?room=${room_id}`)).items[4].kwh === 44444);
    await mine.click();
    await page.getByText("Bills saved.").waitFor();
    await t.check("bills: kept, mine is what stands", await waitFor(async () => (await api.get(`/energy/bills?room=${room_id}`)).items[4].kwh === 50000));

    // A month that is emptied is taken away.
    await page.getByRole("button", { name: "Bills" }).click();
    while (!(await sheet.getByRole("group", { name: "Year" }).innerText()).includes(String(year))) await sheet.getByRole("button", { name: "The year before" }).click();
    await waitFor(async () => (await sheet.getByLabel("June, Energy (kWh)").inputValue()) === "41,500");
    await sheet.getByLabel("June, Energy (kWh)").fill("");
    await sheet.getByLabel("June, Cost").fill("");
    await save.click();
    await t.check("bills: a month that is emptied is taken away", await waitFor(async () => (await api.get(`/energy/bills?room=${room_id}`)).items.length === 11));
  });

  await t.step("the meters", async () => {
    const room_id = hall("Hall A").room_id;
    const devices = (await api.get("/energy/meters/devices")).items;
    const ups = devices.find((d) => d.reads === "input");
    await page.getByRole("button", { name: "Meters" }).click();
    const choose = sheet.getByRole("button", { name: "Meters", exact: true });
    await choose.click();
    await page.getByRole("option", { name: ups.name }).click();
    await page.keyboard.press("Escape");
    await t.check("meters: what they say now stands under them", await waitFor(async () => (await sheet.innerText()).includes(`${(Math.round(ups.watts / 100) / 10).toFixed(1).replace(/\.0$/, "")}`) && (await sheet.innerText()).includes("kW now")), await sheet.innerText());
    await t.check("meters: a first choice is asked nothing about time", !(await sheet.innerText()).includes("Use them"));
    await sheet.getByRole("button", { name: "Save" }).click();
    await page.getByText("Meters saved.").waitFor();
    await t.check("meters: the UPS is the meter of the room", (await api.get(`/energy/meters?room=${room_id}`)).items.map((m) => m.name).join() === ups.name);
    // The month that is under way is the one that the UPS was read in.
    await page.getByRole("radiogroup", { name: "Energy by month" }).getByRole("radio").last().click();
    await t.check("meters: the room has a figure of its facility at once", await waitFor(async () => /Meters|From its meters/.test(await figure("facility").innerText())), await figure("facility").innerText());

    // A PDU behind that UPS would count twice.
    const pdu = devices.find((d) => d.kind === "pdu" && d.place.includes("Hall A"));
    await page.getByRole("button", { name: "Meters" }).click();
    await waitFor(async () => (await sheet.innerText()).includes(ups.name));
    await choose.click();
    await page.getByRole("option", { name: pdu.name }).first().click();
    await page.keyboard.press("Escape");
    await t.check("meters: another choice says from when", await sheet.getByText("From now on").isVisible());
    await sheet.getByRole("button", { name: "Save" }).click();
    await t.check("meters: one that is fed by another is refused with the reason", await waitFor(async () => (await sheet.innerText()).includes("would count twice")), await sheet.innerText());
    await sheet.getByRole("button", { name: "Cancel" }).click();
    await page.getByRole("button", { name: "Leave" }).click();
  });

  await t.step("on paper, and as a file", async () => {
    await page.goto(`${t.base}/power/energy`);
    await figure("facility").waitFor();
    await page.evaluate(() => {
      window.printed = 0;
      window.print = () => window.printed++;
    });
    await page.getByRole("button", { name: "Print" }).click();
    await waitFor(() => page.evaluate(() => window.printed > 0));
    await page.emulateMedia({ media: "print" });
    const paper = page.locator(".energy-paper");
    const text = await paper.innerText();
    await t.check("paper: the month, the figures and every place", ["Energy report", long(opened.month), whole(opened.facility_kwh), pue(opened.pue), "Hall A", "Hall B"].every((w) => text.includes(w)), text);
    await t.check("paper: the page itself is not on it", !(await page.locator("main").isVisible()));
    if (t.browser.browserType().name() === "chromium") {
      const pdf = await page.pdf({ format: "A4", margin: { top: "10mm", bottom: "10mm", left: "10mm", right: "10mm" } });
      const pages = pdf.toString("latin1").match(/\/Type\s*\/Page\b/g)?.length;
      await t.check("paper: it is one sheet", pages === 1, String(pages));
    }
    // A browser that made a page of it has closed it as well.
    await page.evaluate(() => window.dispatchEvent(new Event("afterprint")));
    await page.emulateMedia({ media: "screen" });
    await t.check("paper: it goes when the print window closes", await waitFor(async () => (await paper.count()) === 0));

    await page.getByRole("button", { name: "Export" }).click();
    const [file] = await Promise.all([page.waitForEvent("download"), page.getByRole("menuitem", { name: /CSV/ }).or(page.getByRole("button", { name: /CSV/ })).first().click()]);
    await t.check("file: it is named by its months", file.suggestedFilename() === `energy-${report.from}-to-${report.to}.csv`, file.suggestedFilename());
  });

  await t.step("somebody who only reads", async () => {
    await api.post("/users", { username: "vera", display_name: "", password, role: "viewer", locale: "en" });
    const { page } = await t.open("vera", "/power/energy");
    // The buttons come with the numbers: until then there is none, for anybody.
    const print = await waitFor(() => page.getByRole("button", { name: "Print" }).isVisible());
    await t.check("viewer: the numbers and the paper, but nothing to change", print && (await page.getByRole("button", { name: "Bills" }).count()) + (await page.getByRole("button", { name: "Meters" }).count()) === 0);
  });

  await t.step("the price is in the settings", async () => {
    await page.goto(`${t.base}/settings/energy`);
    await sheet.getByLabel("Price per kWh").fill("a lot");
    await sheet.getByRole("button", { name: "Save" }).click();
    await t.check("settings: a price is a number", await waitFor(async () => (await sheet.innerText()).includes("Enter a number such as 0.18.")), await sheet.innerText());
    await sheet.getByLabel("Price per kWh").fill("0.25");
    await sheet.getByLabel("Currency").fill("EUR");
    await sheet.getByRole("button", { name: "Save" }).click();
    await waitFor(async () => (await api.get("/energy")).price === 0.25);
    await page.goto(`${t.base}/power/energy?place=room-${hall("Hall B").room_id}`);
    await page.goto(`${t.base}/power/energy?month=${now}`);
    await figure("cost").waitFor();
    await t.check("settings: the cost goes by it", await says("cost", "€0.25 per kWh"), await figure("cost").innerText());
  });
}
