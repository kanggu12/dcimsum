// What SNMP brings to the pages: a switch with its ports and learned addresses, a PDU that measures
// its load, the form of a device read over SNMP, the credentials of both versions and a rule for
// them. They are photographed on a server of their own that collects, started with the example,
// whose machines exist in its memory only: nothing is asked of any network.
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";

const base = "http://127.0.0.1:8746";
const at = {};
let cookie = null;
let signed = null;

const send = async (method, path, body, headers = signed) => {
  const r = await fetch(base + "/api/v1" + path, { method, headers: { "Content-Type": "application/json", ...headers }, body: body && JSON.stringify(body) });
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${await r.text()}`);
  return r;
};

export async function seed() {
  const proc = spawn("./dcimsum", ["serve", "--data", "/w/snmp", "--listen", "127.0.0.1:8746", "--log-level", "warn"], { cwd: "/w", stdio: "ignore" });
  // It ends with the walk, and does not keep the walk from ending.
  proc.unref();
  process.on("exit", () => proc.kill());
  for (let i = 0; ; i++) {
    const up = await fetch(base + "/api/v1/info").then((r) => r.ok, () => false);
    if (up) break;
    if (i > 100) throw new Error("the server with the example did not start");
    await new Promise((r) => setTimeout(r, 100));
  }
  const admin = await send("POST", "/setup/admin", { code: readFileSync("/w/snmp/setup-code", "utf8").trim(), username: "admin", display_name: "Admin", password: "correct horse battery", locale: "en" }, {});
  const [name, value] = admin.headers.getSetCookie()[0].split(";")[0].split("=");
  cookie = { name, value, url: base };
  signed = { Cookie: `${name}=${value}`, "X-CSRF-Token": (await admin.json()).csrf };
  await send("PUT", "/setup/install", { name: "Example", timezone: "Asia/Seoul" });
  await send("POST", "/setup/finish", { start: "example" });
  const devices = (await (await send("GET", "/devices?limit=500")).json()).items;
  for (const d of devices) at[d.name] = d.id;
  at.pdu = devices.find((d) => d.kind === "pdu").id;
  // The older version beside the example's user of version 3.
  await send("POST", "/credentials", { name: "Old switches", kind: "snmp_v2c", secret: "made-up" });
  // One run by hand, for the raw output and the history.
  const { job_id } = await (await send("POST", "/collect", { device_ids: [at["leaf-a07"], at.pdu] })).json();
  for (let i = 0; i < 300; i++) {
    if ((await (await send("GET", `/jobs/${job_id}`)).json()).finished_at) break;
    await new Promise((r) => setTimeout(r, 100));
  }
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
  const go = async (path, ready) => {
    await page.goto(base + path);
    await page.locator("main h1").first().waitFor();
    if (ready) await page.locator(ready).locator("visible=true").first().waitFor();
  };
  const take = (name, full) => shot(name, full, page);
  const sheet = page.getByRole("dialog");
  const button = (name) => page.getByRole("button", { name, exact: true });

  const leaf = `/devices/${at["leaf-a07"]}`;
  await go(leaf, "main table");
  await take("snmp-switch", true);
  await go(`${leaf}/network`, "#switch-ports table");
  // A port opened, for what does not fit in its row.
  await page.locator("#switch-ports tbody button").first().click();
  await take("snmp-network", true);
  await page.locator("#switch-ports input").fill("nothing like it");
  await page.locator("#switch-ports p").waitFor();
  await take("snmp-no-port");
  // What only a MAC address tells of: all of a switch's, and one of them as a cable.
  await go(`${leaf}/network`, "#switch-ports table");
  await page.getByRole("button", { name: ko ? /장비 간 링크 \d+개 등록/ : /^Record \d+ device links?$/ }).click();
  await sheet.locator("tbody tr").first().waitFor();
  await take("snmp-links");
  await page.keyboard.press("Escape");
  await page.locator("main tr", { hasText: "Ethernet21" }).first().getByRole("button", { name: ko ? "케이블로 등록" : "Record as cable" }).click();
  await sheet.waitFor();
  await take("snmp-mac-cable");
  await page.keyboard.press("Escape");
  await go(`${leaf}/hardware`, "main table");
  await take("snmp-hardware", true);
  await go(`${leaf}/bmc`);
  await take("snmp-no-bmc");
  await go(`${leaf}/history`, "main table");
  await take("snmp-history");
  await go(`${leaf}/raw`, "main pre");
  await take("snmp-raw");

  await go(`/devices/${at.pdu}`, "main table");
  await take("snmp-pdu", true);
  await go(`/devices/${at.pdu}/hardware`, "main table");
  await take("snmp-pdu-hardware", true);
  await button(ko ? "편집" : "Edit").click();
  await sheet.getByText(ko ? "SNMP 주소" : "SNMP address").scrollIntoViewIfNeeded();
  await take("snmp-form");
  await page.keyboard.press("Escape");

  await go("/access/credentials", "main tbody tr");
  await take("snmp-credentials");
  await page.locator("main tbody tr", { hasText: "Network reader" }).click();
  await sheet.waitFor();
  await take("snmp-v3");
  await page.keyboard.press("Escape");
  await page.locator("main tbody tr", { hasText: "Old switches" }).click();
  await sheet.waitFor();
  await take("snmp-v2c");
  await page.keyboard.press("Escape");
  await go(`/access/rules?new=1&device=${at["leaf-a07"]}&purpose=snmp`, "[role=dialog]");
  await sheet.locator("li").first().waitFor();
  await take("snmp-rule");
  await go("/settings/collect", "[role=dialog]");
  await take("snmp-settings");
  await ctx.close();
}
