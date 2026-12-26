// Backups from the settings page: one made now, saved to this computer, deleted; and the daily
// one set and refused a time that is none.
import { readFileSync } from "node:fs";
import { user } from "./lib.mjs";

export default async function (t) {
  const { api } = t;

  await t.step("settings: back up now, download, delete", async () => {
    const { page } = await t.open("admin", "/settings");
    await page.getByText("No backups").waitFor();
    await page.locator('a[href="/settings/backup"]').click();
    const sheet = page.getByRole("dialog");
    await sheet.getByText("No backups yet.").waitFor();
    await sheet.getByText("The next daily backup is at").waitFor();
    await sheet.getByRole("button", { name: "Back up now" }).click();
    const row = sheet.getByRole("listitem");
    await row.waitFor();
    const { items } = await api.get("/backups");
    await t.check("backup: one made by hand is listed", items.length === 1 && !items[0].automatic && (await row.innerText()).includes("Manual") && (await row.innerText()).includes(items[0].name), await row.innerText());
    await t.check("backup: the way back names the file", (await sheet.innerText()).includes(`dcimsum restore ${items[0].name} --data ${t.server?.data ?? "/w/data"}`));

    const [d] = await Promise.all([page.waitForEvent("download"), row.getByRole("link", { name: `Download ${items[0].name}` }).click()]);
    const file = readFileSync(await d.path());
    await t.check("backup: the saved file is the whole database", d.suggestedFilename() === items[0].name && file.length === items[0].bytes && file.subarray(0, 15).toString() === "SQLite format 3", `${d.suggestedFilename()} ${file.length}`);

    await row.getByRole("button", { name: `Delete ${items[0].name}` }).click();
    await page.getByRole("button", { name: "Delete", exact: true }).click();
    await sheet.getByText("No backups yet.").waitFor();
    await t.check("backup: the deleted one is gone", (await api.get("/backups")).items.length === 0);
  });

  await t.step("settings: the time of the daily one", async () => {
    const { page } = await t.open("admin", "/settings/backup");
    const sheet = page.getByRole("dialog");
    await sheet.getByLabel("Backup time", { exact: true }).fill("25:00");
    await sheet.getByRole("button", { name: "Save" }).click();
    await sheet.getByText("Enter a time such as 03:00.").waitFor();
    await sheet.getByLabel("Backup time", { exact: true }).fill("04:30");
    await sheet.getByLabel("Backups to keep").fill("14");
    await sheet.getByRole("button", { name: "Save" }).click();
    await sheet.waitFor({ state: "detached" });
    const { items } = await api.get("/settings");
    const value = (k) => items.find((s) => s.key === k).value;
    await t.check("backup: the time and the number are saved", value("backup.time") === "04:30" && value("backup.keep") === 14);
    const next = new Date((await api.get("/backups")).next_at);
    await t.check("backup: the next one is at that time", next.getUTCHours() === 4 && next.getUTCMinutes() === 30, next.toISOString());
  });

  await t.step("an operator has no backups", async () => {
    await user(api, "olga", "operator");
    const { page } = await t.open("olga", "/");
    const status = await page.evaluate(async () => (await fetch("/api/v1/backups")).status);
    await t.check("backup: closed to an operator", status === 403, String(status));
  });
}
