// When something is missing: a page's script that cannot be fetched, a server that answers with
// an error, and a browser that keeps nothing for the site. The page says so and the rest goes on.
import { cutOff, device, place, sleep, waitFor } from "./lib.mjs";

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
  // anything. (Its script is held back alone, as the other pages' are here by then, and from the start: a slow browser is long
  // enough on the first page to have fetched it ahead.)
  await t.step("a page whose script does not come while the server is away", async () => {
    const { page, ctx } = await t.open("admin", "/devices");
    let away = false;
    let gone = true;
    let looks = 0;
    await ctx.route("**/assets/Spares-*.js", (r) => (gone ? r.abort() : r.continue()));
    await ctx.route("**/api/v1/info", (r) => (away ? (looks++, r.abort()) : r.continue()));
    await page.goto(t.base + "/devices");
    await page.getByText("web-01").first().waitFor();
    away = true;
    await page.evaluate(() => (history.pushState({}, "", "/spares"), dispatchEvent(new PopStateEvent("popstate"))));
    const said = await waitFor(async () => (await page.getByText("The page opens once it does.").count()) > 0, 8000);
    await sleep(3500);
    const still = await page.getByText("The page opens once it does.").isVisible();
    away = gone = false;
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

  // The editor of texts is fetched ahead as well. Where it cannot be had, as in a tab that was open while the server was upgraded,
  // the field is a plain one: a form is never taken away for it, with what is typed in its other fields.
  await t.step("the editor of texts that does not come", async () => {
    const { page, ctx } = await t.open(null);
    await ctx.request.post(t.base + "/api/v1/auth/login", { data: { username: "admin", password: t.password } });
    let refused = 0;
    let read = 0;
    await ctx.route("**/assets/Editor-*", (r) => (refused++, r.abort()));
    page.on("load", () => read++);
    await page.goto(t.base + "/devices");
    await page.getByRole("button", { name: "Add device" }).first().click();
    const sheet = page.getByRole("dialog");
    await sheet.getByLabel("Name", { exact: true }).fill("plain-01");
    await waitFor(async () => refused > 0, 8000);
    await sleep(1500);
    const notes = sheet.getByRole("textbox", { name: "Notes" });
    const plain = (await notes.count()) === 1 && (await notes.evaluate((e) => e.tagName)) === "TEXTAREA";
    const kept = await sheet.getByLabel("Name", { exact: true }).inputValue({ timeout: 1000 }).catch(() => "(no form)");
    await t.check("without the editor the form stays, with a plain field for the text", refused > 0 && plain && kept === "plain-01" && read === 1, `refused ${refused}, plain ${plain}, the form holds "${kept}", the page was read ${read} times`);
    if (plain) {
      const box = await notes.evaluate((e) => getComputedStyle(e.closest(".write") ?? e).borderTopWidth);
      await t.check("it has the line of a field round it", parseFloat(box) >= 1, box);
      await notes.fill("Ordered with **two** supplies.\n\n- one\n- two");
      await sheet.getByRole("button", { name: "Create", exact: true }).click();
      const stored = await waitFor(async () => (await api.get("/devices?q=plain-01")).items.find((d) => d.name === "plain-01"));
      const text = stored && (await api.get(`/devices/${stored.id}`)).description;
      await t.check("and what is typed in it is stored as Markdown", text === "Ordered with **two** supplies.\n\n- one\n- two", JSON.stringify(text));
    }
  });

  // Until the editor is there, and where a text may only be read, the field looks as it will: its style comes with the page.
  await t.step("a field before its editor", async () => {
    const { page, ctx } = await t.open(null);
    await ctx.request.post(t.base + "/api/v1/auth/login", { data: { username: "admin", password: t.password } });
    await ctx.route("**/assets/Editor-*", () => {});
    await page.goto(t.base + "/devices");
    await page.getByRole("button", { name: "Add device" }).first().click();
    const field = page.getByRole("dialog").locator(".write").first();
    await field.waitFor({ state: "attached" });
    const at = await field.evaluate((e) => [getComputedStyle(e).borderTopWidth, e.getBoundingClientRect().height]);
    await t.check("a field has its line and its height before its editor is there", parseFloat(at[0]) >= 1 && at[1] >= 90, at.join(", "));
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

  // refuse has every read of an address answered with an error, and counts them.
  const refuse = async (ctx, address) => {
    let asked = 0;
    await ctx.route(address, (r) => (asked++, r.fulfill({ status: 500, contentType: "application/problem+json", body: '{"status":500,"code":"internal","detail":"made up"}' })));
    return () => asked;
  };

  // A page stood on an answer that its own part asked for again: it came and went as fast as the server refused, two hundred
  // times a second, and showed nothing but its title.
  await t.step("one read of a page that is refused", async () => {
    const { page, ctx } = await t.open("admin", "/devices");
    const asked = await refuse(ctx, "**/api/v1/example");
    await page.goto(t.base + "/import");
    const stands = await waitFor(() => page.getByRole("button", { name: "Import a spreadsheet" }).isVisible());
    await sleep(2500);
    const still = await page.getByRole("button", { name: "Import a spreadsheet" }).isVisible();
    await t.check("import: the page stands where whether there is an example cannot be read, and does not ask for ever", stands && still && asked() < 5, `stands ${stands}, still ${still}, asked ${asked()} times`);
  });

  // What cannot be read is said where it would be: a pane that was left out looked as if nothing had been measured.
  await t.step("graphs that cannot be read", async () => {
    const { rack } = await place(api);
    const team = await api.post("/teams", { name: "Platform" });
    const { page, ctx } = await t.open("admin", "/devices");
    await refuse(ctx, /\/api\/v1\/(graph|backups|storage)(\?.*)?$/);
    // A lower window has no graph on its dashboard, and how low differs by the letters of a browser.
    await page.setViewportSize({ width: 1280, height: 1000 });
    for (const path of ["/", `/racks/${rack.id}`, `/teams/${team.id}`]) {
      await page.goto(t.base + path);
      const pane = page.locator("main section").filter({ has: page.getByRole("heading", { name: "Power and inlet temperature" }) }).last();
      const said = await waitFor(async () => /internal error/i.test(await pane.innerText().catch(() => "")), 9000);
      await t.check(`${path.replace(/\d+/, "N")}: a graph that cannot be read is said in its pane`, said && (await pane.getByRole("button", { name: "Try again" }).isVisible()));
    }
    await page.goto(t.base + "/settings");
    const waits = await waitFor(async () => (await page.getByText("Last backup").count()) > 0 && (await page.locator("main dl .skeleton").count()) === 0, 9000);
    await t.check("settings: what cannot be read does not look as if it were on its way", waits, `${await page.locator("main dl .skeleton").count()} blocks`);
  });

  // A team that was deleted took the page down, and an address that is none waited for ever.
  await t.step("what is not there", async () => {
    const { page } = await t.open("admin", "/devices");
    for (const [path, words] of [["/teams/999999", "Not found."], ["/teams/abc", "Not found."], ["/work/999999", "There is no such work order."], ["/work/abc", "There is no such work order."], ["/work/abc/steps", "There is no such work order."], ["/checks/999999", "This check was deleted."], ["/checks/abc", "This check was deleted."]]) {
      await page.goto(t.base + path);
      const said = await waitFor(async () => (await page.getByRole("main").getByText(words).count()) > 0);
      await t.check(`${path} says that it is not there`, said && (await page.locator("[data-broken]").count()) === 0, (await page.locator("body").innerText()).replaceAll("\n", " ").slice(-160));
    }
    const team = await api.post("/teams", { name: "Gone soon" });
    await page.goto(`${t.base}/teams/${team.id}`);
    await page.getByText("Gone soon").first().waitFor();
    await api.del(`/teams/${team.id}`, team.version);
    await t.check("a team that is deleted while its page is open is said to be", await waitFor(async () => (await page.getByRole("main").getByText("Not found.").count()) > 0, 8000));
  });
}
