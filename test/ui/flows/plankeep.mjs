// What a plan keeps: the steps back over a save and over a rack's own form, a picture taken off,
// what was drawn when the session ends, and what is said when someone else deletes a rack that was
// moved here; and which values its fields take.
import { password, place, png, sleep, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { room, rack } = await place(api);
  const two = await api.post("/racks", { room_id: room.id, name: "RK2", x_mm: 1200, y_mm: 600, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" });
  const { page, ctx } = await t.open("admin", `/plan/${room.id}?edit=1`);
  page.setDefaultTimeout(8000);
  const panel = page.locator("aside");
  const dialog = page.getByRole("alertdialog");
  const sheet = page.getByRole("dialog");
  const at = async (x, y) => {
    const p = await page.locator("[data-paper]").boundingBox();
    return [p.x + (x * p.width) / 6000, p.y + (y * p.width) / 6000];
  };
  const ready = async () => {
    await page.locator("[data-paper]").waitFor();
    await sleep(900);
  };
  const racks = async () => (await api.get(`/racks?room_id=${room.id}`)).items;
  const said = async () => (await racks()).map((r) => `${r.name} ${r.x_mm} ${r.width_mm}`).join(", ");
  const save = async () => {
    await page.keyboard.press("Control+s");
    await waitFor(async () => (await page.getByText(/unsaved change/i).count()) === 0);
    await sleep(300);
  };
  const pick = async (x, y) => {
    await page.mouse.click(...(await at(x, y)));
    await sleep(200);
  };
  const field = async (label, text) => {
    await panel.getByLabel(label, { exact: true }).fill(text);
    await page.keyboard.press("Enter");
    await sleep(150);
  };
  await ready();

  await t.step("back over a save", async () => {
    await pick(1500, 1200);
    await page.keyboard.press("ArrowRight");
    await field("Width", "1,000 mm");
    await t.check("plankeep: a number is taken as people write it", (await panel.getByLabel("Width", { exact: true }).inputValue()) === "1000");
    await save();
    await t.check("plankeep: a move and a width are saved", (await said()) === "RK1 600 600, RK2 1500 1000", await said());
    await page.keyboard.press("Control+z");
    await page.keyboard.press("Control+z");
    await t.check("plankeep: what was saved can still be taken back", await waitFor(() => page.getByText("1 unsaved change").isVisible()));
    await save();
    await t.check("plankeep: and saved as it was", (await said()) === "RK1 600 600, RK2 1200 600", await said());
    await page.keyboard.press("Control+Shift+z");
    await page.keyboard.press("Control+Shift+z");
    await save();
    await t.check("plankeep: and done again", (await said()) === "RK1 600 600, RK2 1500 1000", await said());
    await pick(1900, 1200);
    await page.keyboard.press("Delete");
    await save();
    await t.check("plankeep: a rack is deleted", (await racks()).length === 1);
    await page.keyboard.press("Control+z");
    await save();
    await t.check("plankeep: and comes back as it was", (await said()) === "RK1 600 600, RK2 1500 1000", await said());
  });

  await t.step("a rack's own form", async () => {
    await pick(900, 1200);
    await field("Width", "800");
    await panel.getByRole("button", { name: /Height, status/ }).click();
    const width = sheet.getByLabel("Width", { exact: true });
    await t.check("plankeep: the form has what is drawn", (await width.inputValue()) === "800", await width.inputValue());
    await width.fill("5000");
    await t.check("plankeep: a value out of range is said at its field", (await sheet.getByText("Enter a number from 100 to 3,000.").isVisible()) && (await sheet.getByRole("button", { name: "Save" }).isDisabled()));
    await width.fill("700");
    await sheet.getByRole("button", { name: "Save" }).click();
    await waitFor(async () => (await racks()).some((r) => r.width_mm === 700));
    await sleep(500);
    await t.check("plankeep: the form's values are saved, and nothing waits", (await page.getByText(/unsaved change/i).count()) === 0, await said());
    await page.keyboard.press("Control+z");
    await sleep(200);
    await t.check("plankeep: undo goes back over the form", (await panel.getByLabel("Width", { exact: true }).inputValue()) === "800");
    await page.keyboard.press("Control+Shift+z");
  });

  await t.step("a rack only drawn", async () => {
    await page.keyboard.press("Escape");
    await page.keyboard.press("1");
    await sleep(200);
    await page.mouse.click(...(await at(3300, 4200)));
    await page.keyboard.press("Escape");
    await pick(3300, 4200);
    await panel.getByRole("button", { name: /Height, status/ }).click();
    await sheet.getByLabel("Height", { exact: true }).fill("150");
    await t.check("plankeep: so it is for one not saved yet", (await sheet.getByText("Enter a number from 1 to 100.").isVisible()) && (await sheet.getByRole("button", { name: "Apply" }).isDisabled()));
    await sheet.getByLabel("Height", { exact: true }).fill("24");
    await sheet.getByLabel("Power budget").fill("0");
    await sheet.getByRole("button", { name: "Apply" }).click();
    await save();
    const made = (await racks()).find((r) => r.height_u === 24);
    await t.check("plankeep: a budget of 0 is none, and it is saved", !!made && !made.power_budget_w, JSON.stringify(made?.power_budget_w));
    await pick(3300, 4200);
    await panel.getByRole("button", { name: "Add device" }).click();
    await t.check("plankeep: a device is added to the rack in hand from its panel", await waitFor(async () => (await sheet.innerText().catch(() => "")).includes(made.name)));
    await page.keyboard.press("Escape");
    // The keys are the sheet's until it has gone.
    await waitFor(async () => (await sheet.count()) === 0);
  });

  await t.step("a picture taken off", async () => {
    await page.keyboard.press("Escape");
    await api.put(`/rooms/${room.id}/picture`, { file: png(400, 400).toString("base64"), x_mm: 300, y_mm: 300, width_mm: 4000, opacity: 40 });
    await page.keyboard.press("i");
    await panel.getByRole("button", { name: "Remove" }).click();
    const there = async () => (await api.get(`/rooms/${room.id}`)).picture;
    await t.check("plankeep: the picture is taken off", await waitFor(async () => !(await there())));
    await panel.getByRole("button", { name: "Undo" }).click();
    const back = await waitFor(there);
    await t.check("plankeep: and put back where it lay", back?.x_mm === 300 && back?.width_mm === 4000 && back?.opacity === 40, JSON.stringify(back && [back.x_mm, back.width_mm, back.opacity]));
    await page.keyboard.press("Escape");
  });

  await t.step("deleted by someone else", async () => {
    await pick(1900, 1200);
    await page.keyboard.press("ArrowDown");
    const it = (await racks()).find((r) => r.name === "RK2");
    await api.del(`/racks/${it.id}`, it.version);
    await t.check("plankeep: a rack moved here and deleted elsewhere is named", await waitFor(() => page.getByText("Deleted by someone else, so your changes to them are gone: RK2").isVisible()));
  });

  await t.step("the session ends", async () => {
    await pick(900, 1200);
    await page.keyboard.press("ArrowDown");
    await ctx.clearCookies();
    await page.keyboard.press("Control+s");
    // Anything else the page asks in that moment is refused too, and brings the sign-in page itself.
    const user = page.getByLabel("User name");
    const told = await waitFor(async () => (await page.getByText(/your session expired/i).first().isVisible()) || (await user.isVisible()));
    await t.check("plankeep: a save without a session says so", told);
    if (!(await user.isVisible())) await page.getByRole("button", { name: "Sign in" }).first().click();
    await page.getByLabel("User name").fill("admin");
    await page.getByLabel("Password", { exact: true }).fill(password);
    await page.locator("form").getByRole("button", { name: "Sign in" }).click();
    await t.check("plankeep: signed in again, the drawing is offered", await waitFor(() => dialog.getByText("Restore your unsaved plan?").or(page.getByText("Restore your unsaved plan?")).first().isVisible()));
    await t.check("plankeep: no page errors", page.errors.length === 0, page.errors.join("; "));
  });
}
