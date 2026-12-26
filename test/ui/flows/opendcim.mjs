// Importing from openDCIM from end to end: a wrong password is said at its field, the connection is
// tried, what would come in is checked, the problem openDCIM has is left out and the rest is imported.
// The openDCIM is then kept, with its password, for the next import, which asks for the password again
// only for another user. The openDCIM is a server of this test on the loopback of the container
// (test/ui/opendcim.mjs), with what a real openDCIM 26.01 answered.
import { opendcim, opendcimPassword, opendcimUser } from "../opendcim.mjs";
import { password } from "./lib.mjs";

export default async function (t) {
  // The openDCIM is on this container's loopback.
  await t.server.stop();
  await t.server.start({ env: { DCIMSUM_ALLOW_THIS_HOST: "1" } });
  const api = t.api;
  const od = await opendcim();
  const { page } = await t.open("admin", "/import");
  const sheet = page.locator("aside[role=dialog]");
  const said = (where, text, ms = 15000) => where.getByText(text).first().waitFor({ timeout: ms }).then(() => true, () => false);
  const closed = async () => {
    await page.keyboard.press("Escape");
    await sheet.waitFor({ state: "detached" });
  };

  await t.step("a wrong password, then the right one", async () => {
    await page.getByRole("button", { name: "Import from openDCIM" }).click();
    await sheet.waitFor();
    await sheet.getByLabel("openDCIM address", { exact: true }).fill(od.url);
    await sheet.getByLabel("User", { exact: true }).fill(opendcimUser);
    await sheet.getByLabel("Password", { exact: true }).fill("not it");
    await sheet.getByRole("button", { name: "Test connection" }).click();
    await t.check("wrong: the password is said to be refused, at its field", await said(sheet, /^openDCIM refused this user and password or key\.$/));
    const why = sheet.locator("details", { hasText: "Server message" }).first();
    await why.locator("summary").click();
    const told = await why.locator("p").innerText();
    await t.check("wrong: and why, in the server's words", told.includes("refused the user name and password"), `"${told.slice(0, 120)}"`);
    await sheet.getByLabel("Password", { exact: true }).fill(opendcimPassword);
    await sheet.getByRole("button", { name: "Test connection" }).click();
    await t.check("right: the test signs in and counts the data centers", await said(sheet, "Signed in. The user can see 2 data centers."));
    const stored = (await api.get("/opendcims")).total;
    await t.check("right: a test stores nothing", stored === 0, `${stored} stored`);
    // What was found is of the address and the user it was asked with.
    await sheet.getByLabel("User", { exact: true }).fill("someone-else");
    await t.check("changed: \"signed in\" goes with the user it was of", !(await sheet.getByText("Signed in. The user can see").isVisible()));
    await sheet.getByLabel("User", { exact: true }).fill(opendcimUser);
  });

  await t.step("check, leave out the problem, import", async () => {
    await sheet.getByRole("button", { name: "Load", exact: true }).click();
    await t.check("check: what openDCIM has is said", await said(sheet, "openDCIM has 2 data centers, 6 cabinets, 19 devices, 7 connections, 10 power connections.", 30000));
    const table = sheet.locator("table").filter({ has: page.locator("th", { hasText: "Location" }) });
    const where = await table.locator("tbody").innerText();
    await t.check("check: the second device of a label is named by its openDCIM id", where.includes("device NRTH-R660-01 (id 14)") && where.includes("Label"), where.replace(/\n/g, " | "));
    // openDCIM's racks and rooms come with its devices, so there is no switch to make missing ones.
    await t.check("check: only the options that do something are there", (await sheet.getByRole("switch").count()) === 1, `${await sheet.getByRole("switch").count()} switches`);
    const off = !(await sheet.getByRole("button", { name: "Import", exact: true }).isEnabled());
    await t.check("check: with a problem, Import is off", off);
    await sheet.getByText("Skip what cannot be imported, and import the rest").click();
    await sheet.getByRole("button", { name: "Review again", exact: true }).click();
    await sheet.getByRole("button", { name: "Import", exact: true }).waitFor();
    for (let i = 0; i < 60 && !(await sheet.getByRole("button", { name: "Import", exact: true }).isEnabled()); i++) await page.waitForTimeout(250);
    await sheet.getByRole("button", { name: "Import", exact: true }).click();
    await t.check("import: done", await said(sheet, /^Imported \d+ things and skipped 1\.$/, 30000));
    const sw = (await api.get("/devices?q=NRTH-SW01")).items[0];
    await t.check("import: a switch is in its rack and unit", sw?.rack_name === "A01" && sw?.position_u === 42 && sw?.host_ip === "10.10.0.2", JSON.stringify(sw ?? {}).slice(0, 200));
    const kept = (await api.get("/opendcims")).items[0];
    await t.check("import: the openDCIM is kept, with when it was imported and without its password", !!kept?.imported_at && kept.has_secret && !JSON.stringify(kept).includes(opendcimPassword));
    // From there to what came in.
    await t.check("import: its power chain is one press away", await sheet.getByRole("button", { name: "Open Power" }).isVisible());
    await sheet.getByRole("button", { name: "Open the device list" }).click();
    await page.waitForURL(/\/devices$/);
    await t.check("import: and so are its devices", true);
    await page.goto(`${t.base}/import`);
  });

  await t.step("the next import starts from the kept one", async () => {
    await page.getByRole("button", { name: "Import from openDCIM" }).click();
    await sheet.waitFor();
    await t.check("again: the kept openDCIM is filled in, its password not", (await sheet.getByLabel("openDCIM address", { exact: true }).inputValue()) === od.url && (await sheet.getByLabel("Password", { exact: true }).inputValue()) === "");
    await t.check("again: the password is said to be kept", await said(sheet, "Saved. Enter it only to change it."));
    const load = sheet.getByRole("button", { name: "Load", exact: true });
    await sheet.getByLabel("User", { exact: true }).fill("dcim");
    await t.check("another user: Load waits for the password", !(await load.isEnabled()));
    await sheet.getByLabel("User", { exact: true }).fill(opendcimUser);
    await load.click();
    await t.check("again: it loads with the kept password", await said(sheet, "openDCIM has 2 data centers", 30000));
    await closed();
  });

  await t.step("in Korean", async () => {
    await api.post("/users", { username: "kora", display_name: "", password, role: "admin", locale: "ko" });
    const { page: p } = await t.open("kora", "/import");
    const s = p.locator("aside[role=dialog]");
    await p.getByRole("button", { name: "openDCIM에서 가져오기" }).click();
    await s.waitFor();
    await s.getByRole("button", { name: "불러오기", exact: true }).click();
    const table = s.locator("table").filter({ has: p.locator("th", { hasText: "위치" }) });
    await table.waitFor({ timeout: 30000 });
    const where = await table.locator("tbody").innerText();
    await t.check("ko: the openDCIM kind is said in Korean", where.includes("장비 NRTH-R660-01 (id 14)") && !where.includes("device NRTH"), where.replace(/\n/g, " | "));
    const has = await s.getByText(/^openDCIM: /).first().innerText();
    // What comes over with a change is what one has to know before importing: it was in English.
    await s.locator("summary", { hasText: "변환해서 가져오는 항목" }).click();
    const notes = await s.locator("details", { hasText: "변환해서 가져오는 항목" }).locator("tbody tr").allInnerTexts();
    const english = notes.map((n) => n.split("\t").pop()).filter((n) => !/[가-힣]{3}/.test(n) || /\b(the|its|which|here)\b/.test(n));
    await t.check("ko: what is carried over with a change is said in Korean", notes.length > 4 && english.length === 0 && notes.some((n) => n.includes("유닛 번호를 위에서부터 매긴 랙입니다.")), (english[0] ?? notes.join(" / ")).replace(/\s+/g, " ").slice(0, 700));
    await t.check("ko: what openDCIM has", has.includes("데이터 센터 2곳") && has.includes("캐비닛 6개") && has.includes("장비 19대"), has);
    await p.keyboard.press("Escape");
    await s.waitFor({ state: "detached" });
  });

  await t.step("delete the kept openDCIM", async () => {
    await page.getByRole("button", { name: "Import from openDCIM" }).click();
    await sheet.waitFor();
    await sheet.getByRole("button", { name: "Delete" }).click();
    const dialog = page.getByRole("alertdialog");
    await dialog.getByRole("button", { name: "Delete" }).click();
    await dialog.waitFor({ state: "detached" });
    const left = (await api.get("/opendcims")).total;
    const devices = (await api.get("/devices?q=NRTH")).total;
    await t.check("delete: the openDCIM goes, what came from it stays", left === 0 && devices > 0, `${left} kept, ${devices} devices`);
    await closed();
  });
  od.close();
}
