// How tickets stand on the pages of the example, whose channels have opened some: what is wrong stays readable beside
// them, on small windows too, and the fields of a channel's form are of one height under a finger.
import { Api, password, sleep } from "./lib.mjs";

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

  await t.step("the list of devices", async () => {
    for (const width of [1280, 1440, 1920, 2560, 360]) {
      const { page } = await t.open("admin", "/devices?sort=-health", { ctx: { viewport: { width, height: 900 } } });
      await page.getByRole("link", { name: /^Open (OPS|INC)/ }).first().waitFor();
      await sleep(400);
      // The words of an issue that has a ticket: how much of them is seen, and how long they are.
      const seen = await page.evaluate(() =>
        [...document.querySelectorAll("main tbody a[aria-label^='Open ']")]
          .filter((a) => a.offsetParent)
          .map((a) => a.parentElement.querySelector(".truncate"))
          .map((e) => [e.clientWidth, e.scrollWidth, e.textContent]),
      );
      const short = seen.filter(([has, wants]) => has < wants && has < 90);
      await t.check(`${width}: an issue with a ticket can still be read`, seen.length > 3 && short.length === 0, `${seen.length} rows, the narrowest ${Math.min(...seen.map(([has, wants]) => (has < wants ? has : 999)))} px, too narrow: ${JSON.stringify(short.slice(0, 3))}`);
      if (width === 360) {
        const [wide, without] = await page.evaluate(() => {
          const table = document.querySelector("main table");
          const all = document.querySelectorAll("main tbody a[aria-label^='Open ']");
          const was = table.offsetWidth;
          for (const a of all) a.style.display = "none";
          const now = table.offsetWidth;
          for (const a of all) a.style.display = "";
          return [was, now];
        });
        await t.check("360: the list is no wider for its tickets", wide === without, `${wide} px, ${without} px without them`);
      }
      const key = page.getByRole("link", { name: /^Open OPS/ }).first();
      await t.check(`${width}: the key is in the hint of the mark`, /^OPS-\d+ /.test(await key.getAttribute("title")), await key.getAttribute("title"));
      if (width === 1280) {
        const [popup] = await Promise.all([page.waitForEvent("popup"), key.click()]);
        // There is no such service here: Firefox gives no address for a page that does not come.
        await t.check("the mark leads to the ticket", popup.url() === "" || /^https:\/\/jira\.example\.com\/browse\/OPS-/.test(popup.url()) || popup.url() === "about:blank" || popup.url().startsWith("chrome-error"), popup.url());
        await popup.close();
      }
    }
  });

  await t.step("the list of issues", async () => {
    const { page } = await t.open("admin", "/issues", { ctx: { viewport: { width: 1280, height: 900 } } });
    await page.getByRole("link", { name: /^Open OPS/ }).first().waitFor();
    await sleep(400);
    const tall = await page.evaluate(() => Math.max(...[...document.querySelectorAll("main tbody tr")].map((r) => r.offsetHeight)));
    await t.check("1280: an issue takes three lines at most", tall <= 78, `the tallest row is ${tall} px`);
  });

  await t.step("a device with several", async () => {
    const devices = (await api.get("/devices?limit=500")).items;
    for (const name of ["gpu03", "cn027"]) {
      const { page } = await t.open("admin", `/devices/${devices.find((d) => d.name === name).id}`, { ctx: { viewport: { width: 1440, height: 900 } } });
      const links = page.getByRole("list", { name: /issue/i }).getByRole("link", { name: /^Open OPS/ });
      await links.first().waitFor();
      await sleep(400);
      const at = await links.evaluateAll((all) => all.map((a) => Math.round(a.getBoundingClientRect().left)));
      await t.check(`${name}: the keys of its tickets begin under each other`, at.length > 1 && new Set(at).size === 1, at.join(", "));
    }
  });

  await t.step("under a finger", async () => {
    const { page } = await t.open("admin", "/alerts", { ctx: { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true } });
    const row = page.locator("main tbody tr", { hasText: "Hardware tickets" });
    await row.waitFor();
    await t.check("390: the list says of what kind a channel is", (await row.innerText()).includes("Jira"), await row.innerText());
    await row.click();
    const sheet = page.locator("aside[role=dialog]");
    await sheet.getByText("Signed in as dcimsum").waitFor();
    const heights = await sheet.evaluate((s) => [...s.querySelectorAll(".field")].filter((e) => e.offsetParent && e.tagName !== "TEXTAREA").map((e) => [e.offsetHeight, e.getAttribute("aria-label") ?? e.id]));
    await t.check("390: no field is lower than the others", heights.length > 10 && heights.every(([h]) => h >= 40), JSON.stringify(heights.filter(([h]) => h < 40)));
  });

  await t.step("a chat and a region", async () => {
    const { page } = await t.open("admin", "/alerts");
    const sheet = page.locator("aside[role=dialog]");
    await page.locator("main tbody tr", { hasText: "Night watch" }).click();
    await sheet.getByText("Signed in as @dcimsum_bot").waitFor();
    await sheet.getByLabel("Chat", { exact: true }).click();
    const chats = await page.getByRole("option").allInnerTexts();
    await t.check("telegram: the chats there are to pick have names, and nothing stands in for one", chats.length === 1 && chats[0].trim() === "Ops night watch", JSON.stringify(chats));
    await page.keyboard.press("Escape");
    await page.keyboard.press("Escape");
    await page.locator("main tbody tr", { hasText: "On call" }).first().click();
    await sheet.getByText(/^It would have sent/).waitFor();
    const cards = await sheet.locator("ul li", { hasText: "Critical, " }).count();
    const total = Number(/(\d+) alerts?/.exec(await sheet.getByText(/^It would have sent/).innerText())?.[1]);
    await t.check("pagerduty: the preview is an alert for each issue", cards === Math.min(total, 3), `${cards} of ${total}`);
  });
}
