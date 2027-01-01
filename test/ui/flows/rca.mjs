// A root cause analysis from end to end: begun from ticked issues, with its times, devices and timeline there at once; what
// people write on its page, also while somebody else writes in it; the timeline marked, hidden and added to; the paper and
// its files; all actions on one list, the analysis, the ways to it from an issue and a device, and what a viewer may do.
import { Api, password, waitFor } from "./lib.mjs";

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
  const has = new Set((await api.get("/rcas")).items.flatMap((r) => r.issues.map((i) => i.issue_id)));
  const device = (await api.get("/devices?q=cn017")).items.find((d) => d.name === "cn017");
  const two = (await api.get(`/issues?device=${device.id}&state=open&limit=50`)).items.filter((i) => !has.has(i.id)).slice(0, 2);
  const { page } = await t.open("admin", `/issues?q=${device.name}`);
  const sheet = page.getByRole("dialog").last();
  const part = (name) => page.locator(`[data-part-of="${name}"]`);
  const figure = (key) => page.locator(`[data-figure="${key}"]`);
  const id = () => Number(new URL(page.url()).pathname.split("/").at(-1));
  const now = () => api.get(`/rcas/${id()}`);
  const toast = (text) => page.getByText(text, { exact: true }).first().waitFor();

  await t.step("begun from issues", async () => {
    await page.locator(`tr[data-row="${two[0].id}"] .check`).check();
    await page.locator(`tr[data-row="${two[1].id}"] .check`).check();
    await page.getByRole("link", { name: "RCA", exact: true }).click();
    await sheet.getByLabel("Title").waitFor();
    const s = await api.get(`/rcas/suggest?issue=${two[0].id},${two[1].id}`);
    await t.check("form: the title is there", await waitFor(async () => (await sheet.getByLabel("Title").inputValue()).startsWith(device.name)), await sheet.getByLabel("Title").inputValue());
    await t.check("form: so is when it began", await waitFor(async () => (await sheet.getByLabel("Started").inputValue()) === s.started_at.slice(0, 16).replace("T", " ")), await sheet.getByLabel("Started").inputValue());
    await t.check("form: and how bad it was", await sheet.getByRole("radio", { name: new RegExp(s.severity, "i") }).isChecked());
    await t.check("form: its issues are listed", (await sheet.getByRole("button", { name: /^Remove / }).count()) === 2);
    await t.check("form: what began at the same time is offered", s.near.length === 0 || (await sheet.getByText("Started at about the same time").isVisible()), `${s.near.length}`);
    // A time before it began, and one that is none.
    await sheet.getByLabel(/^Resolved/).fill("2020-01-01 10:00");
    await t.check("form: an end before the beginning is none", (await sheet.getByText("This is before it started.").isVisible()) && (await sheet.getByRole("button", { name: "Create" }).isDisabled()));
    await sheet.getByLabel(/^Resolved/).fill("tomorrow or so");
    await t.check("form: nor is what is no time", await sheet.getByText("Enter a time such as 2027-01-31 09:30.").isVisible());
    await sheet.getByLabel(/^Resolved/).fill("");
    await sheet.getByLabel("Title").fill("cn017 lost a power supply");
    await sheet.getByRole("button", { name: "Create" }).click();
    await page.waitForURL(/\/rca\/\d+$/);
    const r = await now();
    await t.check("report: it has the issues and the device", r.issues.length === 2 && r.things.length === 1 && r.things[0].device_id === device.id && r.title === "cn017 lost a power supply", JSON.stringify(r.things));
    await t.check("report: the second of when it began is kept", r.started_at === s.started_at, `${r.started_at} ${s.started_at}`);
    await t.check("report: the timeline is filled in", r.entries.some((e) => e.kind === "issue_opened") && (await waitFor(async () => (await page.locator("[data-entry]").count()) > 0)), JSON.stringify(r.entries.map((e) => e.kind)));
    await t.check("report: a value that was read for the first time is no change", r.entries.every((e) => e.kind !== "change" || e.said.old !== undefined), String(r.entries.filter((e) => e.kind === "change").length));
    await t.check("report: a bar for each issue", (await page.locator(".lane-bar").count()) === 2);
  });

  await t.step("what people write", async () => {
    await t.check("parts: the first empty one is what comes next", (await part("summary").getAttribute("data-lit")) === "now" && (await page.locator('[data-lit="now"]').count()) === 1);
    await part("summary").getByRole("button", { name: "Write Summary" }).click();
    await part("summary").getByRole("textbox").fill("A power supply failed.");
    // Somebody else writes another part meanwhile.
    const r = await now();
    const { title, state, severity, started_at, things, issues } = r;
    const input = { title, state, severity, started_at, issues: issues.map((i) => ({ issue_id: i.issue_id })), things: things.map((x) => ({ device_id: x.device_id })), impact: "No job was lost." };
    await api.put(`/rcas/${r.id}`, input, r.version);
    await part("summary").getByRole("button", { name: "Save" }).click();
    await t.check("parts: both are kept", await waitFor(async () => { const x = await now(); return x.summary === "A power supply failed." && x.impact === "No job was lost."; }), JSON.stringify(await now()).slice(0, 400));
    await t.check("parts: the light goes on to the next", await waitFor(async () => (await part("causes").getAttribute("data-lit")) === "now"));
    await part("summary").getByRole("button", { name: "Edit Summary" }).click();
    await part("summary").getByRole("textbox").fill("Something else");
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: "Leave", exact: true }).click();
    await t.check("parts: what is thrown away is gone", await waitFor(async () => (await part("summary").innerText()).includes("A power supply failed.")), await part("summary").innerText());

    await part("causes").getByRole("button", { name: "Add a cause" }).click();
    await t.check("cause: the first is the root", await sheet.getByRole("radio", { name: "Root cause" }).isChecked());
    await sheet.getByLabel("Type", { exact: true }).click();
    await page.getByRole("option", { name: "Power" }).click();
    await sheet.getByLabel("Cause", { exact: true }).fill("The feed of PDU B has spikes");
    for (const [i, why] of ["The supply burnt out", "It had high voltage", "Nobody measures the feed"].entries()) {
      await sheet.getByRole("button", { name: "Ask why again" }).click();
      await t.check(`cause: why ${i + 1} has the keyboard`, await waitFor(() => sheet.getByLabel(`Why ${i + 1}`, { exact: true }).evaluate((e) => e === document.activeElement)));
      await page.keyboard.type(why);
    }
    await sheet.getByRole("button", { name: "Remove why 2" }).click();
    await sheet.getByRole("button", { name: "Save" }).click();
    await t.check("cause: it is stored with its answers", await waitFor(async () => { const c = (await now()).causes[0]; return c?.role === "root" && c.kind === "power" && c.whys.join() === "The supply burnt out,Nobody measures the feed"; }), JSON.stringify((await now()).causes));
    await part("causes").getByRole("button", { name: "Add a cause" }).click();
    await t.check("cause: the next is not", !(await sheet.getByRole("radio", { name: "Root cause" }).isChecked()));
    await sheet.getByLabel("Cause", { exact: true }).fill("Nobody saw the alert");
    await sheet.getByRole("button", { name: "Save" }).click();
    await t.check("cause: both are there", await waitFor(async () => (await now()).causes.length === 2));
    await part("causes").getByRole("button", { name: /^Edit cause: Nobody saw/ }).click();
    await sheet.getByRole("button", { name: "Delete" }).click();
    await t.check("cause: and one is gone", await waitFor(async () => { const c = (await now()).causes; return c.length === 1 && c[0].role === "root"; }));
  });

  await t.step("what is done about it", async () => {
    const add = async (text, fill) => {
      await part("actions").getByRole("button", { name: "Add an action" }).click();
      await sheet.getByLabel("Action", { exact: true }).fill(text);
      await fill?.();
      await sheet.getByRole("button", { name: "Save" }).click();
      await part("actions").getByText(text).waitFor();
    };
    await add("Measure the feed", async () => {
      await sheet.getByLabel(/^Owner/).fill("Electrician");
      await sheet.getByLabel(/^Due/).fill("2026-01-05");
      await page.keyboard.press("Tab");
    });
    await add("Alert on high voltage", async () => sheet.getByRole("radio", { name: "Detection" }).click());
    let r = await now();
    await t.check("action: they are stored", r.actions.length === 2 && r.actions[0].owner === "Electrician" && r.actions[0].due_on === "2026-01-05" && r.actions[1].kind === "detect", JSON.stringify(r.actions));
    await t.check("action: one whose day has passed is said in the head", await page.getByText("1 action overdue").first().isVisible());
    await part("actions").getByRole("checkbox", { name: "Done: Alert on high voltage" }).click();
    await t.check("action: ticked it is done today", await waitFor(async () => !!(await now()).actions[1].done_on));
    await t.check("action: the figure goes with it", await waitFor(async () => (await figure("actions").innerText()).includes("1 / 2")), await figure("actions").innerText());
    await part("actions").getByRole("button", { name: "More for Measure the feed" }).click();
    await page.getByRole("menuitem", { name: "Make a work order" }).click();
    await t.check("action: it becomes a work order", await waitFor(async () => (await now()).actions[0].work?.name === "Measure the feed"), JSON.stringify((await now()).actions[0]));
    await part("actions").getByRole("button", { name: "More for Alert on high voltage" }).click();
    await page.getByRole("menuitem", { name: "Move up" }).click();
    await t.check("action: and moves up", await waitFor(async () => (await now()).actions[0].text === "Alert on high voltage"));
    r = await now();
    await page.goto(`${t.base}/work/${r.actions[1].work_order_id}`);
    await t.check("action: the work order says where it comes from", await waitFor(async () => (await page.locator("main").innerText()).includes("cn017 lost a power supply")), await page.locator("main").innerText());
    await page.goBack();
    await part("actions").waitFor();
  });

  await t.step("the timeline", async () => {
    const box = page.getByRole("region", { name: "Timeline" });
    const line = (text) => box.locator("li[data-entry]").filter({ hasText: text });
    await box.getByRole("button", { name: "Add an entry" }).click();
    await box.getByLabel("What happened").fill("At the rack, the supply is dark");
    await box.getByRole("button", { name: "Save" }).click();
    await line("At the rack").waitFor();
    await t.check("timeline: the line that was written is shown where it stands", await waitFor(async () => (await line("At the rack").locator(".rca-line").getAttribute("data-marked")) === "true"));
    await line("At the rack").getByRole("button", { name: /^More for/ }).click();
    await page.getByRole("menuitem", { name: "Edit" }).click();
    await box.getByLabel("What happened").fill("At the rack, the supply is dark and warm");
    await box.getByRole("button", { name: "Save" }).click();
    await line("dark and warm").waitFor();
    await line("dark and warm").getByRole("button", { name: /^More for/ }).click();
    await page.getByRole("menuitem", { name: "Mark as key" }).click();
    await t.check("timeline: it is marked", await waitFor(async () => (await now()).entries.find((e) => e.text.includes("warm"))?.pinned === true));
    const all = (await now()).entries.length;
    const other = (await now()).entries.find((e) => e.kind === "log" || e.kind === "issue_acked" || e.kind === "issue_opened");
    await box.locator(`[data-entry="${other.id}"]`).getByRole("button", { name: /^More for/ }).click();
    await page.getByRole("menuitem", { name: "Hide from the report" }).click();
    await t.check("timeline: a hidden line is not seen", await waitFor(async () => (await box.locator(`[data-entry="${other.id}"]`).count()) === 0));
    await box.getByRole("button", { name: "More for Timeline" }).click();
    await page.getByRole("menuitemradio", { name: "Show hidden entries (1)" }).click();
    await t.check("timeline: but when it is asked for", await waitFor(async () => (await box.locator(`[data-entry="${other.id}"]`).count()) === 1));
    await box.getByRole("button", { name: "More for Timeline" }).click();
    await page.getByRole("menuitem", { name: "Collect records again" }).click();
    await toast("Timeline collected again");
    const r = await now();
    await t.check("timeline: collected again it has the same, and what was said of it", r.entries.length >= all && r.entries.find((e) => e.id === other.id)?.hidden === true && r.entries.some((e) => e.text.includes("warm")), `${all} ${r.entries.length}`);
    await box.getByRole("radio", { name: "Key entries" }).click();
    await t.check("timeline: the key entries alone", await waitFor(async () => (await box.locator("[data-entry]").count()) === r.entries.filter((e) => e.pinned || ["note", "issue_opened", "issue_closed"].includes(e.kind)).length), String(await box.locator("[data-entry]").count()));
    const bar = page.locator(".lane-bar").last();
    await bar.click();
    await t.check("timeline: a bar leads to its line", await waitFor(async () => (await box.locator('.rca-line[data-marked="true"]').count()) === 1));
    await line("dark and warm").getByRole("button", { name: /^More for/ }).click();
    await page.getByRole("menuitem", { name: "Delete" }).click();
    await t.check("timeline: what somebody wrote is deleted", await waitFor(async () => !(await now()).entries.some((e) => e.text.includes("warm"))));
  });

  await t.step("read, and done", async () => {
    await part("lessons").getByRole("button", { name: "Write Lessons learned" }).click();
    await part("lessons").getByRole("textbox").fill("Measure before it burns.");
    await page.keyboard.press("Control+Enter");
    await t.check("parts: Ctrl+Enter saves", await waitFor(async () => (await now()).lessons === "Measure before it burns."));
    await t.check("parts: nothing is lit once all say something", await waitFor(async () => (await page.locator('[data-lit="now"]').count()) === 0));
    await page.getByRole("button", { name: "Send to review" }).click();
    await toast("Now in review");
    await page.getByRole("button", { name: "Mark as done" }).click();
    await toast("Marked as done");
    await t.check("state: it is done", (await now()).state === "done");
    await page.getByRole("button", { name: "Report", exact: true }).click();
    const paper = page.locator(".paper");
    await t.check("paper: it has what was written", await waitFor(async () => { const x = await paper.innerText(); return ["A power supply failed.", "No job was lost.", "Nobody measures the feed", "Electrician", "Measure before it burns."].every((w) => x.includes(w)); }), await paper.innerText());
    await page.getByRole("radio", { name: "한국어" }).click();
    await t.check("paper: in Korean too", await waitFor(async () => (await paper.innerText()).includes("근본 원인")));
    await page.getByRole("alertdialog").getByRole("button", { name: "Export" }).click();
    const [file] = await Promise.all([page.waitForEvent("download"), page.getByRole("menuitem", { name: "Excel (.xlsx)" }).click()]);
    await t.check("paper: and as a workbook", file.suggestedFilename().endsWith(".xlsx"), file.suggestedFilename());
    await page.keyboard.press("Escape");
  });

  await t.step("all of them", async () => {
    const mine = id();
    await page.goto(`${t.base}/rca/actions`);
    await t.check("actions: the work order has its action on the list", await waitFor(async () => (await page.locator("main tbody").innerText()).includes("Measure the feed")));
    await page.getByRole("radio", { name: "Overdue" }).click();
    const late = await api.get("/rcas/actions?state=late");
    await t.check("actions: those whose day has passed", await waitFor(async () => (await page.locator("main tbody tr").count()) === late.total), `${late.total}`);
    await page.getByRole("row", { name: /Measure the feed/ }).getByRole("checkbox").click();
    await t.check("actions: one ticked off leaves it", await waitFor(async () => (await api.get(`/rcas/${mine}`)).actions.every((a) => a.done_on) && (await page.getByRole("row", { name: /Measure the feed/ }).count()) === 0));
    await page.goto(`${t.base}/rca/analysis`);
    const a = await api.get("/rcas/analysis?months=12");
    await t.check("analysis: it counts the reports", await waitFor(async () => (await figure("reports").locator(".readout").innerText()).trim() === String(a.reports)), await figure("reports").innerText());
    await page.getByRole("region", { name: "Reports by cause" }).getByRole("link", { name: /^Power/ }).click();
    await t.check("analysis: a cause leads to its reports", (await waitFor(() => page.url().includes("cause=power"))) && (await waitFor(async () => (await page.locator("main tbody").innerText()).includes("cn017 lost a power supply"))), page.url());
    await page.goto(`${t.base}/devices/${device.id}`);
    await t.check("device: an issue leads to its report", await waitFor(async () => (await page.getByRole("link", { name: "Root cause analysis: cn017 lost a power supply" }).count()) === 2));
    await page.goto(`${t.base}/devices/${device.id}/history`);
    await t.check("device: the report is in its history", await waitFor(async () => (await page.locator("main").innerText()).includes("cn017 lost a power supply")));
  });

  await t.step("who only reads", async () => {
    await api.post("/users", { username: "vera", display_name: "", password, role: "viewer", locale: "en" });
    const { page: hers } = await t.open("vera", "/rca");
    await hers.getByRole("link", { name: /cn017 lost a power supply/ }).first().click();
    await hers.locator('[data-part-of="summary"]').waitFor();
    await t.check("viewer: reads it", (await hers.locator("main").innerText()).includes("Nobody measures the feed"));
    await t.check("viewer: and changes nothing", (await hers.getByRole("button", { name: /^(Edit|Add|Write|Mark|Reopen)/ }).count()) === 0 && (await hers.locator('main input[type="checkbox"]:enabled').count()) === 0);
  });

  await t.step("and away", async () => {
    await page.goto(`${t.base}/rca?q=cn017`);
    await page.getByRole("link", { name: /cn017 lost a power supply/ }).first().click();
    await page.getByRole("button", { name: "Edit", exact: true }).click();
    await sheet.getByRole("button", { name: "Delete" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete" }).click();
    await t.check("delete: it is gone", (await waitFor(() => new URL(page.url()).pathname.endsWith("/rca"))) && (await waitFor(async () => !(await api.get("/rcas")).items.some((r) => r.title.startsWith("cn017 lost")))));
    await t.check("delete: and its issues stay", (await api.get(`/issues?id=${two[0].id}`)).items.length === 1);
  });
}
