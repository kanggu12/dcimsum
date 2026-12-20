// Photos of racks and devices: a rack and a device that have some and a device that has none, one
// photo over the window, whole and closer, and the page with all of them, as it is filled, searched
// and empty.
import { chromium } from "playwright";

const at = {};

// taken draws what a phone might have taken in a server room, as a JPEG file: the front of a rack
// with its machines and their lights, from nearer or farther, lit from above. n makes each another.
async function taken(list) {
  const browser = await chromium.launch();
  const page = await browser.newPage();
  const files = await page.evaluate((list) => {
    const one = ([n, w, h]) => {
      let seed = n * 7919 + 13;
      const any = () => (seed = (seed * 16807) % 2147483647) / 2147483647;
      const c = document.createElement("canvas");
      [c.width, c.height] = [w, h];
      const d = c.getContext("2d");
      const room = d.createLinearGradient(0, 0, 0, h);
      room.addColorStop(0, "#b9c0c4");
      room.addColorStop(1, "#4c5256");
      d.fillStyle = room;
      d.fillRect(0, 0, w, h);
      // Held a little askew, as by hand.
      d.translate(w / 2, h / 2);
      d.rotate((any() - 0.5) * 0.09);
      const near = 0.9 + any() * 0.9;
      const [rw, u] = [Math.min(w, h) * near, (Math.min(w, h) * near) / 11];
      for (const k of [-1, 0, 1]) {
        const x = k * rw * 1.08 - rw / 2;
        d.fillStyle = "#121314";
        d.fillRect(x - u * 0.5, -h, rw + u, h * 2);
        for (let y = -h; y < h; ) {
          const high = any() < 0.5 ? u : u * 2;
          if (any() < 0.86) {
            const g = 38 + any() * 40;
            d.fillStyle = `rgb(${g} ${g + 2} ${g + 5})`;
            d.fillRect(x, y + 2, rw, high - 4);
            d.fillStyle = "rgb(0 0 0 / 0.5)";
            for (let i = 0; i < 12; i++) d.fillRect(x + rw * (0.12 + i * 0.06), y + high * 0.22, rw * 0.045, high * 0.56);
            for (let i = 0; i < 3; i++) {
              d.fillStyle = any() < 0.85 ? "#52e07c" : "#f5b13d";
              d.beginPath();
              d.arc(x + rw * (0.9 + i * 0.03), y + high / 2, u * 0.07, 0, 7);
              d.fill();
            }
          }
          y += high;
        }
      }
      d.setTransform(1, 0, 0, 1, 0, 0);
      const light = d.createRadialGradient(w * any(), 0, 0, w / 2, h / 2, Math.max(w, h));
      light.addColorStop(0, "rgb(255 250 235 / 0.35)");
      light.addColorStop(1, "rgb(0 0 0 / 0.45)");
      d.fillStyle = light;
      d.fillRect(0, 0, w, h);
      return c.toDataURL("image/jpeg", 0.85).split(",")[1];
    };
    return list.map(one);
  }, list);
  await browser.close();
  return files;
}

export async function seed({ api, ids }) {
  const racks = await api("GET", "/racks?limit=500");
  const devices = await api("GET", "/devices?limit=1000");
  const rack = racks.items.find((r) => r.id === ids.racks[0]);
  const held = devices.items.filter((d) => d.rack_id === rack.id);
  const elsewhere = devices.items.find((d) => d.rack_id && d.rack_id !== rack.id);
  const bare = devices.items.find((d) => d.rack_id === rack.id && d.id !== held[0].id);
  const of = (d) => ({ device_id: d.id });
  const list = [
    [of(held[0]), "Rear, after the second power supply was replaced", 1600, 1200],
    [{ rack_id: rack.id }, "", 1200, 1600],
    [of(held[0]), "", 1600, 1200],
    [{ rack_id: rack.id }, "Front with the door open, before the cables were moved to the left side", 1600, 1200],
    [of(elsewhere), "Label with the serial", 1600, 900],
    [{ rack_id: rack.id }, "전면 도어를 연 상태", 1600, 1200],
    [of(held[2] ?? held[0]), "디스크 교체 후", 1200, 1600],
    [of(held[0]), "Cables", 1600, 1200],
    [{ rack_id: ids.racks[1] }, "", 2400, 800],
    [{ rack_id: ids.racks[1] }, "Cable tray over the rack", 1600, 1200],
  ];
  const files = await taken(list.map(([, , w, h], i) => [i + 1, w, h]));
  for (const [i, [thing, caption]] of list.entries()) at.last = await api("POST", "/photos", { ...thing, caption, file: files[i] });
  Object.assign(at, { rack: rack.id, device: held[0].id, bare: bare.id });
}

export async function run({ page, base, width, ko, shot, fault }) {
  const L = (en, k) => (ko ? k : en);
  // Drawn, and not still on its way.
  const loaded = () => page.waitForFunction(() => [...document.querySelectorAll("[data-photo] img, .stage img")].filter((i) => i.getBoundingClientRect().top < innerHeight).every((i) => i.complete && i.naturalWidth > 0));
  await page.goto(`${base}/devices/${at.device}`);
  const pane = page.getByRole("region", { name: L("Photos", "사진"), exact: true });
  await pane.scrollIntoViewIfNeeded();
  await loaded();
  // From its top, where the bar of the page is on a picture of all of it.
  await page.evaluate(() => window.scrollTo(0, 0));
  await shot("photos-device", true);
  await pane.locator("[data-photo]").first().click();
  const viewer = page.locator(".stage");
  await viewer.waitFor();
  await loaded();
  await shot("photos-viewer");
  await page.keyboard.press("ArrowRight");
  await viewer.getByText("2 / 3").waitFor();
  await page.waitForTimeout(100);
  await page.keyboard.press("1");
  await page.waitForTimeout(100);
  await loaded();
  await shot("photos-closer");
  await viewer.getByRole("button", { name: L("Delete photo", "사진 삭제") }).click();
  await page.getByRole("alertdialog").waitFor();
  await shot("photos-delete");
  await page.keyboard.press("Escape");
  await page.getByRole("alertdialog").waitFor({ state: "detached" });
  await page.keyboard.press("Escape");
  await viewer.waitFor({ state: "detached" }).catch(() => fault("layer", "the photo", "Escape did not close it"));
  await page.goto(`${base}/devices/${at.bare}`);
  await page.getByRole("button", { name: L("More", "더 보기"), exact: true }).click();
  await page.getByRole("menuitem", { name: L("Add photos", "사진 추가") }).waitFor();
  await shot("photos-none");
  await page.goto(`${base}/racks/${at.rack}`);
  await page.locator("[data-photo]").first().waitFor();
  await shot("photos-rack");
  await page.locator("[data-photo]").first().scrollIntoViewIfNeeded();
  await loaded();
  await shot("photos-rack-pane");
  if (width >= 700) {
    // A file held over the page.
    await page.evaluate(() => {
      const data = new DataTransfer();
      data.items.add(new File(["x"], "rack.jpg", { type: "image/jpeg" }));
      const over = () => window.dispatchEvent(new DragEvent("dragover", { dataTransfer: data, cancelable: true, bubbles: true }));
      over();
      window.held = setInterval(over, 100);
    });
    await page.getByText(L("Drop to add photos", "여기에 놓으면")).waitFor();
    await shot("photos-drop");
    await page.evaluate(() => clearInterval(window.held));
  }
  await page.goto(`${base}/photos`);
  await page.locator("[data-photo]").first().waitFor();
  await loaded();
  await shot("photos-all");
  await page.getByRole("textbox").first().fill("cable");
  await page.waitForTimeout(700);
  await loaded();
  await shot("photos-found");
  await page.getByRole("textbox").first().fill("nothing like it");
  await page.getByText(L("No photos match.", "조건에 맞는 사진이 없습니다.")).waitFor();
  await shot("photos-none-match");
  // As it is before anyone has added one.
  const empty = "**/api/v1/photos?*";
  await page.route(empty, (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto(`${base}/photos`);
  await page.getByText(L("Photos are added on the page", "사진은 랙이나 장비 화면에서")).waitFor();
  await shot("photos-empty");
  await page.unroute(empty);
}
