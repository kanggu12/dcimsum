// An installation started with the example data: the overview says it is there, and stops
// saying so once another admin has removed it, without a reload.
import { Api, password, waitFor } from "./lib.mjs";

// The first run is made through the API here, with the example as the start.
export const fresh = true;

export default async function (t) {
  const r = await fetch(t.base + "/api/v1/setup/admin", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code: t.server.setupCode(), username: "admin", display_name: "", password, locale: "en" }),
  });
  if (!r.ok) throw new Error(`setup admin: ${r.status}`);
  const api = new Api(t.base, r.headers.getSetCookie()[0].split(";")[0], (await r.json()).csrf);
  await api.put("/setup/install", { name: "Test", timezone: "UTC" });
  await api.post("/setup/finish", { start: "example" });

  await t.step("example note", async () => {
    const { page } = await t.open("admin", "/");
    await page.locator("main h1").first().waitFor();
    const note = page.getByText("This dcimsum holds the example data.");
    const before = await waitFor(() => note.isVisible(), 5000);
    // Removed by another session: the page hears of it by its events only.
    await api.post("/example/remove");
    const gone = await waitFor(async () => !(await note.isVisible()), 6000);
    await t.check("overview: the note about the example data goes once it is removed elsewhere", before && gone, `shown before=${before}, gone after=${gone}`);
  });
}
