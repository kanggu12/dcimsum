// The UPSes and cooling units of the example, followed through the pages: what each says on the
// plan and in its side panel, the device an object of the plan stands for changed by an operator
// and kept across a save of the plan, the UPS's state beside its source on the Power page, the
// one alarm in the faults, and what a viewer has. The machines are the example's, in the server's
// memory, so nothing is sent to anyone.
import { Api, password, sleep, waitFor } from "./lib.mjs";

export const fresh = true;

export default async function (t) {
  await t.server.stop();
  await t.server.start({ collect: true });
  const r = await fetch(t.base + "/api/v1/setup/admin", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code: t.server.setupCode(), username: "admin", display_name: "", password, locale: "en" }),
  });
  if (!r.ok) throw new Error(`setup admin: ${r.status}`);
  const api = new Api(t.base, r.headers.getSetCookie()[0].split(";")[0], (await r.json()).csrf);
  await api.put("/setup/install", { name: "Test", timezone: "UTC" });
  await api.post("/setup/finish", { start: "example" });
  for (const [name, role] of [["olga", "operator"], ["vera", "viewer"]]) await api.post("/users", { username: name, display_name: "", password, role, locale: "en" });
  const hall = (await api.get("/rooms")).items.find((x) => x.name === "Hall A");
  const objects = async () => (await api.get(`/room-objects?room_id=${hall.id}`)).items;
  const object = async (label) => (await objects()).find((o) => o.label === label);
  const devices = (await api.get("/devices?limit=500")).items;
  const id = (name) => devices.find((d) => d.name === name).id;
  const units = ["ups-a", "ups-b", "crah-1", "crah-2"].map(id);
  // Read once by hand, so that no check waits for the schedule.
  await t.step("read", async () => {
    const { job_id } = await api.post("/collect", { device_ids: units });
    await waitFor(async () => (await api.get(`/jobs/${job_id}`)).finished_at, 30000);
    const plant = await api.get(`/plant?room_id=${hall.id}`);
    const said = plant.items.filter((u) => (u.ups ?? u.cooling)?.at);
    await t.check("plant: the hall's UPSes and cooling units answer the reading", said.length === 4, JSON.stringify(plant.items.map((u) => [u.name, !!(u.ups ?? u.cooling)?.at])));
    // What they say they are is what the example has on record for them.
    const listed = (await api.get("/devices?limit=500")).items.filter((d) => units.includes(d.id));
    await t.check("plant: what the units say of themselves matches their records", listed.length === 4 && listed.every((d) => d.drift_count === 0), JSON.stringify(listed.map((d) => [d.name, d.drift_count])));
  });
  const drawn = (page, o) => page.locator(`svg [data-key="room_object:${o.id}"]`).first();
  const sheet = (page) => page.locator("aside").filter({ has: page.getByText("Device", { exact: true }) });

  await t.step("plan", async () => {
    const { page } = await t.open("vera", `/plan/${hall.id}`);
    const ups = await object("UPS-A");
    await drawn(page, ups).waitFor();
    const lines = page.locator("svg [data-unit]");
    await t.check("plan: the two UPSes and the two cooling units say what they read under their names", await waitFor(async () => (await lines.count()) === 4, 8000), `${await lines.count()} lines`);
    // The words of a drawing have no innerText; what they hold is their text content.
    const said = (await lines.evaluateAll((all) => all.map((e) => e.textContent))).join(" | ");
    await t.check("plan: a UPS says its charge, the unit with an alarm says so", /100%/.test(said) && /1 alarm|Alarm/.test(said), said);
    await t.check("plan: the unit with an alarm is marked as a warning", (await page.locator('svg [data-unit="warning"]').count()) === 1, said);
    await drawn(page, await object("CRAH 2")).click();
    const side = page.locator("aside").last();
    await t.check("plan: the side panel of a cooling unit lists its alarm and leads to its device", await waitFor(() => side.getByText("Air filter clogged").isVisible()), (await side.innerText()).replaceAll("\n", " "));
    await t.check("plan: a viewer is shown the device and is offered no choice of it", (await side.getByRole("link", { name: "crah-2", exact: true }).count()) === 1 && (await side.getByRole("button", { name: /^Device/ }).count()) === 0);
    // On a phone the boxes have no room for the readings: the light of the unit with an alarm stays.
    await page.setViewportSize({ width: 360, height: 760 });
    await page.goto(page.url());
    await drawn(page, ups).waitFor();
    const lit = page.locator('svg [data-unit="warning"], svg [data-lit="warning"]');
    await t.check("plan: a unit whose words do not fit still shows its light", await waitFor(async () => (await lit.count()) === 1, 8000), `${await page.locator("svg [data-unit]").count()} lines, ${await lit.count()} lit`);
  });

  // The plate under the words of a unit was as wide as its box in a window of 1440, and took the lines of its sides away.
  await t.step("the lines of a box", async () => {
    const door = await object("Entrance");
    for (const locale of ["en", "ko"]) {
      await api.post("/users", { username: `box-${locale}`, display_name: "", password, role: "viewer", locale });
      const { page } = await t.open(`box-${locale}`, `/plan/${hall.id}`);
      for (const [width, height] of [[1920, 1080], [1536, 864], [1440, 900], [1366, 768], [1280, 800], [1100, 900]]) {
        await page.setViewportSize({ width, height });
        await drawn(page, await object("UPS-A")).waitFor();
        await sleep(700);
        const seen = await page.evaluate(() => {
          const mid = (e) => { const b = e.getBoundingClientRect(); return [b.x + b.width / 2, b.y + b.height / 2]; };
          const boxes = [...document.querySelectorAll('svg [data-key^="room_object:"] rect.pl-body')];
          return [...document.querySelectorAll("svg [data-unit], svg [data-lit]")].filter((g) => g.querySelector("text")).map((g) => {
            const [x, y] = mid(g.querySelector("text"));
            const of = boxes.filter((e) => { const b = e.getBoundingClientRect(); return x > b.left && x < b.right && y > b.top && y < b.bottom; }).sort((a, b) => a.getBBox().width - b.getBBox().width)[0]?.getBoundingClientRect();
            const parts = [...g.querySelectorAll("rect, text, circle")].map((e) => e.getBoundingClientRect());
            return { says: g.textContent, room: of ? Math.min(...parts.map((b) => Math.min(b.left - of.left, of.right - b.right, b.top - of.top, of.bottom - b.bottom))) : -99 };
          });
        });
        await t.check(`plan: what a unit says leaves the lines of its box at ${width} in ${locale}`, seen.length > 0 && seen.every((u) => u.room >= 0.9), JSON.stringify(seen.map((u) => [u.says, Math.round(u.room * 10) / 10])));
        // The name of the door began on its leaf: how far it is from the leaf, and from the arc at its far corner.
        const name = await page.evaluate((key) => {
          const text = [...document.querySelectorAll("svg text")].find((e) => e.textContent === "Entrance")?.getBoundingClientRect();
          const leaf = document.querySelector(`svg [data-key="${key}"] rect.pl-wall`).getBoundingClientRect();
          return text && { off: text.left - leaf.right, arc: leaf.height - Math.hypot(text.right - leaf.left, leaf.bottom - text.top - 3) };
        }, `room_object:${door.id}`);
        await t.check(`plan: the name of the door is clear of its leaf and arc at ${width} in ${locale}`, name ? name.off > 2 && name.arc > 2 : height < 800, JSON.stringify(name));
      }
    }
  });

  await t.step("tie", async () => {
    const { page } = await t.open("olga", `/plan/${hall.id}`);
    const crah = await object("CRAH 2");
    await drawn(page, crah).click();
    const side = page.locator("aside").last();
    const field = side.getByRole("button", { name: /^Device/ });
    await field.waitFor();
    await field.click();
    await page.getByRole("option", { name: "None", exact: true }).click();
    const untied = await waitFor(async () => (await object("CRAH 2")).device_id == null);
    await t.check("tie: an operator takes the device from an object in its side panel", untied, JSON.stringify(await object("CRAH 2")));
    await t.check("tie: the plan stops showing the reading of a device that is no longer tied", await waitFor(async () => (await page.locator('svg [data-unit="warning"]').count()) === 0, 8000));
    await field.click();
    await page.getByRole("option", { name: "crah-2", exact: true }).click();
    const tied = await waitFor(async () => (await object("CRAH 2")).device_id === id("crah-2"));
    await t.check("tie: and gives it back", tied, JSON.stringify(await object("CRAH 2")));
    const audit = await api.get("/audit?entity=room_object&limit=5");
    await t.check("tie: each change is in the audit log", audit.items.filter((a) => a.entity_id === crah.id).length >= 2, JSON.stringify(audit.items.map((a) => [a.entity, a.entity_id, a.action])));

    // A save of the plan moves the object and keeps which device it stands for.
    const now = await object("CRAH 2");
    await api.post(`/rooms/${hall.id}/layout`, { moves: [{ entity: "room_object", id: now.id, version: now.version, x_mm: now.x_mm, y_mm: now.y_mm + 600, rotation: now.rotation ?? 0 }] });
    const after = await object("CRAH 2");
    await t.check("tie: a layout save moves an object and keeps its device", after.y_mm === now.y_mm + 600 && after.device_id === id("crah-2"), JSON.stringify(after));
  });

  await t.step("power", async () => {
    const { page } = await t.open("vera", "/power");
    const row = page.locator("main tbody tr", { hasText: "UPS-A" }).first();
    await row.waitFor();
    await t.check("power: a source's UPS says it is on mains and how charged it is", await waitFor(async () => /On mains/.test(await row.innerText()) && /battery 100%/.test(await row.innerText()), 8000), (await row.innerText()).replaceAll("\n", " "));
  });

  await t.step("faults", async () => {
    const { page } = await t.open("vera", `/devices/${id("crah-2")}`);
    await t.check("faults: the cooling unit's alarm is a fault on its page", await waitFor(() => page.getByText("Cooling unit alarm").first().isVisible(), 8000), "");
  });

  // Of a PDU that measures its outlets each has a strip over time, by the device in it, and a free one none.
  await t.step("outlets over time", async () => {
    const pdu = id("pdu-a01-a");
    const load = await api.get(`/devices/${pdu}/pdu`);
    const used = load.outlets.filter((o) => o.measured_w > 0);
    const { page } = await t.open("vera", `/devices/${pdu}/trends`);
    const heat = page.locator("#trend-heat");
    await heat.getByRole("heading", { name: "Power by outlet" }).waitFor();
    let missing;
    await waitFor(async () => {
      const said = await heat.innerText();
      missing = used.filter((o) => !said.includes(o.device_name)).map((o) => o.device_name);
      return missing.length === 0;
    }, 8000);
    await t.check("outlets: each one in use has its strip, named by its device", used.length > 3 && missing.length === 0, `${used.length} in use, without a strip: ${missing.join(", ")}`);
    const graph = await api.get(`/devices/${pdu}/graph?hours=24&metric=outlet.power`);
    await t.check("outlets: the readings of all of them are kept", graph.lines.length === 24 && graph.lines.every((l) => l.metric === "outlet.power"), `${graph.lines.length} lines`);
  });

  // Deleted on the plan, saved, and taken back: it is the same UPS again, and not a box that looks like it.
  await t.step("back over a saved delete", async () => {
    const { page } = await t.open("olga", `/plan/${hall.id}?edit=1`);
    const ups = await object("UPS-A");
    const save = async () => {
      await page.keyboard.press("Control+s");
      await waitFor(async () => (await page.getByText(/unsaved change/i).count()) === 0);
    };
    await drawn(page, ups).click();
    await page.keyboard.press("Delete");
    await waitFor(async () => (await page.getByText(/unsaved change/i).count()) > 0);
    await save();
    const gone = await waitFor(async () => !(await object("UPS-A")));
    await page.keyboard.press("Control+z");
    await waitFor(async () => (await page.getByText(/unsaved change/i).count()) > 0);
    await save();
    const back = await waitFor(() => object("UPS-A"));
    await t.check("plan: a UPS that was deleted and brought back stands for the same device", gone && back?.device_id === id("ups-a"), JSON.stringify(back));
    // Its device is deleted before it is brought back: the object comes alone.
    await drawn(page, back).click();
    await page.keyboard.press("Delete");
    await waitFor(async () => (await page.getByText(/unsaved change/i).count()) > 0);
    await save();
    const device = await api.get(`/devices/${id("ups-a")}`);
    const dropped = await api.req("DELETE", `/devices/${device.id}`, undefined, { "If-Match": `"${device.version}"` });
    await page.keyboard.press("Control+z");
    await waitFor(async () => (await page.getByText(/unsaved change/i).count()) > 0);
    await save();
    const alone = await waitFor(() => object("UPS-A"));
    await t.check("plan: and comes back alone where the device is gone", dropped.status < 300 && !!alone && alone.device_id == null, `${dropped.status} ${JSON.stringify(alone)}`);
  });
}
