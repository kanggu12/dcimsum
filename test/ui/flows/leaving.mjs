// What leaves the room, as a person keeps it: a part that goes back to its maker, from the issue that it was found by to
// the day it is closed, with the statement the vendor asks for; and a device that is disposed of, with what was done with
// its disks and the paper of it.
import { Api, password, user, waitFor } from "./lib.mjs";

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
  const today = (await api.get("/warranties")).today;
  const devices = (await api.get("/devices?limit=500&sort=name")).items;
  const named = (name) => devices.find((d) => d.name === name);
  const wide = { ctx: { viewport: { width: 1440, height: 1000 } } };
  // prints has the browser not open its own window for printing, and counts how often it was asked to.
  const prints = (page) =>
    page.evaluate(() => {
      window.__sheets = [];
      window.print = () => {
        window.__sheets.push(document.querySelector("body > .print-sheet")?.textContent ?? "");
        window.dispatchEvent(new Event("afterprint"));
      };
    });

  // A device with a fault that a maker replaces, and no return of it yet.
  const open = (await api.get("/rmas?state=open")).items;
  const has = new Set(open.flatMap((x) => x.items.map((i) => i.issue_id)));
  const one = devices.find((d) => d.issues.some((i) => ["drive", "psu", "dimm"].includes(i.code) && !has.has(i.id)));
  const issue = one?.issues.find((i) => ["drive", "psu", "dimm"].includes(i.code) && !has.has(i.id));
  let made;

  await t.step("a return begun from an issue", async () => {
    const { page } = await t.open("admin", `/devices/${one.id}`, wide);
    await page.locator("main").getByRole("link", { name: "Start an RMA" }).first().click();
    const sheet = page.getByRole("dialog");
    await sheet.waitFor();
    const serial = sheet.getByLabel("Serial");
    await t.check("the form has the part of the issue with its serial number", await waitFor(async () => (await serial.count()) > 0 && (await serial.inputValue()) !== ""), `${one.name} ${issue.code} ${issue.subject}`);
    await t.check("and what is wrong with it", await waitFor(async () => (await sheet.getByLabel("Fault").innerText()).trim() !== ""), await sheet.getByLabel("Fault").innerText());
    await t.check("the address is that of the list again", await waitFor(() => new URL(page.url()).search === ""), page.url());
    const vendor = sheet.getByLabel("Vendor", { exact: true });
    await vendor.fill("Exam");
    await page.getByRole("option").first().click();
    await t.check("a vendor of before is picked after a few letters", (await vendor.inputValue()).startsWith("Exam"), await vendor.inputValue());
    // As the last one with them was, which another vendor's may not be.
    await sheet.getByRole("radio", { name: "Advance replacement" }).click();
    await sheet.getByRole("button", { name: "Create", exact: true }).click();
    await page.waitForURL(/\/rma\/\d+$/);
    made = Number(page.url().split("/").at(-1));
    const now = await api.get(`/rmas/${made}`);
    await t.check("the return is of the device, the part and the issue", now.items[0].device_id === one.id && now.items[0].issue_id === issue.id && !!now.items[0].serial, JSON.stringify(now.items[0]).slice(0, 200));
    await t.check("it is a draft", now.stage === "draft" && (await waitFor(() => page.locator("main").getByText("Draft", { exact: true }).last().isVisible())));

    await prints(page);
    await page.getByRole("button", { name: "Statement" }).click();
    const paper = page.getByRole("alertdialog");
    await t.check("the statement has the serial number of the part", await waitFor(async () => (await paper.locator(".paper").textContent())?.includes(now.items[0].serial)));
    await paper.getByRole("radio", { name: "한국어" }).or(paper.getByRole("button", { name: "한국어" })).first().click();
    await t.check("and is there in Korean while the pages are in English", await waitFor(async () => (await paper.locator(".paper h1").textContent()) === "RMA 명세서"), await paper.locator(".paper h1").textContent());
    // What the issue said was written down in English.
    const said = now.items[0].fault;
    await t.check("what the issue said is in Korean too", await waitFor(async () => !(await paper.locator(".paper").textContent()).includes(said) && /[가-힣]/.test(await paper.locator(".doc-said, .doc td p").first().textContent())), said);
    await t.check("it is of today while it was not asked for yet", (await paper.locator(".paper").textContent()).includes(today));
    await paper.getByRole("button", { name: "Print or save as PDF" }).click();
    const sheets = await waitFor(() => page.evaluate(() => window.__sheets.length && window.__sheets));
    await t.check("it is printed alone, once", sheets?.length === 1 && sheets[0].includes(now.items[0].serial), String(sheets?.length));
    await t.check("and leaves nothing behind", await waitFor(async () => (await page.locator("body > .print-sheet").count()) === 0));
    await paper.getByRole("button", { name: "Close" }).click();
    await t.check("the paper has a button to close it with", await waitFor(async () => (await paper.count()) === 0));
  });

  await t.step("two issues of one disk", async () => {
    // The disk says it of itself, and the kernel of the server does.
    const two = devices.map((d) => ({ d, disk: d.issues.find((i) => i.code === "drive"), log: d.issues.find((i) => i.code === "kernel.hardware") })).find((x) => x.disk && x.log && x.disk.subject === x.log.subject && !has.has(x.disk.id) && !has.has(x.log.id));
    if (!(await t.check("the example has a device with both", !!two))) return;
    const parts = await api.get(`/devices/${two.d.id}/parts`);
    const part = parts.items.find((p) => p.kind === "disk" && p.slot.split(/[^a-z0-9]+/).includes(two.log.subject));
    const { page } = await t.open("admin", `/rma?add=1&device=${two.d.id}&issue=${two.log.id}`, wide);
    const sheet = page.getByRole("dialog");
    await t.check("begun from the log of the server, the form has the disk", await waitFor(async () => (await sheet.getByLabel("Serial").count()) > 0 && (await sheet.getByLabel("Serial").inputValue()) === part?.serial), `${two.d.name} ${two.log.subject} ${part?.serial}`);
    await sheet.getByLabel("Vendor", { exact: true }).fill("Two Issues");
    await sheet.getByRole("button", { name: "Create", exact: true }).click();
    await page.waitForURL(/\/rma\/\d+$/);
    await page.goto(`${t.base}/devices/${two.d.id}`);
    const links = page.locator("main").getByRole("link", { name: "Start an RMA" });
    await page.locator("main").getByText(two.log.subject).first().waitFor();
    await t.check("neither of the two asks for another one", await waitFor(async () => (await links.count()) === 0), String(await links.count()));
  });

  await t.step("its steps", async () => {
    const { page } = await t.open("admin", `/rma/${made}`, wide);
    // The day's name says which step the line is of.
    const at = (name) => page.getByLabel(`${name} on`, { exact: true }).waitFor();
    const record = async (name) => {
      await at(name);
      await page.getByRole("button", { name: "Mark as done" }).click();
    };
    await record("Requested");
    await t.check("the keyboard is in the first field of the next step", await waitFor(async () => page.evaluate(() => document.activeElement?.tagName === "INPUT" && !!document.activeElement.closest("main form"))));
    await t.check("it was asked for today", await waitFor(async () => (await api.get(`/rmas/${made}`)).requested_on === today));
    await at("Approved");
    await page.getByLabel("RMA number").fill("RMA-7001");
    await record("Approved");
    await t.check("the page is named by the number of the return", await waitFor(async () => (await page.getByRole("heading", { level: 1 }).textContent())?.includes("RMA-7001")));
    // The vendor sent the new one at once.
    await at("New part received");
    await page.getByLabel(/^New serial/).fill("NEW-0001");
    await record("New part received");
    const got = await waitFor(async () => {
      const x = await api.get(`/rmas/${made}`);
      return x.received_on && x;
    });
    await t.check("what came is kept with its serial number", got?.items[0].new_serial === "NEW-0001", got?.items[0].new_serial);
    // The old one was kept, as was agreed: that step is passed over.
    await page.locator(".rma-steps").getByRole("button", { name: /Closed/ }).click();
    await record("Closed");
    await t.check("a step may be passed over", await waitFor(async () => (await api.get(`/rmas/${made}`)).stage === "closed"));
    await t.check("nothing more is asked once it is closed", await waitFor(async () => (await page.getByRole("button", { name: "Mark as done" }).count()) === 0));
    // What was got wrong on the way is put right in the form.
    await page.getByRole("button", { name: "Edit" }).first().click();
    const form = page.getByRole("dialog");
    await form.getByLabel(/^New serial/).fill("NEW-0002");
    await form.getByLabel("Outcome").click();
    await page.getByRole("option", { name: "Refused" }).click();
    await form.getByRole("button", { name: "Save", exact: true }).click();
    const right = await waitFor(async () => {
      const x = await api.get(`/rmas/${made}`);
      return x.outcome === "refused" && x;
    });
    await t.check("how it ended and the new serial number can be put right", right?.items[0].new_serial === "NEW-0002", JSON.stringify([right?.outcome, right?.items[0].new_serial]));
    await page.getByLabel(/A call, a reply/).fill("They keep the old one.");
    await page.getByRole("button", { name: "Add note" }).click();
    await t.check("a note is there with who wrote it", await waitFor(() => page.getByText("They keep the old one.", { exact: true }).last().isVisible()));
  });

  await t.step("the list", async () => {
    const { page } = await t.open("admin", "/rma", wide);
    const rows = page.locator("main tbody tr");
    await rows.first().waitFor();
    // The lines that stand there while it loads are lines of the table too.
    const { total } = await api.get("/rmas?state=open");
    await t.check("only what is open is in it at first", await waitFor(async () => (await rows.count()) === total), String(await rows.count()));
    await page.getByLabel("Search by device, serial or number").fill("RMA-7001");
    await t.check("a closed one is not among them", await waitFor(async () => page.getByText("No RMA matches.").isVisible()));
    await page.goto(`${t.base}/rma?show=all&q=RMA-7001`);
    await rows.first().waitFor();
    await t.check("and is found among all", await waitFor(async () => (await rows.count()) === 1 && (await rows.first().textContent()).includes(one.name)));
  });

  await t.step("a device that is disposed of", async () => {
    const d = named("bastion") ?? devices[0];
    const other = devices.find((x) => x.kind === "server" && x.position_u && x.id !== d.id && x.id !== one.id && /^cn\d/.test(x.name));
    const { page } = await t.open("admin", `/disposals?add=1&device=${other.id}`, wide);
    const sheet = page.getByRole("dialog");
    await t.check("the form has the device that it was begun with", await waitFor(() => sheet.getByText(other.name, { exact: true }).isVisible()));
    await sheet.getByLabel("Receiver").fill("Example Recycling");
    await sheet.getByRole("button", { name: "Create", exact: true }).click();
    await page.waitForURL(/disposal=\d+/);
    const id = Number(new URL(page.url()).searchParams.get("disposal"));
    const was = await api.get(`/disposals/${id}`);
    await t.check("its disks were taken from what collection saw", was.disks.length > 0 && was.disks.every((k) => k.erased === "none" && k.serial), `${was.disks.length}`);
    const edit = page.getByRole("dialog");
    // One that nothing read is typed, also where one was left out before it, which comes back from the device.
    await edit.getByRole("button", { name: "Remove disk 1", exact: true }).click();
    await edit.getByRole("button", { name: "Add a disk" }).click();
    await edit.getByLabel("Serial").fill("BY-HAND-1");
    await t.check("a disk that is typed has its fields, and one that was read has not", (await edit.getByLabel("Serial").count()) === 1 && (await edit.getByLabel("Serial").inputValue()) === "BY-HAND-1");
    await edit.getByRole("button", { name: "Save", exact: true }).click();
    await edit.waitFor({ state: "detached" });
    await page.goto(`${t.base}/disposals?disposal=${id}`);
    await edit.getByRole("button", { name: "Add the disk of the device" }).click();
    await edit.getByRole("button", { name: `Remove disk ${was.disks.length}`, exact: true }).click();
    await edit.getByRole("button", { name: `Apply to all ${was.disks.length}` }).click();
    // Nothing was saved yet: the paper is of what stands in the form, so it is saved on the way to it.
    await edit.getByRole("button", { name: "Disposal certificate" }).click();
    await t.check("all of them are done in one press", await waitFor(async () => (await api.get(`/disposals/${id}`)).unerased === 0));
    await t.check("the paper says what was just entered", await waitFor(async () => (await page.locator(".paper").textContent())?.includes("Overwritten")));

    await user(api, "reader", "viewer");
    const { page: read } = await t.open("reader", `/disposals?disposal=${id}`, wide);
    const only = read.getByRole("dialog");
    await only.getByLabel("Receiver").waitFor();
    await t.check("who may only look at it has nothing to type in or to save", (await only.locator("input:enabled, textarea:enabled, [contenteditable=true], [role=toolbar]").count()) === 0 && (await only.getByRole("button", { name: "Save" }).count()) === 0 && (await only.getByRole("button", { name: "Close" }).count()) > 0);

    await page.goto(`${t.base}/disposals?show=open`);
    await page.getByRole("checkbox", { name: `Select ${other.name}` }).check();
    await prints(page);
    await page.getByRole("button", { name: "Disposal certificate" }).click();
    await t.check("the paper of it has its disks", await waitFor(async () => (await page.locator(".paper").textContent())?.includes(was.disks[0].serial)));
    await page.keyboard.press("Escape");
    await page.locator(".paper").waitFor({ state: "detached" });
    // An Escape in the same moment in which it comes closes it too: a layer heard of the keys only once it had been drawn.
    const left = page.evaluate(() => new Promise((done) => {
      const m = new MutationObserver(() => {
        if (!document.querySelector(".paper")) return;
        m.disconnect();
        document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
        done();
      });
      m.observe(document.body, { childList: true, subtree: true });
    }));
    await page.getByRole("button", { name: "Disposal certificate" }).click();
    await left;
    const closed = await waitFor(async () => (await page.locator(".paper").count()) === 0, 5000);
    await t.check("an Escape as the paper comes closes it", closed);
    if (!closed) await page.keyboard.press("Escape");
    await page.getByRole("button", { name: "Mark as gone" }).click();
    const ask = page.getByRole("alertdialog");
    await ask.getByLabel("Handed over by").fill("Avery");
    await ask.getByRole("button", { name: "Mark as gone" }).click();
    const gone = await waitFor(async () => {
      const x = await api.get(`/disposals/${id}`);
      return x.done_on && x;
    });
    await t.check("it is gone since today, by whom", gone?.done_on === today && gone.done_by === "Avery", JSON.stringify([gone?.done_on, gone?.done_by]));
    await t.check("its device is off the record, and what it was is kept", (await api.req("GET", `/devices/${other.id}`)).status === 404 && gone.name === other.name && gone.disks.length === was.disks.length, gone?.name);
    await page.goto(`${t.base}/disposals?show=done&q=${encodeURIComponent(was.disks[0].serial)}`);
    await t.check("it is found by the serial number of a disk", await waitFor(async () => (await page.locator("main tbody tr").count()) === 1));
  });
  for (const p of t.browser.contexts().flatMap((c) => c.pages())) await t.check("no page had an error", !p.errors?.length, p.errors?.join(" | ") ?? "");
}
