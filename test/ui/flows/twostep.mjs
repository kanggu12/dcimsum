// Signing in with a code from a phone beside the password: set up with the picture, asked for at the next sign-in, a
// recovery code in its place, a new phone, an admin who takes it away, and the setting that asks it of everybody.
import { createHmac } from "node:crypto";
import { password, sleep, user, waitFor } from "./lib.mjs";

const letters = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";
// codeOf is what the app on the phone shows for a key, steps half minutes from now.
function codeOf(key, steps = 0) {
  let bits = "";
  for (const c of key.replace(/[^A-Z2-7]/g, "")) bits += letters.indexOf(c).toString(2).padStart(5, "0");
  const secret = Buffer.from(bits.match(/.{8}/g).map((b) => parseInt(b, 2)));
  const at = Buffer.alloc(8);
  at.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30000) + steps));
  const h = createHmac("sha1", secret).update(at).digest();
  return String((h.readUInt32BE(h[19] & 15) & 0x7fffffff) % 1000000).padStart(6, "0");
}
// early waits until the half minute has some seconds to go, so that the code typed is the one of now.
const early = async () => {
  while (Date.now() % 30000 > 24000) await sleep(500);
};

export default async function (t) {
  const { api } = t;
  await user(api, "ann", "operator");
  const { page, ctx } = await t.open("ann", "/account");
  const dialog = page.getByRole("alertdialog");
  const said = (text, on = page) => on.getByText(text).first().waitFor({ timeout: 8000 }).then(() => true, () => false);
  let key = "";
  let codes = [];
  const setUp = async (on) => {
    await on.getByRole("img", { name: "QR code for the authenticator app" }).waitFor();
    key = (await on.locator(".mono.select-all").textContent()).trim();
    const field = on.getByLabel("6-digit code in the app");
    await early();
    // Six digits are sent as they are typed.
    await field.pressSequentially(codeOf(key));
    const list = on.getByRole("list", { name: "Recovery codes" });
    await list.waitFor();
    codes = await list.locator("li").allTextContents();
  };
  const signOut = async (page) => {
    await page.getByRole("button", { name: "Your account" }).click();
    await page.getByRole("button", { name: "Sign out" }).click();
    await page.getByRole("heading", { name: "Sign in" }).waitFor();
  };
  const signIn = async (page, name = "ann", pw = password) => {
    await page.getByLabel("User name").fill(name);
    await page.getByLabel("Password", { exact: true }).fill(pw);
    await page.getByRole("button", { name: "Sign in", exact: true }).click();
  };

  await t.step("turn it on", async () => {
    const pane = page.getByRole("region", { name: "Two-step sign-in" });
    await pane.getByRole("button", { name: "Turn on" }).click();
    await dialog.getByRole("img", { name: "QR code for the authenticator app" }).waitFor();
    await page.screenshot({ path: "/w/out/twostep-setup.png" });
    const field = dialog.getByLabel("6-digit code in the app");
    await field.pressSequentially("000000");
    // One in a million it is right.
    await t.check("a wrong first code is said under its field, which is empty again", (await said("The code is wrong.", dialog)) && (await waitFor(async () => (await field.inputValue()) === "")));
    await setUp(dialog);
    await t.check("ten recovery codes are shown", codes.length === 10 && codes.every((c) => /^[0-9a-z]{4}(-[0-9a-z]{4}){3}$/.test(c)), codes[0]);
    await page.screenshot({ path: "/w/out/twostep-codes.png" });
    await page.keyboard.press("Escape");
    await t.check("a slipped Escape does not take them away", await dialog.isVisible());
    const file = page.waitForEvent("download");
    await dialog.getByRole("button", { name: "Save as file" }).click();
    await t.check("they can be kept as a file", (await file).suggestedFilename() === "Test-recovery-codes.txt", (await file).suggestedFilename());
    await dialog.getByRole("button", { name: "I have kept them" }).click();
    await t.check("the account says that it is on, with how many codes are left", (await said(/^Turned on .* 10 recovery codes left\.$/)) && (await pane.getByText("On", { exact: true }).isVisible()));
    await page.screenshot({ path: "/w/out/twostep-account.png" });
  });

  await t.step("sign in with the code", async () => {
    await signOut(page);
    await signIn(page, "ann", "not the password");
    await t.check("a wrong password is told as before, and no code asked for", (await said("Wrong user name or password.")) && !(await page.getByLabel("Code", { exact: true }).count()));
    await signIn(page);
    const field = page.getByLabel("Code", { exact: true });
    await field.waitFor();
    await page.screenshot({ path: "/w/out/twostep-signin.png" });
    await t.check("the way back in is for this user", await page.getByText("dcimsum admin reset-second-step ann").isVisible());
    await field.pressSequentially("000000");
    await t.check("a wrong code is said, and the next one can be typed at once", (await said("The code is wrong.")) && (await waitFor(async () => (await field.inputValue()) === "" && (await field.evaluate((e) => e === document.activeElement)))));
    await early();
    await field.pressSequentially(codeOf(key, 1));
    await t.check("six digits of the app sign in", await waitFor(() => page.locator("header").first().isVisible()));
  });

  await t.step("a recovery code, and a new phone", async () => {
    await signOut(page);
    await signIn(page);
    const field = page.getByLabel("Code", { exact: true });
    await field.fill(codes[0].toUpperCase());
    await page.getByRole("button", { name: "Sign in", exact: true }).click();
    await page.locator("header").first().waitFor();
    await page.goto(t.base + "/account");
    await t.check("a recovery code signs in once", await said(/9 recovery codes left\.$/));
    await page.getByRole("button", { name: "Change phone" }).click();
    await dialog.getByLabel("Code", { exact: true }).fill(codes[1]);
    await dialog.getByRole("button", { name: "Next" }).click();
    const was = key;
    await setUp(dialog);
    await t.check("another phone gets another key", key !== was);
    await dialog.getByRole("button", { name: "I have kept them" }).click();
    await page.getByRole("button", { name: "New recovery codes" }).click();
    await dialog.getByLabel("Code", { exact: true }).fill(codes[2]);
    await dialog.getByRole("button", { name: "Create" }).click();
    const list = dialog.getByRole("list", { name: "Recovery codes" });
    await list.waitFor();
    const fresh = await list.locator("li").allTextContents();
    await t.check("new recovery codes take the place of the old ones", fresh.length === 10 && !fresh.some((c) => codes.includes(c)));
    await dialog.getByRole("button", { name: "I have kept them" }).click();
  });

  await t.step("an admin takes it away", async () => {
    const { page: admin } = await t.open("admin", "/users");
    const row = admin.locator("main tbody tr", { hasText: "ann" });
    await row.getByText("On", { exact: true }).waitFor();
    await admin.screenshot({ path: "/w/out/twostep-users.png" });
    await row.click();
    await admin.locator("aside[role=dialog]").getByLabel("Two-step sign-in").click();
    await admin.getByRole("alertdialog").getByRole("button", { name: "Reset", exact: true }).click();
    await t.check("the list says that it is off", await waitFor(() => row.getByText("Off", { exact: true }).isVisible()));
    await page.goto(t.base + "/devices");
    await signIn(page);
    await t.check("and the password alone signs in", await waitFor(() => page.locator("header").first().isVisible()));
  });

  await t.step("asked of everybody", async () => {
    const { page: admin } = await t.open("admin", "/settings/auth");
    const sheet = admin.locator("aside[role=dialog]");
    await sheet.getByLabel("Two-step sign-in").click();
    await admin.getByRole("option", { name: "Required for everyone" }).click();
    await sheet.getByRole("button", { name: "Save" }).click();
    await t.check("who asked for it sets it up first too", await admin.getByRole("heading", { name: "Set up two-step sign-in" }).waitFor({ timeout: 8000 }).then(() => true, () => false));
    await admin.screenshot({ path: "/w/out/twostep-first.png" });
    // Their page hears of it as it stands.
    await t.check("so does whoever is signed in, at once", await page.getByRole("heading", { name: "Set up two-step sign-in" }).waitFor({ timeout: 8000 }).then(() => true, () => false));
    await setUp(page);
    await page.getByRole("button", { name: "I have kept them" }).click();
    await t.check("and then goes on", await waitFor(() => page.locator("header").first().isVisible()));
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(t.base + "/account");
    await page.getByRole("region", { name: "Two-step sign-in" }).waitFor();
    await sleep(400);
    await page.screenshot({ path: "/w/out/twostep-phone.png", fullPage: true });
    await page.setViewportSize({ width: 1280, height: 800 });
  });

  await t.step("the session ends under what is being written", async () => {
    await page.goto(t.base + "/devices");
    await page.getByRole("button", { name: "Add device" }).click();
    const name = page.locator("aside[role=dialog]").getByLabel("Name", { exact: true });
    await name.fill("half-written");
    await ctx.clearCookies();
    await page.locator("aside[role=dialog]").getByRole("button", { name: "Create" }).click();
    await page.getByRole("button", { name: "Sign in", exact: true }).click();
    await dialog.getByLabel("Password", { exact: true }).fill(password);
    await dialog.getByRole("button", { name: "Sign in", exact: true }).click();
    await dialog.getByLabel("Code", { exact: true }).waitFor();
    // Typed without a look at where the caret is.
    await sleep(300);
    await page.keyboard.type(codes[3]);
    await t.check("the caret is in the code's field when it comes", (await dialog.getByLabel("Code", { exact: true }).inputValue()) === codes[3], await dialog.getByLabel("Code", { exact: true }).inputValue());
    await page.screenshot({ path: "/w/out/twostep-again.png" });
    await dialog.getByRole("button", { name: "Sign in", exact: true }).click();
    await t.check("signing in again asks for the code too, and what was written is still there", (await waitFor(async () => !(await dialog.count()))) && (await name.inputValue()) === "half-written");
  });
}
