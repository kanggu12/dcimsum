// When something is missing: a page's script that cannot be fetched, a server that answers with
// an error, and a browser that keeps nothing for the site. The page says so and the rest goes on.
import { device, sleep, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  await api.post("/devices", device("web-01"));

  await t.step("a page that cannot be drawn", async () => {
    const { page, ctx } = await t.open("admin", "/devices");
    await page.getByText("web-01").first().waitFor();
    // Not its script: an answer the page did not expect, a list where the items are missing.
    await ctx.route("**/api/v1/cables*", (r) => r.fulfill({ status: 200, contentType: "application/json", body: '{"items":[{"id":1}],"total":1}' }));
    await page.getByRole("link", { name: "Cables" }).first().click();
    const said = await waitFor(async () => (await page.getByText("This page could not be drawn.").count()) > 0);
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
    const said = await waitFor(async () => (await page.getByText("This page could not be drawn.").count()) > 0);
    const bar = await page.getByRole("link", { name: "Devices" }).first().isVisible();
    await t.check("a page whose script does not come says so, and the menu stays", said && bar, `note ${said}, menu ${bar}`);
    await ctx.unroute(script);
    await page.getByRole("link", { name: "Devices" }).first().click();
    await page.getByText("web-01").first().waitFor();
    await page.getByRole("link", { name: "Cables" }).first().click();
    const came = await waitFor(async () => (await page.locator("main h1", { hasText: "Cables" }).count()) > 0 && (await page.getByText("This page could not be drawn.").count()) === 0);
    await t.check("and opens once the script can be had", came);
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
    page.on("pageerror", (e) => errors.push(e.message));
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
