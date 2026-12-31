// The frame around every page, at every width: the header's two menus, a toast wherever it can
// show (over a page, a sheet, a menu and a confirmation, and on a phone scrolled down), the toast
// for a collection that ended while another page was open, a page scrolled on a phone, and pages
// whose data could not be read.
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
    // Words, or the element itself when the same words are on the page too.
    const el = typeof text === "string" ? page.getByText(text, { exact: true }).first() : text;
    await el.waitFor();
    // The menu of a phone is longer than its screen.
    await el.scrollIntoViewIfNeeded();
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

  // The page menu, under its button: every page on a phone; on a wider window, where the
  // others stand in the bar, those that manage the installation.
  await page.goto(base + "/devices");
  await page.locator("main table tbody tr").first().waitFor();
  const menu = width < 640 ? L("Menu", "메뉴") : L("Manage", "관리");
  await page.getByRole("button", { name: menu, exact: true }).click();
  await page.getByRole("dialog", { name: menu }).waitFor();
  await page.mouse.move(1, 1);
  await shot("menu-pages");
  await hit(L("Audit log", "감사 로그"), "page menu");
  await page.getByText(L("Audit log", "감사 로그"), { exact: true }).click();
  await page.waitForURL(/\/audit$/);

  // The account menu, at the right end of the bar.
  await page.goto(base + "/devices");
  await page.locator("main table tbody tr").first().waitFor();
  await page.getByRole("button", { name: L("Your account", "내 계정") }).click();
  await page.getByRole("dialog", { name: L("Your account", "내 계정") }).waitFor();
  await page.mouse.move(1, 1);
  await shot("menu-account");
  await hit(L("Change password", "비밀번호 변경"), "account menu");
  await page.getByText(L("Change password", "비밀번호 변경"), { exact: true }).click();
  await page.waitForURL(/\/account$/);

  // The shortcuts, by their key, from a page that has none of its own.
  await page.goto(base + "/devices");
  await page.locator("main table tbody tr").first().waitFor();
  await page.keyboard.press("?");
  await page.getByRole("alertdialog", { name: L("Shortcuts", "단축키") }).waitFor();
  await shot("shortcuts");

  // Toasts. "Collect now" on a server that does not collect says so in a toast that stays for
  // eight seconds; the page is opened afresh for each, as the button then stays off.
  // The device's panels say the same words, so the toast is found by its place.
  // Whether it can be read is asked before the picture: a page is measured a window at a time, and on a busy machine the
  // toast has gone by the end of that.
  const toastText = page.locator("[role=status] .toast-text", { hasText: L("Scheduled collection is off in the server settings.", "서버 설정에서 정기 수집이 꺼져 있습니다.") }).first();
  const collect = async () => {
    await page.goto(base + `/devices/${device}`);
    await page.locator("main table").first().waitFor();
    await page.getByRole("button", { name: L("Collect now", "지금 수집") }).first().click();
    await toastText.waitFor();
    // The pointer would stay on the button, lit, in the picture.
    await page.mouse.move(1, 1);
    // It comes in from the bar: where it stands is asked once it stands there.
    await page.waitForTimeout(650);
  };
  await collect();
  await hit(toastText, "toast");
  await shot("toast");

  await collect();
  await page.getByRole("button", { name: L("Edit", "편집"), exact: true }).first().click();
  await page.getByRole("dialog").waitFor();
  await hit(toastText, "toast over a sheet");
  await shot("toast-sheet");
  await page.keyboard.press("Escape");

  await collect();
  await page.getByRole("button", { name: L("More", "더 보기"), exact: true }).click();
  await page.getByRole("menuitem", { name: L("Delete", "삭제") }).click();
  await page.getByRole("alertdialog").waitFor();
  await hit(toastText, "toast over a confirmation");
  await shot("toast-confirm");
  await page.keyboard.press("Escape");

  await collect();
  await page.getByRole("button", { name: L("Your account", "내 계정") }).click();
  await hit(toastText, "toast over a menu");
  await shot("toast-menu");
  await page.keyboard.press("Escape");

  await collect();
  await page.mouse.wheel(0, 600);
  await page.waitForTimeout(200);
  await hit(toastText, "toast on a scrolled page");
  await shot("toast-scrolled");

  // A collection that ends while another page is open is told there, with the way back to it.
  // The server here does not collect, so the start and the job are answered in the browser: the
  // job runs until the person has gone to another page, then is done.
  let ended = false;
  const now = new Date().toISOString();
  const job = { id: 4242, kind: "collect", state: "running", created_by: null, actor: "admin", created_at: now, started_at: now, finished_at: null, total: 1, done: 0, failed: 0, params: { devices: [device] }, summary: {} };
  const start = (url) => url.pathname === "/api/v1/collect";
  const follow = (url) => url.pathname === "/api/v1/jobs/4242";
  await page.route(start, (r) => r.fulfill({ status: 202, contentType: "application/json", body: JSON.stringify({ job_id: job.id }) }));
  await page.route(follow, (r) => r.fulfill({ contentType: "application/json", body: JSON.stringify(ended ? { ...job, state: "done", done: 1, finished_at: now } : job) }));
  await page.goto(base + `/devices/${device}`);
  await page.locator("main table").first().waitFor();
  await page.getByRole("button", { name: L("Collect now", "지금 수집") }).first().click();
  await page.getByText(L("Collection started.", "수집을 시작했습니다.")).first().waitFor();
  // Another page, in the same tab: the person goes on with their work.
  await page.evaluate(() => {
    history.pushState({}, "", "/cables");
    dispatchEvent(new PopStateEvent("popstate"));
  });
  await page.waitForURL(/\/cables$/);
  ended = true;
  const awayText = /cn016/;
  await page.locator("[role=status] .toast", { hasText: awayText }).waitFor({ timeout: 15000 });
  await page.mouse.move(1, 1);
  await shot("toast-away");
  await hit((await page.locator("[role=status] .toast .toast-text").innerText()).trim(), "toast with a way back");
  await page.locator("[role=status] .toast").getByRole("button", { name: L("Open", "열기"), exact: true }).click();
  await page.waitForURL(new RegExp(`/devices/${device}$`));
  await page.unroute(start);
  await page.unroute(follow);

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

  // The first run's card at every width, theme and language, at each of its steps: the steps
  // with the language beside them, the card at one height whatever the step. The server's
  // answers say the first run is not done; before the first step nobody is signed in.
  const info = await (await page.request.get(base + "/api/v1/info")).json();
  const infoRoute = "**/api/v1/info";
  const setupRoute = "**/api/v1/setup";
  const meRoute = "**/api/v1/auth/me";
  await page.route(infoRoute, (r) => r.fulfill({ json: { ...info, setup_done: false } }));
  // Before anyone is signed in the page's language is the browser's last choice: this round's.
  await page.evaluate((l) => localStorage.setItem("dcimsum.locale", l), ko ? "ko" : "en");
  for (const step of ["admin", "install", "start"]) {
    await page.route(setupRoute, (r) => r.fulfill({ json: { step, example_available: true } }));
    if (step === "admin") await page.route(meRoute, (r) => r.fulfill({ status: 401, contentType: "application/problem+json", body: JSON.stringify({ status: 401, title: "Unauthorized", code: "unauthorized" }) }));
    await page.goto(base + "/");
    await page.getByRole("button", { name: L("Language", "언어") }).waitFor();
    await shot(`setup-card-${step}`);
    await page.unroute(setupRoute);
    if (step === "admin") await page.unroute(meRoute);
  }
  await page.unroute(infoRoute);
}
