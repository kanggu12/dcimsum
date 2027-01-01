// What is further down a page is seen from its top: a long page has its parts in a line, with what is wrong marked, and nothing
// stands under a list that grows.
import { Api, password, sleep, waitFor } from "./lib.mjs";

export const fresh = true;

export default async function (t) {
  const r = await fetch(t.base + "/api/v1/setup/admin", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ code: t.server.setupCode(), username: "admin", display_name: "", password, locale: "en" }) });
  const api = new Api(t.base, r.headers.getSetCookie()[0].split(";")[0], (await r.json()).csrf);
  await api.put("/setup/install", { name: "DC", timezone: "UTC" });
  await api.post("/setup/finish", { start: "example" });
  await waitFor(async () => (await api.get("/devices?q=gpu03")).total > 0, 20000);
  const one = async (q) => (await api.get(`/devices?q=${q}`)).items[0].id;
  const [gpu, leaf] = [await one("gpu03"), await one("leaf-a01")];
  const nav = (page) => page.getByRole("navigation", { name: "Parts of this page" });

  await t.step("the parts of a server's hardware", async () => {
    const { page } = await t.open("admin", `/devices/${gpu}/hardware`, { fit: true, ctx: { viewport: { width: 1440, height: 800 } } });
    const word = nav(page).getByRole("button", { name: /^GPU/ });
    await word.waitFor({ timeout: 15000 });
    await t.check("parts: what is wrong is marked from the top", (await word.getByRole("img", { name: "Critical" }).count()) === 1, await nav(page).innerText());
    await word.click();
    await waitFor(async () => (await word.getAttribute("aria-current")) !== null, 5000);
    await sleep(400);
    const at = await page.locator("main h2:visible", { hasText: /^GPU/ }).first().boundingBox();
    const bar = await nav(page).boundingBox();
    await t.check("parts: a press shows it, right under the line and alone", at.y > bar.y + bar.height && at.y < bar.y + 110 && (await page.locator("main h2:visible").count()) === 1 && page.url().includes("part=gpu"), JSON.stringify({ at, bar, url: page.url() }));
    // The block stands under the word that was pressed, and goes there: it is asked once it has arrived.
    const under = () => page.evaluate(() => {
      const [b, w, s] = [".jump-block", ".jump-word[aria-current]", ".jump-words"].map((q) => document.querySelector(q).getBoundingClientRect());
      return { off: Math.max(Math.abs(b.left - w.left), Math.abs(b.width - w.width), Math.abs(b.top - w.top), b.top - s.top - 1, s.bottom - b.bottom - 1), left: w.left };
    });
    const stands = async () => (await under()).off < 1;
    await t.check("parts: the block stands under the word, from the strip's head to its foot", await waitFor(stands, 3000), JSON.stringify(await under()));
    // It slides all of the way: a movement that is broken off ends as well, but never comes to this.
    const slid = page.evaluate(() => new Promise((ok) => {
      document.querySelector(".jump-block").addEventListener("transitionend", (e) => e.propertyName === "left" && ok(true));
      setTimeout(() => ok(false), 4000);
    }));
    await nav(page).locator(".jump-word").first().click();
    await t.check("parts: the block slides to the next word that is pressed", await slid);
    await word.click();
    await waitFor(stands, 3000);
    await page.reload();
    await t.check("parts: it is there when the page is read again", await waitFor(async () => (await page.locator("main h2:visible").first().innerText().catch(() => "")).startsWith("GPU"), 15000));
    await nav(page).getByRole("button", { name: "Show all" }).click();
    await waitFor(async () => (await page.locator("main h2:visible").count()) > 4, 5000);
    await page.evaluate(() => window.scrollTo(0, 900));
    await sleep(300);
    await waitFor(stands, 3000);
    const down = (await under()).left;
    await page.evaluate(() => window.scrollTo(0, 0));
    await sleep(300);
    const up = (await under()).left;
    await t.check("parts: the words stay where they are as the page is scrolled", Math.abs(up - down) < 0.6, `${up} at the top, ${down} further down`);
    await page.evaluate(() => window.scrollTo(0, 900));
    await sleep(300);
    await t.check("parts: with all of them the line stays under the menu", Math.round((await nav(page).boundingBox()).y) === 48);
    // What scrolls under it has its head under it too.
    await page.context().close();
  });

  await t.step("on a phone", async () => {
    const { page } = await t.open("admin", `/devices/${gpu}/hardware`, { fit: true, ctx: { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true } });
    const field = nav(page).getByRole("button").last();
    await waitFor(async () => (await nav(page).locator("button:visible").count()) === 1, 15000);
    await field.click();
    await page.getByRole("option", { name: "InfiniBand" }).click();
    await t.check("parts: on a phone they are a field, which says where one is", await waitFor(async () => /InfiniBand/.test(await field.innerText()), 6000), await field.innerText());
    const wide = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
    await t.check("parts: and the page is no wider for it", wide <= 0, String(wide));
    await page.context().close();
  });

  await t.step("the racks of the power page", async () => {
    const { page } = await t.open("admin", "/power", { fit: true, ctx: { viewport: { width: 1440, height: 800 } } });
    const tab = page.getByRole("link", { name: /^Racks/ }).last();
    await tab.waitFor();
    // How many there are goes with the time of day, as what the machines of the example draw does.
    const over = (await api.get("/power")).racks.filter((x) => x.left_w != null && x.left_w < 0).length;
    await t.check("power: how many racks are over their budget is on the first screen", over > 0 && (await waitFor(async () => (await tab.innerText()).includes(String(over)) && (await page.getByRole("link", { name: over === 1 ? "1 rack over budget" : `${over} racks over budget` }).isVisible()))), await tab.innerText());
    await tab.click();
    await page.waitForURL("**/power/racks");
    const first = page.locator("main tbody tr").first();
    await t.check("power: the racks are a tab of their own, the one with the least left first", await waitFor(async () => /kW over/.test(await first.innerText())), await first.innerText());
    await page.context().close();
  });

  // A page of several parts that goes on for more than two screens says so at its top.
  await t.step("every long page", async () => {
    const rack = (await api.get("/racks")).items.find((x) => x.name === "A01").id;
    const { page } = await t.open("admin", "/", { fit: true, ctx: { viewport: { width: 1440, height: 800 } } });
    const hidden = [];
    for (const path of ["/", `/racks/${rack}`, "/racks/find", "/power", "/power/racks", "/power/energy", "/reliability", "/rca", "/rca/actions", "/rca/analysis", ...["", "/trends", "/hardware", "/software", "/network", "/bmc"].map((x) => `/devices/${gpu}${x}`), `/devices/${leaf}/network`, "/monitor/os", "/monitor/bmc", "/ip", "/drift", "/access/keys", "/teams", "/clusters", "/models/firmware", "/issues", `/rma/${(await api.get("/rmas")).items[0].id}`, "/disposals"]) {
      await page.goto(t.base + path);
      await page.locator("main h1").first().waitFor();
      await waitFor(async () => (await page.locator("main .skeleton").count()) === 0, 8000);
      await sleep(700);
      const far = await page.evaluate(() => ({ far: [...document.querySelectorAll("main h2")].filter((h) => h.getClientRects().length && !h.closest("[data-found]") && h.getBoundingClientRect().top > 1.6 * innerHeight).map((h) => h.textContent), line: !!document.querySelector(".jump:not([hidden])") }));
      if (far.far.length && !far.line) hidden.push(`${path}: ${far.far.join(", ")}`);
    }
    await t.check("parts: nothing is further down than a screen and a half unsaid", hidden.length === 0, hidden.join(" | "));
    await page.context().close();
  });
}
