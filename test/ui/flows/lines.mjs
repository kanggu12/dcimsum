// What stands on one line and how far things are apart, where a page puts it together from parts that
// know nothing of each other: the two tiles at the foot of the overview, the lists of what a failure of
// power does, the panes under a rack, the photos with and without a caption, and the edge of a pane on a
// phone. The places are read from the page; test/ui/measure.mjs looks at every picture for the rest.
import { readFileSync } from "node:fs";
import { Api, password, sleep, waitFor } from "./lib.mjs";

const photo = readFileSync(new URL("./photo.jpg", import.meta.url)).toString("base64");

// The example is the start: it has clusters, budgets and a chain of power, whose parts are looked at.
export const fresh = true;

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
  const racks = (await api.get("/racks?limit=500")).items;
  const rack = racks.find((x) => x.name === "A02");
  const top = (el) => el.evaluate((e) => Math.round(e.getBoundingClientRect().top * 10) / 10);

  await t.step("the tiles of the overview", async () => {
    const { page } = await t.open("admin", "/?view=detail");
    const over = page.locator("main section").filter({ hasText: "Racks closest to their weight limit" }).last();
    await over.waitFor();
    // Nothing is collected here, so the clusters of the example have said nothing of their nodes.
    let line;
    const one = await waitFor(async () => {
      line = await Promise.all(["Power state (from BMCs)", "Racks closest to their power budget", "Racks closest to their weight limit"].map((name) => top(page.locator("main section").getByText(name, { exact: true }).last())));
      return Math.max(...line) - Math.min(...line) <= 1;
    });
    await t.check("overview: clusters without nodes have no part, and what the racks have at their foot shares its line", (await page.getByText("Cluster nodes", { exact: true }).count()) === 0 && one, JSON.stringify(line));
    // As it is once they were read.
    await page.route("**/api/v1/overview", async (route) => {
      const answer = await route.fetch();
      await route.fulfill({ response: answer, json: { ...(await answer.json()), nodes: { ready: 62, down: 3, drained: 3 } } });
    });
    await page.reload();
    const at = async (name) => top(page.locator("main section").getByText(name, { exact: true }).last());
    await page.getByText("Racks closest to their weight limit", { exact: true }).waitFor();
    const pairs = [["By type", "Fullest racks"], ["Power state (from BMCs)", "Racks closest to their power budget"], ["Cluster nodes", "Racks closest to their weight limit"]];
    // Read one after the other, two of them are of two moments while the page above them still fills.
    let seen;
    const level = await waitFor(async () => {
      seen = [];
      for (const [a, b] of pairs) seen.push([await at(a), await at(b)]);
      return seen.every(([a, b]) => Math.abs(a - b) <= 1);
    });
    await t.check("overview: the parts of the two tiles stand on the same lines", level, JSON.stringify(seen));
  });

  await t.step("a failure of a source", async () => {
    const chain = await api.get("/power");
    const ups = chain.nodes.find((n) => n.level === "source" && n.name === "UPS-A");
    const { page } = await t.open("admin", `/power?fail=source:${ups.id}`);
    const pane = page.locator("main section").first();
    await pane.locator("svg g.cabinet").first().waitFor();
    await sleep(300);
    const got = await pane.evaluate((p) => {
      const lists = [...p.querySelectorAll("tbody")];
      const cells = lists.slice(0, -1).map((b) => [...b.rows[0].cells].map((c) => Math.round(c.getBoundingClientRect().left)));
      const plan = p.querySelector("svg:has(g.cabinet)").getBoundingClientRect();
      const loads = lists.at(-1).getBoundingClientRect();
      const words = (e) => { const range = document.createRange(); range.selectNodeContents(e); return Math.round(range.getBoundingClientRect().left); };
      return { cells, planFoot: plan.bottom, loadsTop: loads.top, loadsWide: loads.width / p.getBoundingClientRect().width, head: words(p.querySelector("h2")), first: lists.map((b) => words(b.rows[0].cells[0])) };
    });
    await t.check("power: the lists of a failure have the same columns", got.cells.length < 2 || got.cells.every((c) => c.join() === got.cells[0].join()), JSON.stringify(got.cells));
    await t.check("power: the loads go across under the plan", got.loadsTop > got.planFoot && got.loadsWide > 0.95, JSON.stringify(got));
    await t.check("power: the rows of the lists begin under the name of the pane", got.first.every((x) => Math.abs(x - got.head) <= 1), JSON.stringify([got.head, got.first]));
  });

  await t.step("the panes of a rack", async () => {
    await api.post("/photos", { rack_id: rack.id, caption: "", file: photo });
    await api.post("/photos", { rack_id: rack.id, caption: "The front", file: photo });
    const { page } = await t.open("admin", `/racks/${rack.id}`);
    await waitFor(async () => (await page.locator("[data-photo]").count()) === 2);
    await page.locator("#trend svg").first().waitFor();
    await page.getByRole("region", { name: "External connections" }).locator("table, p").first().waitFor();
    await sleep(500);
    const lines = await page.locator("[data-photo]").evaluateAll((all) => all.map((b) => [...b.children].slice(1).map((s) => [s.textContent, Math.round(s.getBoundingClientRect().top)])));
    await t.check("photos: when each was taken stands on the same line, with a caption and without", lines.every((l) => l.length === 2 && l.every(([text]) => text)) && lines[0][1][1] === lines[1][1][1], JSON.stringify(lines));
    const gaps = await page.locator("main").evaluate((m) => {
      const panes = [...m.querySelectorAll("section.panel")].map((e) => e.getBoundingClientRect()).sort((a, b) => a.top - b.top);
      return { gaps: panes.slice(1).map((p, i) => Math.round(p.top - panes[i].bottom)), heads: [...m.querySelectorAll("section.panel h2")].map((h) => Math.round(h.getBoundingClientRect().top - h.closest("section").getBoundingClientRect().top)) };
    });
    await t.check("rack: its panes are 16 px apart, and their names as far from their tops", gaps.gaps.length >= 2 && gaps.gaps.every((g) => g === 16) && Math.max(...gaps.heads) - Math.min(...gaps.heads) <= 1, JSON.stringify(gaps));
  });

  await t.step("the plates of a rack", async () => {
    const { page } = await t.open("admin", `/racks/${rack.id}?view=power`, { ctx: { viewport: { width: 1280, height: 1600 } } });
    const plates = page.locator("[data-plate]:has(.track)");
    await plates.first().waitFor();
    await sleep(300);
    const off = await plates.evaluateAll((all) => all.map((p) => { const mid = (e) => { const r = e.getBoundingClientRect(); return (r.top + r.bottom) / 2; }; return [p.title, Math.round((mid(p.querySelector(".track")) - mid(p.querySelector(".font-medium"))) * 10) / 10]; }));
    await t.check("rack: the bar of a plate stands on the line of its name", off.length > 0 && off.every(([, d]) => Math.abs(d) <= 0.6), JSON.stringify(off));
  });

  await t.step("a phone", async () => {
    const { page } = await t.open("admin", "/racks", { ctx: { viewport: { width: 360, height: 780 } } });
    await page.locator("main tbody tr a").first().waitFor();
    const edge = () =>
      page.locator("main table").first().evaluate((table) => {
        const pane = table.closest(".panel").getBoundingClientRect();
        const cell = [...table.tHead.rows[0].cells].find((c) => c.offsetWidth);
        return Math.round(cell.getBoundingClientRect().left + parseFloat(getComputedStyle(cell).paddingLeft) - pane.left);
      });
    const list = await edge();
    await t.check("racks: on a phone the first column there is keeps its distance from the edge", list >= 10, `${list} px`);
    await page.goto(`${t.base}/racks/${rack.id}`);
    const links = page.getByRole("region", { name: "External connections" });
    await links.locator("tbody tr").first().waitFor();
    const both = await links.evaluate((s) => {
      const left = (e) => { const range = document.createRange(); range.selectNodeContents(e); return Math.round(range.getBoundingClientRect().left - s.getBoundingClientRect().left); };
      return [left(s.querySelector("h2")), left(s.querySelector("th"))];
    });
    await t.check("rack: on a phone the name of a pane and its table begin 16 px in", both.every((x) => Math.abs(x - 17) <= 1), both.join(", "));
  });
}
