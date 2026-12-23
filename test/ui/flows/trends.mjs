// The time of the graphs: a stretch dragged out in one, with the mouse and with the keys, the way back
// from it, the steps before and after, and the week before behind them; from an issue to the time it
// began, from the front page's strips to a rack at that hour, and from a column of new issues to their
// list; and that a UPS and a cooling unit say how they are doing.
import { Api, password, waitFor } from "./lib.mjs";

export const fresh = true;
const HOUR = 3_600_000;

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
  const devices = (await api.get("/devices?limit=500")).items;
  const id = (name) => devices.find((d) => d.name === name).id;
  const span = (page) => {
    const p = new URL(page.url()).searchParams;
    return p.has("from") ? [Number(p.get("from")), Number(p.get("to"))] : null;
  };
  const cpu = (page) => page.locator("#trend-cpu svg[data-drawing]").first();
  const errors = [];

  await t.step("drag", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn001")}/trends`);
    await cpu(page).waitFor();
    await cpu(page).scrollIntoViewIfNeeded();
    const box = await cpu(page).boundingBox();
    const y = box.y + box.height / 2;
    // From a quarter to half of a day: the plot ends 56 px before the box, where the scale stands.
    const w = box.width - 56;
    await page.mouse.move(box.x + w / 4, y);
    await page.mouse.down();
    await page.mouse.move(box.x + w / 3, y, { steps: 4 });
    const during = await page.locator("#trend-cpu svg").first().innerHTML();
    await page.mouse.move(box.x + w / 2, y, { steps: 6 });
    await page.mouse.up();
    await page.waitForURL(/from=\d+&to=\d+/);
    const [from, to] = span(page);
    const now = Date.now();
    const six = Math.abs(to - from - 6 * HOUR) < 0.6 * HOUR && Math.abs(now - 18 * HOUR - from) < 0.6 * HOUR;
    await t.check("trends: a stretch dragged out in a graph is what the page shows", six && during.includes("accent-soft"), `${((to - from) / HOUR).toFixed(1)} h from ${((now - from) / HOUR).toFixed(1)} h ago, drawn while dragging=${during.includes("accent-soft")}`);
    // Every graph of the page is of it: the axis has no time outside of it.
    const asked = await waitFor(async () => {
      const g = await page.evaluate(() => [...document.querySelectorAll("#trend-heat svg[data-drawing] title")].map((e) => e.textContent));
      return g.length > 0 && !g.some((x) => /undefined/.test(x));
    }, 3000);
    await page.waitForTimeout(400);
    // A double click goes back, and so does the browser.
    const again = await cpu(page).boundingBox();
    await page.mouse.dblclick(again.x + again.width / 3, again.y + again.height / 2);
    const back = await waitFor(() => span(page) === null, 4000);
    await page.goBack();
    const there = await waitFor(() => span(page)?.[0] === from, 4000);
    await t.check("trends: a double click goes back from it, and Back to it again", asked && back && there, `back=${back}, again=${there}`);
    // Within the stretch it can be dragged out again; a click alone is no stretch.
    await page.waitForTimeout(400);
    const b = await cpu(page).boundingBox();
    await page.mouse.click(b.x + 100, b.y + b.height / 2);
    await page.waitForTimeout(300);
    await t.check("trends: a click in a graph changes nothing", span(page)[0] === from && span(page)[1] === to, page.url());
    errors.push(...page.errors);
  });

  await t.step("keys", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn001")}/trends?h=6`);
    await cpu(page).waitFor();
    await cpu(page).focus();
    // From the newest reading 12 steps of five minutes back, twice.
    await page.keyboard.press("ArrowLeft");
    await page.keyboard.press("Shift+PageUp");
    await page.keyboard.press("Shift+PageUp");
    await page.keyboard.press("Enter");
    const got = await waitFor(() => span(page) !== null, 4000);
    const [from, to] = span(page) ?? [0, 0];
    await t.check("trends: Shift and the arrow keys drag out a stretch as the mouse does", got && Math.abs(to - from - 125 * 60_000) < 10 * 60_000, `${Math.round((to - from) / 60_000)} min`);
    await cpu(page).waitFor();
    await cpu(page).focus();
    await page.keyboard.press("ArrowLeft");
    await page.keyboard.press("Shift+ArrowLeft");
    await page.keyboard.press("Escape");
    await page.keyboard.press("Enter");
    await page.waitForTimeout(300);
    await t.check("trends: Escape lets it go", span(page)?.[0] === from, page.url());
    errors.push(...page.errors);
  });

  await t.step("time bar", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn050")}/trends`);
    await cpu(page).waitFor();
    await page.getByRole("button", { name: "Earlier" }).click();
    await page.waitForURL(/from=/);
    const [from, to] = span(page);
    const day = Math.abs(to - from - 24 * HOUR) < 1000 && Math.abs(Date.now() - 24 * HOUR - to) < 60_000;
    await page.getByRole("button", { name: "Later" }).click();
    const now = await waitFor(() => span(page) === null, 4000);
    await t.check("trends: the day before, and back to the last one", day && now, `day=${day}, now=${now}`);
    // A week ago the readings themselves are gone, and the hours are drawn: no empty graph.
    await page.getByRole("button", { name: "Choose a time" }).click();
    const wall = (ms) => new Date(ms).toISOString().slice(0, 16).replace("T", " ");
    await page.getByLabel("From", { exact: true }).fill(wall(Date.now() - 10 * 24 * HOUR));
    await page.getByLabel("To", { exact: true }).fill(wall(Date.now() - 9 * 24 * HOUR));
    await page.getByRole("button", { name: "Show", exact: true }).click();
    await page.waitForURL(/from=/);
    const drawn = await waitFor(async () => (await page.locator("#trend-cpu svg path").count()) > 2, 5000);
    await t.check("trends: a day of ten days ago, by its two ends, has its graphs", drawn, page.url());
    // The same time on the device beside it in the rack, and after a look at another tab.
    const own = span(page);
    await page.getByRole("link", { name: "Hardware", exact: true }).click();
    await page.waitForURL(/\/hardware/);
    await page.getByRole("link", { name: "Trends", exact: true }).click();
    await page.waitForURL(/\/trends/);
    const after = span(page);
    await page.getByRole("link", { name: /^Device (above|below): / }).first().click();
    await page.waitForURL((u) => !u.pathname.includes(`/${id("cn050")}/`));
    const beside = span(page);
    await t.check("trends: the time goes along to the device beside this one, and stays while another tab is looked at", after?.[0] === own[0] && beside?.[0] === own[0] && beside?.[1] === own[1], `${after} ${beside}`);
    // One typed the wrong way says why it is none.
    await page.getByRole("button", { name: / ~ / }).click();
    await page.getByLabel("From", { exact: true }).fill(wall(Date.now() - 2 * HOUR));
    await page.getByLabel("To", { exact: true }).fill(wall(Date.now() - 3 * HOUR));
    await page.getByRole("button", { name: "Show", exact: true }).click();
    await t.check("trends: a time that ends before it starts says so", await waitFor(async () => (await page.getByRole("alert").filter({ hasText: "end after it starts" }).count()) === 1, 2000));
    await page.keyboard.press("Escape");
    await page.getByRole("radio", { name: "24 h" }).click();
    await page.getByRole("radio", { name: "Week before" }).click();
    await page.waitForURL(/vs=week/);
    const said = page.locator("#trend-cpu").getByText("Week before").first();
    const held = await waitFor(async () => /\d%/.test(await said.locator("xpath=..").innerText().catch(() => "")), 5000);
    await t.check("trends: the week before stands behind a graph, with its number", held, await said.locator("xpath=..").innerText().catch(() => "none"));
    // Longer than a week it would be the same hours twice, and is not offered.
    await page.getByRole("radio", { name: "30 d" }).click();
    const gone = await waitFor(async () => (await page.getByRole("radio", { name: "Week before" }).count()) === 0, 3000);
    await t.check("trends: a month is held against nothing", gone);
    errors.push(...page.errors);
  });

  await t.step("half a year of two weeks", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn001")}/trends?h=4320`);
    await cpu(page).waitFor();
    const title = await cpu(page).locator("title").first().textContent();
    const g = await api.get(`/devices/${id("cn001")}/graph?hours=4320&fit=true&metric=cpu.busy`);
    const days = (Date.parse(g.to) - Date.parse(g.from)) / (24 * HOUR);
    const first = g.lines[0].avg.findIndex((v) => v !== null);
    await t.check("trends: half a year asked for begins with the first reading", days < 16 && first <= 1, `${days.toFixed(1)} days, the first reading in step ${first}, "${title}"`);
  });

  await t.step("from an issue", async () => {
    const { page } = await t.open("admin", "/issues?state=closed");
    const row = page.locator("main tbody tr", { hasText: "gpu02" });
    await row.waitFor();
    const codes = await page.locator("main tbody tr").allInnerTexts();
    const all = (await api.get("/issues?state=closed&limit=50")).items;
    const ended = all.map((i) => Date.parse(i.closed_at));
    await t.check("issues: those that are over are in the order they ended", codes.length > 5 && ended.every((v, i) => !i || v <= ended[i - 1]) && codes[0].includes(all[0].device_name), all.map((i) => i.device_name).join(" "));
    await row.getByRole("link", { name: /GPU temperature/ }).click();
    await page.waitForURL(/\/trends\?from=\d+&to=\d+/);
    const issue = all.find((i) => i.device_name === "gpu02");
    const [from, to] = span(page);
    const inside = from < Date.parse(issue.opened_at) && to > Date.parse(issue.closed_at);
    // The strip of what was wrong has it, in the colour of a warning.
    const strip = page.locator("#trend-state svg[data-drawing]");
    await strip.waitFor();
    const marked = await waitFor(async () => (await strip.innerHTML()).includes("warn-dot"), 4000);
    await t.check("issues: one of last week leads to the graphs of the time it was there", inside && marked, `${page.url()}, marked=${marked}`);
    errors.push(...page.errors);
  });

  await t.step("the time of issues", async () => {
    const { page } = await t.open("admin", "/issues?state=closed");
    await page.locator("main tbody tr", { hasText: "cn036" }).waitFor();
    await page.getByRole("button", { name: "Choose a time" }).or(page.getByRole("button", { name: "Any time" })).first().click();
    await page.getByRole("button", { name: "Last 7 days" }).click();
    await page.waitForURL(/h=168/);
    const kept = await waitFor(async () => (await page.locator("main tbody tr", { hasText: "cn036" }).count()) === 0 && (await page.locator("main tbody tr", { hasText: "cn003" }).count()) === 1, 5000);
    await t.check("issues: a time keeps those that began or ended in it", kept, page.url());
    errors.push(...page.errors);
  });

  await t.step("front page", async () => {
    const { page } = await t.open("admin", "/");
    const pane = page.locator("#trend");
    const strip = pane.locator("svg[data-drawing]").nth(1);
    await strip.waitFor();
    await strip.scrollIntoViewIfNeeded();
    const box = await strip.boundingBox();
    // At the height of the rack's name, which stands beside its row.
    const name = await pane.locator("li a", { hasText: "A05" }).boundingBox();
    await page.mouse.click(box.x + box.width / 2, name.y + name.height / 2);
    await page.waitForURL(/\/racks\/\d+\?from=\d+&to=\d+#trend/);
    const [from, to] = span(page);
    const noon = Date.now() - 12 * HOUR;
    await page.locator("#trend svg[data-drawing]").first().waitFor();
    // The page before stands until the rack has come.
    const here = () => waitFor(async () => (await page.locator("main h1").innerText()).includes("A05"), 5000);
    const rack = await here();
    await t.check("overview: a cell of the strips of racks leads to that rack at that hour", rack && from < noon && to > noon && to - from <= 7 * HOUR, `the rack=${rack}, ${((to - from) / HOUR).toFixed(1)} h`);
    // There the air is told by device, and the budget is a line with how much of it is drawn.
    const graphs = () => page.locator("#trend").innerText();
    await waitFor(async () => (await graphs()).includes("cn050"));
    const said = await graphs();
    await t.check("rack: its graphs name the device that is warm and the budget", said.includes("cn050") && /Budget 12 kW, \d+%/.test(said), said.replaceAll("\n", " ").slice(0, 200));
    await page.goBack();
    await page.locator("#trend svg[data-drawing]").nth(1).waitFor();
    await page.locator("#trend li a", { hasText: "A05" }).click();
    await page.waitForURL(/\/racks\/\d+$/);
    await t.check("overview: the name of a row leads to the rack", await here(), page.url());
    errors.push(...page.errors);
  });

  await t.step("new issues", async () => {
    const { page } = await t.open("admin", "/?h=168");
    const bars = page.locator("#trend svg[data-drawing]").last();
    await bars.waitFor();
    await bars.scrollIntoViewIfNeeded();
    const box = await bars.boundingBox();
    const g = await api.get("/issues/graph?hours=168");
    const i = g.critical.findIndex((v, k) => v + g.warning[k] > 0);
    await page.mouse.click(box.x + ((box.width - 56) * (i + 0.5)) / g.count, box.y + box.height - 30);
    await page.waitForURL(/\/issues\?/);
    const want = g.critical[i] + g.warning[i];
    const rows = page.locator("main tbody tr");
    const there = await waitFor(async () => (await rows.count()) >= want && new URL(page.url()).searchParams.has("from"), 5000);
    await t.check("overview: a column of new issues leads to the list of that time", there, `${await rows.count()} rows for ${want} that began`);
    errors.push(...page.errors);
  });

  await t.step("plant", async () => {
    const { page } = await t.open("admin", `/devices/${id("ups-b")}`);
    const now = page.locator("main section").first();
    const said = await waitFor(async () => /Battery charge/.test(await now.innerText()), 5000);
    const text = (await now.innerText()).replaceAll("\n", " ");
    await t.check("a UPS says its charge, its time left and its load on its first tab", said && /UPS load/.test(text) && /Time on battery left/.test(text) && /UPS output power/.test(text), text.slice(0, 200));
    await page.goto(`${t.base}/devices/${id("ups-b")}/trends`);
    await page.locator("#trend-battery svg[data-drawing]").first().waitFor();
    const battery = await page.locator("#trend-battery").innerText();
    await t.check("a UPS: the time it ran on its battery is on its graphs", /On battery/.test(battery) && /UPS on battery/.test(battery), battery.replaceAll("\n", " ").slice(0, 160));
    await page.goto(`${t.base}/devices/${id("ups-b")}/hardware`);
    const facts = await waitFor(async () => /Mains/.test(await page.locator("main").innerText()), 5000);
    const words = await page.locator("main").innerText();
    await t.check("a UPS: its facts are words, and no time on battery is 0 s", facts && /0 s/.test(words) && !/0 ms/.test(words));
    await page.goto(`${t.base}/devices/${id("crah-1")}`);
    const air = await waitFor(async () => /Supply and return air/.test(await page.locator("main section").first().innerText()), 5000);
    await t.check("a cooling unit says its two airs and its fans on its first tab", air && /Fan speed/.test(await page.locator("main section").first().innerText()));
    errors.push(...page.errors);
  });

  await t.check("no page threw an error", errors.length === 0, errors.join(" | "));
}
