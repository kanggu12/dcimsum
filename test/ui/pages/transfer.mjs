// Import and export: the tiles, the spreadsheet wizard at each step, and a dcimsum file with a
// problem in it. Nothing is imported for real (only checked), so the other areas' data stays.

// A sheet as people keep one: Korean headers, host names as the names, racks that do not exist yet.
const csv = [
  "호스트명,랙,U 위치,높이,IP,BMC IP,제조사,모델,시리얼",
  "lab-cn01,C01,30,1,203.0.113.01,198.51.100.201,Supermicro,SYS-1029U,S1029-0201",
  "lab-cn02,C01,31,1,203.0.113.02,198.51.100.202,Supermicro,SYS-1029U,S1029-0202",
  "lab-gpu01,C02,10,4,203.0.113.11,198.51.100.211,Dell,PowerEdge XE9680,XE-0211",
  "lab-gpu02,C02,14,4,203.0.113.12,198.51.100.212,Dell,PowerEdge XE9680,XE-0212",
  "lab-stor01,C01,20,2,203.0.113.20,,NetApp,AFF A250,NA-0220",
  "lab-sw01,C01,42,1,203.0.113.00,,Arista,DCS-7050,AR-0200",
].join("\n");

// A dcimsum file that names a room no one has.
const doc = JSON.stringify({
  format: "dcimsum",
  version: 1,
  racks: [{ name: "Z01", site: "Main campus", room: "Hall Z", height_u: 42 }],
  devices: [{ name: "edge01", kind: "server", rack: "Z01", position_u: 10, height_u: 1 }],
});

export async function run({ page, base, width, ko, shot }) {
  await page.goto(base + "/import");
  await page.locator("main h1").waitFor();
  await shot("import");
  if (width < 1000) {
    // The wizard at a phone's width: the columns step is the narrowest fit.
    await page.getByRole("button", { name: ko ? "스프레드시트 가져오기" : "Import a spreadsheet" }).click();
    await page.locator("aside input[type=file]").setInputFiles({ name: "devices.csv", mimeType: "text/csv", buffer: Buffer.from(csv) });
    await page.locator("aside table").waitFor();
    await shot("import-columns");
    await page.keyboard.press("Escape");
    return;
  }
  await page.getByRole("button", { name: ko ? "스프레드시트 가져오기" : "Import a spreadsheet" }).click();
  await shot("import-pick");
  await page.locator("aside input[type=file]").setInputFiles({ name: "devices.csv", mimeType: "text/csv", buffer: Buffer.from(csv) });
  await page.locator("aside table").waitFor();
  await shot("import-columns");
  await page.getByRole("button", { name: ko ? "다음" : "Next" }).click();
  await page.getByRole("button", { name: ko ? "확인" : "Check" }).click();
  await page.locator("aside .dot").first().waitFor();
  await shot("import-problems");
  // The racks are to be made, in Hall B.
  await page.getByRole("switch").click();
  await page.getByLabel(ko ? "랙이 있는 전산실" : "Room of the racks").click();
  await page.getByRole("option", { name: /Hall B/ }).click();
  await page.getByRole("button", { name: ko ? "확인" : "Check" }).click();
  await page.waitForTimeout(400);
  await shot("import-ready");
  await page.keyboard.press("Escape");

  await page.getByRole("button", { name: ko ? "파일 가져오기" : "Import a file" }).click();
  await page.locator("aside input[type=file]").setInputFiles({ name: "edge.json", mimeType: "application/json", buffer: Buffer.from(doc) });
  await page.getByRole("button", { name: ko ? "확인" : "Check" }).click();
  // The outcome, or the note that says why there is none.
  await page.locator("aside .dot, aside [role=alert]").first().waitFor();
  await shot("import-file");
  await page.keyboard.press("Escape");

  // A NetBox: the page's server has none to reach, so the answer is made up here, in the shape
  // the server gives, and the browser receives it in place of a real read.
  let reads = 0;
  await page.route(/\/api\/v1\/import\/netbox$/, (route) => {
    reads++;
    const body = JSON.parse(route.request().postData() || "{}");
    const skip = !!body.skip_problems;
    const problems = [
      { entity: "device", key: "device (no name) (id 51)", field: "name", code: "required", message: "NetBox has no name for this device" },
      { entity: "cable", key: "cable #12 (id 12)", code: "invalid", message: "one end is a circuit termination, which dcimsum does not keep" },
    ];
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        netbox_version: "4.7.7",
        read: { sites: 3, locations: 4, racks: 12, device_roles: 6, device_types: 9, devices: 64, cables: 80, prefixes: 14, ip_addresses: 120 },
        left_out: skip ? problems : [],
        notes: [{ key: "device lab-shelf01 (id 77)", message: "it sits at unit 2.5, so it takes units 2 and 3" }],
        result: {
          applied: false,
          dry_run: true,
          counts: { site: { created: 3 }, room: { created: 4 }, rack: { created: 12 }, device: { created: skip ? 63 : 64 }, cable: { created: skip ? 79 : 80 } },
          problems: skip ? [] : problems,
        },
      }),
    });
  });
  await page.getByRole("button", { name: ko ? "NetBox 읽기" : "Read a NetBox" }).click();
  await page.getByLabel(ko ? "주소" : "Address").fill("https://netbox.example.net");
  await page.getByLabel(ko ? "API 토큰" : "API token").fill("nbt_example");
  await shot("import-netbox");
  await page.getByRole("button", { name: ko ? "읽기" : "Read", exact: true }).click();
  await page.locator("aside .dot").first().waitFor();
  await shot("import-netbox-problems");
  await page.getByRole("switch").nth(1).click();
  await page.getByRole("button", { name: ko ? "확인" : "Check" }).click();
  await page.waitForTimeout(300);
  await page.locator("aside summary").first().click();
  await shot("import-netbox-ready");
  await page.keyboard.press("Escape");
  await page.unroute(/\/api\/v1\/import\/netbox$/);
  if (reads !== 2) throw new Error(`NetBox read ${reads} times, not 2`);
}
