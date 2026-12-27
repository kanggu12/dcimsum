// Photos of racks and devices, as people use them: one adds some at a rack, by the button, by a
// drop, by a paste and from a phone, another sees them from the desk; they are looked at closely, get
// a caption, are found again in the list of all, and are deleted. Nothing of where or with what one
// was taken stays in its file.
import { readFileSync } from "node:fs";
import { device, focusInfo, place, png, sleep, user, waitFor } from "./lib.mjs";

// What an ordinary phone writes: 48 by 32 points lying on their side, the place, the maker and the
// serial number of the phone (internal/picture/testdata, made with ExifTool).
const phone = readFileSync(new URL("./photo.jpg", import.meta.url));
const tells = /GPS|Example Phones|EXSERIAL1|photoshop|xpacket/i;

export default async function (t) {
  const { api } = t;
  const { rack, site } = await place(api);
  const annex = await api.post("/rooms", { site_id: site.id, name: "Annex", width_mm: 6000, depth_mm: 6000, tile_mm: 600 });
  const far = await api.post("/racks", { room_id: annex.id, name: "AX1", x_mm: 600, y_mm: 600, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" });
  const one = await api.post("/devices", device("one", { rack_id: rack.id, position_u: 3 }));
  const bare = await api.post("/devices", device("bare", { rack_id: rack.id, position_u: 9 }));
  await user(api, "vera", "viewer");
  const photos = async (q) => (await api.get(`/photos?${q}`)).items;
  const file = async (id) => Buffer.from(await (await fetch(`${t.base}/api/v1/photos/${id}/file`, { headers: { Cookie: api.cookie } })).arrayBuffer());

  const { page } = await t.open("admin", `/devices/${one.id}`);
  page.setDefaultTimeout(8000);
  const { page: desk } = await t.open("vera", `/devices/${one.id}`);
  desk.setDefaultTimeout(8000);
  const stage = page.locator(".stage");
  const tiles = (p) => p.locator("[data-photo]");
  const pane = (p) => p.getByRole("region", { name: "Photos", exact: true });

  await t.step("a device without photos", async () => {
    await page.getByRole("button", { name: "More", exact: true }).click();
    await t.check("photos: the menu offers to add them, and there is no empty pane", (await page.getByRole("menuitem", { name: "Add photos" }).count()) === 1 && (await pane(page).count()) === 0);
    await desk.getByRole("link", { name: "RK1" }).first().waitFor();
    await t.check("photos: someone who only looks is offered nothing", (await desk.getByText("Add photos").count()) === 0);
  });

  await t.step("a photo from a phone", async () => {
    const chooser = page.waitForEvent("filechooser");
    await page.getByRole("menuitem", { name: "Add photos" }).click();
    await (await chooser).setFiles({ name: "IMG_0001.jpg", mimeType: "image/jpeg", buffer: phone });
    await tiles(page).first().waitFor();
    const [p] = await photos(`device_id=${one.id}`);
    await t.check("photos: added, it stands the right way up", p?.w_px === 32 && p?.h_px === 48 && p?.type === "image/jpeg", JSON.stringify(p));
    await t.check("photos: the file says nothing of where or with what it was taken", tells.test(phone.toString("latin1")) && !tells.test((await file(p.id)).toString("latin1")));
    await t.check("photos: someone else sees it come", await waitFor(async () => (await tiles(desk).count()) === 1));
    // The note that it was added leads to its caption.
    await page.getByRole("button", { name: "Add a caption" }).click();
    await stage.waitFor();
    const field = stage.getByLabel("Caption");
    await t.check("photos: the note that it was added leads to its caption", (await focusInfo(page, ".stage")).desc.includes("Caption"), (await focusInfo(page, ".stage")).desc);
    await field.fill("Front, before the move");
    await field.press("Enter");
    await t.check("photos: the caption is kept", await waitFor(async () => (await photos(`device_id=${one.id}`))[0].caption === "Front, before the move"));
    await t.check("photos: the keys are the photo's again", (await focusInfo(page, ".stage")).tag === "div", (await focusInfo(page, ".stage")).desc);
    await page.keyboard.press("Escape");
    await stage.waitFor({ state: "detached" });
    await t.check("photos: the page shows the caption", await waitFor(async () => (await tiles(page).first().innerText()).includes("Front, before the move")));
  });

  await t.step("a caption by two people", async () => {
    const one_ = async () => (await photos(`device_id=${one.id}`))[0];
    const other = async (caption) => {
      const p = await one_();
      await api.put(`/photos/${p.id}`, { caption }, p.version);
    };
    const field = stage.getByLabel("Caption");
    await tiles(page).first().click();
    await stage.waitFor();
    // Entered and left again, with nothing typed, while somebody else writes.
    await field.click();
    await other("Front of one");
    await t.check("photos: a caption somebody else writes shows in the field", await waitFor(async () => (await field.inputValue()) === "Front of one"), await field.inputValue());
    await page.keyboard.press("Enter");
    await sleep(300);
    await t.check("photos: a field that was only entered writes nothing", (await one_()).caption === "Front of one", (await one_()).caption);
    // Both write: the one who comes second is told, and sees what the other wrote.
    await field.click();
    await field.fill("Mine");
    await other("Theirs");
    await sleep(500);
    await t.check("photos: what is being typed stays in the field", (await field.inputValue()) === "Mine", await field.inputValue());
    await page.keyboard.press("Enter");
    await t.check("photos: the second one is told and sees the first one's", (await waitFor(() => page.getByText(/changed this/).first().isVisible())) && (await waitFor(async () => (await field.inputValue()) === "Theirs")) && (await one_()).caption === "Theirs", `${await field.inputValue()} ${(await one_()).caption}`);
    // Back with the field still in use.
    await field.click();
    await field.fill("Front, before the move");
    await page.goBack();
    await stage.waitFor({ state: "detached" });
    await t.check("photos: Back keeps the caption that was being typed", await waitFor(async () => (await one_()).caption === "Front, before the move"), (await one_()).caption);
  });

  await t.step("the file of an API client", async () => {
    const p = await api.post("/photos", { rack_id: far.id, caption: "From a script", file: phone.toString("base64") });
    const back = await file(p.id);
    await t.check("photos: the server takes out what a script left in, and keeps which way is up", !tells.test(back.toString("latin1")) && p.w_px === 32 && p.h_px === 48, JSON.stringify(p));
    const { page: p2 } = await t.open("vera", `/racks/${far.id}?photo=${p.id}`);
    const img = p2.locator(".stage img").last();
    await img.waitFor();
    const size = await waitFor(() => img.evaluate((i) => i.naturalWidth && [i.naturalWidth, i.naturalHeight].join()));
    await t.check("photos: a link opens it for someone else, turned as it was taken", size === "32,48", String(size));
    await p2.context().close();
  });

  await t.step("several at once, dropped and pasted", async () => {
    const give = (kind, names) =>
      page.evaluate(
        async ([kind, names]) => {
          const data = new DataTransfer();
          for (const [name, w, h] of names) {
            const c = document.createElement("canvas");
            [c.width, c.height] = [w, h];
            const d = c.getContext("2d");
            d.fillStyle = "#557";
            d.fillRect(0, 0, w, h);
            const blob = await new Promise((done) => c.toBlob(done, "image/jpeg"));
            data.items.add(new File([blob], name, { type: "image/jpeg" }));
          }
          if (kind === "text") data.items.add(new File(["words"], "notes.txt", { type: "text/plain" }));
          if (kind === "paste") {
            const e = new ClipboardEvent("paste", { clipboardData: data, bubbles: true, cancelable: true });
            // Firefox leaves the files out of an event that is made up.
            if (!e.clipboardData?.files.length) Object.defineProperty(e, "clipboardData", { value: data });
            return void document.body.dispatchEvent(e);
          }
          document.body.dispatchEvent(new DragEvent("dragover", { dataTransfer: data, bubbles: true, cancelable: true }));
          await new Promise((r) => setTimeout(r, 60));
          window.said = document.body.innerText.includes("Drop to add photos to one");
          document.body.dispatchEvent(new DragEvent("drop", { dataTransfer: data, bubbles: true, cancelable: true }));
        },
        [kind, names],
      );
    await give("drop", [
      ["a.jpg", 4000, 3000],
      ["b.jpg", 600, 900],
    ]);
    await t.check("photos: a file over the page is told where it will go", await page.evaluate(() => window.said));
    await waitFor(async () => (await photos(`device_id=${one.id}`)).length === 3, 15000);
    const [b, a] = await photos(`device_id=${one.id}`);
    await t.check("photos: both are added in their order, the large one made smaller", a?.w_px === 2560 && a?.h_px === 1920 && b?.w_px === 600 && b?.h_px === 900, JSON.stringify([a, b]));
    await give("paste", [["c.jpg", 500, 400]]);
    await t.check("photos: a pasted one is added", await waitFor(async () => (await photos(`device_id=${one.id}`)).length === 4));
    await give("text", []);
    await page.getByText("The browser cannot open notes.txt as an image.").waitFor();
    await t.check("photos: a file that is no image is refused by its name", (await photos(`device_id=${one.id}`)).length === 4);
  });

  await t.step("more than a device can have", async () => {
    const small = png(20, 20);
    const full = await api.post("/devices", device("full", { rack_id: far.id, position_u: 1 }));
    for (let i = 0; i < 99; i++) await api.post("/photos", { device_id: full.id, file: small.toString("base64") });
    const { page: p } = await t.open("admin", `/devices/${full.id}`);
    await p.getByRole("region", { name: "Photos", exact: true }).waitFor();
    await t.check("photos: the page shows the last of many, with the way to all", (await tiles(p).count()) === 24 && (await p.getByRole("link", { name: "All 99 photos" }).count()) === 1, String(await tiles(p).count()));
    await p.locator("input[type=file][multiple]").setInputFiles([1, 2, 3, 4].map((n) => ({ name: `${n}.png`, mimeType: "image/png", buffer: small })));
    await p.getByText("3 photos were not added. A rack or a device can have up to 100 photos.").waitFor();
    await t.check("photos: those that fit are added, and the rest is said once", (await photos(`device_id=${full.id}&limit=200`)).length === 100 && (await p.getByText(/not added/).count()) === 1);
    await p.getByRole("link", { name: "All 100 photos" }).click();
    await waitFor(async () => (await tiles(p).count()) === 50);
    await p.getByRole("button", { name: "Next page" }).click();
    await t.check("photos: the list goes on to its next page", await waitFor(async () => (await tiles(p).count()) === 50 && p.url().includes("offset=50")), String(await tiles(p).count()));
    await p.getByRole("button", { name: "Only full" }).click();
    await t.check("photos: one press shows those of every device", await waitFor(() => !p.url().includes("device=")), p.url());
    await p.context().close();
    await api.del(`/devices/${full.id}`, (await api.get(`/devices/${full.id}`)).version);
    await t.check("photos: they go with their device", (await api.get("/photos")).total === 5, String((await api.get("/photos")).total));
  });

  await t.step("looking through them", async () => {
    await page.keyboard.press("Escape");
    await waitFor(async () => (await tiles(page).count()) === 4);
    await tiles(page).nth(0).click();
    await stage.waitFor();
    await t.check("photos: the first of four", await waitFor(async () => (await stage.innerText()).includes("1 / 4")));
    await page.keyboard.press("ArrowRight");
    await t.check("photos: an arrow goes to the next", await waitFor(async () => (await stage.innerText()).includes("2 / 4")));
    await stage.getByRole("button", { name: "Next photo" }).click();
    await t.check("photos: so does the button", await waitFor(async () => (await stage.innerText()).includes("3 / 4")));
    const shown = () => stage.locator("img").last().boundingBox();
    const was = await shown();
    const scale = () => stage.getByTitle(/Actual size|Fit to window/).innerText();
    const fit = await scale();
    await page.keyboard.press("+");
    await t.check("photos: + goes closer", await waitFor(async () => (await shown()).width > was.width * 1.4), JSON.stringify([was, await shown()]));
    await page.keyboard.press("0");
    await t.check("photos: 0 shows it whole again", await waitFor(async () => (await scale()) === fit));
    await page.keyboard.press("1");
    await t.check("photos: 1 shows its points as they are", await waitFor(async () => (await scale()) === "100%"), await scale());
    // Dragged, it follows the pointer.
    const from = await shown();
    await page.mouse.move(640, 400);
    await page.mouse.down();
    await page.mouse.move(540, 360, { steps: 4 });
    await page.mouse.up();
    const to = await shown();
    await t.check("photos: a drag moves it", Math.abs(to.x - from.x + 100) < 3 && Math.abs(to.y - from.y + 40) < 3, JSON.stringify([from, to]));
    // What is under the pointer stays there as the wheel goes closer.
    const part = async () => {
      const b = await shown();
      return (500 - b.x) / b.width;
    };
    const held = await part();
    await page.mouse.move(500, 300);
    await page.mouse.wheel(0, -300);
    await sleep(200);
    await t.check("photos: the wheel goes closer about the pointer", (await shown()).width > to.width && Math.abs((await part()) - held) < 0.01, JSON.stringify([held, await part()]));
    const [original] = [await stage.getByRole("link", { name: "Open the image file" }).getAttribute("href")];
    const r = await page.request.get(t.base + original);
    await t.check("photos: the file itself is a press away", r.ok() && r.headers()["content-type"] === "image/jpeg" && /immutable/.test(r.headers()["cache-control"]), `${original} ${r.status()}`);
    await page.goBack();
    await stage.waitFor({ state: "detached" });
    await t.check("photos: the back button closes it and stays on the page", new URL(page.url()).pathname === `/devices/${one.id}` && !page.url().includes("photo="), page.url());
  });

  await t.step("deleting", async () => {
    await tiles(page).nth(2).click();
    await stage.waitFor();
    const [, , third] = await photos(`device_id=${one.id}`);
    // The news that it is gone is there before the answer: that is still one's own deletion.
    await page.route(`**/api/v1/photos/${third.id}`, async (route) => {
      if (route.request().method() !== "DELETE") return route.fallback();
      const response = await route.fetch();
      await sleep(1500);
      await route.fulfill({ response });
    });
    await stage.getByRole("button", { name: "Delete photo" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete", exact: true }).click();
    await sleep(1200);
    await t.check("photos: one being deleted is not said to be gone", (await stage.count()) === 1 && (await page.getByText(/was deleted/).count()) === 0, page.url());
    await t.check("photos: deleted, the next one is shown", (await waitFor(async () => (await stage.innerText()).includes("3 / 3"))) && !(await photos(`device_id=${one.id}`)).some((p) => p.id === third.id), (await stage.count()) ? await stage.innerText() : "nothing is shown");
    await page.keyboard.press("Escape");
    await stage.waitFor({ state: "detached" });
    await t.check("photos: it is gone from the page, and from the other person's", (await waitFor(async () => (await tiles(page).count()) === 3)) && (await waitFor(async () => (await tiles(desk).count()) === 3)));
    const [{ id }] = (await api.get("/audit?entity=photo&limit=1")).items;
    const entry = await api.get(`/audit/${id}`);
    await t.check("photos: the audit log has it, without the picture", entry.action === "photo.delete" && entry.before?.hash === third.hash && JSON.stringify(entry).length < 2000, JSON.stringify(entry).slice(0, 600));
  });

  await t.step("a rack and what is in it", async () => {
    await page.goto(`${t.base}/racks/${rack.id}`);
    await tiles(page).first().waitFor();
    await t.check("photos: a rack's page has those of its devices, by their names", (await tiles(page).count()) === 3 && (await tiles(page).first().innerText()).includes("one"), await tiles(page).first().innerText());
    await page.locator("input[type=file][multiple]").setInputFiles({ name: "rack.png", mimeType: "image/png", buffer: png(300, 200) });
    await waitFor(async () => (await photos(`rack_id=${rack.id}`)).length === 4);
    const [p] = await photos(`rack_id=${rack.id}`);
    await t.check("photos: one added there is the rack's own, a drawing still a PNG", p.device_id == null && p.rack_id === rack.id && p.type === "image/png", JSON.stringify(p));
    await page.getByText("Added the photo.").waitFor();
    // A form over the page keeps what is pasted or dropped to itself.
    await page.getByRole("button", { name: "Add device", exact: true }).click();
    await page.getByRole("dialog").waitFor();
    await page.evaluate(() => {
      const data = new DataTransfer();
      data.items.add(new File(["x"], "x.jpg", { type: "image/jpeg" }));
      document.body.dispatchEvent(new ClipboardEvent("paste", { clipboardData: data, bubbles: true, cancelable: true }));
    });
    await sleep(400);
    await t.check("photos: nothing is added under an open form", (await page.getByText(/cannot open x.jpg/).count()) === 0 && (await photos(`rack_id=${rack.id}`)).length === 4);
  });

  await t.step("all photos", async () => {
    await page.goto(`${t.base}/racks`);
    await page.getByRole("link", { name: "Photos" }).click();
    await waitFor(async () => (await tiles(page).count()) === 5);
    await t.check("photos: the list of racks leads to all of them", new URL(page.url()).pathname === "/photos" && (await tiles(page).count()) === 5, String(await tiles(page).count()));
    await page.getByLabel("Caption, rack, device or user").fill("before the move");
    await t.check("photos: the search finds one by its caption", await waitFor(async () => (await tiles(page).count()) === 1 && page.url().includes("q=before")));
    await page.getByRole("button", { name: "Clear filters" }).click();
    await waitFor(async () => (await tiles(page).count()) === 5);
    await page.getByRole("button", { name: "Server room" }).click();
    await page.getByRole("option", { name: "Annex" }).click();
    await t.check("photos: a room has its own", (await waitFor(async () => (await tiles(page).count()) === 1)) && (await tiles(page).first().innerText()).includes("From a script"));
    await desk.goto(t.base + "/");
    await desk.getByRole("heading", { level: 1 }).first().waitFor();
    await desk.keyboard.press("Control+k");
    await desk.getByRole("textbox", { name: "Search or jump to" }).fill("photos");
    await desk.getByRole("option", { name: "Photos", exact: true }).waitFor();
    await desk.keyboard.press("Enter");
    await t.check("photos: the search of the header leads there", await waitFor(() => new URL(desk.url()).pathname === "/photos"), desk.url());
    await tiles(desk).first().click();
    const there = desk.locator(".stage");
    await there.waitFor();
    await t.check("photos: someone who only looks cannot delete or write", (await there.getByRole("button", { name: "Delete photo" }).count()) === 0 && (await there.locator("input").count()) === 0);
    // Deleted by someone else while it is looked at.
    const [first] = await photos("limit=1");
    await api.del(`/photos/${first.id}`, first.version);
    await desk.getByText("The photo was deleted.").waitFor();
    await there.waitFor({ state: "detached" });
    await t.check("photos: one deleted meanwhile closes and says so", !desk.url().includes("photo="), desk.url());
  });

  await t.step("a phone", async () => {
    const { page: hand } = await t.open("admin", `/devices/${bare.id}`, { ctx: { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true } });
    hand.setDefaultTimeout(8000);
    const chooser = hand.waitForEvent("filechooser");
    await hand.getByRole("button", { name: "Take a photo" }).tap();
    const input = await (await chooser).element();
    await t.check("photos: on a phone the camera is one press away", (await input.getAttribute("capture")) === "environment");
    for (const n of [1, 2]) {
      await hand.locator("input[capture]").setInputFiles({ name: `IMG_000${n}.jpg`, mimeType: "image/jpeg", buffer: phone });
      await waitFor(async () => (await photos(`device_id=${bare.id}`)).length === n);
    }
    await waitFor(async () => (await tiles(hand).count()) === 2);
    await tiles(hand).first().tap();
    const there = hand.locator(".stage");
    await there.waitFor();
    await waitFor(async () => (await there.innerText()).includes("1 / 2"));
    // A finger's way over the photo, as the browser tells of it.
    const cdp = await hand.context().newCDPSession(hand);
    const touch = (type, ...points) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: points.map(([x, y], id) => ({ x, y, id })) });
    await touch("touchStart", [300, 300]);
    for (const x of [260, 200, 140]) await touch("touchMove", [x, 300]);
    await touch("touchEnd");
    await t.check("photos: a swipe goes to the next", await waitFor(async () => (await there.innerText()).includes("2 / 2")), await there.innerText());
    const before = await there.locator("img").last().boundingBox();
    await touch("touchStart", [180, 400], [210, 400]);
    for (const d of [20, 50, 90]) await touch("touchMove", [180 - d, 400], [210 + d, 400]);
    await touch("touchEnd");
    const after = await there.locator("img").last().boundingBox();
    await t.check("photos: two fingers go closer", after.width > before.width * 2, JSON.stringify([before, after]));
    await t.check("photos: the pages threw no error", [page, desk, hand].every((p) => p.errors.length === 0), [page, desk, hand].flatMap((p) => p.errors).join("; "));
  });

  // Between the racks the line is slow, or gone for a while.
  await t.step("a caption on a bad line", async () => {
    const it = await api.post("/photos", { device_id: one.id, caption: "", file: phone.toString("base64") });
    const caption = async () => (await photos(`device_id=${one.id}`)).find((p) => p.id === it.id).caption;
    const { page: bad } = await t.open("admin", `/devices/${one.id}?photo=${it.id}`);
    bad.setDefaultTimeout(8000);
    const field = bad.locator(".stage").getByLabel("Caption");
    await field.waitFor();
    let answers = 0;
    bad.on("response", (r) => r.request().method() === "PUT" && r.url().includes("/photos/") && answers++);
    // Reading takes a while, so that the second edit is made before the first is read back.
    await bad.route("**/api/v1/photos**", async (route) => {
      if (route.request().method() === "GET") await sleep(1200);
      await route.continue().catch(() => {});
    });
    await field.fill("Front");
    await field.press("Enter");
    await waitFor(() => answers === 1);
    await field.click();
    await bad.keyboard.press("End");
    await bad.keyboard.type(", cable 7 is loose");
    await bad.keyboard.press("Enter");
    await waitFor(() => answers === 2);
    await t.check("photos: a second edit right after the first is kept", (await waitFor(async () => (await caption()) === "Front, cable 7 is loose")) && (await field.inputValue()) === "Front, cable 7 is loose", `${await caption()}; in the field ${await field.inputValue()}`);
    await bad.unroute("**/api/v1/photos**");
    let asked = 0;
    await bad.route("**/api/v1/photos/*", (route) => (route.request().method() === "PUT" ? (asked++, route.abort("internetdisconnected")) : route.continue()));
    await field.fill("PSU 2 is dead");
    await field.press("Enter");
    await waitFor(() => asked === 1);
    await sleep(600);
    await t.check("photos: a caption that could not be saved stays in the field", (await field.inputValue()) === "PSU 2 is dead", await field.inputValue());
    await bad.unroute("**/api/v1/photos/*");
    await field.focus();
    await field.press("Enter");
    await t.check("photos: and is saved when the line is back", await waitFor(async () => (await caption()) === "PSU 2 is dead"), await caption());
  });
}
