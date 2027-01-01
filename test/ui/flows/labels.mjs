// The page of labels, as a person uses it: a template made beside the label it gives, chosen, changed and deleted; the labels
// on paper of their own sizes, in a file for a label printer, and sent to one that stands in on this machine.
import { createServer } from "node:net";
import { readFileSync } from "node:fs";
import { device, place, png, user, waitFor } from "./lib.mjs";

// dots reads a label that was sent in ZPL: its size and how much of it is black.
function dots(zpl) {
  const [, width] = /\^PW(\d+)/.exec(zpl) ?? [];
  const [, height] = /\^LL(\d+)/.exec(zpl) ?? [];
  const [, line, data] = /\^GFA,\d+,\d+,(\d+),([^^]*)\^FS/.exec(zpl) ?? [];
  if (!data) return null;
  const rows = [];
  let now = "";
  let times = 0;
  for (const c of data) {
    if (c === ":") rows.push(rows.at(-1));
    else if (c === ",") (rows.push(now.padEnd(line * 2, "0")), (now = ""));
    else if (c >= "g" && c <= "z") times += (c.charCodeAt(0) - 102) * 20;
    else if (c >= "G" && c <= "Y") times += c.charCodeAt(0) - 70;
    else {
      now += c.repeat(times || 1);
      times = 0;
      if (now.length === line * 2) (rows.push(now), (now = ""));
    }
  }
  const black = rows.join("").split("").reduce((n, c) => n + [0, 1, 1, 2, 1, 2, 2, 3, 1, 2, 2, 3, 2, 3, 3, 4][parseInt(c, 16)], 0);
  return { width: Number(width), height: Number(height), rows: rows.length, black: black / (width * height) };
}

export default async function (t) {
  const { api } = t;
  // A printer on this machine is one only where the server is told so, as here.
  await t.server.stop();
  await t.server.start({ env: { DCIMSUM_ALLOW_THIS_HOST: "1" } });
  const { rack } = await place(api);
  const one = await api.post("/devices", device("web01", { recorded_serial: "SN-0001", asset_tag: "A-1001", rack_id: rack.id, position_u: 4 }));
  const two = await api.post("/devices", device("web02", { recorded_serial: "SN-0002", asset_tag: "A-1002", rack_id: rack.id, position_u: 6 }));
  const got = [];
  const printer = createServer((c) => {
    let text = "";
    c.on("data", (b) => (text += b));
    c.on("end", () => (got.push(text), c.end()));
  });
  await new Promise((r) => printer.listen(0, "127.0.0.1", r));
  const list = async () => (await api.get("/label-templates?entity=device")).items;
  const both = `/labels?tab=device&device=${one.id},${two.id}`;
  const { page } = await t.open("admin", both);
  const sheet = page.getByRole("dialog").last();
  const card = (name) => page.locator(".label-card", { has: page.getByText(name, { exact: true }) });
  const drawn = page.locator("[data-label] img");
  const svgOf = async (img) => decodeURIComponent((await img.getAttribute("src")) ?? "");
  // said is the words on a label: a long line is set on two.
  const said = async (img) => [...(await svgOf(img)).matchAll(/<text[^>]*>([^<]*)<\/text>/g)].map((m) => m[1]).join(" ");
  const line = (n) => sheet.getByRole("combobox", { name: `Line ${n}`, exact: true });

  await t.step("a template made beside its label", async () => {
    await drawn.nth(1).waitFor();
    await t.check("cards: each has a label of its own", (await page.locator(".label-card img").count()) === 5, String(await page.locator(".label-card img").count()));
    await page.getByRole("button", { name: "New template" }).click();
    await sheet.getByLabel("Template name").fill("Blade");
    await sheet.getByLabel("Label size", { exact: true }).click();
    await page.getByRole("option", { name: "Other size" }).click();
    await sheet.getByLabel("Width").fill("40");
    await sheet.getByLabel("Height").fill("20");
    const seen = sheet.locator(".label-drawn img");
    await t.check("design: the label has the size typed", await waitFor(async () => (await svgOf(seen)).includes('width="40mm"')), (await svgOf(seen)).slice(0, 200));
    await sheet.getByRole("button", { name: "Add a line" }).click();
    await t.check("design: a new line has the keyboard", await waitFor(() => line(2).evaluate((e) => e === document.activeElement)));
    await line(2).pressSequentially("S/N {ser");
    await page.getByRole("option", { name: /^Serial/ }).waitFor();
    await page.keyboard.press("Enter");
    await t.check("design: a field is put in by its first letters", (await line(2).inputValue()) === "S/N {serial}", await line(2).inputValue());
    await page.keyboard.type(" ok");
    await t.check("design: and one types on behind it", (await line(2).inputValue()) === "S/N {serial} ok", await line(2).inputValue());
    await t.check("design: the label has the line at once", await waitFor(async () => (await said(seen)) === "cn001 S/N SN7K2M0417 ok"), await said(seen));
    await line(2).fill("S/N {nothing}");
    await t.check("design: a field that there is none of is said at its line", await waitFor(() => sheet.getByText("There is no such field. Type { to choose one.").isVisible()));
    await line(2).fill("S/N {serial}");
    await t.check("design: and is right again once it is", await waitFor(async () => (await sheet.getByText("There is no such field.").count()) === 0));
    await sheet.getByLabel("QR code").click();
    await page.getByRole("option", { name: "Asset tag" }).click();
    await sheet.locator('input[type="file"]').setInputFiles({ name: "logo.png", mimeType: "image/png", buffer: png(200, 100, () => [0, 0, 0]) });
    await t.check("design: a logo is on it", await waitFor(async () => (await svgOf(seen)).includes("<image ")), (await svgOf(seen)).slice(0, 300));
    await sheet.getByLabel("Shown with").click();
    await page.getByRole("option", { name: "web02" }).click();
    await t.check("design: it can be seen with a device that is chosen", await waitFor(async () => (await said(seen)) === "web02 S/N SN-0002"), await said(seen));
    await sheet.getByRole("button", { name: "Create" }).click();
    await page.getByText("Blade was made.", { exact: true }).waitFor();
    const made = (await list()).find((x) => x.name === "Blade");
    await t.check("design: all of it is kept", made?.width_mm === 40 && made.lines.length === 2 && made.lines[1].text === "S/N {serial}" && made.qr === "{asset_tag}" && /^\/pictures\//.test(made.logo ?? ""), JSON.stringify(made).slice(0, 500));
    await t.check("cards: the new one is chosen", await waitFor(async () => (await card("Blade").getAttribute("data-on")) === "true"));
    await t.check("labels: they are drawn with it", await waitFor(async () => (await svgOf(drawn.first())).includes('width="40mm"') && (await said(drawn.first())) === "web01 S/N SN-0001"), await said(drawn.first()));
  });

  await t.step("a template changed, copied and deleted", async () => {
    const more = async (name) => card(name).getByRole("button", { name: `More for ${name}` }).click();
    await more("Blade");
    await page.getByRole("menuitem", { name: /^Edit/ }).click();
    await line(1).waitFor();
    await sheet.getByRole("button", { name: "More for line 2" }).click();
    await page.getByRole("menuitem", { name: "Move up" }).click();
    await t.check("lines: one moves over the other", (await line(1).inputValue()) === "S/N {serial}" && (await line(2).inputValue()) === "{name}", `${await line(1).inputValue()}, ${await line(2).inputValue()}`);
    await sheet.getByRole("switch", { name: "Use as the standard" }).click();
    await sheet.getByRole("button", { name: "Save", exact: true }).click();
    await page.getByText("Blade was saved.", { exact: true }).waitFor();
    await t.check("template: it is the standard", await waitFor(async () => (await list()).find((x) => x.name === "Blade")?.standard === true && (await card("Blade").innerText()).includes("standard")), await card("Blade").innerText());
    // One of dcimsum's own is copied, not changed.
    await more("Asset");
    await t.check("template: one that comes with dcimsum is only copied", (await page.getByRole("menuitem").count()) === 1);
    await page.getByRole("menuitem", { name: "Make a copy" }).click();
    await t.check("template: the copy has a name to change", (await sheet.getByLabel("Template name").inputValue()) === "Asset copy");
    await sheet.getByRole("button", { name: "Create" }).click();
    await page.getByText("Asset copy was made.", { exact: true }).waitFor();
    await more("Asset copy");
    await page.getByRole("menuitem", { name: "Delete" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete" }).click();
    await t.check("template: it is gone, and the standard is taken in its place", await waitFor(async () => (await card("Asset copy").count()) === 0 && (await card("Blade").getAttribute("data-on")) === "true"));
    await t.check("template: and the server has it no more", (await list()).every((x) => x.name !== "Asset copy"));
  });

  await t.step("on paper", async () => {
    await page.goto(`${t.base}/labels?tab=rack&rack=${rack.id}&device=${one.id},${two.id}`);
    await drawn.nth(2).waitFor();
    await page.evaluate(() => (window.print = () => {}));
    await page.getByRole("button", { name: "Print", exact: true }).click();
    await page.locator("[data-print] img").nth(2).waitFor({ state: "attached" });
    const style = await page.locator("[data-print] style").textContent();
    await t.check("paper: each size is a page of its own", style.includes("@page l40x20 { size: 40mm 20mm") && style.includes("@page l50x25 { size: 50mm 25mm"), style.slice(0, 600));
    if (t.browser.browserType().name() === "chromium") {
      const file = (await page.pdf({ preferCSSPageSize: true })).toString("latin1");
      const sizes = [...file.matchAll(/\/MediaBox\s*\[0 0 ([\d.]+) ([\d.]+)\]/g)].map((m) => `${Math.round((m[1] / 72) * 25.4)}x${Math.round((m[2] / 72) * 25.4)}`);
      await t.check("paper: and the pages are of these sizes", sizes.length === 3 && sizes.filter((s) => s === "40x20").length === 2 && sizes.includes("50x25"), sizes.join(", "));
    }
  });

  await t.step("a file for a label printer", async () => {
    await page.goto(t.base + both);
    await drawn.nth(1).waitFor();
    await page.getByLabel("Print to", { exact: true }).click();
    await page.getByRole("option", { name: "ZPL file for a label printer" }).click();
    await page.getByRole("radio", { name: "300" }).click();
    await page.getByLabel("Copies").fill("0");
    await t.check("file: not without a number of copies", await page.getByRole("button", { name: "Save the file" }).isDisabled());
    await page.getByLabel("Copies").fill("3");
    const file = page.waitForEvent("download");
    await page.getByRole("button", { name: "Save the file" }).click();
    const zpl = readFileSync(await (await file).path(), "utf8");
    const labels = zpl.split("^XZ").slice(0, -1);
    const d = dots(labels[0]);
    await t.check("file: a label for each, as dots of the printer", labels.length === 2 && labels.every((l) => l.includes("^PQ3")) && d?.width === 472 && d.height === 236 && d.rows === 236, JSON.stringify(d));
    await t.check("file: with something on them", d.black > 0.05 && d.black < 0.6, JSON.stringify(d));
  });

  await t.step("a label printer", async () => {
    await page.getByLabel("Print to", { exact: true }).click();
    await page.getByRole("option", { name: "Add a label printer" }).click();
    await sheet.getByLabel("Printer name").fill("Hall A desk");
    await sheet.getByLabel("Address", { exact: true }).fill(`127.0.0.1:${printer.address().port}`);
    await sheet.getByRole("button", { name: "Create" }).click();
    await page.getByText("Hall A desk was added.", { exact: true }).waitFor();
    await t.check("printer: it is what prints now", await waitFor(async () => (await page.getByLabel("Print to", { exact: true }).innerText()).includes("Hall A desk")), await page.getByLabel("Print to", { exact: true }).innerText());
    await page.getByLabel("Copies").fill("2");
    await page.getByRole("button", { name: "Print", exact: true }).click();
    await page.getByText("4 labels sent to Hall A desk.", { exact: true }).waitFor();
    await t.check("printer: both labels came in", await waitFor(() => got.join("").split("^XZ").length === 3), String(got.join("").length));
    const d = dots(got.join("").split("^XZ")[0]);
    await t.check("printer: in its dots, twice each", d?.width === 320 && d.height === 160 && d.black > 0.05 && d.black < 0.6 && got.join("").includes("^PQ2"), JSON.stringify(d));
    await t.check("printer: it is in the audit log", (await api.get("/audit?entity=label_printer&limit=5")).items.some((e) => /print$/.test(e.action)), JSON.stringify((await api.get("/audit?limit=3")).items).slice(0, 500));
    // It is remembered, and one that does not answer is said to.
    await new Promise((r) => printer.close(r));
    await page.reload();
    await drawn.nth(1).waitFor();
    await page.getByRole("button", { name: "Print", exact: true }).click();
    await t.check("printer: one that is off is said to be", await waitFor(async () => (await page.locator(".toast").last().innerText()).length > 10 && (await page.getByText(/labels sent to/).count()) === 0), await page.locator(".toast").last().innerText().catch(() => "no toast"));
    await page.getByRole("button", { name: "Edit Hall A desk" }).click();
    await sheet.getByRole("button", { name: "Delete" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete" }).click();
    await t.check("printer: once it is deleted they go on paper again", await waitFor(async () => (await page.getByLabel("Print to", { exact: true }).innerText()).includes("Label paper")), await page.getByLabel("Print to", { exact: true }).innerText());
  });

  await t.step("who may what", async () => {
    await user(api, "vera", "viewer");
    const { page } = await t.open("vera", both);
    await page.locator("[data-label] img").nth(1).waitFor();
    await t.check("viewer: chooses among the templates and makes none", (await page.locator(".label-card").count()) === 6 && (await page.getByRole("button", { name: "New template" }).count()) === 0 && (await page.getByRole("button", { name: /^More for/ }).count()) === 0);
    // In a narrower window there are as many as go beside each other, so that the list under them stays in sight.
    const tops = () => page.locator(".label-card").evaluateAll((v) => v.map((e) => Math.round(e.getBoundingClientRect().top)));
    await page.setViewportSize({ width: 1024, height: 800 });
    await t.check("cards: one row of them, and the rest is opened", await waitFor(async () => { const v = await tops(); return v.length === 5 && new Set(v).size === 1; }), JSON.stringify(await tops()));
    await page.getByRole("button", { name: "Show all 6" }).click();
    await t.check("cards: opened all are there", await waitFor(async () => (await tops()).length === 6), JSON.stringify(await tops()));
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.getByLabel("Print to", { exact: true }).click();
    await t.check("viewer: prints on paper, and into a file", (await page.getByRole("option").count()) === 3, String(await page.getByRole("option").count()));
  });

  await t.step("on a phone", async () => {
    const { page } = await t.open("admin", both, { ctx: { viewport: { width: 390, height: 844 }, hasTouch: true } });
    await page.locator("[data-label] img").nth(1).waitFor();
    const wide = await page.evaluate(() => [document.documentElement.scrollWidth, innerWidth]);
    await t.check("phone: the page is as wide as the phone", wide[0] <= wide[1], wide.join(", "));
    await page.locator('.label-card[data-on] .label-card-more button').click();
    await page.getByRole("menuitem", { name: /^Edit/ }).click();
    const s = page.getByRole("dialog").last();
    await s.locator(".label-drawn img").waitFor();
    const at = await s.locator(".label-drawn").boundingBox();
    const form = await s.getByLabel("Template name").boundingBox();
    await t.check("phone: the label stands over the form", at.y < form.y, `${at.y}, ${form.y}`);
  });
}
