// Saved views on the example data: the filters of the device list are saved under a name, shared,
// opened by somebody else from the row and from the search, changed and put back, and a view whose
// room was deleted opens as an empty list.
import { Api, password, sleep, user, waitFor } from "./lib.mjs";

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
  await user(api, "olive", "operator");
  await user(api, "vera", "viewer");
  const row = (page) => page.getByRole("navigation", { name: "Saved views" });
  const current = async (page) => (await row(page).locator('[aria-current="true"]').innerText()).trim();
  const search = (page) => page.getByRole("textbox", { name: "Filter by name, address, serial, MAC, tag" });
  const count = (page) => page.locator("main tbody tr").count();

  await t.step("save", async () => {
    const { page } = await t.open("olive", "/devices");
    await page.locator("main tbody tr").nth(5).waitFor();
    await t.check("views: no row and nothing to save with no filter", (await row(page).count()) === 0 && (await page.getByRole("button", { name: "Save as view" }).count()) === 0);
    await search(page).fill("gpu");
    await page.getByRole("button", { name: "Save as view" }).click();
    const dialog = page.getByRole("alertdialog");
    await dialog.getByLabel("Name").fill("GPU servers");
    await page.keyboard.press("Enter");
    await row(page).waitFor();
    await t.check("views: the filters have a name, and it is marked", (await current(page)).startsWith("GPU servers") && page.url().includes("q=gpu") && (await page.getByRole("button", { name: "Save as view" }).count()) === 0, page.url());
    // The same name once more says so beside the field.
    await page.goto(t.base + "/devices?kind=switch");
    await page.getByRole("button", { name: "Save as view" }).click();
    await dialog.getByLabel("Name").fill("gpu servers");
    await dialog.getByRole("button", { name: "Save", exact: true }).click();
    await dialog.getByText("Already in use.").waitFor();
    await t.check("views: a name that is taken is refused in the dialog", true);
    await dialog.getByLabel("Name").fill("Switches");
    await dialog.getByRole("button", { name: "Save", exact: true }).click();
    await row(page).getByRole("link", { name: "Switches" }).waitFor();
    // One press opens the other.
    await row(page).getByRole("link", { name: "GPU servers" }).click();
    await waitFor(async () => (await count(page)) === 8);
    await t.check("views: one press opens another view", (await current(page)).startsWith("GPU servers") && (await count(page)) === 8, `${await count(page)} rows`);
  });

  await t.step("share", async () => {
    const { page } = await t.open("olive", "/devices");
    await row(page).getByRole("link", { name: "GPU servers" }).click();
    await page.getByRole("button", { name: "Options for GPU servers" }).click();
    await page.getByRole("menuitem", { name: "Rename or share" }).click();
    const dialog = page.getByRole("alertdialog");
    await dialog.getByRole("switch").click();
    await dialog.getByRole("button", { name: "Save", exact: true }).click();
    await dialog.waitFor({ state: "detached" });
    const kept = (await api.get("/views?page=devices")).items;
    await t.check("views: shared, it is in the list of others, and the other one is not", kept.length === 1 && kept[0].name === "GPU servers" && kept[0].shared, JSON.stringify(kept.map((v) => v.name)));
  });

  await t.step("another user", async () => {
    const { page } = await t.open("vera", "/devices");
    await row(page).getByRole("link", { name: /GPU servers/ }).click();
    await waitFor(async () => (await count(page)) === 8);
    await t.check("views: a viewer opens the shared view and is offered no change of it", (await count(page)) === 8 && (await page.getByRole("button", { name: /^Options for/ }).count()) === 0);
    // Changed since: marked, with the way back, and only a new one to save.
    await search(page).fill("gpu0 ");
    await search(page).fill("gpu01");
    await page.getByText("GPU servers changed").waitFor();
    await waitFor(async () => (await count(page)) === 1);
    await t.check("views: changed filters say so, and cannot be put in the place of somebody else's", (await page.getByRole("button", { name: "Save changes" }).count()) === 0 && (await page.getByRole("button", { name: "Save as new view" }).count()) === 1 && (await count(page)) === 1);
    await page.getByRole("link", { name: "Undo" }).click();
    await waitFor(async () => (await count(page)) === 8 && (await search(page).inputValue()) === "gpu");
    await t.check("views: and go back with one press", (await search(page).inputValue()) === "gpu" && (await page.getByText("GPU servers changed").count()) === 0);
    // A viewer saves their own, without the switch that shares it.
    await search(page).fill("cn01");
    await page.getByRole("button", { name: "Save as new view" }).click();
    const dialog = page.getByRole("alertdialog");
    await t.check("views: a viewer is not offered to share", (await dialog.getByRole("switch").count()) === 0);
    await dialog.getByLabel("Name").fill("Mine");
    await dialog.getByRole("button", { name: "Save", exact: true }).click();
    await row(page).getByRole("link", { name: "Mine" }).waitFor();
    // Found with the search of the header, from another page.
    await page.goto(t.base + "/cables");
    await page.locator("main h1").waitFor();
    await page.keyboard.press("Control+k");
    await page.getByRole("textbox", { name: "Search" }).last().fill("gpu serv");
    // What is offered before anything is typed has the view as well, and gives way to what was found: a
    // reservation of the example, named much the same, is in that alone.
    await page.getByRole("option", { name: /GPU servers for training/ }).waitFor();
    const found = page.getByRole("option", { name: /^GPU servers\s+Devices$/ });
    await found.waitFor();
    await t.check("views: the search of the header finds it and says of which list it is", (await found.innerText()).includes("Devices"), await found.innerText());
    await found.click();
    await page.waitForURL(/\/devices\?q=gpu&view=/);
    await t.check("views: and opens it", (await current(page)).startsWith("GPU servers"));
  });

  await t.step("replace and delete", async () => {
    const { page } = await t.open("olive", "/devices");
    await row(page).getByRole("link", { name: "Switches" }).click();
    await search(page).fill("leaf");
    await page.getByRole("button", { name: "Save changes" }).click();
    await waitFor(async () => (await page.getByText("Switches changed").count()) === 0);
    await page.reload();
    await row(page).getByRole("link", { name: "Switches" }).waitFor();
    await t.check("views: changed filters take the place of the saved ones", (await current(page)).startsWith("Switches") && (await page.getByText("Switches changed").count()) === 0);
    await page.getByRole("button", { name: "Options for Switches" }).click();
    await page.getByRole("menuitem", { name: "Delete" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete" }).click();
    await row(page).getByRole("link", { name: "Switches" }).waitFor({ state: "detached" });
    await t.check("views: a deleted one leaves its list as it is", page.url().includes("kind=switch") && (await page.getByRole("button", { name: "Save as view" }).count()) === 1, page.url());
  });

  await t.step("the other lists", async () => {
    for (const [path, name] of [["/racks?show=free&sort=-units", "Room left"], ["/issues?level=critical", "Critical"], ["/audit?period=7d&entity=view", "Views this week"]]) {
      const { page } = await t.open("admin", path);
      await page.getByRole("button", { name: "Save as view" }).click();
      await page.getByRole("alertdialog").getByLabel("Name").fill(name);
      await page.keyboard.press("Enter");
      await row(page).getByRole("link", { name }).waitFor();
      await row(page).getByRole("link", { name: "All" }).click();
      await page.waitForURL((u) => !u.search);
      await row(page).getByRole("link", { name }).click();
      const open = await waitFor(async () => (await current(page)).startsWith(name));
      await t.check(`views: ${path.split("?")[0]} has them too`, open && page.url().includes(path.split("?")[1].split("&")[0]), `${await current(page)}, ${page.url()}`);
    }
  });

  await t.step("what is gone", async () => {
    // A room that was deleted, and a kind of fault and a status there is no more.
    for (const [q, page_] of [["room=999", "devices"], ["status=lent&issue=ghosts&room=999", "devices"], ["code=ghosts&level=dire&room=999", "issues"], ["room=999&show=none", "racks"], ["user=999&entity=ghost&period=1y", "audit"]])
      await api.post("/views", { page: page_, name: `gone ${q}`.slice(0, 60), query: q });
    const errors = [];
    for (const v of (await api.get("/views")).items.filter((v) => v.name.startsWith("gone"))) {
      const { page } = await t.open("admin", `/${v.page}`);
      await row(page).getByRole("link", { name: v.name }).click();
      await page.waitForURL(/view=/);
      await page.locator("main table tbody .skeleton").waitFor({ state: "detached" }).catch(() => {});
      await sleep(500);
      const main = await page.locator("main").innerText();
      if (/Some values are not valid|internal error|Try again/i.test(main)) errors.push(`${v.page}?${v.query}: ${main.slice(0, 200)}`);
      if (v.query.includes("room=999") && (await page.getByRole("button", { name: /Deleted/ }).count()) === 0) errors.push(`${v.page}?${v.query}: the filter does not say it is gone`);
    }
    await t.check("views: one whose filter names what is gone opens without an error", errors.length === 0, errors.join("\n"));
  });
}
