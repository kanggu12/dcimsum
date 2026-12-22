// Two people at one work order and at one check of a rack, and answers that come late: what one
// changes while the other has the same thing open stays, a device or a step in view stays in view, a
// double tap marks one step, and what is refused can be tried again.
import { device, place, sleep, user, waitFor } from "./lib.mjs";

const phone = { ctx: { viewport: { width: 390, height: 800 } } };

export default async function (t) {
  const api = t.api;
  const olive = await user(api, "olive", "operator");
  const p = await place(api);
  const rack2 = await api.post("/racks", { room_id: p.room.id, name: "RK2", x_mm: 1800, y_mm: 600, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" });
  const devices = [];
  for (let i = 0; i < 6; i++) devices.push(await api.post("/devices", device(`srv${i + 1}`, { rack_id: p.rack.id, position_u: 40 - 2 * i })));
  const cable = await api.post("/cables", { kind: "copper", a: { device_id: devices[4].id, port: "eth0" }, b: { device_id: devices[5].id, port: "eth0" }, label: "C-1" });
  const olives = (await api.get("/work-orders/people")).items.find((x) => x.username === "olive").id;
  const sheet = (page) => page.locator("aside[role=dialog]");
  const box = (page) => page.getByRole("alertdialog");
  const said = (page, text) => page.locator(".toast-text", { hasText: text }).first().waitFor({ timeout: 6000 }).then(() => true, () => false);
  const order = async (title, steps = []) => {
    const w = await api.post("/work-orders", { title, kind: "other", state: "planned" });
    for (const s of steps) await api.post(`/work-orders/${w.id}/steps`, { face: "front", text: "", ...s });
    return api.get(`/work-orders/${w.id}`);
  };
  const edit = async (page, n) => {
    await page.getByRole("button", { name: `More for step ${n}` }).click();
    await page.getByRole("menuitem", { name: "Edit" }).click();
    await sheet(page).waitFor();
  };
  const mine = async (page) => {
    await box(page).getByRole("button", { name: "Keep my changes" }).click();
    await sheet(page).waitFor({ state: "detached", timeout: 6000 }).catch(() => {});
  };

  await t.step("a work order both have open", async () => {
    let w = await order("Order one");
    const { page } = await t.open("admin", `/work/${w.id}`);
    await page.getByRole("button", { name: "Edit" }).click();
    await sheet(page).getByLabel("Notes").fill("my notes");
    await olive.put(`/work-orders/${w.id}`, { title: "Order one, renamed", kind: "install", state: "under_way", assignee_id: olives, starts_at: "2030-01-02T10:00:00Z", notes: "", ticket_url: "https://t.example.net/1" }, w.version);
    await sheet(page).getByRole("button", { name: "Save" }).click();
    await mine(page);
    w = await api.get(`/work-orders/${w.id}`);
    await t.check("order: keeping my notes keeps what the other changed", w.notes === "my notes" && w.title.endsWith("renamed") && w.kind === "install" && w.state === "under_way" && w.assignee_id === olives && !!w.starts_at && !!w.ticket_url, JSON.stringify({ ...w, steps: 0 }));
    // Called off meanwhile, a note does not plan it again.
    w = await order("Order off");
    await page.goto(`${t.base}/work/${w.id}`);
    await page.getByRole("button", { name: "Edit" }).click();
    await sheet(page).getByLabel("Notes").fill("my notes");
    await olive.put(`/work-orders/${w.id}`, { title: w.title, kind: w.kind, state: "called_off", notes: "", ticket_url: "" }, w.version);
    await sheet(page).getByRole("button", { name: "Save" }).click();
    await mine(page);
    w = await api.get(`/work-orders/${w.id}`);
    await t.check("order: called off by the other, it stays called off", w.state === "called_off" && w.notes === "my notes", w.state);
  });

  await t.step("a step both have open", async () => {
    const w = await order("Steps", [
      { kind: "move", device_id: devices[2].id, rack_id: rack2.id, position_u: 10 },
      { kind: "install", device: { ...device("new-srv", { rack_id: rack2.id, position_u: 30 }), recorded_model: "R1", recorded_serial: "SN-77" } },
      { kind: "connect", cable: { kind: "fiber", label: "F-99", length_m: 3.5, color: "aqua", a: { device_id: devices[0].id, port: "eth5" }, b: { device_id: devices[1].id, port: "eth5" } } },
      { kind: "disconnect", cable_id: cable.id },
    ]);
    const steps = async () => (await api.get(`/work-orders/${w.id}`)).steps;
    const { page } = await t.open("admin", `/work/${w.id}`);
    await edit(page, 1);
    await sheet(page).getByLabel("Note").fill("mind the rails");
    const [move, put] = w.steps;
    await olive.put(`/work-orders/${w.id}/steps/${move.id}`, { kind: "move", face: "front", device_id: devices[2].id, rack_id: rack2.id, position_u: 20, text: "" }, move.version);
    await sheet(page).getByRole("button", { name: "Save" }).click();
    await mine(page);
    let s = (await steps())[0];
    await t.check("step: keeping my note keeps the unit the other planned", s.position_u === 20 && s.text === "mind the rails", JSON.stringify({ u: s.position_u, text: s.text }));

    // The new device of an install, whose form is the device form's own.
    await edit(page, 2);
    await t.check("install: a step that is there is saved, not added", (await sheet(page).getByRole("button", { name: "Save", exact: true }).count()) === 1, (await sheet(page).locator("footer").innerText()).replace(/\n/g, " / "));
    await sheet(page).getByLabel("Asset tag").fill("AT-1");
    await olive.put(`/work-orders/${w.id}/steps/${put.id}`, { kind: "install", face: "front", text: "from olive", device: { ...put.device, recorded_serial: "SN-78" } }, put.version);
    await sheet(page).locator("footer .btn-primary").click();
    await mine(page);
    s = (await steps())[1];
    await t.check(
      "install: keeping my change keeps the rest of the device, and what the other changed",
      s.device.name === "new-srv" && s.device.recorded_model === "R1" && s.device.asset_tag === "AT-1" && s.device.recorded_serial === "SN-78" && s.text === "from olive" && (await sheet(page).count()) === 0,
      JSON.stringify({ open: await sheet(page).count(), device: s.device }),
    );
    for (let i = 0; i < 3 && (await page.locator("[aria-modal=true]").count()); i++) await page.reload();

    // A cable planned with more than a step first asked for: none of it goes with a note.
    await edit(page, 3);
    await t.check("connect: the cable's label and length are in the form", (await sheet(page).getByLabel("Label").inputValue().catch(() => "")) === "F-99" && (await sheet(page).getByLabel("Length").inputValue().catch(() => "")) === "3.5");
    await sheet(page).getByLabel("Note").fill("use the left tray");
    await sheet(page).getByRole("button", { name: "Save" }).click();
    await sheet(page).waitFor({ state: "detached" });
    s = (await steps())[2];
    await t.check("connect: a note added keeps the label, the length and the color", s.text === "use the left tray" && s.cable.label === "F-99" && s.cable.length_m === 3.5 && s.cable.color === "aqua", JSON.stringify(s.cable));

    await edit(page, 4);
    await waitFor(async () => (await sheet(page).getByLabel("Port the cable is in").inputValue()) === "eth0");
    await page.keyboard.press("Escape");
    await t.check("disconnect: opened and left as it is, it closes without asking", await waitFor(async () => (await page.locator("[aria-modal=true]").count()) === 0, 2000));
    await t.check("steps: no errors on the page", page.errors.length === 0, page.errors.join(" | "));
  });

  // The step-through of an order that moves three servers to the second rack, from unit u up.
  const moving = async (title, u) => {
    const moves = [0, 1, 2].map((i) => ({ kind: "move", device_id: devices[i].id, rack_id: rack2.id, position_u: u + 2 * i }));
    return { w: await order(title, [...moves, { kind: "note", text: "Close the doors." }]), moves };
  };
  const doneOf = async (w) => (await api.get(`/work-orders/${w.id}`)).steps_done;

  await t.step("a double tap on Done", async () => {
    const { w } = await moving("Double tap", 1);
    const { page } = await t.open("admin", `/work/${w.id}/steps`, phone);
    await page.getByRole("button", { name: "Done", exact: true }).click({ clickCount: 2, delay: 20 });
    await waitFor(async () => (await doneOf(w)) > 0, 6000);
    await sleep(800);
    await t.check("through: a double tap on Done marks one step", (await doneOf(w)) === 1, `${await doneOf(w)} done`);
    await t.check("through: no errors on the page", page.errors.length === 0, page.errors.join(" | "));
  });

  await t.step("a step answered late", async () => {
    const { w } = await moving("Late answer", 11);
    const { page } = await t.open("admin", `/work/${w.id}/steps`, phone);
    // An answer that takes its time, and the person gone on to the last step meanwhile: it goes on to
    // the second step for one who is still at the first.
    await page.route("**/steps/*/done", async (r) => (await sleep(1500), r.continue()));
    await page.getByRole("button", { name: "Done", exact: true }).click();
    for (let i = 0; i < 3; i++) await page.getByRole("button", { name: "Next step" }).click();
    await page.getByText("Step 4 of 4").waitFor();
    await waitFor(async () => (await doneOf(w)) === 1, 6000);
    await sleep(700);
    await t.check("through: the person stays at the step they went to", /Step 4 of 4/.test(await page.locator("main").innerText()), page.url());
  });

  await t.step("a step someone else marks, while it is in view", async () => {
    const { w } = await moving("In view", 15);
    const { page } = await t.open("admin", `/work/${w.id}/steps`, phone);
    const main = () => page.locator("main").innerText();
    await page.getByText("Step 1 of 4").waitFor();
    await olive.req("POST", `/work-orders/${w.id}/steps/${w.steps[0].id}/done`, {}, { "If-Match": `"${w.steps[0].version}"` });
    const undo = page.getByRole("button", { name: "Mark not done" });
    const shown = await waitFor(async () => (await page.getByRole("button", { name: "Done", exact: true }).count()) === 0, 6000);
    await t.check("through: the step in view stays there, done, when someone else marks it", shown && /Step 1 of 4/.test(await main()) && (await main()).includes(devices[0].name), (await main()).slice(0, 200));
    // Where Done stood nothing takes it back: the thumb was on its way there.
    await t.check("through: what someone else marked is not taken back from there", (await undo.count()) === 0 && (await doneOf(w)) === 1, `${await undo.count()} buttons`);
    // A step put before the one in view gives it another number, and it stays in view.
    await page.getByRole("button", { name: "Next step" }).click();
    await page.getByText("Step 2 of 4").waitFor();
    const now = await api.get(`/work-orders/${w.id}`);
    const cable = await api.post("/cables", { kind: "copper", status: "connected", label: "", a: { device_id: devices[1].id, port: "eth9" } });
    await api.req("POST", `/work-orders/${w.id}/steps/${now.steps[1].id}/cables`, {}, { "If-Match": `"${now.steps[1].version}"` });
    const moved = await waitFor(async () => /Step 3 of 6/.test(await main()), 6000);
    await t.check("through: and when steps are put before it", moved && (await main()).includes(devices[1].name) && page.url().includes("step=3"), `${page.url()} ${(await main()).slice(0, 200)}`);
    await api.req("DELETE", `/cables/${cable.id}`, undefined, { "If-Match": `"${cable.version}"` });
    // Deleted, it says so, and nothing else comes under the thumb until the person goes on.
    const steps = (await api.get(`/work-orders/${w.id}`)).steps;
    const mine = steps.find((x) => x.seq === 3);
    await olive.req("DELETE", `/work-orders/${w.id}/steps/${mine.id}`, undefined, { "If-Match": `"${mine.version}"` });
    const other = (await api.get(`/work-orders/${w.id}`)).steps.at(-1);
    await olive.req("POST", `/work-orders/${w.id}/steps/${other.id}/done`, {}, { "If-Match": `"${other.version}"` });
    const told_ = await waitFor(async () => (await main()).includes("This step was deleted."), 6000);
    await t.check("through: a step that someone deletes is said to be gone, with nothing to mark", told_ && (await page.getByRole("button", { name: "Done", exact: true }).count()) === 0, (await main()).slice(0, 200));
    await page.getByRole("button", { name: "Next step" }).click();
    await t.check("through: and the person goes on to the next one", await waitFor(async () => /Step 3 of/.test(await main()), 6000), (await main()).slice(0, 200));
    await t.check("through: no errors on the page while others change the steps", page.errors.length === 0, page.errors.join(" | "));
  });

  await t.step("a step done in error, on the phone", async () => {
    const { w } = await moving("Taken back", 21);
    const first = w.steps[0];
    const was = (await api.get(`/devices/${devices[0].id}`)).rack_id;
    await api.req("POST", `/work-orders/${w.id}/steps/${first.id}/done`, {}, { "If-Match": `"${first.version}"` });
    const { page } = await t.open("admin", `/work/${w.id}/steps?step=1`, phone);
    await page.getByText("Step 1 of 4").waitFor();
    const undo = page.getByRole("button", { name: "Mark not done" });
    const offered = await waitFor(() => undo.isVisible(), 4000);
    if (offered) await undo.click();
    await t.check("through: a step done in error is taken back at the foot of the screen", offered && (await waitFor(async () => (await doneOf(w)) === 0, 6000)) && (await api.get(`/devices/${devices[0].id}`)).rack_id === was, `offered: ${!!offered}, ${await doneOf(w)} done`);
  });

  await t.step("a step changed under the thumb", async () => {
    const { w, moves } = await moving("Changed", 31);
    const { page } = await t.open("admin", "/", phone);
    // A phone whose live updates do not come.
    await page.route("**/api/v1/events", (r) => r.abort());
    await page.goto(`${t.base}/work/${w.id}/steps`);
    const done = page.getByRole("button", { name: "Done", exact: true });
    await done.waitFor();
    await olive.put(`/work-orders/${w.id}/steps/${w.steps[0].id}`, { ...moves[0], face: "front", text: "from olive" }, w.steps[0].version);
    await done.click();
    const told = await said(page, "Someone else changed this step");
    await t.check("through: a step somebody only changed is not said to be done", told && (await doneOf(w)) === 0, await page.locator(".toast-text").innerText().catch(() => ""));
  });

  await t.step("the keyboard after a step is done", async () => {
    const w = await order("Notes", [{ kind: "note", text: "one" }, { kind: "note", text: "two" }]);
    const { page } = await t.open("admin", `/work/${w.id}`);
    const at = () => page.evaluate(() => document.activeElement?.getAttribute("aria-label") || document.activeElement?.textContent?.trim().slice(0, 40));
    await page.getByRole("button", { name: "Mark step 1 done" }).focus();
    await page.keyboard.press("Enter");
    await t.check("keys: after a step is done the keyboard is at the next one", await waitFor(async () => (await at()) === "Mark step 2 done", 5000), await at());
    await page.keyboard.press("Enter");
    await t.check("keys: and at the steps' heading after the last", await waitFor(async () => (await at()) === "Steps", 5000), await at());
  });

  const check = (rack = p.rack.id) => api.post("/rack-checks", { rack_id: rack });
  const drop = async (c) => api.del(`/rack-checks/${c.id}`, (await api.get(`/rack-checks/${c.id}`)).version);
  // The devices of the first rack, top to bottom.
  const there = (await api.get(`/devices?rack=${p.rack.id}&limit=100`)).items.sort((a, b) => b.position_u - a.position_u);

  await t.step("two at the top of one rack", async () => {
    const c = await check();
    const { page } = await t.open("admin", `/checks/${c.id}`, phone);
    const title = page.locator("section[aria-live=polite] .text-lg");
    await title.waitFor();
    const m = await olive.put(`/rack-checks/${c.id}/marks/${there[0].id}`, { verdict: "missing", serial: "", note: "" });
    const seen = await waitFor(async () => (await page.locator("section[aria-live=polite]").innerText()).includes("Missing"), 6000);
    await t.check("check: the device both looked at stays in view, with what the other said", seen && (await title.innerText()) === there[0].name, await title.innerText());
    // The other takes the mark back: it is still the one in view.
    await olive.del(`/rack-checks/${c.id}/items/${m.id}`, m.version);
    await waitFor(async () => !(await page.locator("section[aria-live=polite]").innerText()).includes("Missing"), 6000);
    await t.check("check: and stays when the mark is taken back", (await title.innerText()) === there[0].name, await title.innerText());

    await drop(c);
  });

  await t.step("a mark answered late", async () => {
    const c = await check();
    const { page } = await t.open("admin", `/checks/${c.id}`, phone);
    const title = page.locator("section[aria-live=polite] .text-lg");
    await title.waitFor();
    // The first device marked, and the last one picked before the answer came.
    await page.route("**/marks/*", async (r) => (await sleep(1500), r.continue()));
    await page.getByRole("button", { name: "Matches" }).click();
    await page.locator("main tbody button", { hasText: there.at(-1).name }).click();
    await waitFor(async () => (await api.get(`/rack-checks/${c.id}`)).items?.length === 1, 6000);
    await sleep(700);
    await t.check("check: a mark answered late leaves the person where they are", (await title.innerText()) === there.at(-1).name, await title.innerText());
    await page.unroute("**/marks/*");

    // A device put into the rack while it is checked is there to check.
    await api.post("/devices", device("latecomer", { rack_id: p.rack.id, position_u: 3 }));
    await t.check("check: a device put into the rack meanwhile comes into the list", await waitFor(() => page.getByText("latecomer").count(), 6000));
    await drop(c);
  });

  await t.step("a difference written while the other marks the device", async () => {
    const c = await check();
    const { page } = await t.open("admin", `/checks/${c.id}`);
    await page.getByRole("button", { name: "Different" }).click();
    await sheet(page).getByLabel("What is different").fill("The front bezel is another one");
    await olive.put(`/rack-checks/${c.id}/marks/${there[0].id}`, { verdict: "as_recorded", serial: "", note: "" });
    await sleep(500);
    await sheet(page).getByRole("button", { name: "Different" }).click();
    // Told of the other's mark once, or marked over it at once where the page knew of it.
    if (await sheet(page).count()) {
      await sleep(800);
      if (await sheet(page).count()) await sheet(page).getByRole("button", { name: "Different" }).click();
    }
    const now = await waitFor(async () => (await api.get(`/rack-checks/${c.id}`)).items.find((i) => i.device_id === there[0].id && i.verdict === "different"), 6000);
    await t.check("different: what was written is marked over the other's, as the note says", now?.note === "The front bezel is another one", JSON.stringify(now ?? null));

    await t.check("different: no errors on the page", page.errors.length === 0, page.errors.join(" | "));
    await drop(c);
  });

  await t.step("a check the other ended", async () => {
    // Said as a check that has ended, and not as a work order.
    const c = await check();
    const { page } = await t.open("admin", `/checks/${c.id}`);
    await page.getByRole("button", { name: "Different" }).click();
    await sheet(page).getByLabel("What is different").fill("typed");
    await olive.post(`/rack-checks/${c.id}/end`, { rest: "leave" });
    await sheet(page).getByRole("button", { name: "Different" }).click();
    await t.check("different: a check that has ended says so", await said(page, "This check has ended"), await page.locator(".toast-text").innerText().catch(() => ""));
  });

  await t.step("a unit past the rack, in Korean", async () => {
    const c = await check();
    const kim = await user(api, "kim", "operator");
    await kim.put("/auth/prefs", { display_name: "", locale: "ko", theme: "" }, (await kim.get("/auth/me")).user.version);
    const { page } = await t.open("kim", `/checks/${c.id}`);
    await page.getByRole("button", { name: "미등록 장비" }).first().click();
    await sheet(page).locator("input").first().fill("99");
    await sheet(page).getByRole("button", { name: "추가" }).click();
    const error = sheet(page).locator(".error-text").first();
    await error.waitFor();
    await t.check("found: a unit past the rack is said in the page's language", /[가-힣]/.test(await error.innerText()), await error.innerText());
    await drop(c);
  });

  await t.step("the last finding of the last page", async () => {
    // One more check with a finding than a page holds.
    const open = (await api.get("/rack-checks?state=done&unsettled=true&limit=1")).total;
    for (let i = open; i < 41; i++) {
      const c = await check(p.rack.id);
      await api.put(`/rack-checks/${c.id}/marks/${there[1].id}`, { verdict: "different", serial: "", note: `n${i}` });
      await api.post(`/rack-checks/${c.id}/end`, { rest: "leave" });
    }
    const { page } = await t.open("admin", "/drift/checks?offset=40");
    await page.getByRole("button", { name: "Leave as is" }).first().click();
    const rows = page.locator("main tbody tr[data-finding]");
    await t.check("findings: the last one of the last page settled, the page before is shown", await waitFor(async () => (await rows.count()) >= 40 && !/offset/.test(page.url()), 6000), `${await rows.count()} rows at ${page.url()}`);
  });

  await t.step("a finding the other settled", async () => {
    // Settled a moment before, on a page whose live updates do not come.
    const { page } = await t.open("admin", "/");
    await page.route("**/api/v1/events", (r) => r.abort());
    await page.goto(`${t.base}/drift/checks`);
    await page.locator("main tbody tr[data-finding]").first().waitFor();
    const list = (await api.get("/rack-checks?state=done&unsettled=true&limit=1")).items[0];
    const f = list.findings.find((x) => !x.settled_at);
    await olive.req("POST", `/rack-checks/${list.id}/items/${f.id}/settle`, { how: "left" }, { "If-Match": `"${f.version}"` });
    await page.locator(`[data-finding="${f.id}"]`).getByRole("button", { name: "Leave as is" }).first().click();
    await t.check("findings: one settled by the other says so", await said(page, "Someone else settled this already"), await page.locator(".toast-text").innerText().catch(() => ""));
    await t.check("findings: no errors on the page", page.errors.length === 0, page.errors.join(" | "));
  });

  await t.step("a rack renamed under the open lists", async () => {
    await order("Move it", [{ kind: "move", device_id: devices[3].id, rack_id: rack2.id, position_u: 30 }]);
    const work = (await t.open("admin", "/work")).page;
    await work.getByRole("link", { name: /Move it/ }).waitFor();
    const found = (await t.open("admin", "/drift/checks")).page;
    await found.locator("main tbody").getByText("RK1", { exact: true }).first().waitFor();
    for (const id of [p.rack.id, rack2.id]) {
      const r = await api.get(`/racks/${id}`);
      await api.put(`/racks/${id}`, { room_id: r.room_id, name: `${r.name}-NEW`, x_mm: r.x_mm, y_mm: r.y_mm, width_mm: r.width_mm, depth_mm: r.depth_mm, height_u: r.height_u, status: r.status }, r.version);
    }
    await t.check("lists: the work orders have the rack's new name", await waitFor(async () => (await work.locator("main").innerText()).includes("RK2-NEW"), 6000));
    await t.check("lists: what the checks found has the rack's new name", await waitFor(async () => (await found.locator("main").innerText()).includes("RK1-NEW"), 6000));
  });
}
