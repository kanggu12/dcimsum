// Secret stores from end to end: a Vault is added, a credential takes its password from it, a change there
// comes here, and one that stops answering says so. And a credential is tried on a device before it is saved.
import { vault } from "../vault.mjs";
import { device, waitFor } from "./lib.mjs";

export default async function (t) {
  await t.server.stop();
  await t.server.start({ collect: true, env: { DCIMSUM_ALLOW_THIS_HOST: "1" } });
  const api = t.api;
  const v = await vault();
  const said = (where, text, ms = 15000) => where.getByText(text).first().waitFor({ timeout: ms }).then(() => true, () => false);
  const { page } = await t.open("admin", "/access/stores");
  const sheet = page.locator("aside[role=dialog]");
  const closed = () => sheet.waitFor({ state: "detached" });
  const row = (name) => page.locator("main tbody tr", { hasText: name });

  await t.step("add a store", async () => {
    await t.check("none: the page says what one is for", (await said(page, "No secret stores yet.")) && (await said(page, /not stored in dcimsum/)));
    await page.getByRole("button", { name: "Add secret store" }).click();
    await sheet.getByLabel("Name", { exact: true }).fill("Vault");
    await sheet.getByLabel("Address", { exact: true }).fill(v.url);
    await sheet.getByLabel("Token", { exact: true }).fill("s.wrong");
    await sheet.getByRole("button", { name: "Test", exact: true }).click();
    await t.check("test: a token it does not take is told", await said(sheet, "The sign-in was refused. Check the token or the AppRole."));
    await sheet.getByLabel("Token", { exact: true }).fill(v.token);
    await sheet.getByRole("button", { name: "Test", exact: true }).click();
    await t.check("test: with the right one it signs in", await said(sheet, "Signed in."));
    await sheet.getByRole("button", { name: "Create" }).click();
    await closed();
    await row("Vault").waitFor();
    const kept = JSON.stringify(await api.get("/secret-stores")) + JSON.stringify(await api.get("/audit?limit=200"));
    await t.check("add: the token does not come back, nor is it in the audit log", kept.includes('"Vault"') && !kept.includes(v.token));
  });

  await t.step("a credential in it", async () => {
    await page.goto(`${t.base}/access/credentials`);
    await page.getByRole("button", { name: "Add credential" }).click();
    await sheet.getByLabel("Name", { exact: true }).fill("BMCs");
    await sheet.getByLabel("Type", { exact: true }).click();
    await page.getByRole("option", { name: "BMC password" }).click();
    await sheet.getByLabel("User name", { exact: true }).fill("admin");
    await sheet.getByLabel("Kept in", { exact: true }).click();
    await page.getByRole("option", { name: "Vault" }).click();
    await t.check("form: a secret that is elsewhere has no field here", (await sheet.getByLabel("Password", { exact: true }).count()) === 0);
    await sheet.getByLabel("Path of the secret").fill("secret/dc/bmcs");
    await sheet.getByRole("button", { name: "Check", exact: true }).click();
    await t.check("form: a path with nothing at it is told before it is saved", await said(sheet, "There is no such secret or field."));
    await sheet.getByLabel("Path of the secret").fill("secret/dc/bmc");
    await sheet.getByRole("button", { name: "Check", exact: true }).click();
    await t.check("form: and what is there, with when it was changed", await said(sheet, /The secret is there\. Last changed .+ ago/), await sheet.innerText());
    await sheet.getByRole("button", { name: "Create" }).click();
    await closed();
    await t.check("list: where it is kept", await said(row("BMCs"), "secret/dc/bmc"), await row("BMCs").innerText());
    v.secrets["dc/bmc"] = { ...v.secrets["dc/bmc"], version: 4, changed: new Date(Date.now() - 120000).toISOString() };
    await page.goto(`${t.base}/access/stores`);
    await page.getByRole("button", { name: "Read now: Vault" }).click();
    await t.check("read: it says so", await said(page, "Vault was read."));
    const [c] = (await api.get("/credentials")).items;
    await t.check("read: a change there has its day here", Date.now() - Date.parse(c.secret_at) < 600000, c.secret_at);
  });

  await t.step("a cluster's token in it", async () => {
    await page.goto(`${t.base}/clusters`);
    await page.getByRole("button", { name: "Add cluster" }).first().click();
    await sheet.getByLabel("Kind", { exact: true }).click();
    await page.getByRole("option", { name: "Prometheus" }).click();
    await sheet.getByLabel("Name", { exact: true }).fill("alerts");
    await sheet.locator("input[type=url]").fill("http://127.0.0.1:1");
    await sheet.getByLabel("Sign-in", { exact: true }).click();
    await page.getByRole("option", { name: "Bearer token" }).click();
    await sheet.getByRole("button", { name: "Read from a secret store" }).click();
    const create = sheet.getByRole("button", { name: "Create" });
    await t.check("cluster: without the place there is nothing to save", await create.isDisabled());
    await sheet.getByLabel("Path of the secret").fill("secret/dc/bmc");
    await sheet.getByLabel("Field", { exact: true }).fill("password");
    await create.click();
    await closed();
    const [s] = (await api.get("/secret-stores")).items;
    await t.check("cluster: the store says what is in it", s.used_by === 2 && s.refs[0]?.name === "alerts" && s.refs[0].path === "secret/dc/bmc" && s.refs[0].field === "password", JSON.stringify(s.refs));
    await page.getByRole("button", { name: "Edit alerts" }).click();
    await t.check("cluster: its form shows the place again", (await sheet.getByLabel("Path of the secret").inputValue()) === "secret/dc/bmc");
    await page.keyboard.press("Escape");
  });

  await t.step("it stops taking the token", async () => {
    v.token = "s.another";
    await page.goto(`${t.base}/access/stores`);
    await page.getByRole("button", { name: "Read now: Vault" }).click();
    await t.check("store: its line says why", await said(row("Vault"), /The sign-in was refused/), await row("Vault").innerText());
    await page.goto(`${t.base}/access/credentials`);
    const tab = page.getByRole("link", { name: /^Stores/ });
    await t.check("tab: the count of those that fail is on it from every part", await waitFor(async () => /1/.test((await tab.textContent()) ?? "")), await tab.textContent());
  });

  await t.step("try a password on one device, and what uses it", async () => {
    const d = await api.post("/devices", device("cn01", { host_ip: "192.0.2.31" }));
    const c = await api.post("/credentials", { name: "ops", kind: "ssh_password", username: "ops", secret: "made-up-password-7", sudo: "none" });
    await api.post("/credential-rules", { purpose: "ssh", match: "name_glob", value: "cn0*", credential_id: c.id, priority: 5 });
    await page.goto(`${t.base}/access/credentials`);
    await row("ops").click();
    const uses = sheet.locator("section", { has: page.getByRole("heading", { name: "Used by" }) });
    await t.check("uses: the device that a rule gives it to", await said(uses, "cn01"), await uses.innerText());
    const trial = sheet.locator("section", { has: page.getByRole("heading", { name: "Try on one device" }) });
    await t.check("try: a device that uses it is chosen", (await trial.innerText()).includes("cn01"), await trial.innerText());
    // The documentation's addresses lead nowhere, so what the page can show is that it went there and why not.
    await page.route("**/api/v1/credentials/test", async (r) => {
      const sent = r.request().postDataJSON();
      const ok = sent.secret === "the new one" && sent.id === c.id && sent.device_id === d.id;
      await r.fulfill({ json: ok ? { ok: true, source: "ssh", sudo: "ok", took_ms: 84 } : { ok: false, source: "ssh", error: "auth", detail: "refused", took_ms: 84 } });
    });
    await trial.getByRole("button", { name: "Try", exact: true }).click();
    await t.check("try: a refusal is told", await said(trial, "cn01: Sign-in refused"), await trial.innerText());
    await sheet.getByLabel("Password", { exact: true }).fill("the new one");
    await t.check("try: with another password the answer before is gone", (await trial.getByText("Sign-in refused").count()) === 0);
    await trial.getByRole("button", { name: "Try", exact: true }).click();
    await t.check("try: what was typed is tried before it is saved", await said(trial, "Signed in to cn01, and sudo works (84 ms)."), await trial.innerText());
  });
}
