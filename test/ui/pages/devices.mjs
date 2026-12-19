// The front page, the device list, its quick look, selection, the add form and search.
export async function run({ page, base, width, ko, shot }) {
  await page.goto(base + "/");
  await page.locator("main h1").waitFor();
  // The racks nearest full come from a list of their own: the picture waits for it.
  await page.getByText(ko ? "가장 찬 랙" : "Fullest racks").waitFor();
  await shot("overview", true);
  // With the example data in, the head says so and leads to where it is removed.
  const example = "**/api/v1/example";
  await page.route(example, (r) => r.fulfill({ json: { applied: false, counts: { device: { created: 0, deleted: 40, skipped: 0, updated: 0 } }, problems: [] } }));
  await page.goto(base + "/");
  await page.getByText(ko ? "예시 데이터가 들어 있습니다." : "This dcimsum holds the example data.").waitFor();
  await shot("overview-example");
  await page.unroute(example);
  await page.goto(base + "/devices");
  await page.locator("table tbody tr").first().waitFor();
  await shot("devices");
  await page.getByRole("button", { name: ko ? "파일로 받기" : "Download" }).click();
  await page.getByRole("dialog").waitFor();
  await shot("devices-file");
  await page.keyboard.press("Escape");
  if (width < 640) {
    // On a phone the filters are a button that opens them in a sheet.
    await page.getByRole("button", { name: ko ? "거르기" : "Filters", exact: true }).click();
    await page.getByRole("dialog").waitFor();
    await shot("devices-filters");
    await page.keyboard.press("Escape");
  }
  if (width < 1000) return;
  await page.locator("table tbody tr").nth(3).click();
  await shot("devices-peek");
  await page.keyboard.press("Escape");
  const boxes = page.locator("table tbody tr input[type=checkbox]");
  await boxes.nth(1).check();
  await boxes.nth(2).check();
  await shot("devices-selected");
  await boxes.nth(1).uncheck();
  await boxes.nth(2).uncheck();
  await page.getByRole("button", { name: ko ? "장비 추가" : "Add device" }).first().click();
  await shot("devices-add");
  await page.keyboard.press("Escape");
  await page.keyboard.press("/");
  await page.keyboard.type("gpu0");
  await shot("search");
  await page.keyboard.press("Escape");
}
