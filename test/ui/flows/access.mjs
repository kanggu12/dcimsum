// A device whose last collection had no credential, and a rule made since that gives it one:
// the device's page does not offer a rule any more, and a rule aimed at the device opens with a
// priority that wins over the rules that match it now, with its credential chosen also when
// the list of credentials comes after the device. A rule aimed at a device that is not there
// does not open as a rule for every device.
import { DatabaseSync } from "node:sqlite";
import { device, sleep } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  // A rule gives a credential: with none yet its page leads to the first one.
  await t.step("the rules before there is a credential", async () => {
    const { page } = await t.open("admin", "/access/rules");
    await page.locator("main").getByRole("button", { name: "Add credential" }).click();
    await page.locator("aside[role=dialog]").getByLabel("Password", { exact: true }).waitFor();
    await t.check("access: the rules lead to the credential that one needs", new URL(page.url()).pathname === "/access/credentials", page.url());
  });
  const cred = await api.post("/credentials", { name: "ops key", kind: "ssh_password", username: "ops", secret: "made-up-password-7", sudo: "none" });
  const d = await api.post("/devices", device("cn01", { host_ip: "192.0.2.31" }));
  // The last collection found no credential for it, as the server writes that run.
  const me = (await api.get("/auth/me")).user;
  const db = new DatabaseSync(`/w/data/${t.area}/dcimsum.db`);
  db.exec("PRAGMA busy_timeout = 10000");
  const now = Date.now();
  const job = Number(
    db
      .prepare("INSERT INTO jobs (kind, state, created_by, actor, created_at, started_at, finished_at, total, done, failed, params, summary) VALUES ('collect', 'done', ?, ?, ?, ?, ?, 1, 1, 1, '{}', '{}')")
      .run(me.id, me.username, now, now, now + 1000).lastInsertRowid,
  );
  db.prepare("INSERT INTO runs (device_id, source, job_id, started_at, finished_at, outcome, error_class, error_detail, sudo_used, duration_ms) VALUES (?, 'ssh', ?, ?, ?, 'failed', 'not_configured', 'no ssh credential applies to this device', 0, 5)").run(d.id, job, now, now + 5);
  db.close();
  // Since then a rule of priority 5 gives it the credential.
  await api.post("/credential-rules", { purpose: "ssh", match: "name_glob", value: "cn0*", credential_id: cred.id, priority: 5 });

  await t.step("device page after a rule was made", async () => {
    const { page } = await t.open("admin", `/devices/${d.id}`);
    await page.locator("main h1").first().waitFor();
    await sleep(1000);
    const panel = page.locator("section", { has: page.getByRole("heading", { name: "Collection" }) });
    const offer = await panel.getByRole("link", { name: "Add rule" }).count();
    const credLine = await panel.innerText();
    await t.check(
      "device: with a credential that applies now, the panel offers no rule for the missing one",
      offer === 0 && credLine.includes("ops key"),
      `"Add rule" links ${offer}; panel "${credLine.replace(/\n/g, " | ")}"`,
    );
  });

  await t.step("rule aimed at the device", async () => {
    const { page } = await t.open("admin", "/");
    await page.locator("main h1").first().waitFor();
    // The credentials come after the device, as on a slow line.
    await page.route("**/api/v1/credentials", async (route) => {
      await sleep(1200);
      await route.continue();
    });
    await page.goto(`${t.base}/access/rules?new=1&device=${d.id}&purpose=ssh`);
    const sheet = page.locator("aside[role=dialog]");
    await sheet.waitFor();
    await sleep(1800);
    const priority = await sheet.getByLabel("Priority").inputValue();
    const chosen = await sheet.getByLabel("Credential").innerText();
    await t.check(
      "rules: a rule aimed at a device wins over the rules that match it now, its credential chosen",
      priority === "6" && chosen.includes("ops key"),
      `priority "${priority}", credential "${chosen}"`,
    );
  });

  await t.step("what a rule would do, as it is written", async () => {
    await api.post("/devices", device("cn02", { host_ip: "192.0.2.32" }));
    await api.post("/devices", device("db01"));
    const { page } = await t.open("admin", "/access/rules");
    await page.getByRole("button", { name: "Add rule" }).click();
    const sheet = page.locator("aside[role=dialog]");
    const said = async (text) => {
      await sheet.getByText(text).first().waitFor();
      await sheet.locator('[aria-busy="false"]').waitFor();
      return (await sheet.locator("section", { hasText: "Matching devices" }).innerText()).replace(/\s+/g, " ");
    };
    // For every device: the rule of priority 5 comes first on two of the three.
    const all = await said("Use ops key from a rule with priority 5");
    await t.check("rules: the preview counts what another rule takes", all.includes("Matched 3 Will use this credential 1") && all.includes("with priority 5 2") && all.includes("Have no host address 1"), all);
    await sheet.getByLabel("Priority").fill("9");
    await sheet.getByLabel("Applies to").click();
    await page.getByRole("option", { name: "Devices whose name matches a pattern" }).click();
    await sheet.getByText("Choose what the rule applies to, and the matching devices are listed here.").waitFor();
    await sheet.getByLabel("Name pattern").fill("cn*");
    const some = await said("cn02");
    await t.check("rules: the preview follows the pattern and the priority", some.includes("Matched 2 Will use this credential 2") && !some.includes("db01"), some);
    await sheet.getByLabel("Name pattern").fill("x*");
    await sheet.getByText("No devices match.").waitFor();
    await t.check("rules: nothing is stored by looking", (await api.get("/credential-rules")).items.length === 1);
  });

  await t.step("a paused credential, resumed", async () => {
    const db = new DatabaseSync(`/w/data/${t.area}/dcimsum.db`);
    db.exec("PRAGMA busy_timeout = 10000");
    db.prepare("INSERT INTO auth_strikes (device_id, credential_id, failures, last_at) VALUES (?, ?, 3, ?)").run(d.id, cred.id, Date.now());
    db.close();
    const { page } = await t.open("admin", "/access/rules");
    await page.getByRole("link", { name: "A credential is paused on 1 device" }).click();
    const panel = page.getByRole("region", { name: "Paused credentials" });
    const text = (await panel.innerText()).replace(/\s+/g, " ");
    await t.check("credentials: the paused one is listed with its device", text.includes("ops key") && text.includes("cn01"), text);
    await panel.getByRole("button", { name: "Resume ops key" }).click();
    await panel.waitFor({ state: "detached" });
    await t.check("credentials: resumed", (await api.get("/credentials/paused")).items.length === 0);
  });

  await t.step("rule aimed at a device that is not there", async () => {
    const { page } = await t.open("admin", "/access/rules?new=1&device=99999&purpose=ssh");
    const sheet = page.locator("aside[role=dialog]");
    await sheet.waitFor();
    await sleep(500);
    const applies = await sheet.getByLabel("Applies to").innerText();
    await t.check("rules: a rule aimed at a device that is not there does not open for every device", applies !== "All devices", `applies "${applies}"`);
  });
}
