// Imports: what was checked is what is imported, a file over the size limit says so, and the
// problems found are said in the page's language.
import { password, sleep } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { page } = await t.open("admin", "/import");
  const sheet = page.locator("aside[role=dialog]");
  const csv = (name, text) => ({ name, mimeType: "text/csv", buffer: Buffer.from(text) });

  // A check of one file does not let another file in unchecked.
  await t.step("spreadsheet: another file after a check", async () => {
    await page.getByRole("button", { name: "Import a spreadsheet" }).click();
    await sheet.locator("input[type=file]").setInputFiles(csv("a.csv", "name\nalpha-1\n"));
    await sheet.getByRole("button", { name: "Next" }).click();
    // The step reviews by itself: it was called Review, and wanted one more press on Review.
    await sheet.getByText("No errors. Choose Import to save.").waitFor();
    await t.check("spreadsheet: the review comes with its step", (await sheet.getByRole("button", { name: "Review", exact: true }).count()) === 0);
    await sheet.getByRole("button", { name: "Back" }).click();
    await sheet.getByRole("button", { name: "Back" }).click();
    await sheet.locator("input[type=file]").setInputFiles(csv("b.csv", "name\nbeta-1\nbeta-2\n"));
    await sheet.getByRole("button", { name: "Next" }).waitFor();
    // The answer of the second file's review is held back, as from a slow server.
    let go;
    const held = new Promise((r) => (go = r));
    await page.route("**/api/v1/import/table", async (route) => {
      await held;
      await route.continue().catch(() => {});
    });
    await sheet.getByRole("button", { name: "Next" }).click();
    await sleep(300);
    const on = await sheet.getByRole("button", { name: "Import", exact: true }).isEnabled();
    await t.check("spreadsheet: Import is off for a file not checked yet", !on);
    go();
    await page.unroute("**/api/v1/import/table");
    if (on) await sheet.getByRole("button", { name: "Import", exact: true }).click();
    await sleep(800);
    const stored = (await api.get("/devices?q=beta")).total;
    await t.check("spreadsheet: nothing of the unchecked file is stored", stored === 0, `${stored} devices stored`);
    await page.keyboard.press("Escape");
    await sheet.waitFor({ state: "hidden" });
  });

  // What cannot be read of a sheet and what the installation refuses are both said by their rows, down the sheet.
  await t.step("spreadsheet: every problem has its row", async () => {
    await page.getByRole("button", { name: "Import a spreadsheet" }).click();
    await sheet.locator("input[type=file]").setInputFiles(csv("c.csv", "name,rack,u,kind\ngamma-1,NOWHERE,1,\ngamma-2,,,\ngamma-2,,,\ngamma-3,,,nonsense\n"));
    await sheet.getByRole("button", { name: "Next" }).click();
    const rows = sheet.locator("table", { has: page.getByRole("columnheader", { name: "Location" }) }).locator("tbody tr td:first-child > div:first-child");
    await rows.first().waitFor();
    const said = await rows.allInnerTexts();
    await t.check("spreadsheet: a problem is on its row, from the top down", said.join("; ") === "Row 2; Row 3, Row 4; Row 5", said.join("; "));
    await page.keyboard.press("Escape");
    await page.getByRole("alertdialog").getByRole("button", { name: "Leave" }).click({ timeout: 1500 }).catch(() => {});
    await sheet.waitFor({ state: "hidden" });
  });

  await t.step("dcimsum file: another file after a check", async () => {
    const json = (name, sites) => ({ name, mimeType: "application/json", buffer: Buffer.from(JSON.stringify({ format: "dcimsum", version: 1, sites: sites.map((n) => ({ name: n })) })) });
    await page.getByRole("button", { name: "Import a file" }).click();
    await sheet.locator("input[type=file]").setInputFiles(json("a.json", ["F1"]));
    await sheet.getByText("No errors. Choose Import to save.").waitFor();
    await sheet.getByRole("button", { name: "Back" }).click();
    let go;
    const held = new Promise((r) => (go = r));
    await page.route(/\/api\/v1\/import\?/, async (route) => {
      await held;
      await route.continue().catch(() => {});
    });
    await sheet.locator("input[type=file]").setInputFiles(json("b.json", ["F2", "F3"]));
    await sleep(300);
    const on = await sheet.getByRole("button", { name: "Import", exact: true }).isEnabled();
    await t.check("dcimsum file: Import is off for a file not checked yet", !on);
    go();
    await page.unroute(/\/api\/v1\/import\?/);
    await page.keyboard.press("Escape");
    await sheet.waitFor({ state: "hidden" });
  });

  // A NetBox that cannot be read is said in the page's words; the server's English, which names
  // what went wrong, opens under them on demand.
  await t.step("netbox: an address that does not answer", async () => {
    await page.getByRole("button", { name: "Import from NetBox" }).click();
    await sheet.getByLabel("NetBox address", { exact: true }).fill("http://127.0.0.1:9");
    await sheet.getByLabel("API token", { exact: true }).fill("not-a-token");
    await sheet.getByRole("button", { name: "Load", exact: true }).click();
    await sheet.locator(".error-text").first().waitFor({ timeout: 15000 });
    const said = await sheet.locator(".error-text").first().innerText();
    await t.check("netbox: an address that does not answer is said in the page's words", said === "NetBox could not be read at this address.", `"${said.slice(0, 90)}"`);
    const why = sheet.locator("details", { hasText: "Server message" }).first();
    const shut = !(await why.locator("p").isVisible());
    await why.locator("summary").click();
    const told = await why.locator("p").innerText();
    await t.check("netbox: and why opens under them, in the server's words", shut && told.includes("127.0.0.1"), `"${told.slice(0, 90)}"`);
    await t.check("netbox: the token can be shown, and the sheet has a Cancel", (await sheet.getByRole("button", { name: "Show the password" }).count()) === 1 && (await sheet.getByRole("button", { name: "Cancel" }).count()) === 1);
    await page.keyboard.press("Escape");
    const leave = page.getByRole("alertdialog").getByRole("button", { name: "Leave" });
    if (await leave.isVisible().catch(() => false)) await leave.click();
    await sheet.waitFor({ state: "hidden" });
  });

  // Problems on a Korean page: a site with no name is not said to be a row with no device name,
  // and what NetBox could not give is named in Korean, with the server's words on where it is in
  // NetBox kept under it. The NetBox answer is made up, in the shape internal/importer/netbox.go
  // gives it: the page's server has no NetBox to read.
  await t.step("problems in Korean", async () => {
    await api.post("/users", { username: "kora", display_name: "", password, role: "admin", locale: "ko" });
    const { page: p } = await t.open("kora", "/import");
    const s = p.locator("aside[role=dialog]");
    await p.getByRole("button", { name: "파일 가져오기" }).click();
    const file = { format: "dcimsum", version: 1, sites: [{ name: "" }] };
    await s.locator("input[type=file]").setInputFiles({ name: "nameless.json", mimeType: "application/json", buffer: Buffer.from(JSON.stringify(file)) });
    const found = s.locator("table").filter({ has: p.locator("th", { hasText: "위치" }) });
    await found.waitFor();
    const site = await found.locator("tbody").innerText();
    await t.check("file: a site with no name is said to have no name", site.includes("이름이 없습니다.") && !site.includes("별명"), `"${site.replace(/\n/g, " | ")}"`);
    await p.keyboard.press("Escape");
    await s.waitFor({ state: "hidden" });

    // A sheet that names a rack that is not there, on two rows, and one device twice: each thing
    // wrong once, with its value and the rows it is on, and the numbers of the rows in words.
    await p.getByRole("button", { name: "스프레드시트 가져오기" }).click();
    await s.locator("input[type=file]").setInputFiles(csv("c.csv", "name,rack,position_u\ngpu-1,C01,1\ngpu-2,C01,3\ngpu-3,,\ngpu-3,,\n"));
    await s.getByRole("button", { name: "다음" }).click();
    await found.waitFor();
    const sheetRows = await found.locator("tbody tr").allInnerTexts();
    const twice = sheetRows.find((r) => r.includes("gpu-3")) ?? "";
    await t.check("spreadsheet: a name given twice is said once for each row, in words", twice.includes("4행") && twice.includes("5행") && !/row \d/i.test(sheetRows.join(" ")), sheetRows.join(" / ").replace(/\n/g, " | "));
    await s.getByRole("button", { name: "이전" }).click();
    await s.getByRole("button", { name: "이전" }).click();
    await s.locator("input[type=file]").setInputFiles(csv("d.csv", "name,rack,position_u\ngpu-1,C01,1\ngpu-2,C01,3\n"));
    await s.getByRole("button", { name: "다음" }).click();
    await found.waitFor();
    const gone = await found.locator("tbody tr").allInnerTexts();
    await t.check("spreadsheet: a rack that is not there is named, once for its two rows", gone.length === 1 && gone[0].includes("C01") && gone[0].includes("2행, 3행"), gone.join(" / ").replace(/\n/g, " | "));
    await p.keyboard.press("Escape");
    await s.waitFor({ state: "hidden" });

    const problems = [
      { entity: "netbox", key: "device (id 51)", field: "name", code: "invalid", message: "it has no name, and dcimsum knows devices by name; name it in NetBox (it is a PowerEdge R650 in rack A03, unit 12 at North campus)" },
      { entity: "netbox", key: "cable (id 14)", field: "b_terminations", code: "not_found", message: "side B is on device id 51, which is not carried over: it has no name" },
      { entity: "netbox", key: "cable WAN-2 (id 12)", field: "a_terminations", code: "invalid", message: "side A is circuit termination CID-4410: Termination A, and dcimsum keeps cables between interfaces, front ports and rear ports of devices" },
    ];
    await p.route(/\/api\/v1\/import\/netbox$/, (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          netbox_version: "4.7.7",
          read: { sites: 1, locations: 1, racks: 1, device_roles: 1, device_types: 1, devices: 2, cables: 1, prefixes: 0, ip_addresses: 0 },
          left_out: [],
          notes: [{ key: "rack A03 (id 3)", message: "NetBox numbers its units from 0 and dcimsum from 1: unit 0 is unit 1, and every device is -1 lower in the numbering" }],
          result: { applied: false, dry_run: true, counts: { site: { created: 1 } }, problems },
        }),
      }),
    );
    await p.getByRole("button", { name: "NetBox에서 가져오기" }).click();
    await s.getByLabel("NetBox 주소", { exact: true }).fill("https://netbox.example.net");
    await s.getByLabel("API 토큰", { exact: true }).fill("nbt_example");
    await s.getByRole("button", { name: "불러오기", exact: true }).click();
    // The table of problems, under the counts.
    const table = s.locator("table").filter({ has: p.locator("th", { hasText: "위치" }) });
    await table.waitFor();
    // The server's sentences are closed at first, and open one by one.
    const closed = await table.locator("tbody details p").first().isVisible();
    for (const d of await table.locator("tbody details summary").all()) await d.click();
    const nb = await table.locator("tbody").innerText();
    await t.check("netbox: the server's English is closed until asked for", !closed && nb.includes("서버 메시지"));
    await t.check(
      "netbox: what NetBox could not give is named in Korean, with where it is in NetBox",
      nb.includes("장비 (id 51)") &&
        nb.includes("NetBox에서 별명이 비어 있습니다.") &&
        nb.includes("PowerEdge R650 in rack A03") &&
        nb.includes("케이블 (id 14)") &&
        nb.includes("B단") &&
        nb.includes("이 항목도 제외됩니다") &&
        nb.includes("which is not carried over: it has no name") &&
        nb.includes("케이블 WAN-2 (id 12)") &&
        nb.includes("circuit termination CID-4410") &&
        !/device \(id|cable |_terminations|별명이 없습니다|찾을 수 없습니다|너무 길거나/.test(nb),
      `"${nb.replace(/\n/g, " | ")}"`,
    );
    const changed = s.locator("details", { hasText: "변환해서 가져오는 항목" });
    await changed.locator("summary").click();
    const notes = await changed.innerText();
    await t.check("netbox: a thing carried over with a change is named in Korean", notes.includes("랙 A03 (id 3)") && !notes.includes("rack A03"), `"${notes.replace(/\n/g, " | ")}"`);
    await p.context().close();
  });

  // A list as people keep it: the address of management beside iLO's own, units from one to another,
  // columns nothing reads, and rows that cannot come over among those that can.
  await t.step("spreadsheet: a server list with everything in it", async () => {
    if (!(await api.get("/rooms")).items.length) {
      const site = await api.post("/sites", { name: "Sheet site" });
      await api.post("/rooms", { site_id: site.id, name: "Sheet hall", width_mm: 9000, depth_mm: 1900 });
    }
    const room = (await api.get("/rooms")).items.at(-1);
    const rows = ["장비명,랙,유닛,관리IP,iLO IP,PDU-A,담당자", "sheet-1,SH1,14-15,192.0.2.71,198.51.100.71,3,kim", "sheet-2,SH1,맨 위,192.0.2.72,,,", "sheet-3,SH1,15,192.0.2.73,,,"];
    await page.getByRole("button", { name: "Import a spreadsheet" }).click();
    await sheet.locator("input[type=file]").setInputFiles(csv("servers.csv", rows.join("\n")));
    await sheet.locator("table").waitFor();
    await t.check("spreadsheet: the columns that nothing reads are said", (await sheet.getByText(/^Columns not imported:/).innerText()) === "Columns not imported: PDU-A, 담당자", await sheet.getByText(/^Columns not imported:/).innerText().catch(() => "none"));
    await sheet.getByRole("button", { name: "Next" }).click();
    await sheet.getByRole("switch", { name: /Add missing racks/ }).click();
    await sheet.getByLabel("Room of the racks").click();
    await page.getByRole("option", { name: room.name }).first().click();
    await sheet.getByText("2 things to put right.").waitFor();
    const wrong = await sheet.innerText();
    await t.check("spreadsheet: what is wrong with a unit is said as that", wrong.includes("This is not a unit number.") && !wrong.includes("out of range"), wrong.slice(-400).replace(/\n+/g, " | "));
    await sheet.getByRole("switch", { name: /Skip what cannot be imported/ }).click();
    await sheet.getByText("2 items skipped").waitFor();
    // One device, and the rack that it needs.
    await sheet.getByText("Skipped: 2. Choose Import to save.").waitFor();
    const grown = await sheet.getByText(/^Room enlarged for the new racks:/).innerText().catch(() => "");
    await t.check("spreadsheet: a room made larger says from what to what", new RegExp(`${room.name} \\(.+ → .+\\)$`).test(grown), grown);
    await sheet.getByRole("button", { name: "Import", exact: true }).click();
    await sheet.getByRole("button", { name: "Done" }).waitFor();
    const d = (await api.get("/devices?q=sheet-")).items;
    await t.check(
      "spreadsheet: the row that is right is in, with both addresses, its unit and its height",
      d.length === 1 && d[0].host_ip === "192.0.2.71" && d[0].bmc_address === "198.51.100.71" && d[0].position_u === 14 && d[0].height_u === 2,
      JSON.stringify(d.map((x) => [x.name, x.host_ip, x.bmc_address, x.position_u, x.height_u])),
    );
    await sheet.getByRole("button", { name: "Done" }).click();
    await sheet.waitFor({ state: "hidden" });
  });

  // With several sites the rooms that a sheet names, and that are to be made, go to the one that is chosen for them.
  await t.step("spreadsheet: the site of the rooms to make", async () => {
    const names = (await api.get("/sites")).items.map((x) => x.name);
    for (const name of ["Sheet north", "Sheet south"]) if (!names.includes(name)) await api.post("/sites", { name });
    await page.getByRole("button", { name: "Import a spreadsheet" }).click();
    await sheet.locator("input[type=file]").setInputFiles(csv("rooms.csv", "name,room,rack,mounted on\nroomed-1,New hall,N1,2024-03-01\n"));
    await sheet.locator("table").waitFor();
    await t.check("spreadsheet: a day under Mounted on is not a face", (await sheet.getByText(/^Columns not imported:/).innerText()) === "Columns not imported: mounted on");
    await sheet.getByRole("button", { name: "Next" }).click();
    const where = sheet.getByLabel("Site of the new rooms");
    await sheet.getByRole("switch", { name: /Add missing racks/ }).waitFor();
    await t.check("spreadsheet: no site is asked for while no room is to be made", (await where.count()) === 0);
    await sheet.getByRole("switch", { name: /Add missing racks/ }).click();
    await where.click();
    await page.getByRole("option", { name: "Sheet south" }).click();
    await sheet.getByText("No errors. Choose Import to save.").waitFor();
    await sheet.getByRole("button", { name: "Import", exact: true }).click();
    await sheet.getByRole("button", { name: "Done" }).click();
    await sheet.waitFor({ state: "hidden" });
    const room = (await api.get("/rooms")).items.find((r) => r.name === "New hall");
    await t.check("spreadsheet: the new room is in the site that was chosen", room?.site_name === "Sheet south", JSON.stringify(room?.site_name));
  });

  // With nothing left to bring in the review says so and why, and there is nothing to press: it said that there were no
  // errors, and then that the import was complete.
  await t.step("spreadsheet: every row left out", async () => {
    await page.getByRole("button", { name: "Import a spreadsheet" }).click();
    await sheet.locator("input[type=file]").setInputFiles(csv("none.csv", "name,rack\nnone-1,NOWHERE-1\nnone-2,NOWHERE-2\n"));
    await sheet.getByRole("button", { name: "Next" }).click();
    await sheet.getByText("2 things to put right.").waitFor();
    await sheet.getByRole("switch", { name: /Skip what cannot be imported/ }).click();
    await sheet.getByText("Nothing to add or change.").waitFor();
    const text = (await sheet.innerText()).replace(/\n+/g, " | ");
    await t.check("spreadsheet: with every row left out nothing is promised, and why is open", !text.includes("No errors") && text.includes("NOWHERE-1") && (await sheet.getByRole("button", { name: "Import", exact: true }).isDisabled()), text.slice(-300));
    await sheet.getByRole("button", { name: "Close" }).click();
    await sheet.waitFor({ state: "hidden" });
  });

  // A file over the limit says it is too large, not that the page is out of date.
  await t.step("spreadsheet: too large", async () => {
    await page.getByRole("button", { name: "Import a spreadsheet" }).click();
    const big = "name\n" + "server-name-0000000000,192.0.2.1,abcdefghijklmnopqrstuvwxyz\n".repeat(420000);
    let sent = 0;
    page.on("request", (r) => (sent += r.url().includes("/import/table") ? 1 : 0));
    await sheet.locator("input[type=file]").setInputFiles(csv("big.csv", big));
    const said = await sheet.locator("[role=alert]").innerText({ timeout: 10000 }).catch(() => "");
    await t.check("spreadsheet: a file over the limit is said to be too large, and is not sent", sent === 0 && /too large/i.test(said), `${sent} requests, "${said}"`);
    // What a page did not see to be too large is still told by the server, also to a browser that sends the whole
    // body before it reads an answer.
    const status = await page.evaluate(async () => {
      const file = "a".repeat(25 << 20);
      const me = await fetch("/api/v1/auth/me").then((r) => r.json());
      const headers = { "Content-Type": "application/json", "X-CSRF-Token": me.csrf };
      return fetch("/api/v1/import/table", { method: "POST", headers, body: JSON.stringify({ filename: "a.csv", file }) }).then((r) => r.status, String);
    });
    await t.check("spreadsheet: and the server's refusal arrives", status === 413, String(status));
  });
}
