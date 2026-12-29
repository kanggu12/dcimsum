// The first run under a path of a name that other programs share (https://example.com/dcim): its steps, and the way out of it
// into a page of the app, which is the first address that the wizard itself writes.
import { password } from "./lib.mjs";

export const fresh = true;

export default async function (t) {
  const code = t.server.setupCode();
  await t.server.stop();
  await t.server.start({ env: { DCIMSUM_PUBLIC_URL: `${t.base}/dcim` } });
  const { page } = await t.open(null, `/dcim/setup?code=${code}`);
  const press = (name) => page.getByRole("button", { name, exact: true }).last().click();

  await t.step("through the steps", async () => {
    await page.getByLabel("Password", { exact: true }).fill(password);
    await page.getByLabel("Confirm password").fill(password);
    await press("Create admin");
    await page.getByLabel("Name of this installation").fill("North campus");
    await press("Next");
    await page.getByRole("radio", { name: /Draw a new server room/ }).waitFor();
    await press("Next");
    await page.getByRole("button", { name: "Create room" }).waitFor();
    await press("Skip");
    await page.getByLabel("User name").first().waitFor();
    await press("Skip");
    await page.getByLabel("Targets", { exact: true }).waitFor();
    await press("Skip");
    await page.getByRole("button", { name: "Open dcimsum" }).waitFor();
  });

  await t.step("into the app", async () => {
    await page.getByRole("button", { name: /Draw|plan/i }).last().click();
    await page.locator("main h1").first().waitFor();
    const at = new URL(page.url()).pathname;
    await page.reload();
    await page.locator("main h1").first().waitFor();
    const again = new URL(page.url()).pathname;
    await t.check("wizard under a path: the way out stays below it, and the page is there after a reload", at.startsWith("/dcim/plan") && again === at, `${at}, then ${again}`);
    await t.check("wizard under a path: no error in the page", page.errors.length === 0, page.errors.join(" | "));
  });
}
