// Two people at one thing at the same time: what each changed of something else is saved together, and what cannot be told apart
// or says one thing in several fields is asked about. And what is picked, asked for or read while the list under it changes.
import { device, place, sleep, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const p = await place(api);
  const rack2 = await api.post("/racks", { room_id: p.room.id, name: "RK2", x_mm: 1800, y_mm: 600, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" });
  const sheet = (page) => page.locator("aside[role=dialog]").last();
  const box = (page) => page.getByRole("alertdialog").last();
  const toasts = (page) => page.locator(".toast-text").allInnerTexts();
  const save = (page) => sheet(page).getByRole("button", { name: "Save", exact: true }).click();
  const asked = (page) => waitFor(() => page.getByRole("alertdialog").getByRole("button", { name: "Keep my changes" }).isVisible(), 3000);
  const secret = { sudo: "none", passphrase: "", description: "" };

  await t.step("a secret that two change", async () => {
    const c = await api.post("/credentials", { name: "root-pw", kind: "ssh_password", username: "root", secret: "first-pass", ...secret });
    const { page } = await t.open("admin", "/access/credentials");
    await page.getByText("root-pw").first().click();
    await sheet(page).locator("input[type=password]").first().fill("mine-pass");
    await api.put(`/credentials/${c.id}`, { name: "root-pw", kind: "ssh_password", username: "deploy", secret: "theirs-pass", ...secret }, c.version);
    await save(page);
    const said = await asked(page);
    const now = (await api.get("/credentials")).items.find((x) => x.id === c.id);
    await t.check("both: a password is not put over another one unasked", said && now.version === c.version + 1, `version ${now.version}, user ${now.username}`);
    await page.context().close();
  });

  await t.step("fields that say one thing together", async () => {
    const c = (await api.get("/credentials")).items[0];
    const rule = await api.post("/credential-rules", { credential_id: c.id, purpose: "ssh", match: "name_glob", value: "gpu*", priority: 100 });
    let { page } = await t.open("admin", "/access/rules");
    await page.getByText("gpu*").first().click();
    await sheet(page).locator("input.mono").first().fill("web*");
    await api.put(`/credential-rules/${rule.id}`, { credential_id: c.id, purpose: "ssh", match: "tag", value: "gpu*", priority: 100 }, rule.version);
    await save(page);
    await t.check("both: the kind and the pattern of a rule are one thing", await asked(page));
    await page.context().close();

    await api.post("/users", { username: "lee", display_name: "Lee", password: t.password, role: "operator", locale: "en", everywhere: false, places: [{ room_id: p.room.id, role: "operator" }] });
    const u = (await api.get("/users")).items.find((x) => x.username === "lee");
    ({ page } = await t.open("admin", "/users"));
    await page.getByText("Lee").first().click();
    await sheet(page).getByRole("radio", { name: /every|all/i }).first().click();
    await api.put(`/users/${u.id}`, { role: "operator", display_name: "Lee", everywhere: false, places: [{ room_id: p.room.id, role: "viewer" }], team_ids: [], disabled: false }, u.version);
    await save(page);
    const now = (await api.get("/users")).items.find((x) => x.username === "lee");
    await t.check("both: what somebody was kept to is not widened unasked", (await asked(page)) && !now.everywhere, JSON.stringify({ everywhere: now.everywhere, places: now.places }));
    await page.context().close();

    const d = await api.post("/devices", device("mv", { rack_id: p.rack.id, position_u: 3 }));
    const w = await api.post("/work-orders", { title: "Move it", kind: "move", state: "planned" });
    await api.post(`/work-orders/${w.id}/steps`, { kind: "move", device_id: d.id, rack_id: p.rack.id, position_u: 10, face: "front", text: "" });
    const s = (await api.get(`/work-orders/${w.id}`)).steps[0];
    ({ page } = await t.open("admin", `/work/${w.id}`));
    await page.getByRole("button", { name: "More for step 1" }).click();
    await page.getByRole("menuitem", { name: "Edit" }).click();
    await sheet(page).getByLabel(/Position/).first().fill("20");
    await api.put(`/work-orders/${w.id}/steps/${s.id}`, { kind: "move", device_id: d.id, rack_id: rack2.id, position_u: 10, face: "front", text: "" }, s.version);
    await save(page);
    await t.check("both: the rack of one and the unit of another are no place", await asked(page));
    await page.context().close();
  });

  await t.step("a custom field that somebody emptied", async () => {
    await api.post("/fields", { key: "owner", name: "Owner", kind: "text", unit: "", description: "", targets: ["device"], choices: [] });
    const d = await api.post("/devices", device("cf-1", { fields: { owner: "Kim" } }));
    const { page } = await t.open("admin", `/devices/${d.id}`);
    await page.getByRole("button", { name: "Edit" }).first().click();
    await sheet(page).getByLabel("Asset tag").fill("A-77");
    await api.put(`/devices/${d.id}`, device("cf-1", { fields: { owner: null } }), d.version);
    await save(page);
    await waitFor(async () => (await api.get(`/devices/${d.id}`)).asset_tag === "A-77", 4000);
    const now = await api.get(`/devices/${d.id}`);
    await t.check("both: what one emptied stays empty as the other saves something else", now.asset_tag === "A-77" && !now.fields?.owner, JSON.stringify({ tag: now.asset_tag, fields: now.fields }));
    await page.context().close();
  });

  await t.step("credentials of many", async () => {
    for (let i = 0; i < 3; i++) await api.post("/devices", device(`gpu-${i}`, { host_ip: `192.0.2.${20 + i}` }));
    const { page } = await t.open("admin", "/devices?q=gpu-");
    await page.locator("tbody tr").nth(2).waitFor();
    await page.locator("thead input[type=checkbox]").check();
    await page.getByRole("button", { name: "Change", exact: false }).last().click();
    await box(page).getByLabel(/SSH.*credential/i).click();
    await page.getByRole("option", { name: /root-pw/ }).click();
    await box(page).getByRole("button", { name: "Apply" }).click();
    await t.check("both: it is said that the credential was changed, and nothing stays picked", (await waitFor(async () => (await toasts(page)).some((x) => /3 devices/.test(x)), 4000)) && (await page.getByText("3 selected").count()) === 0, JSON.stringify(await toasts(page)));
    await page.context().close();
  });

  await t.step("back to the rules", async () => {
    const c = (await api.get("/credentials")).items[0];
    await api.post("/credential-rules", { credential_id: c.id, purpose: "ssh", match: "name_glob", value: "gpu-*", priority: 5 });
    const own = async () => (await Promise.all((await api.get("/devices?q=gpu-")).items.map(async (d) => (await api.get(`/devices/${d.id}/credentials`)).items.find((x) => x.purpose === "ssh")?.via))).join();
    const { page } = await t.open("admin", "/access/rules");
    await page.getByText("gpu-*").first().click();
    const follow = sheet(page).getByRole("button", { name: "Have them follow the rules" });
    await follow.waitFor();
    await sheet(page).locator("input.mono").first().fill("*");
    await t.check("both: a rule that is only typed takes no credential from anybody", await waitFor(async () => (await follow.count()) === 0));
    await sheet(page).locator("input.mono").first().fill("gpu-*");
    await follow.click();
    await t.check("both: it is asked first", (await waitFor(() => box(page).getByRole("button", { name: "Follow the rules" }).isVisible())) && (await own()) === "device,device,device", await own());
    await box(page).getByRole("button", { name: "Follow the rules" }).click();
    await t.check("both: and then they follow", (await waitFor(async () => (await own()) === "rule,rule,rule", 5000)) && (await waitFor(async () => (await toasts(page)).some((x) => /3 devices follow/.test(x)))), `${await own()} ${JSON.stringify(await toasts(page))}`);
    await page.context().close();
  });

  await t.step("rows of a day as another entry comes", async () => {
    const { page } = await t.open("admin", "/audit");
    const rows = page.locator("tbody tr[tabindex]");
    await rows.nth(3).waitFor();
    await sleep(1000);
    const n = await rows.count();
    await rows.nth(2).focus();
    await page.evaluate(() => (window.rows = [...document.querySelectorAll("tbody tr[tabindex]")]));
    await api.post("/devices", device("new-one"));
    await waitFor(async () => (await rows.count()) > n, 8000);
    await sleep(300);
    const now = await page.evaluate(() => ({ kept: window.rows.filter((r) => r.isConnected).length, of: window.rows.length, focus: document.activeElement.tagName }));
    await t.check("both: the rows stay, and the keyboard on its own", now.kept === now.of && now.focus === "TR", JSON.stringify(now));
    await page.context().close();
  });

  await t.step("signing in again", async () => {
    await user(api, "olga", "operator");
    const d = (await api.get("/devices?q=cf-1")).items[0];
    const { page, ctx } = await t.open("admin", `/devices/${d.id}`);
    await page.getByRole("button", { name: "Edit" }).first().click();
    await sheet(page).getByLabel("Asset tag").fill("A-301");
    await ctx.clearCookies();
    await save(page);
    await page.getByRole("button", { name: "Sign in", exact: true }).click();
    const again = page.getByRole("alertdialog", { name: "Sign in again" });
    await again.waitFor();
    // Longer than the notice of an ended session holds its tongue.
    await sleep(8500);
    await again.getByLabel("Password", { exact: true }).fill("not this one");
    await page.keyboard.press("Enter");
    await again.getByText("wrong", { exact: false }).first().waitFor({ timeout: 4000 }).catch(() => {});
    await t.check("both: a wrong password says one thing", (await toasts(page)).length === 0, JSON.stringify(await toasts(page)));
    await again.getByLabel("Password", { exact: true }).fill(t.password);
    await page.keyboard.press("Enter");
    await again.waitFor({ state: "detached" });
    await save(page);
    await t.check("both: and after the right one it is saved", await waitFor(async () => (await api.get(`/devices/${d.id}`)).asset_tag === "A-301", 5000));
    await page.context().close();
  });
}
