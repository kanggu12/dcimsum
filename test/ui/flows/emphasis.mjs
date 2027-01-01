// What is seen first on a page: the flags in the head count what the list under them has and lead to it, the pane that
// matters has its light, a row that needs somebody has one, and where every row does none has.
import { Api, password, waitFor } from "./lib.mjs";

export const fresh = true;

export default async function flow(t) {
  const r = await fetch(`${t.base}/api/v1/setup/admin`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code: t.server.setupCode(), username: "admin", password, locale: "en" }),
  });
  if (r.status !== 200) throw new Error(`setup/admin ${r.status}`);
  const api = new Api(t.base, r.headers.getSetCookie()[0].split(";")[0], (await r.json()).csrf);
  await api.put("/setup/install", { name: "North", timezone: "UTC" });
  await api.post("/setup/finish", { start: "example" });
  const total = async (path) => (await api.get(path)).total;
  const { page } = await t.open("admin", "/devices", { ctx: { viewport: { width: 1440, height: 900 } } });
  const flag = (words) => page.locator("main .flag").filter({ hasText: words });
  // The words of a flag, or nothing while it is not there.
  const said = (words) => flag(words).first().textContent().catch(() => "");
  const lit = (e) => getComputedStyle(e).backgroundImage.includes("gradient");

  await t.step("the flags of the devices", async () => {
    const [critical, warning] = [await total("/devices?health=critical&limit=1"), await total("/devices?health=warning&limit=1")];
    await t.check("the head counts the critical ones and those with a warning", critical > 0 && warning > 0 && (await waitFor(async () => (await said("critical")) === `${critical} critical` && (await said("with a warning")) === `${warning} with a warning`)), `${await said("critical")}, ${await said("warning")}`);
    const rows = page.locator("main tbody tr[data-row]");
    await t.check("a critical one among the others has a light on its row", await waitFor(() => page.locator("main tbody tr[data-call=bad]").first().evaluate(lit).catch(() => false)));
    await flag("critical").click();
    await t.check("pressed, the list has those alone", await waitFor(async () => new URL(page.url()).searchParams.get("health") === "critical" && (await rows.count()) === critical && (await page.locator("main tbody tr[data-row]:not([data-call=bad])").count()) === 0));
    await t.check("and says that it is pressed, and still counts the others", (await flag("critical").getAttribute("aria-pressed")) === "true" && (await said("with a warning")) === `${warning} with a warning`);
    await t.check("where every row needs somebody none of them has a light", !(await rows.first().evaluate(lit)));
    await flag("critical").click();
    await t.check("pressed again, they are all there", await waitFor(async () => !new URL(page.url()).searchParams.has("health") && (await rows.count()) > critical));
  });

  await t.step("the flags of the issues", async () => {
    await page.goto(`${t.base}/issues`);
    const [critical, warning] = [await total("/issues?state=open&level=critical&limit=1"), await total("/issues?state=open&level=warning&limit=1")];
    await t.check("the head counts both levels", await waitFor(async () => (await said("critical")) === `${critical} critical` && (await said("warnings")) === `${warning} warnings`), `${await said("critical")}, ${await said("warning")}`);
    await flag("warnings").click();
    await t.check("pressed, the list has those alone", await waitFor(async () => (await page.locator("main h1 ~ * .fact").first().textContent()) === `${warning} open`));
    await page.goto(`${t.base}/issues?state=closed`);
    await page.locator("main tbody tr").first().waitFor();
    await t.check("of those that are over nothing is to be looked at", (await page.locator("main .flag").count()) === 0);
  });

  await t.step("the flags of the racks", async () => {
    await page.goto(`${t.base}/racks`);
    const words = await flag("critical").first().textContent();
    await flag("critical").first().click();
    await t.check("lead to the devices they count", await waitFor(async () => page.url().endsWith("/devices?health=critical") && (await said("critical")) === words), `${words}, ${await said("critical")}`);
  });

  await t.step("the pane that matters", async () => {
    const pane = page.locator("main .panel[data-lit]");
    await page.goto(t.base);
    await t.check("the dashboard: the open issues, in red, and no other", await waitFor(async () => (await pane.count()) === 1 && (await pane.getAttribute("data-lit")) === "bad" && (await pane.evaluate(lit))));
    const bad = (await api.get("/devices?health=critical&limit=1")).items[0];
    await page.goto(`${t.base}/devices/${bad.id}/history`);
    await t.check("a device says on each of its tabs that something is wrong with it", await waitFor(async () => /^\d+ issues?$/.test(await said("issue"))), await said("issue"));
    await flag("issue").click();
    await t.check("and its flag leads to what that is", await waitFor(async () => new URL(page.url()).pathname === `/devices/${bad.id}` && (await pane.getAttribute("data-lit")) === "bad"));
    for (const i of (await api.get(`/devices/${bad.id}`)).issues) await api.post("/issues/ack", { ids: [i.id], acked: true, note: "" });
    await page.reload();
    await page.locator("main h1").waitFor();
    await t.check("known of, it is no longer pointed at", await waitFor(async () => (await page.getByRole("list", { name: /^\d+ issues?$/ }).count()) === 1 && (await pane.count()) === 0 && (await page.locator("main .flag").count()) === 0));
    const order = (await api.get("/work-orders?open=true&limit=1")).items[0];
    await page.goto(`${t.base}/work/${order.id}`);
    await t.check("a work order: its steps, and the next one is filled", await waitFor(async () => (await pane.count()) === 1 && (await pane.evaluate(lit)) && (await page.locator("main .step-next").count()) === 1));
    await page.goto(`${t.base}/racks/find`);
    await t.check("finding a place: the rack that suits best, and no other", await waitFor(async () => (await page.locator("main [data-found][data-lit]").count()) === 1 && (await page.locator("main [data-found]").first().evaluate(lit))));
  });
}
