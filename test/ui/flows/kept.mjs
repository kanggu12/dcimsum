// What people write and tick is kept: boxes ticked one after the other on a slow line, in the words of a step, a cause, an
// action, a line of the timeline, a rack and a site; a picture that is still being sent when one saves; two people in one
// report; and what is typed and not saved yet.
import { Api, password, png, sleep, waitFor } from "./lib.mjs";

export const fresh = true;

const first = async (t) => {
  const r = await fetch(t.base + "/api/v1/setup/admin", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code: t.server.setupCode(), username: "admin", display_name: "Avery Admin", password, locale: "en" }),
  });
  if (!r.ok) throw new Error(`setup admin: ${r.status}`);
  const api = new Api(t.base, r.headers.getSetCookie()[0].split(";")[0], (await r.json()).csrf);
  await api.put("/setup/install", { name: "Test", timezone: "UTC" });
  await api.post("/setup/finish", { start: "example" });
  return api;
};

export default async function (t) {
  const api = await first(t);
  const { page } = await t.open("admin", "/work");
  const sheet = page.getByRole("dialog").last();
  const boxes = (at) => at.locator(".prose input[type=checkbox]");
  const list = (n, done = []) => Array.from({ length: n }, (_, i) => `- [${done.includes(i) ? "x" : " "}] part ${i + 1}`).join("\n");
  // Each answer to a change comes late, as on a line that is far away.
  const slow = (path, ms, method = "PUT") =>
    page.route(path, async (route) => {
      if (route.request().method() === method) await sleep(ms);
      await route.continue();
    });

  await t.step("ticked on a slow line", async () => {
    const w = await api.post("/work-orders", { title: "Slow", kind: "other", state: "planned", notes: list(6) });
    await page.goto(`${t.base}/work/${w.id}`);
    await boxes(page.locator("main")).nth(5).waitFor();
    await slow("**/api/v1/work-orders/*", 500);
    for (const i of [0, 1, 2, 4, 5]) await boxes(page.locator("main")).nth(i).click();
    await t.check("slow: all that were ticked are shown so at once", (await boxes(page.locator("main")).evaluateAll((l) => l.map((b) => b.checked).join())) === "true,true,true,false,true,true");
    await t.check("slow: and all of them are stored", await waitFor(async () => (await api.get(`/work-orders/${w.id}`)).notes === list(6, [0, 1, 2, 4, 5]), 15000), (await api.get(`/work-orders/${w.id}`)).notes);
    await t.check("slow: nothing went wrong meanwhile", (await page.locator(".toast").count()) === 0);
    await page.unroute("**/api/v1/work-orders/*");
  });

  await t.step("ticked in the words of a step", async () => {
    const w = await api.post("/work-orders", { title: "Steps", kind: "other", state: "planned" });
    await api.post(`/work-orders/${w.id}/steps`, { kind: "note", text: list(3) });
    const text = async () => (await api.get(`/work-orders/${w.id}`)).steps[0].text;
    await page.goto(`${t.base}/work/${w.id}`);
    await boxes(page.locator("main")).nth(1).click();
    await t.check("step: a box is stored on the page of the order", await waitFor(async () => (await text()) === list(3, [1])), await text());
    await page.goto(`${t.base}/work/${w.id}/steps`);
    await boxes(page.locator("main")).nth(2).click();
    await t.check("step: and where one works through it", await waitFor(async () => (await text()) === list(3, [1, 2])), await text());
  });

  await t.step("ticked in the notes of a rack and a site", async () => {
    const rack = (await api.get("/racks")).items[0];
    const { version, ...was } = await api.get(`/racks/${rack.id}`);
    const input = Object.fromEntries(["room_id", "name", "row_label", "height_u", "x_mm", "y_mm", "rotation", "width_mm", "depth_mm", "max_weight_kg", "power_budget_w", "status", "locked", "team_id"].filter((k) => was[k] !== undefined).map((k) => [k, was[k]]));
    await api.put(`/racks/${rack.id}`, { ...input, description: "## Keys\n\n" + list(2) }, version);
    await page.goto(`${t.base}/racks/${rack.id}`);
    const notes = page.getByRole("region", { name: "Notes" });
    await notes.getByRole("heading", { name: "Keys" }).waitFor();
    await boxes(notes).first().click();
    await t.check("rack: what is written about it is on its page, and ticked there", await waitFor(async () => (await api.get(`/racks/${rack.id}`)).description === "## Keys\n\n" + list(2, [0])), (await api.get(`/racks/${rack.id}`)).description);
    const site = (await api.get("/sites")).items[0];
    await api.put(`/sites/${site.id}`, { name: site.name, description: "Gate 3, ask for **Lee**\n\n" + list(1) }, site.version);
    await page.goto(`${t.base}/plan`);
    const of = page.getByRole("region", { name: site.name });
    await of.getByText("ask for").waitFor();
    await boxes(of).first().click();
    await t.check("site: so is what is written about a site", await waitFor(async () => (await api.get("/sites")).items[0].description.endsWith(list(1, [0]))), (await api.get("/sites")).items[0].description);
  });

  await t.step("a picture on its way", async () => {
    await slow("**/api/v1/pictures", 1500, "POST");
    await page.goto(t.base + "/work");
    await page.getByRole("button", { name: "New work order" }).first().click();
    await sheet.getByLabel("Title").fill("Sent late");
    await sheet.getByLabel("Notes").click();
    await page.keyboard.type("The rack:");
    const [chooser] = await Promise.all([page.waitForEvent("filechooser"), sheet.getByRole("toolbar", { name: "Text tools" }).getByRole("button", { name: "Picture" }).click()]);
    await chooser.setFiles({ name: "rack.png", mimeType: "image/png", buffer: png(40, 20, () => [60, 74, 84]) });
    const save = sheet.getByRole("button", { name: "Create" });
    await t.check("picture: while it is sent the form cannot be saved", await waitFor(() => save.isDisabled()));
    await page.keyboard.press("Control+Enter");
    await t.check("picture: not by the keys either", (await api.get("/work-orders?q=Sent late")).total === 0 && (await sheet.isVisible()));
    await t.check("picture: once it is there it can", await waitFor(() => save.isEnabled()));
    await save.click();
    await sheet.waitFor({ state: "hidden" });
    const made = (await api.get("/work-orders?q=Sent late")).items[0];
    await t.check("picture: and it is stored with the text", /!\[\]\(\/pictures\//.test((await api.get(`/work-orders/${made.id}`)).notes), (await api.get(`/work-orders/${made.id}`)).notes);
    await page.unroute("**/api/v1/pictures");
  });

  await t.step("two people in one report", async () => {
    const at = new Date(Date.now() - 86_400_000).toISOString();
    const base = { title: "Kept", severity: "major", state: "draft", started_at: at, summary: list(2) };
    const r = await api.post("/rcas", { ...base, causes: [{ role: "root", kind: "power", text: "The feed\n\n" + list(2), whys: [] }], actions: [{ kind: "fix", text: "Measure\n\n" + list(2) }] });
    const now = () => api.get(`/rcas/${r.id}`);
    const theirs = async (change) => {
      const x = await now();
      await api.put(`/rcas/${r.id}`, { title: x.title, severity: x.severity, state: x.state, started_at: x.started_at, summary: x.summary, causes: x.causes, actions: x.actions.map((a) => ({ kind: a.kind, text: a.text, owner: a.owner })), ...change(x) }, x.version);
    };
    const part = (name) => page.locator(`[data-part-of="${name}"]`);
    await page.goto(`${t.base}/rca/${r.id}`);
    await part("causes").getByRole("button", { name: /^Edit cause/ }).first().waitFor();
    for (const name of ["summary", "causes", "actions"]) await boxes(part(name)).nth(1).click();
    await t.check("report: a box in each of its texts is stored", await waitFor(async () => { const x = await now(); return x.summary === list(2, [1]) && x.causes[0].text.endsWith(list(2, [1])) && x.actions[0].text.endsWith(list(2, [1])); }), JSON.stringify(await now()).slice(0, 600));
    // Somebody puts another cause before the one that is being written.
    await part("causes").getByRole("button", { name: /^Edit cause: The feed/ }).click();
    await sheet.getByRole("button", { name: "Ask why again" }).click();
    await page.keyboard.type("Nobody measures it");
    await theirs((x) => ({ causes: [{ role: "trigger", kind: "work", text: "A breaker was tested", whys: [] }, ...x.causes] }));
    await sheet.getByRole("button", { name: "Save" }).click();
    await sheet.waitFor({ state: "hidden" });
    const both = (await now()).causes;
    await t.check("report: both causes are there, each with its own", both.length === 2 && both[0].text === "A breaker was tested" && !both[0].whys?.length && both[1].whys?.[0] === "Nobody measures it", JSON.stringify(both));
    // And now the same one.
    await part("causes").getByRole("button", { name: /^Edit cause: The feed/ }).click();
    await sheet.getByLabel("Cause", { exact: true }).click();
    await page.keyboard.press("Control+Home");
    await page.keyboard.type("Mine: ");
    await theirs((x) => ({ causes: x.causes.map((c) => (c.role === "root" ? { ...c, text: "Theirs" } : c)) }));
    await sheet.getByRole("button", { name: "Save" }).click();
    const question = page.getByRole("alertdialog");
    await question.waitFor();
    await t.check("report: of the same one it is asked whose stays", (await question.getByRole("button").count()) >= 2 && (await now()).causes.some((c) => c.text === "Theirs"), await question.innerText());
    await page.keyboard.press("Escape");
    await question.waitFor({ state: "hidden" });
    await sheet.getByRole("button", { name: "Cancel" }).click();
    await question.getByRole("button", { name: "Leave" }).click();
    await sheet.waitFor({ state: "hidden" });

    const line = page.getByRole("region", { name: "Timeline" });
    await line.getByRole("button", { name: "Add an entry" }).click();
    await line.getByLabel("What happened").click();
    await page.keyboard.type("[] asked the electrician");
    await line.getByRole("button", { name: "Cancel" }).click();
    await t.check("timeline: what is typed is not thrown away without a question", await question.waitFor().then(() => true, () => false));
    await question.getByRole("button", { name: "Keep editing" }).click();
    await line.getByRole("button", { name: "Save" }).click();
    await boxes(line).first().click();
    await t.check("timeline: a box in a line is ticked there", await waitFor(async () => (await now()).entries.some((e) => e.text === "- [x] asked the electrician")), JSON.stringify((await now()).entries.filter((e) => e.kind === "note")));
  });
}
