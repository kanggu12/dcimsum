// The frame around every page, at every width: the header's two menus, a toast wherever it can
// show (over a page, a sheet, a menu and a confirmation, and on a phone scrolled down), a page
// scrolled on a phone, and pages whose data could not be read.
//
// A floating layer is also tried the way a person meets it: the point in its middle must be the
// layer itself (not a shade drawn over it), and a button in it must work when clicked.

// The device whose page the toasts are shown on, found by name.
let device = 0;

export async function seed({ api }) {
  device = (await api("GET", "/devices?q=cn016&limit=1")).items[0].id;
}

export async function run({ page, base, width, ko, shot, fault }) {
  const L = (en, k) => (ko ? k : en);

  // hit says whether the point in the middle of the element holding text is in its layer: the
  // first box up from it that floats (fixed, or placed over the page) or the box itself.
  const hit = async (text, name) => {
    const el = page.getByText(text, { exact: true }).first();
    await el.waitFor();
    const r = await el.evaluate((e) => {
      let layer = e;
      for (let p = e; p && p !== document.body; p = p.parentElement) {
        const s = getComputedStyle(p);
        if (s.position === "fixed" || (s.position === "absolute" && parseInt(s.zIndex, 10) > 0)) {
          layer = p;
          break;
        }
      }
      const b = layer.getBoundingClientRect();
      const x = b.left + b.width / 2;
      const y = b.top + b.height / 2;
      const top = document.elementFromPoint(x, y);
      return { ok: !!top && layer.contains(top), top: top ? top.tagName + "." + top.className : "nothing", x, y };
    });
    if (!r.ok) fault("hit", name, `the middle of the layer (${Math.round(r.x)}, ${Math.round(r.y)}) is ${r.top}, not the layer`);
  };

  // The page menu: a sheet from under the bar, at the left edge, where its button is.
  await page.goto(base + "/devices");
  await page.locator("main table tbody tr").first().waitFor();
  await page.getByRole("button", { name: L("More", "더 보기"), exact: true }).click();
  await page.getByRole("dialog", { name: L("More", "더 보기") }).waitFor();
  await page.mouse.move(1, 1);
  await shot("menu-pages");
  await hit(L("Audit log", "감사 기록"), "page menu");
  await page.getByText(L("Audit log", "감사 기록"), { exact: true }).click();
  await page.waitForURL(/\/audit$/);

  // The account menu, at the right end of the bar.
  await page.goto(base + "/devices");
  await page.locator("main table tbody tr").first().waitFor();
  await page.getByRole("button", { name: L("Your account", "내 계정") }).click();
  await page.getByRole("dialog", { name: L("Your account", "내 계정") }).waitFor();
  await page.mouse.move(1, 1);
  await shot("menu-account");
  await hit(L("Change password", "비밀번호 바꾸기"), "account menu");
  await page.getByText(L("Change password", "비밀번호 바꾸기"), { exact: true }).click();
  await page.waitForURL(/\/account$/);

  // Toasts. "Collect now" on a server that does not collect says so in a toast that stays for
  // eight seconds; the page is opened afresh for each, as the button then stays off.
  const toastText = L("Collection is turned off on this server.", "이 서버는 수집이 꺼져 있습니다.");
  const collect = async () => {
    await page.goto(base + `/devices/${device}`);
    await page.locator("main table").first().waitFor();
    await page.getByRole("button", { name: L("Collect now", "지금 수집") }).first().click();
    await page.getByText(toastText).first().waitFor();
    // The pointer would stay on the button, lit, in the picture.
    await page.mouse.move(1, 1);
  };
  await collect();
  await shot("toast");
  await hit(toastText, "toast");

  await collect();
  await page.getByRole("button", { name: L("Edit", "편집"), exact: true }).first().click();
  await page.getByRole("dialog").waitFor();
  await shot("toast-sheet");
  await hit(toastText, "toast over a sheet");
  await page.keyboard.press("Escape");

  await collect();
  await page.getByRole("button", { name: L("Delete", "삭제") }).first().click();
  await page.getByRole("alertdialog").waitFor();
  await shot("toast-confirm");
  await hit(toastText, "toast over a confirmation");
  await page.keyboard.press("Escape");

  await collect();
  await page.getByRole("button", { name: L("Your account", "내 계정") }).click();
  await shot("toast-menu");
  await hit(toastText, "toast over a menu");
  await page.keyboard.press("Escape");

  await collect();
  await page.mouse.wheel(0, 600);
  await page.waitForTimeout(200);
  await shot("toast-scrolled");
  await hit(toastText, "toast on a scrolled page");

  // A long page scrolled down, as a phone shows it: the bar stays, the page passes under it.
  await page.goto(base + "/devices");
  await page.locator("main table tbody tr").first().waitFor();
  await page.mouse.wheel(0, 500);
  await page.waitForTimeout(200);
  await shot("devices-scrolled");

  // Pages whose data could not be read: the list, and a device that is not there.
  const list = (url) => url.pathname === "/api/v1/devices";
  await page.route(list, (r) => r.fulfill({ status: 500, contentType: "application/problem+json", body: JSON.stringify({ status: 500, title: "Internal Server Error", detail: "database is locked", code: "internal" }) }));
  await page.goto(base + "/devices");
  await page.getByRole("button", { name: L("Try again", "다시 시도") }).waitFor();
  await shot("devices-error");
  await page.unroute(list);
  await page.goto(base + "/devices/999999");
  await page.getByRole("button", { name: L("Try again", "다시 시도") }).waitFor();
  await shot("device-missing");
}
