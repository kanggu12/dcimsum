// The first run under a path of a name that other programs share (https://example.com/dcim): its steps, and the way out of it
// into a page of the app, which is the first address that the wizard itself writes. The room is made without racks on purpose.
import { password, waitFor } from "./lib.mjs";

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
    await page.getByLabel("Rows", { exact: true }).fill("0");
    await page.getByLabel("Width").fill("3");
    await page.getByLabel("Depth").fill("3");
    // It is made and the answer is lost: the step says so, knows the room, and goes on.
    await page.route("**/api/v1/rooms", async (r) => (r.request().method() === "POST" ? (await r.fetch(), r.abort()) : r.fallback()));
    await press("Create room");
    await page.locator(".dot-bad").first().waitFor();
    await page.unroute("**/api/v1/rooms");
    await page.getByRole("button", { name: "Next" }).and(page.locator(":enabled")).click();
    await page.getByText("There are no racks to feed yet.").waitFor();
    // Gone back to, it is as it was wanted, and Enter goes on.
    await press("Back");
    const rows = page.getByLabel("Rows", { exact: true });
    await rows.waitFor();
    const [many, wrong, way] = [await rows.inputValue(), await page.locator("[role=alert]").count(), await page.locator(".btn-primary").innerText()];
    await rows.press("Enter");
    await waitFor(async () => (await rows.count()) === 0);
    const list = await page.locator("ol li").nth(3).innerText();
    await t.check("wizard: a room made without racks is gone back to as it was wanted", many === "0" && !wrong && way === "Next" && /0 racks/.test(list), `${many} rows, ${wrong} errors, "${way}", ${list.replace(/\s+/g, " ")}`);
    await press("Next");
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
