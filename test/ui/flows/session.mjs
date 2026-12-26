// Signing out, and pages that keep up with what others change (the server's events).
import { device, place, sleep, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { room } = await place(api);
  const d = await api.post("/devices", device("web-01", { host_ip: "192.0.2.10" }));
  await user(api, "vic", "viewer");

  // Signing out shows the sign-in page at once, from any page.
  for (const path of ["/", "/devices", `/devices/${d.id}`]) {
    await t.step(`sign out from ${path}`, async () => {
      const { page } = await t.open("admin", path);
      await page.locator("main h1").first().waitFor();
      await page.getByRole("button", { name: "Your account" }).click();
      await page.getByRole("button", { name: "Sign out" }).click();
      const shown = await waitFor(() => page.getByRole("heading", { name: "Sign in" }).isVisible(), 3000);
      await t.check(`signing out from ${path} shows the sign-in page`, shown);
    });
  }

  // Where the server does not hear of it, nobody is signed out: the sign-in page stood there, and whoever read it again was in.
  await t.step("sign out while the server is away", async () => {
    const { page, ctx } = await t.open("admin", "/devices");
    await page.locator("main h1").first().waitFor();
    await ctx.route("**/api/v1/auth/logout", (r) => r.abort("connectionrefused"));
    await page.getByRole("button", { name: "Your account" }).click();
    await page.getByRole("button", { name: "Sign out" }).click();
    const said = await waitFor(async () => (await page.getByText("Could not sign out.").count()) > 0, 3000);
    await t.check("signing out while the server is away says that it did not", said && (await page.getByRole("heading", { name: "Devices" }).isVisible()));
    await ctx.unroute("**/api/v1/auth/logout");
    await page.getByRole("button", { name: "Your account" }).click();
    await page.getByRole("button", { name: "Sign out" }).click();
    const out = await waitFor(() => page.getByRole("heading", { name: "Sign in" }).isVisible(), 3000);
    await t.check("and does once it answers", out && !(await ctx.request.get(t.base + "/api/v1/auth/me")).ok());
  });

  // A credential rule that starts to apply to an open device page shows there.
  await t.step("device credentials", async () => {
    const { page } = await t.open("admin", `/devices/${d.id}`);
    await page.getByText("Credentials", { exact: true }).waitFor();
    await sleep(500);
    const cred = await api.post("/credentials", { name: "root-pw", kind: "ssh_password", username: "root", secret: "s3cret-pass", description: "", sudo: "none", passphrase: "" });
    await api.post("/credential-rules", { credential_id: cred.id, purpose: "ssh", match: "all", value: "", priority: 100 });
    const shown = await waitFor(() => page.getByText("root-pw").first().isVisible(), 3000);
    await t.check("a new credential rule shows on an open device page", shown);
  });

  // A move of a room object saved by someone else is fetched by an open plan.
  await t.step("room objects", async () => {
    const obj = await api.post("/room-objects", { room_id: room.id, kind: "column", label: "C1", x_mm: 3000, y_mm: 3000, w_mm: 600, d_mm: 600, rotation: 0 });
    const { page } = await t.open("vic", `/plan/${room.id}`);
    await page.locator("svg").first().waitFor();
    await sleep(800);
    let fetched = 0;
    page.on("request", (r) => {
      if (r.url().includes("/api/v1/room-objects")) fetched++;
    });
    await api.post(`/rooms/${room.id}/layout`, { moves: [{ entity: "room_object", id: obj.id, version: obj.version, x_mm: 1200, y_mm: 4200, rotation: 0 }] });
    await waitFor(() => fetched > 0, 3000);
    await t.check("an open plan fetches the room objects again after a saved move", fetched > 0, `${fetched} fetches`);
  });

  // Many tabs of one person, opened in the background as from a list, share the six connections a
  // browser has for a server: each loads, and the one looked at keeps up with what changes.
  await t.step("many tabs", async () => {
    const { page, ctx } = await t.open("admin", "/devices");
    await ctx.addInitScript(() => Object.defineProperty(document, "visibilityState", { get: () => (window.shown ? "visible" : "hidden") }));
    const show = (p, on) => p.evaluate((on) => ((window.shown = on), document.dispatchEvent(new Event("visibilitychange"))), on);
    await page.locator("main table tbody tr").first().waitFor();
    const tabs = [];
    for (let i = 0; i < 8; i++) {
      const p = await ctx.newPage();
      tabs.push(p);
      const ok = await p.goto(`${t.base}/devices`, { timeout: 5000 }).then(
        () => p.locator("main table tbody tr").first().waitFor({ timeout: 5000 }).then(() => true),
        () => false,
      ).catch(() => false);
      if (!ok) break;
    }
    const rows = await tabs.at(-1).locator("main table tbody tr").count().catch(() => 0);
    await t.check("nine tabs of one browser all load", tabs.length === 8 && rows > 0, `${tabs.length} opened behind the first, ${rows} rows in the last`);
    if (tabs.length < 8) return;
    const last = tabs.at(-1);
    await show(last, true);
    await sleep(600);
    await api.post("/devices", device("tab-01"));
    await t.check("a tab looked at hears of a change", await waitFor(() => last.getByText("tab-01").first().isVisible(), 4000));
    // Hidden for longer than it goes on listening, it misses a change and makes up for it.
    await show(last, false);
    await sleep(5600);
    await api.post("/devices", device("tab-02"));
    await sleep(1500);
    const missed = (await last.getByText("tab-02").count()) === 0;
    await show(last, true);
    const caught = await waitFor(() => last.getByText("tab-02").first().isVisible(), 4000);
    await t.check("a hidden tab stops listening, and catches up when it is looked at again", missed && caught, `${missed} ${caught}`);
  });

  // What is typed as the password can be looked at, and is covered again as it is sent.
  await t.step("the password on the sign-in page", async () => {
    const { page } = await t.open(null, "/");
    const field = page.getByLabel("Password", { exact: true });
    await page.getByLabel("User name").fill("admin");
    await field.fill("not my password");
    const type = () => field.getAttribute("type");
    const covered = await type();
    await page.getByRole("button", { name: "Show the password" }).click();
    const shown = await type();
    await page.getByRole("button", { name: "Sign in" }).click();
    await page.getByRole("alert").waitFor();
    const after = await type();
    await field.fill(t.password);
    await page.getByRole("button", { name: "Show the password" }).click();
    await field.press("Enter");
    const signedIn = await waitFor(() => page.getByRole("button", { name: "Your account" }).isVisible(), 4000);
    await t.check("the password shows with the eye, is covered when sent, and signs in", covered === "password" && shown === "text" && after === "password" && signedIn, `${covered} ${shown} ${after} ${signedIn}`);
  });

  // While a form is on its way to the server the page is not read again without a word: the browser drops both.
  await t.step("read again while it is saved", async () => {
    const { page } = await t.open("admin", `/devices/${d.id}`);
    await page.route("**/api/v1/devices/*?force=false", async (route) => (await sleep(2500), route.continue().catch(() => {})));
    await page.getByRole("button", { name: "Edit" }).first().click();
    const sheet = page.locator("aside[role=dialog]");
    await sheet.getByLabel("Asset tag").fill("A-100");
    await sheet.getByRole("button", { name: "Save", exact: true }).click();
    let asked = "";
    page.once("dialog", (x) => ((asked = x.type()), void x.dismiss()));
    await page.evaluate(() => void setTimeout(() => location.reload(), 0));
    await t.check("a page read again while its form is saved asks first", await waitFor(() => asked === "beforeunload", 2000), asked);
    await sheet.waitFor({ state: "detached" });
    await t.check("and what was typed is saved", (await api.get(`/devices/${d.id}`)).asset_tag === "A-100");
    // Saved, there is nothing left to ask about.
    asked = "";
    await page.reload();
    await t.check("saved, nothing is asked", asked === "");
  });

  // A session that ends under a form: the sign-in that takes its place asks for what was typed.
  await t.step("signed out under a form", async () => {
    const { page, ctx } = await t.open("admin", `/devices/${d.id}`);
    await page.getByRole("button", { name: "Edit" }).first().click();
    const sheet = page.locator("aside[role=dialog]");
    await sheet.getByLabel("Asset tag").fill("A-200");
    await ctx.clearCookies();
    await sheet.getByRole("button", { name: "Save", exact: true }).click();
    await page.getByRole("button", { name: "Sign in", exact: true }).click();
    const again = page.getByRole("alertdialog", { name: "Sign in again" });
    const box = page.getByRole("alertdialog").filter({ hasText: /Leave/ });
    await t.check("to sign in again is over the form", await waitFor(() => again.isVisible(), 4000));
    // As somebody else, the form goes, and that is asked about.
    await again.getByRole("button", { name: "As someone else" }).click();
    await t.check("to sign in as someone else asks before the form goes", await waitFor(() => box.getByRole("button", { name: /Leave/ }).isVisible(), 4000));
    await box.getByRole("button", { name: /Keep|Stay/ }).click();
    await t.check("and it stays when that is wanted", (await sheet.getByLabel("Asset tag").inputValue()) === "A-200");
    // The way to the sign-in is there again.
    await page.getByRole("button", { name: "Sign in", exact: true }).first().click();
    await again.getByLabel("Password", { exact: true }).fill("not this one");
    await page.keyboard.press("Enter");
    await t.check("a wrong password is said at its field", await waitFor(() => again.getByText("Wrong user name or password.").isVisible(), 4000));
    await again.getByLabel("Password", { exact: true }).fill(t.password);
    await page.keyboard.press("Enter");
    await again.waitFor({ state: "detached", timeout: 6000 }).catch(() => {});
    await t.check("signed in again, what was typed is there", (await sheet.getByLabel("Asset tag").inputValue()) === "A-200");
    await sheet.getByRole("button", { name: "Save", exact: true }).click();
    await t.check("and is saved", await waitFor(async () => (await api.get(`/devices/${d.id}`)).asset_tag === "A-200", 5000));
  });

  // Signed out in another place, the page hears of it by itself: what is being typed stays, and is asked about.
  await t.step("signed out from elsewhere", async () => {
    const { page, ctx } = await t.open("admin", `/devices/${d.id}`);
    const out = async () => {
      const cookie = (await ctx.cookies()).map((c) => `${c.name}=${c.value}`).join("; ");
      const me = await (await fetch(t.base + "/api/v1/auth/me", { headers: { Cookie: cookie } })).json();
      await fetch(t.base + "/api/v1/auth/logout", { method: "POST", headers: { Cookie: cookie, "X-CSRF-Token": me.csrf } });
    };
    await page.getByRole("button", { name: "Edit" }).first().click();
    const sheet = page.locator("aside[role=dialog]");
    await sheet.getByLabel("Asset tag").fill("A-300");
    await out();
    const again = page.getByRole("button", { name: "Sign in", exact: true });
    await t.check("a form that is being filled in stays as the session ends elsewhere", (await waitFor(() => again.isVisible(), 40000)) && (await sheet.getByLabel("Asset tag").inputValue().catch(() => "gone")) === "A-300");
    await again.click();
    await page.getByRole("alertdialog", { name: "Sign in again" }).getByRole("button", { name: "As someone else" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: /Leave/ }).click();
    await page.getByLabel("User name").waitFor();
    // Somebody else at the same browser, who may see one room, first in another tab.
    const { items } = await api.get("/rooms");
    const other = await api.post("/rooms", { site_id: items[0].site_id, name: "Apart", width_mm: 6000, depth_mm: 6000, tile_mm: 600, description: "" });
    await api.post("/users", { username: "apart", display_name: "", password: t.password, role: "viewer", locale: "en", everywhere: false, places: [{ room_id: other.id, role: "viewer" }] });
    const second = await ctx.newPage();
    await second.goto(t.base + "/");
    await second.getByLabel("User name").fill("apart");
    await second.getByLabel("Password", { exact: true }).fill(t.password);
    await second.keyboard.press("Enter");
    await second.getByRole("button", { name: "Your account" }).waitFor();
    await page.getByLabel("User name").fill("apart");
    await page.getByLabel("Password", { exact: true }).fill(t.password);
    await page.keyboard.press("Enter");
    await page.getByRole("button", { name: "Your account" }).waitFor();
    await sleep(1500);
    const shown = await page.locator("main").innerText();
    await t.check("who signs in next sees nothing that the last one had open", !shown.includes(d.name), shown.slice(0, 200));
    await page.keyboard.press("/");
    const found = await waitFor(() => page.locator("[role=dialog]").first().innerText().catch(() => ""), 3000);
    await t.check("nor what they looked at last", !String(found).includes(d.name), String(found).slice(0, 200));
  });

  // The tokens' page leads to what the API can do, and the command it shows works as it stands.
  await t.step("the API reference", async () => {
    const { text } = await api.post("/tokens", { name: "docs", scope: "viewer", expires_days: 30 });
    const { page } = await t.open("admin", "/account/tokens");
    await page.getByRole("link", { name: "API reference" }).click();
    await page.getByLabel("Search by path or description").fill("list racks");
    // The operation whose summary is that, not one of the others that the words find, such as when racks were checked.
    const row = page.locator("main table tbody tr").filter({ has: page.getByRole("cell", { name: "List racks", exact: true }) }).first();
    await row.click();
    const sheet = page.locator("aside[role=dialog]");
    const line = await sheet.locator("pre").innerText();
    const url = /'(http[^']+)'/.exec(line)?.[1] ?? "";
    const r = await fetch(url, { headers: { Authorization: `Bearer ${text}` } });
    const list = r.ok ? await r.json() : {};
    const fields = await sheet.innerText();
    await t.check("the API reference shows a call that works, with its answer's fields", r.status === 200 && Array.isArray(list.items) && fields.includes("items[].name") && /Requires the viewer role/i.test(fields), `${r.status} ${line.replace(/\s+/g, " ")}`);
    await page.keyboard.press("Escape");
    await sheet.waitFor({ state: "detached" });
    await t.check("closing one operation goes back to the list", !page.url().includes("op="), page.url());
  });

  // A new password revokes the person's tokens: the tokens tab shows them revoked.
  await t.step("tokens after a new password", async () => {
    await api.post("/tokens", { name: "script-1", scope: "viewer", expires_days: 30 });
    const { page } = await t.open("admin", "/account/tokens");
    await page.getByText("script-1").waitFor();
    await page.getByRole("link", { name: "Profile" }).click();
    await page.getByLabel("Current password").fill(t.password);
    await page.getByLabel("New password").fill("a brand new password");
    await page.getByLabel("Confirm password").fill("a brand new password");
    await page.getByRole("button", { name: "Change password" }).click();
    await page.getByText("Password changed").waitFor();
    await page.getByRole("link", { name: "API tokens" }).click();
    const row = page.locator("tr").filter({ hasText: "script-1" });
    await row.waitFor();
    const revoked = await waitFor(async () => !(await row.getByRole("button", { name: "Revoke" }).isVisible().catch(() => false)), 3000);
    await t.check("the tokens tab shows the tokens a new password revoked", revoked, (await row.innerText()).replace(/\s+/g, " "));
  });
}
