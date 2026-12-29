// Edges of the pages that reading the code raised: a plan move that clashes, a rack deleted
// under its form, a device in the way, a selection of a deleted device, a list that fetches
// again while it is open, a session that ended elsewhere and an admin's own password.
import { device, place, sleep, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { room, rack } = await place(api);
  const sheetOf = (page) => page.locator("aside[role=dialog]");
  const question = (page) => page.getByRole("alertdialog");
  // moved makes the rack's stored version newer than the plan's, so its move clashes.
  const bump = async (r, row) => {
    const cur = await api.get(`/racks/${r.id}`);
    const input = { room_id: cur.room_id, name: cur.name, row_label: row, x_mm: cur.x_mm, y_mm: cur.y_mm, rotation: cur.rotation, width_mm: cur.width_mm, depth_mm: cur.depth_mm, height_u: cur.height_u, status: cur.status, power_budget_w: cur.power_budget_w ?? null, description: cur.description ?? "", tags: cur.tags ?? [] };
    await api.put(`/racks/${r.id}`, input, cur.version);
  };
  // A plan opened with the rack picked and editing on, as its address keeps them.
  const plan = async () => {
    const { page } = await t.open("admin", `/plan/${room.id}?rack=${rack.id}&edit=1`);
    await page.locator("svg").first().waitFor();
    await sleep(1000);
    return page;
  };

  await t.step("plan: Escape at the conflict question", async () => {
    const page = await plan();
    await page.keyboard.press("ArrowRight");
    await sleep(200);
    await bump(rack, "B1");
    await sleep(800);
    await page.keyboard.press("Control+s");
    await question(page).getByText(/Someone else changed/).waitFor();
    await page.keyboard.press("Escape");
    await question(page).waitFor({ state: "detached" });
    // The move is still there to be saved: leaving editing asks about it.
    await page.keyboard.press("e");
    const kept = await waitFor(() => question(page).getByText(/Save 1 change/).isVisible(), 4000);
    await t.check("plan: Escape at the conflict question keeps the move", kept);
  });

  await t.step("plan: save when leaving editing fails", async () => {
    const page = await plan();
    await page.keyboard.press("ArrowRight");
    await sleep(200);
    await bump(rack, "B2");
    await sleep(800);
    await page.keyboard.press("e");
    await question(page).getByRole("button", { name: "Save" }).click();
    await question(page).getByText(/Someone else changed/).waitFor();
    await sleep(300);
    await t.check("plan: a refused save when leaving editing stays in editing", page.url().includes("edit=1"), page.url());
  });

  await t.step("plan: Delete with a menu open", async () => {
    const page = await plan();
    await page.getByRole("button", { name: "Your account" }).click();
    await sleep(300);
    await page.keyboard.press("Delete");
    await sleep(400);
    const asked = await question(page).isVisible().catch(() => false);
    await t.check("plan: Delete with a menu open does nothing to the plan", !asked);
  });

  // A rack that goes away while a device form is open on its page keeps the form and its text.
  await t.step("rack: deleted under its form", async () => {
    const r = await api.post("/racks", { room_id: room.id, name: "GOING", x_mm: 3000, y_mm: 600, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" });
    const { page } = await t.open("admin", `/racks/${r.id}`);
    await page.getByRole("button", { name: "Add device" }).click();
    await sheetOf(page).getByLabel("Name", { exact: true }).fill("typed-here");
    await api.del(`/racks/${r.id}`, r.version);
    await sleep(1500);
    const kept = (await sheetOf(page).isVisible()) && (await sheetOf(page).getByLabel("Name", { exact: true }).inputValue()) === "typed-here";
    await t.check("rack: a device form stays with its text when the rack is deleted", kept);
  });

  // A save refused for units taken names the device in the way.
  await t.step("device form: what is in the way", async () => {
    await api.post("/devices", device("in-the-way", { rack_id: rack.id, position_u: 20 }));
    const { page } = await t.open("admin", `/racks/${rack.id}`);
    await page.getByRole("button", { name: "Add device" }).click();
    const sheet = sheetOf(page);
    await sheet.getByLabel("Name", { exact: true }).fill("wants-20");
    await sheet.getByLabel("Position (lowest unit)", { exact: true }).fill("20");
    await sheet.getByRole("button", { name: "Create" }).click();
    const named = await waitFor(() => sheet.getByRole("link", { name: /in-the-way/ }).isVisible().catch(() => false), 6000);
    await t.check("device form: a refusal for taken units names the device in the way", named);
  });

  // The first free place is filled in once the racks were read. On a busy computer React leaves off after a drawing, here
  // always, as its clock runs ahead: a place typed right then was put back to the one found, and saved so.
  await t.step("device form: a place typed as one is found", async () => {
    const { page } = await t.open("admin", "/account");
    await page.addInitScript(() => {
      const now = performance.now.bind(performance);
      let ahead = 0;
      performance.now = () => now() + (window.busy ? (ahead += 10) : ahead);
      // 30 is typed in the moment after 1 was filled in.
      const own = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value");
      Object.defineProperty(HTMLInputElement.prototype, "value", {
        ...own,
        set(v) {
          own.set.call(this, v);
          if (!window.busy || window.typed || String(v) !== "1" || !this.labels?.[0]?.textContent.startsWith("Position")) return;
          window.typed = true;
          setTimeout(() => {
            own.set.call(this, "30");
            this.dispatchEvent(new Event("input", { bubbles: true }));
          });
        },
      });
    });
    let go;
    const asked = new Promise((r) => (go = r));
    await page.route((u) => u.pathname === "/api/v1/racks", async (r) => (await asked, r.fallback()));
    await page.goto(`${t.base}/racks/${rack.id}`);
    await page.getByRole("button", { name: "Add device" }).click();
    const unit = sheetOf(page).getByLabel("Position (lowest unit)", { exact: true });
    await sheetOf(page).getByLabel("Name", { exact: true }).fill("wants-30");
    await sleep(500);
    await page.evaluate(() => (window.busy = true));
    go();
    const typed = await waitFor(() => page.evaluate(() => window.typed));
    await sleep(800);
    const is = await unit.inputValue();
    await t.check("device form: a place that was typed stays, when it was typed as one was found", typed && is === "30", `typed ${typed ? 30 : "nothing"}, "${is}"`);
  });

  // With the keyboard in the field already, what is typed takes the place of what was filled in there.
  await t.step("device form: a place found in the field that has the keyboard", async () => {
    const { page } = await t.open("admin", "/account");
    let go;
    const asked = new Promise((r) => (go = r));
    await page.route((u) => u.pathname === "/api/v1/racks", async (r) => (await asked, r.fallback()));
    await page.goto(`${t.base}/racks/${rack.id}`);
    await page.getByRole("button", { name: "Add device" }).click();
    const unit = sheetOf(page).getByLabel("Position (lowest unit)", { exact: true });
    await unit.focus();
    go();
    const found = await waitFor(() => unit.inputValue());
    await page.keyboard.type("30");
    const is = await unit.inputValue();
    await t.check("device form: a place typed over the one found is that alone", found === "1" && is === "30", `found "${found}", "${is}"`);
  });

  // A device deleted elsewhere leaves the selection.
  await t.step("devices: selection of a deleted device", async () => {
    const a = await api.post("/devices", device("sel-a"));
    await api.post("/devices", device("sel-b"));
    const { page } = await t.open("admin", "/devices?q=sel-");
    await page.getByLabel("Select sel-a").check();
    await page.getByText("1 selected").waitFor();
    await api.del(`/devices/${a.id}`, a.version);
    await sleep(1500);
    const still = await page.getByText("1 selected").isVisible().catch(() => false);
    await t.check("devices: a device deleted elsewhere leaves the selection", !still);
  });

  // A long list keeps what was typed in its filter while the page fetches it again.
  await t.step("combo: filter over a refetch", async () => {
    for (let i = 0; i < 12; i++) await api.post("/racks", { room_id: room.id, name: `F${String(i).padStart(2, "0")}`, x_mm: 600 + (i % 6) * 700, y_mm: 2400 + Math.floor(i / 6) * 1500, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" });
    const { page } = await t.open("admin", "/devices");
    await page.getByRole("button", { name: "Add device" }).first().click();
    await sheetOf(page).getByLabel("Rack", { exact: true }).click();
    const filter = page.getByLabel("Type to filter");
    await filter.fill("F0");
    await api.post("/racks", { room_id: room.id, name: "NEW-ONE", x_mm: 5000, y_mm: 5000, width_mm: 600, depth_mm: 600, height_u: 42, status: "active" });
    await sleep(1500);
    const v = await filter.inputValue().catch(() => "(gone)");
    await t.check("combo: what was typed in a list's filter stays when the page fetches again", v === "F0", `filter "${v}"`);
  });

  // A reserve form opened on a suggested address is not changed when another suggestion comes.
  await t.step("addresses: reserve form after a refetch", async () => {
    const p = await api.post("/prefixes", { cidr: "10.9.0.0/29", name: "", vlan: null, site_id: null, description: "" });
    const { page } = await t.open("admin", `/ip/${p.id}`);
    await page.getByRole("button", { name: "Reserve address" }).first().click();
    const addr = await sheetOf(page).getByLabel("Address", { exact: true }).inputValue();
    await api.post("/reservations", { address: addr, name: "taken", description: "", device_id: null });
    await sleep(1500);
    await page.keyboard.press("Escape");
    await sleep(300);
    const asked = await question(page).isVisible().catch(() => false);
    await t.check("addresses: a reserve form left alone closes without asking after a refetch", !asked && !(await sheetOf(page).isVisible()));
  });

  // A session ended elsewhere shows the sign-in page, not "is not responding".
  await t.step("session: ended elsewhere", async () => {
    await user(api, "vic", "viewer");
    const vic = (await api.get("/users")).items.find((u) => u.username === "vic");
    const { page } = await t.open("vic", "/devices");
    await page.getByRole("heading", { name: "Devices" }).waitFor();
    await sleep(500);
    const r = await api.req("PUT", `/users/${vic.id}/password`, { password: "another long password" });
    if (r.status !== 204) throw new Error(`set password: ${r.status}`);
    const signIn = !!(await waitFor(() => page.getByRole("heading", { name: "Sign in" }).isVisible(), 8000));
    const offline = await page.getByText(/is not responding/).isVisible().catch(() => false);
    await t.check("session: a session ended elsewhere shows the sign-in page", signIn && !offline, `sign-in ${signIn}, offline shown ${offline}`);
  });

  // An admin's own password is changed on their account page, and they stay signed in.
  await t.step("users: own password", async () => {
    const { page } = await t.open("admin", "/users");
    await page.locator("tbody tr").filter({ hasText: "Avery Admin" }).click();
    await sheetOf(page).getByRole("link", { name: "Reset password" }).or(sheetOf(page).getByRole("button", { name: "Reset password" })).click();
    await sleep(500);
    await t.check("users: an admin's own password goes to their account page", page.url().endsWith("/account") && !(await question(page).isVisible().catch(() => false)), page.url());
  });
}
