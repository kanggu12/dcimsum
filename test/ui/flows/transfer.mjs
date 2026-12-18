// Imports: what was checked is what is imported, and a file over the size limit says so.
import { sleep } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { page } = await t.open("admin", "/import");
  const sheet = page.locator("aside[role=dialog]");
  const csv = (name, text) => ({ name, mimeType: "text/csv", buffer: Buffer.from(text) });

  // A check of one file does not let another file in unchecked.
  await t.step("spreadsheet: another file after a check", async () => {
    await page.getByRole("button", { name: "Import a spreadsheet" }).click();
    await sheet.locator("input[type=file]").setInputFiles(csv("a.csv", "name\nalpha-1\n"));
    await sheet.getByRole("button", { name: "Next" }).click();
    await sheet.getByRole("button", { name: "Check", exact: true }).click();
    await sheet.getByText("No problems. Import to store this.").waitFor();
    await sheet.getByRole("button", { name: "Back" }).click();
    await sheet.getByRole("button", { name: "Back" }).click();
    await sheet.locator("input[type=file]").setInputFiles(csv("b.csv", "name\nbeta-1\nbeta-2\n"));
    await sheet.getByRole("button", { name: "Next" }).click();
    await sleep(300);
    const on = await sheet.getByRole("button", { name: "Import", exact: true }).isEnabled();
    await t.check("spreadsheet: Import is off for a file not checked yet", !on);
    if (on) await sheet.getByRole("button", { name: "Import", exact: true }).click();
    await sleep(800);
    const stored = (await api.get("/devices?q=beta")).total;
    await t.check("spreadsheet: nothing of the unchecked file is stored", stored === 0, `${stored} devices stored`);
    await page.keyboard.press("Escape");
    await sheet.waitFor({ state: "hidden" });
  });

  await t.step("dcimsum file: another file after a check", async () => {
    const json = (name, sites) => ({ name, mimeType: "application/json", buffer: Buffer.from(JSON.stringify({ format: "dcimsum", version: 1, sites: sites.map((n) => ({ name: n })) })) });
    await page.getByRole("button", { name: "Import a file" }).click();
    await sheet.locator("input[type=file]").setInputFiles(json("a.json", ["F1"]));
    await sheet.getByRole("button", { name: "Check", exact: true }).click();
    await sheet.getByText("No problems. Import to store this.").waitFor();
    await sheet.getByRole("button", { name: "Back" }).click();
    await sheet.locator("input[type=file]").setInputFiles(json("b.json", ["F2", "F3"]));
    await sleep(300);
    const on = await sheet.getByRole("button", { name: "Import", exact: true }).isEnabled();
    await t.check("dcimsum file: Import is off for a file not checked yet", !on);
    await page.keyboard.press("Escape");
    await sheet.waitFor({ state: "hidden" });
  });

  // A NetBox that cannot be read is said in the page's words first; the server's English, which
  // names what went wrong, follows.
  await t.step("netbox: an address that does not answer", async () => {
    await page.getByRole("button", { name: "Read a NetBox" }).click();
    await sheet.getByLabel("Address", { exact: true }).fill("http://127.0.0.1:9");
    await sheet.getByLabel("API token", { exact: true }).fill("not-a-token");
    await sheet.getByRole("button", { name: "Read", exact: true }).click();
    await sheet.locator(".error-text").first().waitFor({ timeout: 15000 });
    const said = await sheet.locator(".error-text").first().innerText();
    await t.check("netbox: an address that does not answer is said in the page's words", said.startsWith("NetBox could not be read at this address."), `"${said.slice(0, 90)}"`);
    await page.keyboard.press("Escape");
    const leave = page.getByRole("alertdialog").getByRole("button", { name: "Leave" });
    if (await leave.isVisible().catch(() => false)) await leave.click();
    await sheet.waitFor({ state: "hidden" });
  });

  // A file over the limit says it is too large, not that the page is out of date.
  await t.step("spreadsheet: too large", async () => {
    await page.getByRole("button", { name: "Import a spreadsheet" }).click();
    const big = "name\n" + "server-name-0000000000,192.0.2.1,abcdefghijklmnopqrstuvwxyz\n".repeat(420000);
    const answer = page.waitForResponse((r) => r.url().includes("/import/table"), { timeout: 30000 });
    await sheet.locator("input[type=file]").setInputFiles(csv("big.csv", big));
    const r = await answer;
    await sleep(300);
    const said = await sheet.locator("[role=alert]").innerText().catch(() => "");
    await t.check("spreadsheet: a file over the limit is said to be too large", r.status() === 413 && /too large/i.test(said), `HTTP ${r.status()}, "${said}"`);
  });
}
