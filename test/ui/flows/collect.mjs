// The end of the first run: the language changed twice in a row, the step that asks for a
// credential when the server's state is read again under it, and what that step says about a
// key that is not one and about a key locked with a passphrase.
import { generateKeyPairSync } from "node:crypto";
import { Api, login, password, sleep, waitFor } from "./lib.mjs";

// The admin is made through the API; the steps after it are what is tested.
export const fresh = true;

export default async function (t) {
  const r = await fetch(t.base + "/api/v1/setup/admin", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code: t.server.setupCode(), username: "admin", display_name: "", password, locale: "en" }),
  });
  const setupAPI = new Api(t.base, r.headers.getSetCookie()[0].split(";")[0], (await r.json()).csrf);
  await setupAPI.put("/setup/install", { name: "Test", timezone: "UTC" });

  // A browser of its own, with a clock the test can move on: what the app holds goes stale after
  // a minute, and a minute is not waited for.
  const ctx = await t.browser.newContext({ viewport: { width: 1280, height: 800 }, locale: "en-US", colorScheme: "light", timezoneId: "UTC" });
  try {
    const signed = await ctx.request.post(t.base + "/api/v1/auth/login", { data: { username: "admin", password } });
    if (!signed.ok()) throw new Error(`browser login: ${signed.status()}`);
    const page = await ctx.newPage();
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.clock.install();
    await page.goto(t.base + "/");
    await page.getByRole("radio", { name: /Draw a new server room/ }).waitFor();
    const language = page.locator("h1 ~ button[aria-haspopup=listbox]");

    await t.step("language twice", async () => {
      // Each save of the language takes a while to answer, so that the second choice is made
      // while the first is on its way.
      await page.route("**/api/v1/auth/prefs", async (route) => {
        await sleep(500);
        await route.continue();
      });
      await language.click();
      await page.getByRole("option", { name: "한국어" }).click();
      await language.click();
      await page.getByRole("option", { name: "English" }).click();
      await sleep(2500);
      await page.unroute("**/api/v1/auth/prefs");
      const api = await login(t.base, "admin");
      const saved = (await api.get("/auth/me")).user.locale;
      const shown = await page.locator("h1").first().innerText();
      await t.check(
        "first run: the language chosen last is the one saved and shown, with nothing refused",
        saved === "en" && shown === "How do you want to begin?" && errors.length === 0,
        `saved "${saved}", heading "${shown}", page errors ${JSON.stringify(errors)}`,
      );
      // The steps after this one read English words.
      if (shown !== "How do you want to begin?") {
        await language.click();
        await page.getByRole("option", { name: "English" }).click();
        await sleep(1000);
      }
    });

    // Begun with a file: the accounts come next, with no room to draw before them.
    await page.getByRole("radio", { name: /Import what you have/ }).click();
    await page.getByRole("button", { name: "Next" }).click();
    await page.getByRole("radio", { name: "SSH key" }).waitFor();

    await t.step("collect step key words", async () => {
      await page.getByRole("radio", { name: "SSH key" }).click();
      await page.getByLabel("User name").first().fill("root");
      const key = page.getByLabel("Private key");
      const under = (field) => field.locator("xpath=(ancestor-or-self::*/following-sibling::div[contains(@class,'error-text')])[last()]").innerText().catch(() => "");
      const save = async () => {
        await page.getByRole("button", { name: "Save and continue" }).click();
        await sleep(800);
      };
      await key.fill("this is not a key");
      await save();
      const bad = await under(key);
      await t.check("first run: a key that is not one is said under the key", bad === "This is not a valid private key. Paste the whole key in OpenSSH or PEM format.", `"${bad}"`);
      const { privateKey } = generateKeyPairSync("rsa", {
        modulusLength: 2048,
        publicKeyEncoding: { type: "pkcs1", format: "pem" },
        privateKeyEncoding: { type: "pkcs1", format: "pem", cipher: "aes-256-cbc", passphrase: "open sesame" },
      });
      await key.fill(privateKey);
      const pass = page.getByLabel("Passphrase");
      const hasField = (await pass.count()) === 1;
      await t.check("first run: the key step has a field for a key's passphrase", hasField);
      if (!hasField) return;
      await save();
      const locked = await under(pass);
      await t.check("first run: a locked key with no passphrase is said under the passphrase", locked === "This key is protected. Enter its passphrase.", `"${locked}"`);
      await pass.fill("not it");
      await save();
      const wrong = await under(pass);
      await t.check("first run: a wrong passphrase is said under the passphrase", wrong === "The passphrase is wrong.", `"${wrong}"`);
    });

    // The server's setup is done once the start is chosen; this step is the browser's own. A
    // read of the server's state after a minute (here, the network coming back) must not take
    // the app past it.
    await t.step("collect step over a fresh read", async () => {
      await page.clock.fastForward("01:05");
      await page.evaluate(() => {
        window.dispatchEvent(new Event("offline"));
        window.dispatchEvent(new Event("online"));
      });
      await sleep(1500);
      const step = await page.getByRole("radio", { name: "SSH key" }).isVisible().catch(() => false);
      const shell = await page.locator("main h1").count();
      await t.check("first run: the credential step stays when the server's state is read again", step && shell === 0, `step shown=${step}, app pages=${shell > 0}`);
    });

    await t.step("collect step saves a locked key", async () => {
      await page.getByLabel("Passphrase").fill("open sesame");
      await page.getByRole("button", { name: "Save and continue" }).click();
      await page.getByRole("button", { name: "Open dcimsum" }).click();
      const opened = await waitFor(async () => (await page.locator("main h1").count()) > 0, 5000);
      const api = await login(t.base, "admin");
      const creds = (await api.get("/credentials")).items;
      const rules = (await api.get("/credential-rules")).items;
      await t.check(
        "first run: a locked key with its passphrase is saved with a rule for every device, and the app opens",
        opened && creds.length === 1 && creds[0].kind === "ssh_key" && rules.length === 1 && rules[0].match === "all",
        `opened=${!!opened}, credentials ${JSON.stringify(creds.map((c) => c.kind))}, rules ${JSON.stringify(rules.map((x) => x.match))}`,
      );
    });
  } finally {
    await ctx.close();
  }
}
