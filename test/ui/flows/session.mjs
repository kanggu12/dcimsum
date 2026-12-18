// Signing out, and pages that keep up with what others change (the server's events).
import { device, place, sleep, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { room } = await place(api);
  const d = await api.post("/devices", device("web-01", { host_ip: "192.0.2.10" }));
  await user(api, "vic", "viewer");

  // Signing out shows the sign-in page at once, from any page.
  for (const path of ["/", "/devices", `/devices/${d.id}`]) {
    await t.step(`sign out from ${path}`, async () => {
      const { page } = await t.open("admin", path);
      await page.locator("main h1").first().waitFor();
      await page.getByRole("button", { name: "Your account" }).click();
      await page.getByRole("button", { name: "Sign out" }).click();
      const shown = await waitFor(() => page.getByRole("heading", { name: "Sign in" }).isVisible(), 3000);
      await t.check(`signing out from ${path} shows the sign-in page`, shown);
    });
  }

  // A credential rule that starts to apply to an open device page shows there.
  await t.step("device credentials", async () => {
    const { page } = await t.open("admin", `/devices/${d.id}`);
    await page.getByText("Credentials", { exact: true }).waitFor();
    await sleep(500);
    const cred = await api.post("/credentials", { name: "root-pw", kind: "ssh_password", username: "root", secret: "s3cret-pass", description: "", sudo: "none", passphrase: "" });
    await api.post("/credential-rules", { credential_id: cred.id, purpose: "ssh", match: "all", value: "", priority: 100 });
    const shown = await waitFor(() => page.getByText("root-pw").first().isVisible(), 3000);
    await t.check("a new credential rule shows on an open device page", shown);
  });

  // A move of a room object saved by someone else is fetched by an open plan.
  await t.step("room objects", async () => {
    const obj = await api.post("/room-objects", { room_id: room.id, kind: "column", label: "C1", x_mm: 3000, y_mm: 3000, w_mm: 600, d_mm: 600, rotation: 0 });
    const { page } = await t.open("vic", `/plan/${room.id}`);
    await page.locator("svg").first().waitFor();
    await sleep(800);
    let fetched = 0;
    page.on("request", (r) => {
      if (r.url().includes("/api/v1/room-objects")) fetched++;
    });
    await api.post(`/rooms/${room.id}/layout`, { moves: [{ entity: "room_object", id: obj.id, version: obj.version, x_mm: 1200, y_mm: 4200, rotation: 0 }] });
    await waitFor(() => fetched > 0, 3000);
    await t.check("an open plan fetches the room objects again after a saved move", fetched > 0, `${fetched} fetches`);
  });

  // A new password revokes the person's tokens: the tokens tab shows them revoked.
  await t.step("tokens after a new password", async () => {
    await api.post("/tokens", { name: "script-1", scope: "viewer", expires_days: 30 });
    const { page } = await t.open("admin", "/account/tokens");
    await page.getByText("script-1").waitFor();
    await page.getByRole("link", { name: "Profile" }).click();
    await page.getByLabel("Current password").fill(t.password);
    await page.getByLabel("New password").fill("a brand new password");
    await page.getByLabel("Password again").fill("a brand new password");
    await page.getByRole("button", { name: "Change password" }).click();
    await page.getByText("Password changed").waitFor();
    await page.getByRole("link", { name: "API tokens" }).click();
    const row = page.locator("tr").filter({ hasText: "script-1" });
    await row.waitFor();
    const revoked = await waitFor(async () => !(await row.getByRole("button", { name: "Revoke" }).isVisible().catch(() => false)), 3000);
    await t.check("the tokens tab shows the tokens a new password revoked", revoked, (await row.innerText()).replace(/\s+/g, " "));
  });
}
