// More devices than a page of the list has: what is picked stays picked on the next page, all that a filter leaves is picked
// by one press, and one change goes to all of it. A sheet of a thousand servers was tagged fifty at a time, page by page.
import { device, sleep, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  for (let i = 1; i <= 120; i++) await api.post("/devices", device(`${i <= 70 ? "web" : "db"}-${String(i).padStart(3, "0")}`));
  const { page } = await t.open("admin", "/devices");
  const bar = page.getByText(/^\d+ selected$/);
  const said = async () => (await bar.isVisible()) && (await bar.innerText());
  const head = page.getByLabel("Select all on this page");
  const next = async () => {
    await page.getByRole("button", { name: "Next page" }).click();
    await sleep(600);
  };

  await t.step("a selection over two pages", async () => {
    await head.click();
    await waitFor(async () => (await said()) === "50 selected");
    await next();
    await t.check("many: what is picked stays picked on the next page", (await said()) === "50 selected" && !(await head.isChecked()), String(await said()));
    await page.getByLabel(/^Select (web|db)-/).first().click();
    await t.check("many: and one of this page goes with it", (await said()) === "51 selected", String(await said()));
    await page.getByRole("button", { name: "Previous page" }).click();
    await sleep(600);
    await t.check("many: back on the first page all of it is picked still", (await head.isChecked()) && (await said()) === "51 selected", String(await said()));
    await head.click();
    await t.check("many: the box at the head takes out its own page alone", (await said()) === "1 selected", String(await said()));
  });

  await t.step("all that a filter leaves", async () => {
    await page.getByRole("textbox", { name: "Search by name" }).or(page.locator("main input[type=search], main .field.pl-8").first()).first().fill("web-");
    await waitFor(async () => (await page.locator("tr[data-row]").first().innerText()).includes("web-") && page.url().includes("q=web"));
    await t.check("many: another filter starts the selection again", !(await said()), String(await said()));
    await sleep(400);
    await head.click();
    await page.getByRole("button", { name: "Select all 70" }).click();
    await t.check("many: one press picks all that the filter leaves, on every page", await waitFor(async () => (await said()) === "70 selected"), String(await said()));
    // One of them, on a page that is not in sight, is changed by somebody else, and one is deleted.
    const far = (await api.get("/devices?q=web-069")).items[0];
    await api.put(`/devices/${far.id}`, device("web-069", { asset_tag: "THEIRS" }), far.version);
    const gone = (await api.get("/devices?q=web-070")).items[0];
    await api.post("/devices/delete", { items: [{ id: gone.id, version: gone.version }], with_cables: true });
    await t.check("many: one that is deleted meanwhile leaves the selection", await waitFor(async () => (await said()) === "69 selected", 8000), String(await said()));
    await page.getByRole("button", { name: "Change", exact: true }).click();
    const ask = page.getByRole("dialog").or(page.getByRole("alertdialog")).last();
    const tags = ask.getByLabel("Add tags", { exact: true });
    await tags.fill("new");
    await tags.press("Enter");
    await ask.getByRole("button", { name: "Apply", exact: true }).click();
    const tagged = async () => (await api.get("/devices?tag=new&limit=200")).total;
    await t.check("many: the change goes to all of them, with what they are now", await waitFor(async () => (await tagged()) === 69, 8000), String(await tagged()));
    await t.check("many: and leaves what somebody else saved", (await api.get(`/devices/${far.id}`)).asset_tag === "THEIRS");
  });
}
