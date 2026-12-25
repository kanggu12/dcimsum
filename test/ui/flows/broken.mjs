// When something is missing: a page's script that cannot be fetched, a server that answers with
// an error, and a browser that keeps nothing for the site. The page says so and the rest goes on.
import { cutOff, device, sleep, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  await api.post("/devices", device("web-01"));

  await t.step("a page that cannot be drawn", async () => {
    const { page, ctx } = await t.open("admin", "/devices");
    await page.getByText("web-01").first().waitFor();
    // Not its script: an answer the page did not expect, a list where the items are missing.
    await ctx.route("**/api/v1/cables*", (r) => r.fulfill({ status: 200, contentType: "application/json", body: '{"items":[{"id":1}],"total":1}' }));
    await page.getByRole("link", { name: "Cables" }).first().click();
    const said = await waitFor(async () => (await page.getByText("This page could not be displayed.").count()) > 0);
    const bar = await page.getByRole("link", { name: "Devices" }).first().isVisible();
    await t.check("a page that fails says so, and the menu stays", said && bar, `note ${said}, menu ${bar}`);
    await page.getByRole("link", { name: "Devices" }).first().click();
    await t.check("another page opens after it", await waitFor(async () => (await page.getByText("web-01").count()) > 0));
  });

  // The script of a page that does not come. The page is read again once by itself, for a server
  // upgraded meanwhile; after that the page says so, and going to it again asks again.
  await t.step("a page whose script does not come", async () => {
    const { page, ctx } = await t.open("admin", "/devices");
    const script = "**/assets/Cables-*.js";
    await ctx.route(script, (r) => r.abort());
    await page.goto(t.base + "/cables");
    const said = await waitFor(async () => (await page.getByText("This page could not be displayed.").count()) > 0);
    const bar = await page.getByRole("link", { name: "Devices" }).first().isVisible();
    await t.check("a page whose script does not come says so, and the menu stays", said && bar, `note ${said}, menu ${bar}`);
    await ctx.unroute(script);
    await page.getByRole("link", { name: "Devices" }).first().click();
    await page.getByText("web-01").first().waitFor();
    await page.getByRole("link", { name: "Cables" }).first().click();
    // A button of the page itself: its heading is there while the script is waited for.
    const came = await waitFor(async () => (await page.getByRole("main").getByRole("button", { name: "Add cable" }).count()) > 0, 15_000);
    await t.check("and opens once the script can be had", came);
  });

  // The line is gone for a moment, just as a page is opened for the first time: it comes with the line, and nobody presses
  // anything. (Its script is held back alone, as the other pages' are here by then.)
  await t.step("a page whose script does not come while the server is away", async () => {
    const { page, ctx } = await t.open("admin", "/devices");
    let away = false;
    let looks = 0;
    await ctx.route("**/assets/Spares-*.js", (r) => (away ? r.abort() : r.continue()));
    await ctx.route("**/api/v1/info", (r) => (away ? (looks++, r.abort()) : r.continue()));
    await page.goto(t.base + "/devices");
    await page.getByText("web-01").first().waitFor();
    away = true;
    await page.evaluate(() => (history.pushState({}, "", "/spares"), dispatchEvent(new PopStateEvent("popstate"))));
    const said = await waitFor(async () => (await page.getByText("The page opens once it does.").count()) > 0, 8000);
    await sleep(3500);
    const still = await page.getByText("The page opens once it does.").isVisible();
    away = false;
    const came = await waitFor(async () => (await page.getByRole("main").getByRole("button", { name: /Add/ }).count()) > 0, 15_000);
    await t.check("a page that did not come says that the server is away, and opens by itself", said && still && came, `said ${said}, still ${still} after ${looks} looks, came ${came}`);
  });

  // The other pages' scripts are fetched ahead, a moment after the first page. One that does not
  // come is no reason to read the page again, which would take away what is being typed.
  await t.step("a script fetched ahead that does not come", async () => {
    const { page, ctx } = await t.open(null);
    await ctx.request.post(t.base + "/api/v1/auth/login", { data: { username: "admin", password: t.password } });
    let refused = 0;
    await ctx.route("**/assets/Users-*.js", (r) => (refused++, r.abort()));
    await page.goto(t.base + "/devices");
    await page.getByRole("button", { name: "Add device" }).first().click();
    const name = page.getByRole("dialog").getByLabel("Name", { exact: true });
    await name.fill("half typed");
    await waitFor(async () => refused > 0, 8000);
    await sleep(1500);
    const kept = (await name.count()) > 0 ? await name.inputValue() : "(no form)";
    await t.check("a script fetched ahead that does not come leaves the form be", refused > 0 && kept === "half typed", `refused ${refused}, the form holds "${kept}"`);
  });

  await t.step("no storage", async () => {
    const ctx = await t.browser.newContext({ viewport: { width: 1280, height: 800 }, locale: "en-US" });
    // As a browser set to keep nothing for sites does: the getter itself throws.
    await ctx.addInitScript(() => {
      for (const k of ["localStorage", "sessionStorage"])
        Object.defineProperty(window, k, {
          get() {
            throw new DOMException("The operation is insecure.", "SecurityError");
          },
        });
    });
    await ctx.request.post(t.base + "/api/v1/auth/login", { data: { username: "admin", password: t.password } });
    const page = await ctx.newPage();
    const errors = [];
    page.on("pageerror", (e) => cutOff(e) || errors.push(e.message));
    for (const path of ["/", "/devices", "/plan", "/jobs"]) {
      await page.goto(t.base + path);
      await page.locator("main h1").first().waitFor();
    }
    await t.check("the pages open in a browser that keeps nothing", errors.length === 0, errors.join(" | "));
    await ctx.close();
  });

  // The list that is on the page stays when fetching it again fails.
  await t.step("a fetch that fails later", async () => {
    const { page, ctx } = await t.open("admin", "/devices");
    await page.getByText("web-01").first().waitFor();
    await ctx.route("**/api/v1/devices?*", (r) => r.fulfill({ status: 500, contentType: "application/problem+json", body: '{"code":"internal","detail":"made up"}' }));
    await api.post("/devices", device("web-02"));
    await sleep(2500);
    await t.check("devices: the list stays when reading it again fails", await page.getByText("web-01").first().isVisible());
  });
}
