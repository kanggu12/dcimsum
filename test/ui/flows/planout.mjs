// The plan taken along: as a picture in both kinds, on paper, and as a file of the room, which is
// taken in again.
import { copyFileSync, readFileSync, writeFileSync } from "node:fs";
import { device, place, png, sleep, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { room, rack } = await place(api);
  await api.post("/devices", device("db-01", { rack_id: rack.id, position_u: 1, status: "failed" }));
  await api.post("/room-objects", { room_id: room.id, kind: "cooling", label: "CRAC-1", x_mm: 3600, y_mm: 600, w_mm: 1800, d_mm: 900 });
  await api.put(`/rooms/${room.id}/picture`, { file: png(400, 400).toString("base64") });
  const { page, ctx } = await t.open("admin", `/plan/${room.id}`);
  // The print window is the browser's own; that it was asked for is what is looked at.
  await page.evaluate(() => (window.print = () => (window.printed = (window.printed ?? 0) + 1)));
  const menu = async (words) => {
    await page.getByRole("button", { name: "Export", exact: true }).click();
    const [file] = await Promise.all([page.waitForEvent("download"), page.getByRole("button", { name: words }).click()]);
    copyFileSync(await file.path(), `/w/out/${file.suggestedFilename()}`);
    return { name: file.suggestedFilename(), data: readFileSync(await file.path()) };
  };

  // The panel stands at the end of the page, so the keyboard is taken to it and brought back.
  await t.step("the panel by the keyboard", async () => {
    await page.locator("[data-paper]").waitFor();
    const at = () => page.evaluate(() => document.activeElement?.textContent?.trim() ?? "");
    const button = page.getByRole("button", { name: "Export", exact: true });
    await button.focus();
    await page.keyboard.press("Enter");
    await page.getByRole("dialog", { name: "Export" }).waitFor();
    const went = [await at()];
    await page.keyboard.press("ArrowDown");
    went.push(await at());
    await page.keyboard.press("ArrowUp");
    await page.keyboard.press("ArrowUp");
    went.push(await at());
    await t.check("export: the arrows go through the panel, and round", went[0].startsWith("Image (PNG)") && went[1].startsWith("Image (SVG)") && !went[2].startsWith("Image"), went.join(", "));
    await page.keyboard.press("Tab");
    await t.check("export: Tab past its end closes it and goes on from its button", (await page.getByRole("dialog", { name: "Export" }).count()) === 0 && (await page.evaluate(() => document.activeElement !== document.body)), await at());
    await button.focus();
    await page.keyboard.press("Enter");
    await page.keyboard.press("Escape");
    await t.check("export: Escape brings the keyboard back to the button", await button.evaluate((e) => e === document.activeElement), await at());
  });

  await t.step("a picture that stays sharp", async () => {
    await page.locator("[data-paper]").waitFor();
    const { name, data } = await menu("Image (SVG)");
    const svg = data.toString();
    await t.check("export: the SVG has the racks, the words and the picture under them", name === "r1.svg" && />RK1</.test(svg) && />CRAC-1</.test(svg) && /Critical/.test(svg) && /data:image\/png/.test(svg), `${name}, ${svg.length} characters`);
    // Opened by itself in a browser it is drawn, as a mail or a wiki would show it.
    const alone = await ctx.newPage();
    await alone.goto(`${t.base}/api/v1/rooms/${room.id}/plan.svg`);
    await t.check("export: opened by itself it is a picture", await alone.evaluate(() => document.documentElement.tagName === "svg" && !!document.querySelector("text")));
    await alone.close();
  });

  await t.step("a picture for every program", async () => {
    const { name, data } = await menu("Image (PNG)");
    // Its size is in the head of the file, and what is drawn is looked at in a canvas.
    const [w, h] = [data.readUInt32BE(16), data.readUInt32BE(20)];
    const dark = await page.evaluate(async (b64) => {
      const img = new Image();
      img.src = `data:image/png;base64,${b64}`;
      await img.decode();
      const c = document.createElement("canvas");
      c.width = img.width;
      c.height = img.height;
      const g = c.getContext("2d");
      g.drawImage(img, 0, 0);
      const d = g.getImageData(0, 0, c.width, c.height).data;
      let n = 0;
      for (let i = 0; i < d.length; i += 4) if (d[i] < 50 && d[i + 3] > 250) n++;
      return n / (d.length / 4);
    }, data.toString("base64"));
    await t.check("export: the PNG is drawn, twice as large as a screen has it", name === "r1.png" && w > 1500 && h > 1500 && dark > 0.005, `${name}, ${w} x ${h}, ${(dark * 100).toFixed(1)}% dark`);
  });

  await t.step("on paper", async () => {
    await page.keyboard.press("Control+p");
    await t.check("export: Ctrl+P prints the plan", await waitFor(() => page.evaluate(() => window.printed === 1)));
    await page.emulateMedia({ media: "print" });
    const seen = await page.evaluate(() => [...document.body.children].filter((e) => e.getClientRects().length).map((e) => e.tagName + (e.hasAttribute("data-print") ? "[print]" : "")));
    await t.check("export: the picture is all there is on the paper", seen.join() === "DIV[print]", seen.join());
    await page.emulateMedia({ media: null });
    // A printing of the browser's own, which says at its end that it is over.
    const pdf = await page.pdf({ preferCSSPageSize: true });
    writeFileSync("/w/out/print.pdf", pdf);
    const pages = (pdf.toString("latin1").match(/\/Type\s*\/Page\b/g) ?? []).length;
    await t.check("export: on one page", pages === 1, `${pages} pages`);
    await t.check("export: after the printing nothing of it is left", (await page.locator("[data-print]").count()) === 0);
  });

  await t.step("what is out of sight stays out of it", async () => {
    await page.getByRole("button", { name: "Show", exact: true }).click();
    await page.getByLabel("Background image").click();
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: "Color by" }).click();
    await page.getByRole("option", { name: "Space used" }).click();
    await sleep(200);
    const { data } = await menu("Image (SVG)");
    await t.check("export: painted as the page is, without the hidden sheets", !/data:image/.test(data.toString()) && /Space used/.test(data.toString()));
  });

  await t.step("the room as a file, and back from it", async () => {
    await page.getByRole("button", { name: "Export", exact: true }).click();
    const [file] = await Promise.all([page.waitForEvent("download"), page.getByRole("link", { name: "Room file (with racks and devices)" }).click()]);
    const name = file.suggestedFilename();
    const data = readFileSync(await file.path());
    await t.check("export: the file of the room has its name", /^dcimsum-r1-\d{4}-\d\d-\d\d\.json$/.test(name), name);
    // The room goes, and comes back from the file by the page.
    for (const [path, list] of [["/devices", (await api.get("/devices")).items], ["/racks", (await api.get("/racks")).items]]) for (const x of list) await api.del(`${path}/${x.id}`, x.version);
    await api.del(`/rooms/${room.id}`, (await api.get(`/rooms/${room.id}`)).version);
    await page.goto(`${t.base}/import`);
    await page.getByRole("button", { name: "Import a file" }).click();
    const sheet = page.locator("aside[role=dialog]");
    await sheet.locator("input[type=file]").setInputFiles({ name, mimeType: "application/json", buffer: data });
    await sheet.getByRole("button", { name: "Review", exact: true }).click();
    await sheet.getByText("No errors. Choose Import to save.").waitFor();
    await sheet.getByRole("button", { name: "Import", exact: true }).click();
    await sheet.getByRole("button", { name: "Done" }).waitFor();
    const back = (await api.get("/rooms")).items.find((r) => r.name === "R1");
    const racks = (await api.get(`/racks?room_id=${back?.id}`)).items;
    await t.check("export: the room is back from its file, with its picture, rack and device", back?.picture?.width_mm === 6000 && racks[0]?.name === "RK1" && racks[0]?.devices === 1, JSON.stringify([back?.picture, racks.map((r) => [r.name, r.devices])]));
    await t.check("export: no page errors", page.errors.length === 0, page.errors.join("; "));
  });
}
