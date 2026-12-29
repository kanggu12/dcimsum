// The first run when things go wrong: a room cut short and the page read again, a read that fails, a server that is away for a
// while, a save that ends after its step was left, one of two accounts that is not taken, a session that ends, and the way out
// of it while the server is slow. Nothing of it may leave a person before an empty card, or make a thing twice.
import { login, password, sleep, waitFor } from "./lib.mjs";

export const fresh = true;

// lost is a request that the server answers and whose answer never comes.
const lost = async (r) => {
  await r.fetch();
  await r.abort();
};
const away = (r) => r.fulfill({ status: 503, json: { status: 503, title: "", code: "stopping", detail: "stopping" } });

export default async function (t) {
  const { page, ctx } = await t.open(null, `/setup?code=${t.server.setupCode()}`);
  const button = (name) => page.getByRole("button", { name, exact: true });
  const press = (name) => button(name).and(page.locator(":enabled")).last().click();
  // The steps of the list: 1 is the name, 3 the room, 4 its power, 5 the accounts, 6 the devices.
  const step = (n) => page.locator("ol li").nth(n);
  const make = button("Create power");
  const retry = button("Try again");
  let api;

  await t.step("to the name from the first list", async () => {
    await page.getByLabel("Password", { exact: true }).fill(password);
    await page.getByLabel("Confirm password").fill(password);
    await press("Create admin");
    await page.getByLabel("Name of this installation").fill("North campus");
    await press("Next");
    await page.getByRole("radio", { name: /Draw a new server room/ }).waitFor();
    api = await login(t.base, "admin");
    await step(1).getByRole("button").click();
    const name = await page.getByLabel("Name of this installation").inputValue();
    await press("Next");
    await page.getByRole("radio", { name: /Draw a new server room/ }).waitFor();
    await t.check("rough: the name can be gone back to from the list before anything was chosen", name === "North campus", `"${name}"`);
    await page.route("**/api/v1/setup/finish", lost, { times: 1 });
    await press("Next");
    await page.locator(".text-bad").first().waitFor();
    await press("Next");
    await t.check("rough: a choice whose answer was lost is taken the second time", !!(await waitFor(async () => (await button("Create room").count()) === 1)));
  });

  await t.step("a room cut short", async () => {
    const failed = page.locator(".dot-bad").first();
    // The site is there and the room is not, and the page is read again: the site is taken, not refused.
    await page.route("**/api/v1/rooms", (r) => (r.request().method() === "POST" ? away(r) : r.fallback()));
    await press("Create room");
    await failed.waitFor();
    await page.unroute("**/api/v1/rooms");
    await page.reload();
    await button("Create room").waitFor();
    // The room is there, the answer was lost and the rooms cannot be read, and more racks are wanted by then: they are for
    // a larger room, and stood outside the walls of this one.
    let sent = false;
    await page.route("**/api/v1/rooms", (r) => {
      if (r.request().method() !== "POST") return sent ? away(r) : r.fallback();
      sent = true;
      return lost(r);
    });
    await press("Create room");
    await failed.waitFor();
    await button("Create room").and(page.locator(":enabled")).waitFor();
    await page.unroute("**/api/v1/rooms");
    const each = page.getByLabel("Racks per row");
    await each.fill("12");
    await press("Create room");
    await button("Create racks").waitFor();
    const [wide, said, stand] = [await page.getByLabel("Width").inputValue(), await page.locator("form [role=alert]").count(), (await api.get("/racks")).items.length];
    await t.check("rough: a room that was made is shown with its own size before racks go into it", wide === "6" && said === 1 && stand === 0, `${wide} m wide, ${said} said, ${stand} racks`);
    await each.fill("6");
    // The racks are not there, and the page is read again: only they are asked for.
    await page.route("**/api/v1/rooms/*/layout", away);
    await press("Create racks");
    await failed.waitFor();
    await page.unroute("**/api/v1/rooms/*/layout");
    await page.reload();
    await button("Create racks").waitFor();
    const drawn = await page.locator("svg g.cabinet").count();
    // While all of it is read again the form stays: a Next shown for a moment took the Enter that was meant for the form.
    await page.route("**/api/v1/overview*", async (r) => (await sleep(1500), r.fallback()));
    await press("Create racks");
    let between = 0;
    for (let i = 0; i < 40 && !(await make.count()); i++) {
      between += await button("Next").count();
      await sleep(100);
    }
    await make.waitFor();
    await page.unroute("**/api/v1/overview*");
    const [sites, rooms, racks] = [(await api.get("/sites")).items, (await api.get("/rooms")).items, (await api.get("/racks")).items];
    await t.check("rough: a room cut short goes on where it was, also after the page was read again", sites.length === 1 && rooms.length === 1 && racks.length === 12 && drawn === 12, `${sites.length} sites, ${rooms.length} rooms, ${racks.length} racks, ${drawn} drawn`);
    await t.check("rough: the step that was saved is not shown as made before the next one comes", between === 0, `${between} times`);
  });

  await t.step("a read that fails", async () => {
    await page.route("**/api/v1/power/circuits*", away);
    await page.reload();
    await retry.waitFor({ timeout: 30_000 });
    const ways = [await button("Back").count(), await button("Skip").count()];
    await page.unroute("**/api/v1/power/circuits*");
    await retry.click();
    await make.and(page.locator(":enabled")).waitFor();
    const at = await page.evaluate(() => document.activeElement?.value);
    await t.check("rough: a step whose data cannot be read says so and has its ways on", ways.join() === "1,1", ways.join());
    await t.check("rough: the power begins with the keyboard in its first field", at === "UPS-A", `"${at}"`);
  });

  await t.step("a server away for a while", async () => {
    await page.route("**/api/v1/power/build", (r) => r.abort());
    await page.reload();
    await make.waitFor();
    await sleep(1000);
    const shut = await make.isDisabled();
    await page.unroute("**/api/v1/power/build");
    const open = await waitFor(() => make.isEnabled(), 10_000);
    await t.check("rough: what would be made is asked again by itself once the server answers", shut && !!open, `shut=${shut}, open again=${!!open}`);
  });

  await t.step("a save that ends late", async () => {
    await press("Skip");
    const user = page.getByLabel("User name").first();
    await user.waitFor();
    await step(4).getByRole("button").click();
    await make.and(page.locator(":enabled")).waitFor();
    await page.route("**/api/v1/power/build", async (r) => {
      if (!r.request().postDataJSON().dry_run) await sleep(2000);
      await r.fallback();
    });
    await press("Create power");
    await step(5).getByRole("button").click();
    await user.fill("root");
    await waitFor(async () => /24/.test(await step(4).innerText()), 10_000);
    await sleep(500);
    const [name, now] = [await user.inputValue().catch(() => "gone"), await page.locator("ol li[aria-current=step]").innerText()];
    await page.unroute("**/api/v1/power/build");
    await t.check("rough: a save that ends after its step was left ticks it, and leaves the open step alone", name === "root" && /24/.test(await step(4).innerText()), `"${name}" at ${now.replace(/\s+/g, " ")}, ${(await step(4).innerText()).replace(/\s+/g, " ")}`);
  });

  await t.step("one of two accounts", async () => {
    const secret = page.getByLabel("Password", { exact: true });
    await secret.first().fill("a wrong one");
    await page.getByLabel("User name").last().fill("ADMIN");
    await secret.last().fill("right for bmcs");
    let left = 1;
    await page.route("**/api/v1/credentials", async (r) => {
      if (r.request().method() === "POST" && r.request().postDataJSON().kind === "bmc" && left-- > 0) return away(r);
      // What was saved is known a while later.
      if (r.request().method() === "GET" && left < 1) await sleep(1500);
      await r.fallback();
    });
    await press("Save and continue");
    // The one that was taken stands there with its name, to be changed as any other.
    await button("Change").waitFor();
    // Passed over now, it signs in with the one that there is.
    await press("Skip");
    await button("Scan").waitFor();
    const sign = (await page.getByText(/Sign in to read names and models \(SSH root\)/).count()) === 1;
    await t.check("rough: with one of two accounts taken the search signs in with that", sign && !/Skipped/.test(await step(5).innerText()), `sign=${sign}, ${(await step(5).innerText()).replace(/\s+/g, " ")}`);
    // What the search does not need may be missing: the range stays as it is typed.
    await page.route("**/api/v1/power/circuits*", away);
    await page.reload();
    const range = page.getByLabel("Targets", { exact: true });
    await range.fill("127.0.9.1");
    await sleep(5000);
    const typed = (await range.count()) ? await range.inputValue() : "gone";
    const scan = (await button("Scan").count()) === 1 && (await button("Scan").isEnabled());
    await t.check("rough: the search goes on without what it does not need", typed === "127.0.9.1" && scan, `"${typed}", scan=${scan}`);
    await page.unroute("**/api/v1/power/circuits*");
    await page.route("**/api/v1/credential-rules", away);
    await page.reload();
    await retry.waitFor({ timeout: 30_000 });
    const scans = await button("Scan").count();
    await page.unroute("**/api/v1/credential-rules");
    await retry.click();
    await button("Scan").waitFor();
    await t.check("rough: it is not searched without the accounts when they cannot be read", scans === 0, `${scans} buttons`);
    await press("Back");
    await button("Change").click();
    await page.getByLabel("User name").first().fill("operator");
    await secret.first().fill("right for nodes");
    await page.getByLabel("User name").last().fill("ADMIN");
    await secret.last().fill("right for bmcs");
    await press("Save and continue");
    await page.getByLabel("Targets", { exact: true }).waitFor();
    const kept = (await api.get("/credentials")).items.map((c) => `${c.kind} ${c.username}`).sort();
    const rules = (await api.get("/credential-rules")).items.length;
    await t.check("rough: an account corrected after the other one failed is kept as it was corrected", kept.join() === "bmc ADMIN,ssh_password operator" && rules === 2, `${kept.join(", ")}, ${rules} rules`);
  });

  await t.step("a session that ends", async () => {
    await ctx.clearCookies();
    await page.getByLabel("Targets", { exact: true }).fill("127.0.9.1");
    await press("Scan");
    await button("Sign in").waitFor();
    await page.getByLabel("User name").fill("admin");
    await page.getByLabel("Password", { exact: true }).fill(password);
    await press("Sign in");
    await page.getByLabel("Targets", { exact: true }).waitFor();
    const now = await page.locator("ol li[aria-current=step]").innerText();
    await t.check("rough: a session that ended is begun again, and the wizard goes on where it was", /Devices/.test(now), now.replace(/\s+/g, " "));
  });

  await t.step("the way out", async () => {
    await press("Skip");
    await button("Open dcimsum").waitFor();
    await page.route("**/api/v1/power/panels", away);
    await page.reload();
    const said = await retry.waitFor({ timeout: 30_000 }).then(() => true, () => false);
    await page.unroute("**/api/v1/power/panels");
    await retry.click();
    await waitFor(async () => /2 panels/.test(await page.locator("dl").innerText()));
    await t.check("rough: the last step says what it could not read, and reads it again", said && (await retry.count()) === 0);
    await page.route("**/api/v1/info", async (r) => (await sleep(2000), r.fallback()));
    await press("Open dcimsum");
    const seen = new Set();
    for (let i = 0; i < 25; i++) {
      for (const h of await page.locator("h1").allInnerTexts()) seen.add(h.trim());
      await sleep(100);
    }
    await page.unroute("**/api/v1/info");
    await page.getByRole("heading", { name: "Getting started" }).waitFor();
    await t.check("rough: nothing of the wizard comes back on the way out of it", ![...seen].some((h) => /begin/i.test(h)), [...seen].join(" | "));
  });

  await t.step("the end of the guide", async () => {
    const guide = page.getByRole("heading", { name: "Getting started" });
    // As it is once all eight steps are done, and as a device comes in later that is in no rack yet.
    let unplaced = 0;
    await page.route("**/api/v1/overview*", async (r) => {
      const o = await (await r.fetch()).json();
      await r.fulfill({ json: { ...o, devices: o.devices + 5, collected: 5, never_collected: 0, unplaced } });
    });
    for (const path of ["alert-channels", "cables?*"]) await page.route(`**/api/v1/${path}`, (r) => r.fulfill({ json: { items: [{ id: 1, name: "x" }], total: 1 } }));
    await page.goto(t.base + "/");
    const over = await waitFor(async () => (await page.evaluate(() => localStorage.getItem("dcimsum.guide"))) === "off", 10_000);
    const gone = (await guide.count()) === 0;
    unplaced = 1;
    await page.goto(t.base + "/");
    await page.locator("main h1").first().waitFor();
    await sleep(1500);
    await t.check("rough: once all of the guide was done it does not come back for a new device", !!over && gone && (await guide.count()) === 0, `off=${!!over}, gone=${gone}, later=${await guide.count()}`);
    await page.unrouteAll({ behavior: "ignoreErrors" });
  });

  await t.step("power without racks", async () => {
    await page.route((url) => url.pathname.endsWith("/api/v1/racks"), (r) => r.fulfill({ json: { items: [], total: 0 } }));
    await page.goto(t.base + "/power?build=1");
    const sheet = page.getByRole("dialog");
    await sheet.getByText("There are no racks to feed yet.").waitFor();
    const to = await sheet.getByRole("link", { name: "Open the floor plan" }).getAttribute("href");
    await t.check("rough: with no rack anywhere the power sheet says so and leads to the plan", to === "/plan" && (await sheet.getByRole("combobox").count()) === 0, to);
    await page.unrouteAll({ behavior: "ignoreErrors" });
    await page.route((url) => url.pathname.endsWith("/api/v1/rooms"), away);
    await page.goto(t.base + "/power?build=1");
    const why = await sheet.getByRole("button", { name: "Try again" }).waitFor({ timeout: 30_000 }).then(() => true, () => false);
    await t.check("rough: the power sheet says when the rooms cannot be read", why);
    await t.check("rough: no error in the page in all of it", page.errors.length === 0, page.errors.join(" | "));
  });
}
