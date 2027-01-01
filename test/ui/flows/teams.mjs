// People who are given a part of the places, on the example data: somebody of one team, somebody of one room, and somebody
// who was given nothing yet. Each opens every page there is: no page asks the server for what it refuses, none names what is
// of others, and none shows a button that would be refused. Then what an admin does with teams: a team with its people, racks
// that are given to it, and an account that is given a room.
import { Api, login, password, sleep, waitFor } from "./lib.mjs";

export const fresh = true;

export default async function (t) {
  const r = await fetch(t.base + "/api/v1/setup/admin", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code: t.server.setupCode(), username: "admin", display_name: "Avery Admin", password, locale: "en" }),
  });
  if (!r.ok) throw new Error(`setup admin: ${r.status}`);
  const api = new Api(t.base, r.headers.getSetCookie()[0].split(";")[0], (await r.json()).csrf);
  await api.put("/setup/install", { name: "Test", timezone: "UTC" });
  await api.post("/setup/finish", { start: "example" });
  const teams = Object.fromEntries((await api.get("/teams")).items.map((x) => [x.name, x]));
  const rooms = Object.fromEntries((await api.get("/rooms")).items.map((x) => [x.name, x]));
  const racks = (await api.get("/racks")).items;
  const all = { racks, devices: (await api.get("/devices?limit=1000")).items };

  const join = async (name, ...ids) => {
    const x = await api.get(`/teams/${teams[name].id}`);
    await api.put(`/teams/${x.id}`, { name: x.name, mark: x.mark, description: x.description, members: [...x.members.map((m) => m.user_id), ...ids], groups: x.groups, places: x.places }, x.version);
  };
  const person = (username, role, more) => api.post("/users", { username, display_name: "", password, role, locale: "en", ...more });
  const tess = await person("tess", "viewer", { everywhere: false });
  const omar = await person("omar", "operator", { everywhere: false });
  await join("AI research", tess.id, omar.id);
  await person("hana", "operator", { everywhere: false, places: [{ room_id: rooms["Hall B"].id, role: "operator" }] });
  await person("nell", "viewer", { everywhere: false });

  // What is off on a page for the admin as well is off for another reason: nothing was changed or chosen yet. And with fewer
  // racks the walk from one to the next ends sooner, and a row can be one rack.
  const { page: whole } = await t.open("admin", "/");
  const off = async (page) => page.locator("main button:disabled").evaluateAll((all) => all.map((b) => b.getAttribute("aria-label") || b.innerText || b.title || "?"));

  for (const username of ["tess", "omar", "hana", "nell"]) {
    const mine = await login(t.base, username);
    const see = { racks: (await mine.get("/racks")).items, devices: (await mine.get("/devices?limit=1000")).items };
    const known = new Set([...see.racks, ...see.devices].map((x) => x.name));
    const hidden = [...all.racks, ...all.devices].filter((x) => !known.has(x.name)).map((x) => x.name);
    const operator = username !== "tess" && username !== "nell";
    const own = see.racks.find((x) => !x.name_only) ?? see.racks[0];
    const paths = ["/", "/plan", "/racks", "/racks/find", "/racks/reserved", "/power", "/power/energy", "/reliability", "/rca", "/rca/actions", "/rca/analysis", "/devices", "/devices/compare", "/photos", "/cables", "/cables/map", "/cables/trace", "/ip", "/drift", "/drift/errors", "/monitor/os", "/monitor/bmc", "/issues", "/clusters", "/work", "/models", "/models/firmware", "/spares", "/rma", "/disposals", "/labels", "/jobs", "/teams", "/account"];
    if (operator) paths.push("/audit", "/devices/find");
    for (const x of see.racks.slice(0, 3)) paths.push(`/racks/${x.id}`, `/plan/${x.room_id}?rack=${x.id}`);
    for (const x of see.racks.filter((x) => x.name_only).slice(0, 2)) paths.push(`/racks/${x.id}`);
    for (const x of [see.devices.find((d) => d.kind === "server"), see.devices.find((d) => d.kind === "switch")].filter(Boolean)) for (const tab of ["", "/hardware", "/network", "/trends", "/history", "/raw", "/console", "/power", "/os"]) paths.push(`/devices/${x.id}${tab}`);
    if (own?.team) paths.push(`/teams/${own.team.id}`);

    await t.step(`${username} on every page`, async () => {
      const { page } = await t.open(username, "/");
      const refused = [];
      let at = "/";
      page.on("response", (a) => a.url().includes("/api/v1/") && a.status() >= 400 && refused.push(`${at}: ${a.request().method()} ${a.url().split("/api/v1")[1]} ${a.status()}`));
      const said = [];
      const odd = [];
      for (at of paths) {
        await page.goto(t.base + at);
        await page.locator("main h1, main h2, main .panel, main svg").first().waitFor();
        await sleep(700);
        const text = await page.locator("body").innerText();
        const words = new Set(text.split(/[\s,()/]+/));
        for (const n of hidden) if (words.has(n)) said.push(`${at}: ${n}`);
        for (const w of ["undefined", "NaN", "null"]) if (words.has(w)) odd.push(`${at}: ${w}`);
        const dead = await off(page);
        if (dead.length) {
          await whole.goto(t.base + at);
          await whole.locator("main h1, main h2, main .panel, main svg").first().waitFor();
          await sleep(700);
          // One that waits for an answer is off until it has that, for some seconds where a browser draws without a GPU.
          const extra = async () => {
            const usual = await off(whole);
            return (await off(page)).filter((x) => !usual.includes(x) && !/^(No previous rack|No next rack|Whole row|Later)$/.test(x));
          };
          await waitFor(async () => (await extra()).length === 0, 6000);
          const more = await extra();
          if (more.length) odd.push(`${at}: off ${more.join("|")}`);
        }
      }
      await t.check(`${username}: no page asks for what is refused`, refused.length === 0, refused.join("; "));
      await t.check(`${username}: no page names what is of others`, said.length === 0, said.slice(0, 12).join("; "));
      await t.check(`${username}: nothing odd is written and no button is off`, odd.length === 0, odd.join("; "));
      await t.check(`${username}: no page breaks`, page.errors.length === 0, page.errors.join("; "));
    });

    // The rack and the device of somebody else are not there, whatever address is typed.
    await t.step(`${username} at the address of others`, async () => {
      const rack = all.racks.find((x) => !known.has(x.name));
      const device = all.devices.find((x) => !known.has(x.name));
      const { page } = await t.open(username, `/racks/${rack.id}`);
      await sleep(900);
      const a = await page.locator("body").innerText();
      await page.goto(`${t.base}/devices/${device.id}`);
      await sleep(900);
      const b = await page.locator("body").innerText();
      await t.check(`${username}: the page of what is of others names nothing`, !a.includes(rack.name) && !b.includes(device.name), `${rack.name}, ${device.name}`);
    });
  }

  // A page that is not theirs, and an address that there is nothing at, say so where they are: the overview in their place
  // told nobody that the link did not work.
  await t.step("addresses that are no page for them", async () => {
    const { page } = await t.open("omar", "/settings");
    const main = page.locator("main");
    const at = async (path) => {
      await page.goto(t.base + path);
      await page.locator("main h1").waitFor();
      await sleep(400);
      return `${await page.locator("main h1").innerText()}: ${(await main.innerText()).replace(/\n+/g, " | ")} @ ${page.url().slice(t.base.length)}`;
    };
    for (const [path, title] of [["/settings", "Settings"], ["/users", "Users"], ["/alerts", "Alerts"], ["/import", ""], ["/devices/find", "Discover devices"]]) {
      const said = await at(path);
      await t.check(`teams: ${path} is said to be closed to them, and stays in the address`, said.includes("Your account does not have access to this page.") && said.startsWith(title) && said.endsWith(`@ ${path}`), said);
    }
    const none = await at("/no/such-page");
    await t.check("teams: an address of nothing is said to be one", none.includes("There is no page at this address.") && none.includes("/no/such-page") && none.endsWith("@ /no/such-page"), none);
    // One of others and one that never was read the same, and neither is said to be deleted.
    const known = new Set((await (await login(t.base, "omar")).get("/devices?limit=1000")).items.map((x) => x.id));
    const theirs = await at(`/devices/${all.devices.find((x) => !known.has(x.id)).id}`);
    const never = await at("/devices/999999");
    const words = "it is not in a place you can see";
    await t.check("teams: a device of others and one that never was are told alike", theirs.includes(words) && theirs.replace(/@.*/, "") === never.replace(/@.*/, ""), `${theirs}; ${never}`);
    // Their racks have a budget, and no chain of power is theirs to see.
    await page.goto(t.base + "/power");
    const mine = (await (await login(t.base, "omar")).get("/power")).racks.filter((x) => x.budget_w != null);
    await t.check("teams: what their racks draw is on the page of power, also without a chain", mine.length > 0 && (await waitFor(() => main.getByRole("link", { name: mine[0].rack_name, exact: true }).isVisible())), mine.map((x) => x.rack_name).join(", "));
  });

  // A work order is given to a person by their name, and made by the same one.
  await t.step("who did something, by their name", async () => {
    const made = await api.post("/work-orders", { title: "By name", state: "planned" });
    await whole.goto(`${t.base}/work/${made.id}`);
    const by = whole.getByText(/^Made by /);
    await by.waitFor();
    await t.check("teams: who made a work order is said by their name, with the user name to point at", (await waitFor(async () => (await by.innerText()).includes("Avery Admin"))) && (await by.getAttribute("title")) === "admin", await by.innerText());
  });

  // What a person of a team adds is theirs from the start, and what is of others is offered to nobody.
  await t.step("somebody of a team adds a device, and puts nothing into the racks of others", async () => {
    const mine = await login(t.base, "omar");
    const list = (await mine.get("/racks")).items;
    const other = list.find((x) => x.name_only);
    const { page } = await t.open("omar", "/devices");
    await page.getByRole("button", { name: "Add device" }).first().click();
    const sheet = page.locator("aside[role=dialog]");
    await sheet.getByLabel("Name", { exact: true }).or(sheet.getByLabel("Alias", { exact: true })).first().fill("omar-new");
    await sheet.getByRole("button", { name: "Create", exact: true }).click();
    const made = await waitFor(async () => (await api.get("/devices?q=omar-new")).items[0]);
    await t.check("forms: a device that one of a team adds is the team's", made?.team?.name === "AI research" && !made.team.inherited, JSON.stringify(made?.team ?? (await sheet.innerText().catch(() => "")).slice(0, 200)));

    if (other) {
      await page.goto(`${t.base}/racks`);
      const row = page.locator("main tbody tr", { hasText: other.name }).first();
      await t.check("racks: one of others says so in the place of its team", (await row.innerText()).includes("Another team"), await row.innerText());
      await row.locator("input[type=checkbox]").check();
      await t.check("racks: one of others is not given to a team", (await page.getByLabel("Set the team").count()) === 0);
    }
    await page.goto(`${t.base}/spares`);
    await page.locator("main h1").waitFor();
    await sleep(700);
    await t.check("spares: who has a team alone is not asked to add one", (await page.getByRole("button", { name: "Add spare part" }).count()) === 0);
  });

  // A device's page asked for one thing less while it did not know yet whose the device is, and fell over in some of the times.
  await t.step("the page of a device opens every time", async () => {
    const mine = await login(t.base, "hana");
    const d = (await mine.get("/devices?limit=1000")).items.find((x) => x.kind === "server" && x.host_ip);
    const { page } = await t.open("hana", "/devices");
    let fell = 0;
    for (let i = 0; i < 8; i++) {
      await page.goto(`${t.base}/devices/${d.id}`);
      await page.locator("main h1, [data-broken]").first().waitFor();
      await sleep(400);
      fell += await page.locator("[data-broken]").count();
    }
    await t.check("devices: the page of one opens every time for an operator of its room", fell === 0, `${fell} of 8 fell over`);
  });

  // The team of a rack has what it is called and what is in it; where it stands and how large it is are for its room.
  await t.step("the form of a rack for its team and for its room", async () => {
    const own = racks.find((x) => x.team?.name === "AI research");
    const room = racks.find((x) => x.room_name === "Hall B");
    const asked = ["Row", "Height", "Width", "Depth"];
    for (const [username, rack, want] of [["omar", own, 0], ["hana", room, asked.length]]) {
      const { page } = await t.open(username, `/racks/${rack.id}`);
      await page.getByRole("button", { name: "Edit rack" }).first().click();
      const sheet = page.locator("aside[role=dialog]");
      await sheet.getByLabel("Name", { exact: true }).waitFor();
      let there = 0;
      for (const label of asked) there += await sheet.getByLabel(label).count();
      await t.check(`${username}: the form asks for the place and the size of a rack of theirs only with its room`, there === want, `${there} of ${asked.length}`);
      await sheet.getByLabel("Notes").fill("changed by " + username);
      await sheet.getByRole("button", { name: "Save", exact: true }).click();
      const now = await waitFor(async () => {
        const x = await api.get(`/racks/${rack.id}`);
        return x.description === "changed by " + username && x;
      });
      await t.check(`${username}: the rack is saved where it stands`, now && now.x_mm === rack.x_mm && now.width_mm === rack.width_mm && now.height_u === rack.height_u, JSON.stringify(now ?? null).slice(0, 120));
    }
  });

  await t.step("a team from the list", async () => {
    const { page } = await t.open("admin", "/teams");
    await page.getByRole("button", { name: "Add team" }).click();
    const sheet = page.locator("aside[role=dialog]");
    await sheet.getByLabel("Name", { exact: true }).fill("Storage");
    await sheet.getByRole("button", { name: "Create", exact: true }).click();
    await waitFor(async () => (await api.get("/teams")).items.some((x) => x.name === "Storage"));
    const made = (await api.get("/teams")).items.find((x) => x.name === "Storage");
    await t.check("teams: one is added from the list", !!made, JSON.stringify(made ?? null).slice(0, 80));

    // Two racks are given to it from the list of racks.
    await page.goto(`${t.base}/racks`);
    const first = racks.slice(0, 2);
    for (const x of first) await page.locator("main tbody tr", { hasText: x.name }).first().locator("input[type=checkbox]").check();
    await page.getByLabel("Set the team").first().click();
    await page.getByRole("option", { name: "Storage" }).click();
    const has = await waitFor(async () => (await api.get(`/racks?team=${made.id}`)).items.length === 2);
    await t.check("teams: racks are given to one from their list", has, `racks of it ${(await api.get(`/racks?team=${made.id}`)).items.length}`);
  });

  await t.step("an account that is given a room", async () => {
    const { page } = await t.open("admin", "/users");
    await page.getByRole("button", { name: "Add user" }).click();
    const sheet = page.locator("aside[role=dialog]");
    await sheet.getByLabel("User name").fill("rhea");
    await sheet.getByLabel("Password", { exact: true }).fill(password);
    await sheet.getByLabel("Confirm password").fill(password);
    await sheet.getByRole("radio", { name: "Operator" }).or(sheet.getByRole("button", { name: "Operator" })).first().click();
    await sheet.getByRole("radio", { name: "Only some places" }).or(sheet.getByRole("button", { name: "Only some places" })).first().click();
    await sheet.getByLabel("Add site or server room").first().click();
    await page.getByRole("option", { name: "Hall A" }).click();
    await sheet.getByLabel("Teams").first().click();
    await page.getByRole("option", { name: "Storage" }).click();
    await sheet.getByRole("button", { name: "Create", exact: true }).click();
    const u = await waitFor(async () => (await api.get("/users")).items.find((x) => x.username === "rhea"));
    await t.check("users: one is put into a team with the account", u?.teams.map((x) => x.name).join() === "Storage", JSON.stringify(u?.teams ?? null));
    await t.check("users: one is given a room", u && !u.everywhere && u.places.length === 1 && u.places[0].room_name === "Hall A" && u.places[0].role === "operator", JSON.stringify(u ?? null).slice(0, 200));
  });
}
