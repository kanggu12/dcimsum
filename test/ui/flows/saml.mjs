// Signing in with SAML: an admin adds a provider from its metadata, tries it out before anybody can use it,
// and people sign in with it. The provider is made up and is called localhost, while the server is
// 127.0.0.1: to a browser two sites, so that it sends no cookie along with the provider's form.
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";
import { sleep, waitFor } from "./lib.mjs";

const people = [
  {
    saml: {
      NameID: "u-1",
      Format: "urn:oasis:names:tc:SAML:2.0:nameid-format:persistent",
      Attributes: [
        { Name: "username", Values: ["mina"] },
        { Name: "displayName", Values: ["Mina Seo"] },
        { Name: "email", Values: ["mina@example.com"] },
        { Name: "groups", Values: ["dcim-operators", "staff"] },
      ],
    },
  },
];

async function pretend() {
  const proc = spawn("./pretend", [], { cwd: "/w", stdio: ["pipe", "pipe", "inherit"] });
  proc.stdin.write(JSON.stringify(people) + "\n");
  const said = await new Promise((up, fail) => {
    proc.stdout.once("data", (b) => up(String(b)));
    proc.once("exit", (code) => fail(new Error(`the pretended provider ended with ${code}`)));
  });
  return { metadata: said.trim().split(" ")[1], stop: () => proc.stdin.end() };
}

export default async function (t) {
  const { api } = t;
  await t.server.stop();
  await t.server.start({ env: { DCIMSUM_ALLOW_THIS_HOST: "1", DCIMSUM_PUBLIC_URL: t.server.base } });
  const at = await pretend();
  const sheet = (page) => page.locator("aside[role=dialog]");
  const said = (page, text) => page.getByText(text).first().waitFor({ timeout: 8000 }).then(() => true, () => false);
  const row = (page) => page.locator("main tbody tr", { hasText: "Security team" });
  const self = `${t.server.base}/api/v1/auth/saml`;

  const { page } = await t.open("admin", "/users/providers");
  await t.step("add a SAML provider from its metadata", async () => {
    await page.getByRole("button", { name: "Add provider" }).first().click();
    await sheet(page).getByLabel("Type", { exact: true }).click();
    await page.getByRole("option", { name: /SAML 2.0/ }).click();
    await sheet(page).getByLabel("Name", { exact: true }).fill("Security team");
    const own = [await sheet(page).getByLabel("Metadata of dcimsum").textContent(), await sheet(page).getByLabel("Assertion consumer service").textContent()];
    await t.check("provider: what it is told of dcimsum is under the public address", await waitFor(async () => (await sheet(page).getByLabel("Metadata of dcimsum").textContent()) === `${self}/metadata` && (await sheet(page).getByLabel("Assertion consumer service").textContent()) === `${self}/acs`), own.join(" "));
    const [file] = await Promise.all([page.waitForEvent("download"), sheet(page).getByRole("link", { name: "Download the metadata" }).click()]);
    const text = readFileSync(await file.path(), "utf8");
    await t.check("provider: dcimsum's metadata is a file to hand over", text.includes(`entityID="${self}/metadata"`) && text.includes(`Location="${self}/acs"`), text.slice(0, 200));
    await t.check("provider: without metadata there is nothing to create", await sheet(page).getByRole("button", { name: "Create" }).isDisabled());
    await sheet(page).getByLabel("Metadata of the provider").fill(at.metadata.replace("/metadata", "/nothing"));
    await sheet(page).getByRole("button", { name: "Read", exact: true }).click();
    await t.check("provider: an address with no metadata is said under it", await said(sheet(page), "The metadata could not be read: the server answered 404"));
    await sheet(page).getByLabel("Metadata of the provider").fill(at.metadata);
    await page.keyboard.press("Enter");
    await t.check("provider: what was read is shown", (await said(sheet(page), at.metadata.replace("/metadata", "/sso"))) && (await said(sheet(page), "sso.example.com")) && (await said(sheet(page), /until 20\d\d-/)));
    await sheet(page).getByText("People can sign in with it").click();
    await sheet(page).getByLabel("Groups with the role Admin").fill("dcim-admins");
    await page.keyboard.press("Enter");
    await sheet(page).evaluate((e) => (e.querySelector(".overflow-y-auto") ?? e).scrollTo(0, 0));
    await sleep(300);
    await page.screenshot({ path: "/w/out/saml-add.png" });
    await sheet(page).getByRole("button", { name: "Create" }).click();
    await t.check("provider: it is added, and off", (await said(page, "Security team added.")) && (await row(page).getByText("Off").count()) === 1);
  });

  const { ctx: guest, page: g } = await t.open(null, "/racks");
  await t.step("try it out", async () => {
    await g.getByLabel("User name").waitFor();
    await t.check("sign-in: a provider that is off has no button", (await g.getByRole("link", { name: "Sign in with Security team" }).count()) === 0);
    await t.check("try: the list has no test of the metadata alone", (await row(page).getByRole("button", { name: "Test connection" }).count()) === 0);
    await row(page).getByRole("button", { name: "Try a sign-in" }).click();
    await t.check("try: back in the provider's sheet, with why the person could not sign in", await said(sheet(page), "none of their groups has a role"), page.url());
    await t.check("try: what came is shown", (await said(sheet(page), "Mina Seo")) && (await said(sheet(page), "mina@example.com")) && (await said(sheet(page), "dcim-operators")) && (await said(sheet(page), "u-1")));
    await sleep(400);
    await page.screenshot({ path: "/w/out/saml-try.png" });
    // The group that came is put where it belongs, and the same answer says yes.
    await sheet(page).getByLabel("Groups with the role Operator").fill("dcim-operators");
    await page.keyboard.press("Enter");
    await t.check("try: with changes that are not saved there is none", await sheet(page).getByRole("button", { name: "Try again" }).isDisabled());
    await sheet(page).getByText("People can sign in with it").click();
    await sheet(page).getByRole("button", { name: "Save" }).click();
    await said(page, "Provider saved.");
    await t.check("try: the same answer is read again with what was saved", await said(sheet(page), "Mina Seo can sign in as Operator."));
    await sleep(400);
    await page.screenshot({ path: "/w/out/saml-tried.png" });
    const before = page.url();
    await sheet(page).getByRole("button", { name: "Try again" }).click();
    await t.check("try: and so is a new one", await waitFor(async () => /try=/.test(page.url()) && page.url() !== before && (await sheet(page).getByText("Mina Seo can sign in as Operator.").count()) > 0), page.url());
    const { items } = await api.get("/users");
    await t.check("try: nobody was made a user by it", !items.some((u) => u.username === "mina"));
    await page.keyboard.press("Escape");
    await t.check("try: the address is clean again", await waitFor(() => !page.url().includes("try=")), page.url());
  });

  await t.step("sign in with it", async () => {
    await g.reload();
    await g.getByRole("link", { name: "Sign in with Security team" }).click();
    await g.locator("header").first().waitFor();
    await t.check("sign-in: back to the page that was asked for", await waitFor(() => new URL(g.url()).pathname === "/racks"), g.url());
    const me = await g.evaluate(() => fetch("/api/v1/auth/me").then((r) => r.json()));
    await t.check("sign-in: the name and the role are the provider's", me.role === "operator" && me.user?.username === "mina" && me.user?.display_name === "Mina Seo", JSON.stringify(me));
    const kept = (await guest.cookies()).map((c) => c.name);
    await t.check("sign-in: nothing of the way there is left", !kept.includes("dcimsum_saml"), kept.join(" "));
  });

  await t.step("the next certificate of dcimsum", async () => {
    await row(page).click();
    await sheet(page).getByRole("button", { name: "Advanced" }).click();
    await sheet(page).getByRole("button", { name: "Make the next one" }).click();
    await t.check("certificate: both are there, and which is in use", (await said(sheet(page), "In use")) && (await sheet(page).getByText("Next", { exact: true }).count()) === 1);
    await sheet(page).getByText("Certificate of dcimsum").scrollIntoViewIfNeeded();
    await page.screenshot({ path: "/w/out/saml-keys.png" });
    await sheet(page).getByRole("button", { name: "Delete", exact: true }).first().click();
    await page.locator("[role=alertdialog], [role=dialog]").filter({ hasText: "Delete the certificate" }).last().getByRole("button", { name: "Delete" }).click();
    await t.check("certificate: with the old one gone the next is used", await waitFor(async () => (await api.get("/saml")).keys.length === 1));
    // The question is gone once the page has heard of it: Escape would close that and not the sheet.
    await page.getByRole("alertdialog").waitFor({ state: "detached" });
    await page.keyboard.press("Escape");
    await guest.clearCookies();
    await g.goto(t.server.base + "/");
    await g.getByRole("link", { name: "Sign in with Security team" }).click();
    await t.check("certificate: people sign in as before", await g.locator("header").first().waitFor({ timeout: 8000 }).then(() => true, () => false), g.url());
  });

  await t.step("from a file, and by hand", async () => {
    const xml = await (await fetch(at.metadata)).text();
    await page.getByRole("button", { name: "Add provider" }).first().click();
    await sheet(page).getByLabel("Type", { exact: true }).click();
    await page.getByRole("option", { name: /SAML 2.0/ }).click();
    await sheet(page).getByLabel("Name", { exact: true }).fill("From a file");
    await sheet(page).locator("input[type=file]").setInputFiles({ name: "idp.xml", mimeType: "application/xml", buffer: Buffer.from(xml) });
    await t.check("file: what is in it is shown", await said(sheet(page), at.metadata.replace("/metadata", "/sso")));
    await sheet(page).getByRole("button", { name: "Create" }).click();
    await t.check("file: a second provider of one entity ID is refused with words for it", await said(sheet(page), "Another provider has this entity ID."));
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: "Leave" }).click();
  });

  at.stop();
}
