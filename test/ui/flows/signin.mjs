// Signing in with an account from elsewhere: an admin adds an OpenID Connect provider and a
// directory, people sign in with both and have the role of their groups, and what the provider
// decides cannot be changed here. Both are made up, on this container's loopback (test/pretend).
import { spawn } from "node:child_process";
import { sleep, waitFor } from "./lib.mjs";

const reader = "cn=reader,dc=example,dc=com";
const people = [
  { person: { sub: "u-1", preferred_username: "mina", name: "Mina Seo", groups: ["dcim-operators"] } },
  {
    directory: [
      { DN: reader, Password: "reads-it-all" },
      { DN: "uid=joon,ou=people,dc=example,dc=com", Password: "joon-password", Attrs: { objectClass: ["inetOrgPerson"], uid: ["joon"], cn: ["Joon Lim"], memberOf: ["cn=admins,ou=groups,dc=example,dc=com"] } },
      { DN: "uid=hana,ou=people,dc=example,dc=com", Password: "hana-password", Attrs: { objectClass: ["inetOrgPerson"], uid: ["hana"], cn: ["Hana Oh"], memberOf: ["cn=guests,ou=groups,dc=example,dc=com"] } },
    ],
  },
];

async function pretend() {
  const proc = spawn("./pretend", [], { cwd: "/w", stdio: ["pipe", "pipe", "inherit"] });
  proc.stdin.write(JSON.stringify(people) + "\n");
  const said = await new Promise((up, fail) => {
    proc.stdout.once("data", (b) => up(String(b)));
    proc.once("exit", (code) => fail(new Error(`the pretended places ended with ${code}`)));
  });
  const [, provider, directory] = said.trim().split(" ");
  return { provider, directory, stop: () => proc.stdin.end() };
}

export default async function (t) {
  const { api } = t;
  await t.server.stop();
  await t.server.start({ env: { DCIMSUM_ALLOW_THIS_HOST: "1" } });
  const at = await pretend();
  const sheet = (page) => page.locator("aside[role=dialog]");
  const said = (page, text) => page.getByText(text).first().waitFor({ timeout: 8000 }).then(() => true, () => false);
  const pick = async (page, label, option) => {
    await sheet(page).getByLabel(label, { exact: true }).click();
    await page.getByRole("option", { name: option }).click();
  };
  const group = async (page, label, name) => {
    await sheet(page).getByLabel(label).fill(name);
    await page.keyboard.press("Enter");
  };

  const { page } = await t.open("admin", "/users");
  await t.step("add an OpenID Connect provider", async () => {
    await page.getByRole("link", { name: "Identity providers" }).click();
    await page.getByText("No identity providers.").waitFor();
    await page.getByRole("button", { name: "Add provider" }).click();
    await sheet(page).getByLabel("Name", { exact: true }).fill("Company account");
    const back = await sheet(page).getByLabel("Redirect URI").textContent();
    await t.check("providers: the address to register is the server's own", back === `${t.server.base}/api/v1/auth/oidc/callback`, back);
    await sheet(page).getByLabel("Issuer URL").fill("sso.example.com");
    await sheet(page).getByLabel("Client ID").fill("dcimsum");
    await sheet(page).getByLabel("Client secret").fill("client-secret");
    await sheet(page).getByRole("button", { name: "Create" }).click();
    await t.check("providers: an issuer that is no address is refused under its field", await said(sheet(page), "Enter an address that starts with https://"));
    await sheet(page).getByLabel("Issuer URL").fill(at.provider);
    await group(page, "Groups with the role Operator", "dcim-operators");
    await sheet(page).getByRole("button", { name: "Create" }).click();
    await page.screenshot({ path: "/w/out/signin-providers.png" });
    await t.check("providers: it is added, and can be tried at once", await said(page, "Company account added."));
    await page.locator("main tbody tr", { hasText: "Company account" }).getByRole("button", { name: "Test connection" }).click();
    await t.check("providers: the test says that it answers", await said(page, "Company account answers."));
    const kept = JSON.stringify(await api.get("/identity-providers")) + JSON.stringify(await api.get("/audit?entity=identity_provider"));
    await t.check("providers: the secret does not come back, nor is it in the audit log", kept.includes("Company account") && !kept.includes("client-secret"));
  });

  const { ctx: guest, page: g } = await t.open(null, "/racks");
  await t.step("sign in with it", async () => {
    const button = g.getByRole("link", { name: "Sign in with Company account" });
    await button.waitFor();
    await g.screenshot({ path: "/w/out/signin-page.png" });
    await button.click();
    await g.locator("header").first().waitFor();
    await t.check("sign-in: back to the page that was asked for", await waitFor(() => new URL(g.url()).pathname === "/racks"), g.url());
    const { items } = await api.get("/users");
    const mina = items.find((u) => u.username === "mina");
    await t.check("sign-in: the account has the name and the role the provider says", mina?.role === "operator" && mina?.display_name === "Mina Seo", JSON.stringify(mina));
    await g.goto(t.server.base + "/account");
    await t.check("account: no password to change here", await said(g, "You sign in with an identity provider."));
    await t.check("account: the name is not changed here", (await g.getByRole("textbox", { name: "Display name" }).count()) === 0);
  });

  await t.step("the user as an admin sees them", async () => {
    await page.goto(t.server.base + "/users");
    const row = page.locator("main tbody tr", { hasText: "Mina Seo" });
    await row.getByText("Company account").waitFor();
    await row.click();
    await t.check("users: the role comes from the provider", await said(sheet(page), "Company account decides the name and the role"));
    await t.check("users: there is no password to set", (await sheet(page).getByRole("button", { name: /password/i }).count()) === 0);
    await page.keyboard.press("Escape");
  });

  await t.step("without a role nobody comes in", async () => {
    await page.goto(t.server.base + "/users/providers");
    await page.locator("main tbody tr", { hasText: "Company account" }).click();
    await sheet(page).getByRole("button", { name: "- dcim-operators" }).click();
    await group(page, "Groups with the role Admin", "dcim-admins");
    await sheet(page).getByRole("button", { name: "Save" }).click();
    await said(page, "Provider saved.");
    await guest.clearCookies();
    await g.goto(t.server.base + "/");
    await g.getByRole("link", { name: "Sign in with Company account" }).click();
    await t.check("sign-in: it is said why it did not work", await said(g, "Your account has no access to dcimsum."));
    await t.check("sign-in: and the address is clean again", await waitFor(() => !g.url().includes("sign_in")), g.url());
    const fields = g.getByLabel("User name");
    await t.check("sign-in: the form is still there", await fields.isVisible());
  });

  await t.step("add a directory", async () => {
    await page.getByRole("button", { name: "Add provider" }).click();
    await pick(page, "Type", /LDAP directory/);
    await sheet(page).getByLabel("Name", { exact: true }).fill("Directory");
    await sheet(page).getByLabel("Servers").fill(at.directory);
    await page.keyboard.press("Enter");
    await pick(page, "Encryption", "None (389)");
    await sheet(page).getByLabel("Account for lookups").fill(reader);
    await t.check("directory: an account needs its password", await sheet(page).getByRole("button", { name: "Create" }).isDisabled());
    await sheet(page).getByLabel("Its password").fill("reads-it-all");
    await sheet(page).getByLabel("Base DN", { exact: true }).fill("dc=example,dc=com");
    // A name with commas is one group, not three.
    await group(page, "Groups with the role Admin", "cn=admins,ou=groups,dc=example,dc=com");
    await sheet(page).getByRole("button", { name: "Create" }).click();
    await said(page, "Directory added.");
    const { items } = await api.get("/identity-providers");
    await t.check("directory: a group's full name is one group", items.find((p) => p.name === "Directory")?.admin_groups?.length === 1);
    await page.locator("main tbody tr", { hasText: "Directory" }).first().click();
    await sheet(page).getByLabel("User name", { exact: true }).fill("joon");
    await page.keyboard.press("Enter");
    await t.check("directory: a look at someone says who they are and what they could do", (await said(sheet(page), "Joon Lim")) && (await said(sheet(page), "cn=admins,ou=groups,dc=example,dc=com")));
    await sleep(600);
    await page.screenshot({ path: "/w/out/signin-directory.png" });
    await sheet(page).getByLabel("Account for lookups").fill("cn=other,dc=example,dc=com");
    await t.check("directory: another account needs its own password", await sheet(page).getByRole("button", { name: "Save" }).isDisabled());
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: "Leave" }).click();
  });

  await t.step("sign in with the directory's password", async () => {
    await guest.clearCookies();
    await g.goto(t.server.base + "/");
    const sign = async (name, pw) => {
      await g.getByLabel("User name").fill(name);
      await g.locator("input[type=password]").fill(pw);
      await g.getByRole("button", { name: "Sign in", exact: true }).click();
    };
    await sign("hana", "hana-password");
    await t.check("directory: someone in none of the groups does not come in", await said(g, "Your account has no access to dcimsum."));
    await sign("joon", "not-it");
    await t.check("directory: a wrong password is refused as any other", await said(g, "Wrong user name or password."));
    await sign("joon", "joon-password");
    await g.locator("header").first().waitFor();
    const me = await g.evaluate(() => fetch("/api/v1/auth/me").then((r) => r.json()));
    await t.check("directory: the role is the group's", me.role === "admin" && me.user.username === "joon", JSON.stringify(me));
  });

  await t.step("delete it", async () => {
    await page.goto(t.server.base + "/users/providers");
    await page.locator("main tbody tr", { hasText: "Directory" }).first().click();
    await sheet(page).getByRole("button", { name: "Delete" }).click();
    await t.check("delete: it says how many users go with it", await said(page, "The user who signs in with it is deleted too"));
    const box = page.locator("[role=dialog], [role=alertdialog]").filter({ hasText: "Delete Directory?" }).last();
    await box.getByRole("textbox").fill("Directory");
    await box.getByRole("button", { name: "Delete" }).click();
    await said(page, "Directory deleted.");
    const { items } = await api.get("/users");
    await t.check("delete: its user is gone, the others are not", !items.some((u) => u.username === "joon") && items.some((u) => u.username === "mina"));
    await g.goto(t.server.base + "/");
    await t.check("delete: and is signed out", await g.getByLabel("User name").waitFor({ timeout: 8000 }).then(() => true, () => false));
  });

  at.stop();
}
