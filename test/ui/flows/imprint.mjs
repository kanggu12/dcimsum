// What dcimsum says of itself: the line at the foot of the pages, the band at the foot of the account's menu, and the
// language that the pages are in before anybody chose one. And the menus of the bar, which hang in it.
import { sleep, still, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const version = (await (await fetch(t.base + "/api/v1/info")).json()).version;

  await t.step("the foot of the pages", async () => {
    const { page } = await t.open("admin", "/teams");
    const foot = page.getByRole("contentinfo");
    await foot.waitFor();
    const links = await foot.getByRole("link").evaluateAll((all) => all.map((a) => [a.textContent.trim(), a.href, a.target, a.rel]));
    await t.check("foot: the version, the license and the ways to where it is made", (await foot.innerText()).includes(version) && ["/blob/main/LICENSE", "/tree/main/docs", "/issues/new/choose"].every((x) => links.some((l) => l[1].includes(x))) && links.some((l) => l[1] === "https://github.com/kanggu12/dcimsum"), JSON.stringify(links));
    await t.check("foot: each opens beside the app", links.every((l) => l[2] === "_blank" && l[3].includes("noopener")));
    await page.goto(t.base + "/plan");
    await page.locator("main h1").first().waitFor();
    await t.check("foot: a page of the plans has it", await foot.isVisible());
    await page.context().close();
  });

  // Where the page is scrolled to, the menu is under the bar, and what is in it is over everything.
  await t.step("the menus of the bar", async () => {
    const { page } = await t.open("admin", "/account/api", { ctx: { viewport: { width: 1280, height: 600 } } });
    await page.locator("main table tbody tr").nth(20).waitFor();
    const at = () =>
      page.evaluate(() => {
        const [bar, card] = [document.querySelector("header.bar").getBoundingClientRect(), document.querySelector(".drop-card").getBoundingClientRect()];
        const top = document.elementFromPoint(card.left + card.width / 2, card.top + 4);
        return { gap: card.top - bar.bottom, over: !!top?.closest(".drop-card"), left: card.left >= 0 && card.right <= innerWidth, y: scrollY };
      });
    for (const [down, up] of [[0, 0], [900, 0], [900, 900], [900, 600]]) {
      await page.mouse.move(600, 400);
      if (down) await page.mouse.wheel(0, down);
      await sleep(300);
      if (up) await page.mouse.wheel(0, -up);
      for (const name of ["Manage", "Your account"]) {
        await page.getByRole("button", { name, exact: true }).click();
        // It unrolls from the bar, and until it has, what is asked for at its place is the page behind it.
        await page.locator(".drop-card").waitFor();
        await page.locator(".drop-card").evaluate((e) => Promise.all(e.getAnimations({ subtree: true }).map((a) => a.finished.catch(() => {}))));
        await sleep(400);
        const open = await at();
        // The page goes on under it.
        await page.mouse.wheel(0, 200);
        await sleep(250);
        const later = await at();
        await t.check(`menu: ${name} hangs from the bar, ${down} down and ${up} up`, [open, later].every((x) => Math.abs(x.gap - 10) < 0.5 && x.over && x.left), JSON.stringify([open, later]));
        await page.keyboard.press("Escape");
        await sleep(250);
      }
    }
    // One at a time, whatever else of the bar is pressed.
    const cards = () => page.locator(".drop-card").evaluateAll((all) => all.map((c) => c.getAttribute("aria-label")).join(", "));
    await page.getByRole("button", { name: "Manage", exact: true }).click();
    await sleep(300);
    await page.getByRole("button", { name: "Your account", exact: true }).click();
    await sleep(400);
    await t.check("menu: another one takes its place", (await cards()) === "Your account", await cards());
    await page.getByRole("button", { name: "Your account", exact: true }).click();
    await sleep(400);
    await t.check("menu: its own button closes it", (await cards()) === "", await cards());
    await page.getByRole("button", { name: "Manage", exact: true }).click();
    await sleep(300);
    await page.locator("header.bar").click({ position: { x: 1000, y: 4 } });
    await sleep(400);
    await t.check("menu: a press on the bar closes it", (await cards()) === "", await cards());
    await page.getByRole("button", { name: "Your account", exact: true }).click();
    const card = page.getByRole("dialog", { name: "Your account" });
    await t.check("menu: the account's ends in what dcimsum is", (await card.innerText()).includes(version) && (await card.getByRole("link", { name: "dcimsum on GitHub" }).getAttribute("href")) === "https://github.com/kanggu12/dcimsum");
    await page.context().close();
  });

  // Korean to a browser that asks for it, and English to every other one.
  await t.step("the language", async () => {
    await user(api, "nobody", "viewer");
    for (const [locale, word] of [["ko-KR", "로그인"], ["ko", "로그인"], ["en-US", "Sign in"], ["ja-JP", "Sign in"], ["de-DE", "Sign in"], ["zh-CN", "Sign in"]]) {
      const { page } = await t.open(null, "/", { ctx: { locale } });
      const h = page.locator("h1").first();
      await h.waitFor();
      await t.check(`language: ${locale}`, (await h.innerText()) === word && (await page.evaluate(() => document.documentElement.lang)) === (locale.startsWith("ko") ? "ko" : "en"), await h.innerText());
      await page.context().close();
    }
  });

  // Rows of choices are columns too: every one as wide as the ones over and under it.
  await t.step("the choices of the account's menu", async () => {
    await user(api, "chooser", "viewer");
    const prefs = async (page, locale) => {
      const me = await (await page.context().request.get(t.base + "/api/v1/auth/me")).json();
      const r = await page.context().request.put(t.base + "/api/v1/auth/prefs", { data: { display_name: "", theme: "", locale }, headers: { "X-CSRF-Token": me.csrf, "If-Match": `"${me.user.version}"` } });
      if (!r.ok()) throw new Error(`prefs: ${r.status()} ${await r.text()}`);
    };
    for (const [name, ctx] of [["en", { locale: "en-US" }], ["ko", { locale: "ko-KR" }], ["ko on a phone", { locale: "ko-KR", viewport: { width: 360, height: 780 }, hasTouch: true }]]) {
      const { page } = await t.open("chooser", "/", { ctx });
      await prefs(page, name.slice(0, 2));
      await page.reload();
      await page.getByRole("button", { name: /^(Your account|내 계정)$/ }).click();
      const card = page.getByRole("dialog", { name: /^(Your account|내 계정)$/ });
      await still(card);
      const rows = await card.getByRole("radiogroup").evaluateAll((all) => all.map((g) => [...g.querySelectorAll("[role=radio]")].map((e) => [e.getBoundingClientRect().left, e.getBoundingClientRect().width, e.scrollWidth - e.clientWidth].map((v) => Math.round(v * 10) / 10))));
      const same = rows.length === 3 && rows.every((r) => r.length === 3 && r.every(([left, width, over], i) => Math.abs(left - rows[0][i][0]) <= 0.2 && Math.abs(width - rows[0][0][1]) <= 0.2 && over <= 0));
      await t.check(`menu: its choices stand in columns, ${name}`, same, JSON.stringify(rows));
      await page.context().close();
    }
  });

  // Who goes back to the system's language has the one that the browser asks for, and not the one picked before.
  await t.step("the system's language", async () => {
    const { page } = await t.open("chooser", "/", { ctx: { locale: "en-US" } });
    const lang = () => page.evaluate(() => document.documentElement.lang);
    const pick = async (choice) => {
      await page.getByRole("button", { name: /^(Your account|내 계정)$/ }).click();
      await page.getByRole("dialog").getByRole("radiogroup", { name: /^(Language|언어)$/ }).getByRole("radio", { name: choice }).click();
      await page.keyboard.press("Escape");
      await page.getByRole("dialog").waitFor({ state: "detached" });
    };
    await pick("한국어");
    const ko = await waitFor(async () => (await lang()) === "ko");
    await pick("시스템 설정");
    const en = await waitFor(async () => (await lang()) === "en");
    await waitFor(async () => (await (await page.context().request.get(t.base + "/api/v1/auth/me")).json()).user.locale === "");
    await page.reload();
    await page.getByRole("button", { name: "Your account" }).waitFor();
    await t.check("language: the system's is the browser's again, also after reading the page again", ko && en && (await lang()) === "en", `${ko} ${en} ${await lang()}`);
    await page.context().close();
  });
}
