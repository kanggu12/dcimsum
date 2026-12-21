// A device's graphical console: the row on its BMC tab, the window that opens it, and the page that
// shows it. They are photographed on a server of their own that collects, started with the example,
// whose machines show a text console's screen from its memory.
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";

const base = "http://127.0.0.1:8762";
const at = {};
let cookie = null;

export async function seed() {
  const proc = spawn("./dcimsum", ["serve", "--data", "/w/screen", "--listen", "127.0.0.1:8762", "--log-level", "warn"], { cwd: "/w", stdio: "ignore" });
  // It ends with the walk, and does not keep the walk from ending.
  proc.unref();
  process.on("exit", () => proc.kill());
  for (let i = 0; ; i++) {
    const up = await fetch(base + "/api/v1/info").then((r) => r.ok, () => false);
    if (up) break;
    if (i > 100) throw new Error("the server with the example did not start");
    await new Promise((r) => setTimeout(r, 100));
  }
  const send = async (method, path, body, headers) => {
    const r = await fetch(base + "/api/v1" + path, { method, headers: { "Content-Type": "application/json", ...headers }, body: body && JSON.stringify(body) });
    if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${await r.text()}`);
    return r;
  };
  const admin = await send("POST", "/setup/admin", { code: readFileSync("/w/screen/setup-code", "utf8").trim(), username: "admin", display_name: "Admin", password: "correct horse battery", locale: "en" }, {});
  const [name, value] = admin.headers.getSetCookie()[0].split(";")[0].split("=");
  cookie = { name, value, url: base };
  const signed = { Cookie: `${name}=${value}`, "X-CSRF-Token": (await admin.json()).csrf };
  await send("PUT", "/setup/install", { name: "Example", timezone: "Asia/Seoul" }, signed);
  await send("POST", "/setup/finish", { start: "example" }, signed);
  for (const d of (await (await send("GET", "/devices?limit=500", undefined, signed)).json()).items) at[d.name] = d.id;
}

export async function run({ page: other, theme, locale, shot }) {
  const ko = locale === "ko";
  const ctx = await other.context().browser().newContext({
    viewport: other.viewportSize(),
    locale: ko ? "ko-KR" : "en-US",
    colorScheme: theme,
    timezoneId: "Asia/Seoul",
  });
  await ctx.addCookies([cookie]);
  const page = await ctx.newPage();
  const me = await (await page.request.get(base + "/api/v1/auth/me")).json();
  await page.request.put(base + "/api/v1/auth/prefs", {
    headers: { "X-CSRF-Token": me.csrf, "Content-Type": "application/json", "If-Match": `"${me.user.version}"` },
    data: { display_name: me.user.display_name, locale, theme },
  });
  const take = (name, full) => shot(name, full, page);

  await page.goto(`${base}/devices/${at.cn001}/bmc`);
  const here = page.getByRole("button", { name: ko ? "dcimsum에서 열기" : "Open in dcimsum" });
  await here.waitFor();
  await here.click();
  await page.getByRole("alertdialog").waitFor();
  await take("screen-dialog");
  await page.getByRole("alertdialog").getByRole("button", { name: ko ? "열기" : "Open", exact: true }).click();
  await page.waitForURL(/\/screen\//);
  // Drawn once the first picture is in its canvas: a letter's grey at the top left.
  await page.waitForFunction(() => {
    const c = document.querySelector("[data-screen=on] canvas");
    if (!c || c.width < 20) return false;
    return c.getContext("2d").getImageData(12, 12, 1, 1).data[0] > 100;
  });
  await take("screen-page");
  await page.getByRole("button", { name: ko ? "끝내기" : "End", exact: true }).click();
  await page.waitForURL(/\/bmc$/);
  await ctx.close();
}
