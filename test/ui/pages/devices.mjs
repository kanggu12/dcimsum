// The front page, the device list, its quick look, selection, the add form and search.
export async function run({ page, base, width, ko, shot }) {
  await page.goto(base + "/");
  await page.locator("main h1").waitFor();
  await shot("overview", true);
  await page.goto(base + "/devices");
  await page.locator("table tbody tr").first().waitFor();
  await shot("devices");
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
