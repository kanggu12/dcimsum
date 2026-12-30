// The file of what a device answered, for a report to others: what was replaced is counted and marked, one more word is
// taken out, and what is downloaded is what was looked at.
import { readFileSync } from "node:fs";
import { Api, password, waitFor } from "./lib.mjs";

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
  const named = async (name) => (await api.get(`/devices?q=${name}&limit=10`)).items.find((d) => d.name === name);
  const sheet = (page) => page.locator("aside[role=dialog]");
  const text = (page) => sheet(page).getByRole("region", { name: "Preview" });

  const gpu = await named("gpu01");

  await t.step("answer: the file of a server", async () => {
    const { page } = await t.open("admin", `/devices/${gpu.id}/raw`);
    await page.getByRole("button", { name: "Masked file" }).click();
    await text(page).getByText("What a device answered to dcimsum").waitFor();
    const count = (kind) => sheet(page).locator(`[data-replaced] [data-kind=${kind}] dd`).innerText().then((x) => Number(x.replace(/,/g, "")), () => 0);
    const counts = [await count("name"), await count("address"), await count("serial")];
    await t.check("answer: says how many names, addresses and serials were replaced", counts.every((n) => n > 0), counts.join());

    // The lines that are drawn are few, and the scroll bar is that of all of them.
    const size = await text(page).evaluate((el) => ({ drawn: el.querySelectorAll("mark").length && el.innerText.split("\n").length, all: el.scrollHeight / 18 }));
    await t.check("answer: a long file is drawn where it is in sight alone", size.all > 400 && size.drawn < 400, JSON.stringify(size));

    await sheet(page).getByRole("radio", { name: "Changed lines" }).click();
    const marked = await text(page).evaluate((el) => [...el.querySelectorAll("div.flex")].every((l) => l.querySelector("mark")));
    await t.check("answer: the lines that were changed alone, each with its mark", marked);

    // A word that dcimsum does not know, which is looked for and then taken out.
    await sheet(page).getByRole("radio", { name: "Whole file" }).click();
    await sheet(page).getByLabel("Find in the file").fill("example data");
    await text(page).getByText("Example data").first().waitFor();
    const before = (await text(page).innerText()).toLowerCase().includes("example data");
    await sheet(page).getByLabel("More words to mask").fill("Example data");
    await page.keyboard.press("Enter");
    await text(page).getByText("No lines match.").waitFor();
    await t.check("answer: a word that is added is gone from the text", before && (await count("word")) === 1);
    await sheet(page).getByLabel("Find in the file").fill("");
    await text(page).getByText("What a device answered to dcimsum").waitFor();
    // At the first line again, not where the list of what was found was.
    await t.check("answer: the text begins at its top again", (await text(page).evaluate((el) => el.scrollTop)) === 0);

    const [got] = await Promise.all([page.waitForEvent("download"), sheet(page).getByRole("button", { name: "Download" }).click()]);
    const file = readFileSync(await got.path(), "utf8");
    await t.check("answer: the file is named after the maker and the model", /^dcimsum-answer-[a-z0-9-]+\.txt$/.test(got.suggestedFilename()) && !got.suggestedFilename().includes("gpu01"), got.suggestedFilename());
    const left = [gpu.name, gpu.host_ip, gpu.bmc_address, gpu.recorded_serial, "Example data"].filter((w) => w && file.toLowerCase().includes(w.toLowerCase()));
    await t.check("answer: nothing of the device's own is in the file", file.length > 10_000 && left.length === 0, `${file.length} characters, left: ${left.join()}`);
    const seen = (await text(page).innerText()).split("\n").filter((l) => l.startsWith("maker") || l.startsWith("model"));
    await t.check("answer: what was looked at is what was downloaded", seen.every((l) => file.includes(l)), seen.join(" | "));

    // The words stay for the next look, as long as the page is open.
    await sheet(page).getByRole("button", { name: "Close" }).click();
    await sheet(page).waitFor({ state: "detached" });
    await page.getByRole("button", { name: "Masked file" }).click();
    await sheet(page).getByText("Example data").waitFor();
    await t.check("answer: no errors on the page", page.errors.length === 0, page.errors.join(" | "));
  });

  await t.step("answer: a device that was never read", async () => {
    const id = (await api.post("/devices", { name: "quiet-1", kind: "server", host_ip: "192.0.2.77" })).id;
    const { page } = await t.open("admin", `/devices/${id}/raw`);
    await page.getByText("Not collected yet").first().waitFor();
    await t.check("answer: there is no file of one that never answered", (await page.getByRole("button", { name: "Masked file" }).count()) === 0);
  });

  await t.step("answer: on a phone", async () => {
    const { page } = await t.open("admin", `/devices/${gpu.id}/raw`, { ctx: { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true } });
    await page.getByRole("button", { name: "Masked file" }).click();
    await text(page).getByText("What a device answered to dcimsum").waitFor();
    const fits = await waitFor(() => page.evaluate(() => {
      const s = document.querySelector("aside[role=dialog]").getBoundingClientRect();
      const p = document.querySelector("aside[role=dialog] [role=region]").getBoundingClientRect();
      return document.documentElement.scrollWidth <= innerWidth && s.width <= innerWidth && p.height > 150;
    }));
    await t.check("answer: the sheet fits a phone, with room for the text", fits);
  });
}
