// Teams and people who are given a part of the places: the list of teams and the page of one, the forms of a team, an
// account and a group, the lists by team, the plan painted by it, and what somebody of one team sees: the overview, a rack of
// their own with a switch of others in it, a rack that is there for one device of theirs, a list, and a cable that goes elsewhere.
const at = {};

export async function seed({ api, ids }) {
  const user = async (username, display_name, role, more) => (at[username] = await api("POST", "/users", { username, display_name, password: "made-up-password-9", role, ...more }));
  await user("mina", "Mina Operator", "operator", { everywhere: false });
  await user("theo", "Theo Viewer", "viewer", { everywhere: false });
  await user("lena", "Lena Viewer", "viewer", { places: [{ room_id: ids.hall, role: "operator" }] });
  await user("noor", "Noor Newcomer", "viewer", { everywhere: false });
  const ai = await api("POST", "/teams", { name: "AI research", mark: "AI", description: "The GPU racks", members: [at.mina.id, at.theo.id], places: [] });
  const plt = await api("POST", "/teams", { name: "Platform", mark: "PLT", description: "The compute racks and what runs on them", members: [at.lena.id] });
  const net = await api("POST", "/teams", { name: "Network", mark: "NET", description: "The switches in every rack" });
  await api("POST", "/teams/assign", { team_id: ai.id, racks: [ids.racks[0], ids.racks[2]], devices: [] });
  await api("POST", "/teams/assign", { team_id: plt.id, racks: [ids.racks[1], ids.racks[3], ids.racks[5]], devices: [] });
  const devices = (await api("GET", "/devices?limit=1000&sort=name")).items;
  const by = Object.fromEntries(devices.map((d) => [d.name, d]));
  const tors = devices.filter((d) => /^sw-a\d-tor$/.test(d.name));
  await api("POST", "/teams/assign", { team_id: net.id, racks: [], devices: tors.map((d) => d.id) });
  // Two machines of the team stand in a rack of others.
  const guests = devices.filter((d) => d.rack_id === ids.racks[3] && d.kind === "server").slice(0, 2);
  await api("POST", "/teams/assign", { team_id: ai.id, racks: [], devices: guests.map((d) => d.id) });
  const mine = devices.filter((d) => d.rack_id === ids.racks[0] && d.kind === "server");
  for (const [i, d] of mine.slice(0, 3).entries())
    await api("POST", "/cables", { a: { device_id: d.id, port: "eth7" }, b: { device_id: by["sw-a1-tor"].id, port: `Ethernet3${i}` }, kind: "dac", color: "#2f6fb3", length_m: 2, label: `AI-${i + 1}`, status: "connected" });
  Object.assign(at, { ai: ai.id, own: ids.racks[0], guest: ids.racks[3], device: mine[0].id });
}

export async function run({ page, base, ids, width, theme, locale, ko, shot }) {
  const L = (en, k) => (ko ? k : en);
  // What an admin has.
  await page.goto(base + "/teams");
  await page.locator("main tbody tr").nth(2).waitFor();
  await shot("teams-list", true);
  await page.getByRole("button", { name: L("Add team", "팀 추가") }).first().click();
  await page.getByRole("dialog").waitFor();
  await shot("teams-form");
  await page.goto(`${base}/teams/${at.ai}`);
  await page.locator("main tbody tr").first().waitFor();
  await shot("teams-one", true);
  await page.goto(base + "/users");
  await page.locator("main tbody tr").first().waitFor();
  await shot("teams-users", true);
  await page.goto(base + "/users");
  await page.getByText("Mina Operator").first().click();
  await page.getByRole("dialog").waitFor();
  await shot("teams-user");
  await page.goto(base + "/racks");
  await page.locator("main tbody tr").first().waitFor();
  await shot("teams-racks");
  await page.goto(`${base}/devices?team=${at.ai}`);
  await page.locator("main tbody tr").first().waitFor();
  await shot("teams-devices");
  if (width >= 1000) {
    await page.goto(`${base}/plan/${ids.hall}`);
    await page.locator(`[data-key="rack:${at.own}"]`).waitFor();
    await page.getByRole("button", { name: L("Color by", "색상 기준") }).click();
    await page.getByRole("option", { name: L("Team", "팀"), exact: true }).click();
    await page.mouse.move(5, 5);
    await shot("teams-plan");
    await page.getByRole("button", { name: L("Color by", "색상 기준") }).click();
    await page.getByRole("option", { name: L("Health", "진단"), exact: true }).click();
  }
  // What somebody of one team has, and somebody who was given nothing yet.
  for (const who of ["mina", "noor"]) {
    const ctx = await page.context().browser().newContext({ viewport: page.viewportSize(), locale: locale === "ko" ? "ko-KR" : "en-US", colorScheme: theme, timezoneId: "Asia/Seoul" });
    const p = await ctx.newPage();
    const r = await p.request.post(base + "/api/v1/auth/login", { data: { username: who, password: "made-up-password-9" } });
    if (!r.ok()) throw new Error(`login ${who}: ${r.status()}`);
    const me = await (await p.request.get(base + "/api/v1/auth/me")).json();
    await p.request.put(base + "/api/v1/auth/prefs", { headers: { "X-CSRF-Token": me.csrf, "Content-Type": "application/json", "If-Match": `"${me.user.version}"` }, data: { display_name: me.user.display_name, locale, theme } });
    const go = async (path, name, full = false) => {
      await p.goto(base + path);
      await p.locator("main h1, main h2, main .panel, main svg").first().waitFor();
      await p.waitForTimeout(500);
      await shot(name, full, p);
    };
    await go("/", `teams-${who}-overview`, true);
    await go("/racks", `teams-${who}-racks`);
    if (who === "mina") {
      await go("/devices", "teams-mina-devices");
      await go(`/racks/${at.own}`, "teams-mina-own");
      await go(`/racks/${at.guest}`, "teams-mina-guest");
      await go(`/devices/${at.device}/network`, "teams-mina-network");
      await go("/cables", "teams-mina-cables");
      await go(`/plan/${ids.hall}`, "teams-mina-plan");
      await go("/teams", "teams-mina-teams");
    } else {
      await go("/devices", "teams-noor-devices");
      await go("/plan", "teams-noor-plan");
    }
    await ctx.close();
  }
}
