// The pages as they come up in a window: a part at a time and as many rows as there is room for, the dashboard as high as the
// window, and the screen on a wall. The other pages here are photographed with all of their parts.
export async function run({ page, base, ids, width, shot }) {
  const parts = (v, rows) => page.evaluate(([v, rows]) => (localStorage.setItem("dcimsum.parts", v), localStorage.setItem("dcimsum.rows", rows)), [v, rows]);
  const go = async (path) => {
    await page.goto(base + path);
    await page.locator("main h1").first().waitFor();
    await page.locator("main .panel").first().waitFor();
  };
  await go("/");
  await parts("one", "fit");
  await shot("fitted-dashboard", true);
  await go("/?view=detail");
  await shot("fitted-dashboard-detail", true);
  const { items } = await (await page.request.get(`${base}/api/v1/devices?limit=1&q=gpu`)).json();
  const seen = items[0];
  for (const tab of ["", "/hardware", "/software", "/network", "/bmc"]) {
    await go(`/devices/${seen.id}${tab}`);
    await shot(`fitted-device${tab.replace("/", "-")}`, true);
  }
  await go(`/racks/${ids.racks[0]}`);
  await shot("fitted-rack", true);
  for (const [name, path] of [["devices", "/devices"], ["cables", "/cables"], ["issues", "/issues"], ["audit", "/audit"]]) {
    await go(path);
    await page.locator("main tbody tr").first().waitFor();
    await shot(`fitted-${name}`, true);
  }
  if (width >= 1000)
    for (const show of ["all", "rooms", "monitor", "power"]) {
      await page.goto(`${base}/display?show=${show}`);
      await page.locator("[data-display] .panel, [data-display] section").first().waitFor();
      await shot(`fitted-display-${show}`);
    }
  await page.goto(base + "/");
  await page.locator("main h1").first().waitFor();
  await parts("all", "50");
}
