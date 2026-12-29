// The first run from its link to a room full of racks with their power: the steps forward, back and passed over, the plan that
// follows the numbers, both accounts, the last step and what the overview says is still to do. The devices of it are looked for
// in wizardfind.mjs, against machines that answer.
import { login, password, sleep, waitFor } from "./lib.mjs";

export const fresh = true;

export default async function (t) {
  const { page } = await t.open(null, `/setup?code=${t.server.setupCode()}`);
  const next = () => page.getByRole("button", { name: "Next" }).click();
  const heading = () => page.locator("h1").first().innerText();
  const steps = () => page.locator("ol li").allInnerTexts();
  const racks = () => page.locator("svg g.cabinet").count();
  let api;

  await t.step("admin and name", async () => {
    await page.getByLabel("Password", { exact: true }).fill(password);
    await page.getByLabel("Confirm password").fill(password);
    await page.getByRole("button", { name: "Create admin" }).click();
    await page.getByLabel("Name of this installation").fill("North campus");
    await next();
    await page.getByRole("radio", { name: /Draw a new server room/ }).waitFor();
    api = await login(t.base, "admin");
  });

  await t.step("back to the name", async () => {
    await page.getByRole("button", { name: "Back" }).click();
    const name = await page.getByLabel("Name of this installation").inputValue();
    await page.getByLabel("Name of this installation").fill("South campus");
    await next();
    await page.getByRole("radio", { name: /Draw a new server room/ }).waitFor();
    const info = await (await fetch(t.base + "/api/v1/info")).json();
    await t.check("wizard: going back finds the name that was given, and keeps the new one", name === "North campus" && info.name === "South campus", `found "${name}", then "${info.name}"`);
  });

  await t.step("choice", async () => {
    const all = (await steps()).length;
    // The arrows go through the choices, as in any group of them.
    await page.getByRole("radio", { name: /Draw a new server room/ }).focus();
    await page.keyboard.press("ArrowDown");
    const file = { on: await page.getByRole("radio", { name: /Import what you have/ }).getAttribute("aria-checked"), steps: (await steps()).length };
    await page.keyboard.press("ArrowDown");
    const example = (await steps()).length;
    await page.keyboard.press("ArrowDown");
    await t.check("wizard: the steps to come follow the choice", all === 8 && file.on === "true" && file.steps === 5 && example === 3, `${all}, ${file.steps}, ${example}`);
    await next();
    await page.getByLabel("Racks per row").waitFor();
  });

  // Nothing was made yet: how to begin can still be chosen otherwise, by both of the ways on.
  await t.step("back from the first room", async () => {
    const back = () => page.getByRole("button", { name: "Back" }).click();
    const draw = page.getByRole("radio", { name: /Draw a new server room/ });
    const bring = page.getByRole("radio", { name: /Import what you have/ });
    // Also after the page was read again, which knows of the server only that it is set up.
    await page.reload();
    await page.getByLabel("Racks per row").waitFor();
    await back();
    await draw.waitFor();
    const kept = await draw.getAttribute("aria-checked");
    const example = await page.getByRole("radio", { name: /example/i }).count();
    await bring.click();
    await t.check("wizard: back at how to begin all of it is offered, and the steps follow the choice", example === 1 && (await steps()).length === 5, `${example} for the example, ${(await steps()).length} steps`);
    await back();
    const name = await page.getByLabel("Name of this installation").inputValue();
    await next();
    await bring.click();
    await next();
    await page.getByLabel("User name").first().waitFor();
    await page.reload();
    await page.getByLabel("User name").first().waitFor();
    await back();
    await bring.waitFor();
    await t.check("wizard: what was chosen is chosen still after the page was read again", (await bring.getAttribute("aria-checked")) === "true");
    await draw.click();
    await next();
    await page.getByLabel("Racks per row").waitFor();
    await t.check("wizard: from the first room one goes back to how to begin, and on another way", kept === "true" && name === "South campus" && (await api.get("/sites")).items.length === 0, `${kept}, "${name}"`);
  });

  await t.step("room", async () => {
    const before = { racks: await racks(), w: await page.getByLabel("Width").inputValue(), d: await page.getByLabel("Depth").inputValue() };
    await page.getByLabel("Rows", { exact: true }).fill("3");
    await page.getByLabel("Racks per row").fill("8");
    const after = { racks: await racks(), w: await page.getByLabel("Width").inputValue(), d: await page.getByLabel("Depth").inputValue() };
    await t.check("wizard: the plan and the room's size follow the racks", before.racks === 12 && after.racks === 24 && after.w === "7.2" && after.d === "8.4", JSON.stringify({ before, after }));
    // A room of one's own size that the racks do not go into: said, and nothing to press.
    await page.getByLabel("Server room", { exact: true }).fill("Hall A");
    await page.getByLabel("Width").fill("4");
    const tight = (await page.getByText("These racks do not fit in a room of this size.").count()) === 1 && (await page.getByRole("button", { name: "Create room" }).isDisabled());
    await page.getByLabel("Width").fill("12");
    const fits = (await racks()) === 24;
    await t.check("wizard: racks that do not fit are said before anything is made", tight && fits, `said=${tight}, drawn again=${fits}`);
  });

  // A server that fails in the middle of the save: the site and the room are there by then, and
  // the next try must put the racks into that room, not make another.
  await t.step("room saved on the second try", async () => {
    await page.route("**/api/v1/rooms/*/layout", (r) => r.abort(), { times: 1 });
    await page.getByRole("button", { name: "Create room" }).click();
    // The room is there by now, and what is left to make are its racks. They are made and the answer is lost: the step
    // shows them.
    await page.getByRole("button", { name: "Create racks" }).and(page.locator(":enabled")).waitFor();
    await page.route("**/api/v1/rooms/*/layout", async (r) => (await r.fetch(), r.abort()), { times: 1 });
    await page.getByRole("button", { name: "Create racks" }).click();
    await next();
    await page.getByRole("button", { name: "Create power" }).waitFor();
    const rooms = (await api.get("/rooms")).items;
    const sites = (await api.get("/sites")).items;
    const made = (await api.get("/racks")).items;
    const inside = made.every((r) => r.x_mm >= 0 && r.y_mm >= 0 && r.x_mm + r.width_mm <= 12000 && r.y_mm + r.depth_mm <= 8400);
    await t.check("wizard: a save that failed half way goes on with the room it made", sites.length === 1 && rooms.length === 1 && rooms[0].width_mm === 12000 && made.length === 24 && inside, `${sites.length} sites, ${rooms.length} rooms, ${made.length} racks, inside=${inside}`);
  });

  await t.step("back to the room", async () => {
    await page.getByRole("button", { name: "Back" }).click();
    await page.locator("dl").getByText(/24 racks|^24$/).first().waitFor();
    const shown = await waitFor(async () => (await racks()) === 24, 3000);
    const form = await page.getByLabel("Racks per row").count();
    await t.check("wizard: going back shows the room that was made, not its form again", !!shown && form === 0, `drawn=${!!shown}, form fields=${form}`);
    await next();
  });

  await t.step("power", async () => {
    const make = page.getByRole("button", { name: "Create power" });
    await make.waitFor();
    const lines = () => page.locator("svg [data-feed]").count();
    await page.getByText(/^Creates .*48\scircuits/).waitFor();
    const two = { lines: await lines(), ends: await page.locator("svg [data-feed] circle").count() };
    await page.getByText("One side", { exact: true }).click();
    await page.getByText(/^Creates .*24\scircuits/).waitFor();
    const one = { lines: await lines(), ends: await page.locator("svg [data-feed] circle").count() };
    await t.check("wizard: the drawing brings each side of the power to every rack", two.lines === 2 && two.ends === 48 && one.lines === 1 && one.ends === 24, JSON.stringify({ two, one }));
    await page.getByText("Two sides, A and B", { exact: true }).click();
    // Two sides out of one panel are not two: said at the field, and nothing to press.
    const second = page.getByRole("group", { name: "B", exact: true }).getByLabel("Panel");
    await second.fill("PDP-A");
    const refused = await waitFor(async () => (await page.locator(".error-text").count()) === 1 && (await make.isDisabled()), 4000);
    await second.fill("PDP-B");
    await page.getByText(/^Creates .*48\scircuits/).waitFor();
    const nothing = (await api.get("/power/sources")).items.length === 0;
    await make.and(page.locator(":enabled")).click();
    await page.getByLabel("User name").first().waitFor();
    const circuits = (await api.get("/power/circuits")).items.length;
    const pdus = (await api.get("/devices?kind=pdu&limit=1")).total;
    await t.check("wizard: the power is looked at first and then made, a circuit and a PDU of each side for every rack", !!refused && nothing && circuits === 48 && pdus === 48, `refused=${!!refused}, nothing before=${nothing}, ${circuits} circuits, ${pdus} PDUs`);
  });

  await t.step("accounts", async () => {
    const user = page.getByLabel("User name");
    const pass = page.getByLabel("Password", { exact: true });
    const save = page.getByRole("button", { name: "Save and continue" });
    await user.first().fill("ops");
    const half = await save.isDisabled();
    const sudo = await page.getByText("No sudo").count();
    await user.first().fill("root");
    const forRoot = await page.getByText("No sudo").count();
    await user.first().fill("ops");
    await pass.first().fill("Ops-Pass-12345");
    await page.getByText("No sudo").click();
    await page.getByRole("option", { name: "sudo with this password" }).click();
    await user.last().fill("ADMIN");
    await pass.last().fill("Bmc-Pass-12345");
    // The page read again in the middle of it comes back to this step.
    await t.check("wizard: half an account is not saved, and only an account that is not root's is asked about sudo", half && sudo === 1 && forRoot === 0, `half=${half}, sudo asked ${sudo}, for root ${forRoot}`);
    await save.click();
    await page.getByLabel("Targets", { exact: true }).waitFor();
    const creds = (await api.get("/credentials")).items.map((c) => `${c.kind} ${c.username} ${c.sudo}`).sort();
    const rules = (await api.get("/credential-rules")).items.map((r) => `${r.purpose} ${r.match}`).sort();
    await t.check("wizard: both accounts are kept, each with a rule for every device", creds.join() === "bmc ADMIN none,ssh_password ops password" && rules.join() === "bmc all,ssh all", `${creds} | ${rules}`);
  });

  await t.step("passed over and gone back to", async () => {
    const list = page.locator("ol").first();
    await page.getByRole("button", { name: "Skip", exact: true }).click();
    await page.getByRole("button", { name: "Open dcimsum" }).waitFor();
    const lines = await steps();
    await t.check("wizard: the list of steps says what was given in each, and what was passed over", /Server room[\s\S]*Hall A, 24 racks/.test(lines[3]) && /48\scircuits/.test(lines[4]) && /SSH ops, BMC ADMIN/.test(lines[5]) && /Skipped/.test(lines[6]), lines.join(" | ").replace(/\s+/g, " "));
    await list.getByRole("button", { name: /^Power/ }).click();
    await waitFor(async () => /Power to the racks/.test(await heading()), 3000);
    const there = await page.getByRole("button", { name: "Create power" }).count();
    await list.getByRole("button", { name: /^Done/ }).click();
    await page.getByRole("button", { name: "Open dcimsum" }).waitFor();
    await t.check("wizard: a step that was open is a press away, and shows what was made in it", there === 0);
  });

  await t.step("ready", async () => {
    await page.reload();
    await page.getByRole("button", { name: "Open dcimsum" }).waitFor();
    const said = await waitFor(async () => /South campus[\s\S]*Hall A, 24 racks[\s\S]*SSH ops, BMC ADMIN/.test(await page.locator("dl").innerText()), 4000);
    await t.check("wizard: the last step says what there is, after a reload too", !!said && (await heading()) === "dcimsum is ready", (await page.locator("dl").innerText()).replace(/\s+/g, " "));
    await page.getByRole("button", { name: /Discover devices on the network/ }).click();
    await page.getByRole("heading", { name: "Discover devices" }).first().waitFor();
    const at = new URL(page.url()).pathname;
    await t.check("wizard: what is chosen at the end opens", at === "/devices/find", at);
  });

  await t.step("what is left to do", async () => {
    await page.goto(t.base + "/");
    await page.getByRole("heading", { name: "Getting started" }).waitFor();
    const guide = page.locator("section").filter({ has: page.getByRole("heading", { name: "Getting started" }) });
    const done = await guide.getByLabel("Done").count();
    await t.check("wizard: the overview ticks what is done and leads to the rest", done === 3 && /3\/8/.test(await guide.innerText()), `${done} ticked`);
    // The one that is next has the button; it can be passed over, and another chosen by its name.
    const now = () => guide.locator("[aria-current=step]").innerText();
    const first = await now();
    await guide.getByRole("button", { name: "Skip", exact: true }).click();
    const second = await now();
    await guide.getByRole("button", { name: /^Cables/ }).click();
    const link = await guide.getByRole("link").getAttribute("href");
    await page.reload();
    await guide.getByLabel("Skipped").waitFor();
    await t.check("wizard: a step of the guide is passed over, and stays so", /Devices/.test(first) && /Collection/.test(second) && link === "/cables" && (await guide.getByLabel("Skipped").count()) === 1, `${first} | ${second} | ${link}`);
    await guide.getByRole("button", { name: "Hide" }).click();
    await page.reload();
    await page.getByRole("heading", { name: "Dashboard" }).waitFor();
    await sleep(800);
    const gone = (await page.getByRole("heading", { name: "Getting started" }).count()) === 0;
    await t.check("wizard: put away, the steps stay away", gone);
    await t.check("wizard: no error in the page on the way", page.errors.length === 0, page.errors.join(" | "));
  });
}
