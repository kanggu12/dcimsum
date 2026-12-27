// The audit log is searched by a word and narrowed to what was done, both kept in the address bar.
import { device, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  for (const name of ["cn01", "cn02", "st01"]) await api.post("/devices", device(name));
  const gone = await api.post("/devices", device("cn99"));
  await api.del(`/devices/${gone.id}`, gone.version);

  await t.step("audit: a word and an action", async () => {
    const { page } = await t.open("admin", "/audit");
    const rows = page.locator("main table tbody tr:not(.row-group)");
    const names = async () => (await rows.allInnerTexts()).map((x) => x.match(/cn\d+|st\d+/)?.[0] ?? "?").join(" ");
    await page.getByLabel("Search by name, user or address").fill("cn");
    await waitFor(async () => (await names()) === "cn99 cn99 cn02 cn01");
    await t.check("audit: a word finds the entries about it, newest first", (await names()) === "cn99 cn99 cn02 cn01", await names());
    await page.getByRole("button", { name: "Any action" }).click();
    await page.getByRole("option", { name: "Deleted" }).click();
    await waitFor(async () => (await names()) === "cn99");
    await t.check("audit: and what was done narrows it", (await names()) === "cn99" && /q=cn/.test(page.url()) && /action=delete/.test(page.url()), `${await names()} at ${page.url()}`);
    await page.getByRole("button", { name: "Clear filters" }).click();
    // The field follows the address a moment after the list does.
    await waitFor(async () => (await rows.count()) > 4 && (await page.getByLabel("Search by name, user or address").inputValue()) === "");
    const empty = await page.getByLabel("Search by name, user or address").inputValue();
    await t.check("audit: clearing the filters empties the search too", empty === "" && !page.url().includes("?"), `${JSON.stringify(empty)} at ${page.url()}`);
  });
}
