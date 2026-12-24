// The identity providers with one of each kind, on a server of its own, and the sheet of the SAML one: added,
// tried out, and with its certificate near its end. What a try brings is made up here.
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";

const base = "http://127.0.0.1:8789";
let cookie = null;

// A certificate made for these pictures, whose key nobody kept.
const pem = `-----BEGIN CERTIFICATE-----
MIIDFTCCAf2gAwIBAgIUeGFLjlYbggl4GfbxiIKrlvTM1e8wDQYJKoZIhvcNAQEL
BQAwGjEYMBYGA1UEAwwPc3NvLmV4YW1wbGUuY29tMB4XDTI2MTIyNDAzMTE1NloX
DTM2MTIyMTAzMTE1NlowGjEYMBYGA1UEAwwPc3NvLmV4YW1wbGUuY29tMIIBIjAN
BgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEAx5q+gGsI4gE/icFteoyjtjLHhU3z
RgIXuvrM42DkU0MI6PvMZp3nXhgJ2ndSRctIyNO/PDDFMGM5984qp6DIEhhMbtBW
UPKNaI8VsRU3jUdUa+f021IfunP8RciV+ToyEZxbvj6uE+KAnjRkIMAdPAo4CMPo
wc4EmXaYqaxoAPr1x2DmK3gsCKjC6nHoNGVnDRR3fA8G2bSiJsl7gu4QpEpK263Q
oiL5gwHM10j7sGo1v2t+AEUI7P2TUlBv/C7f5nf30vMrpDCXxwV7H84bwppG98hO
jCVBs2MKWOmFKcXAKRNSkmwqdweBcEHSSkbEKCAayMXukh+1cdy+berUoQIDAQAB
o1MwUTAdBgNVHQ4EFgQUxmcgWPkf3DLB0JhxK5pivrIhu5YwHwYDVR0jBBgwFoAU
xmcgWPkf3DLB0JhxK5pivrIhu5YwDwYDVR0TAQH/BAUwAwEB/zANBgkqhkiG9w0B
AQsFAAOCAQEAsJ9HvtCoywwrpJrcCV3cIB8dbY9phZO8pBsPnkBZcHc5jB368lSW
zIZyFUTok0nlKpz17DNMrymFh69KKmrjRPUGX6L7KbGxrTmsdbhRMnYRKoCqri4r
eO4EkxoTu11XypIdfSuuT3BQ2KfKovj1Dh5FZ7NIcNKn9eGKFxWaCIJqaY3/Yewj
Fl7TgBFoLMha3L1u1+so5fwPHheoP9GYYSBztvEFgfenIg7BCl/QqKIKLRUsgf1b
jPjK5ra7hdKiJx4ZqTmuNy2jJjanuEsf5l4lEAljaGE1zCNzA4ixbVU1JXfE0GtF
dFtg3ZDYkBAwH7EhJYVog05eY3DN+VVS7w==
-----END CERTIFICATE-----
`;

export async function seed() {
  const proc = spawn("./dcimsum", ["serve", "--data", "/w/signin", "--listen", "127.0.0.1:8789", "--public-url", base, "--log-level", "warn", "--no-collect"], { cwd: "/w", stdio: "ignore", env: { ...process.env, DCIMSUM_ALLOW_THIS_HOST: "1" } });
  // It ends with the walk, and does not keep the walk from ending.
  proc.unref();
  process.on("exit", () => proc.kill());
  for (let i = 0; !(await fetch(base + "/api/v1/info").then((r) => r.ok, () => false)); i++) {
    if (i > 200) throw new Error("the server for the sign-in pages did not start");
    await new Promise((r) => setTimeout(r, 100));
  }
  let signed = {};
  const send = async (method, path, body) => {
    const r = await fetch(base + "/api/v1" + path, { method, headers: { "Content-Type": "application/json", ...signed }, body: body && JSON.stringify(body) });
    if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${await r.text()}`);
    return r;
  };
  const admin = await send("POST", "/setup/admin", { code: readFileSync("/w/signin/setup-code", "utf8").trim(), username: "admin", display_name: "Admin", password: "correct horse battery", locale: "en" });
  const [name, value] = admin.headers.getSetCookie()[0].split(";")[0].split("=");
  cookie = { name, value, url: base };
  signed = { Cookie: `${name}=${value}`, "X-CSRF-Token": (await admin.json()).csrf };
  await send("PUT", "/setup/install", { name: "Example", timezone: "Asia/Seoul" });
  await send("POST", "/setup/finish", { start: "empty" });
  const roles = { admin_groups: ["dcim-admins"], operator_groups: ["dcim-operators", "facility"], viewer_groups: ["it-staff"] };
  await send("POST", "/identity-providers", { name: "Company account", kind: "saml", enabled: true, issuer: "http://www.okta.com/exk1fcia6d6EMsf3", sign_in_url: "https://example.okta.com/app/sso/saml", certificates: pem, ...roles });
  await send("POST", "/identity-providers", { name: "Partners", kind: "oidc", enabled: true, issuer: "https://login.example.com", client_id: "dcimsum", secret: "made-up", ...roles });
  await send("POST", "/identity-providers", { name: "Head office", kind: "ldap", enabled: false, servers: ["dc1.ad.example.com", "dc2.ad.example.com"], security: "tls", bind_dn: "dcimsum@ad.example.com", secret: "made-up", base_dn: "DC=ad,DC=example,DC=com", username_attr: "sAMAccountName" });
}

const answer = {
  done: true, ok: true, email: "mina.seo@example.com", name_id: "G-3f1c9a52-77f2-4c1a-9c55-0a1b2c3d4e5f", format: "urn:oasis:names:tc:SAML:2.0:nameid-format:persistent", encrypted: true,
  found: { username: "mina", display_name: "Mina Seo", groups: ["dcim-operators", "it-staff"], role: "operator" },
  attributes: [
    { name: "username", values: ["mina"] },
    { name: "urn:oid:2.16.840.1.113730.3.1.241", friendly_name: "displayName", values: ["Mina Seo"] },
    { name: "email", values: ["mina.seo@example.com"] },
    { name: "groups", values: ["dcim-operators", "it-staff"] },
  ],
};

export async function run({ page: other, theme, locale, ko, shot }) {
  const L = (en, k) => (ko ? k : en);
  const ctx = await other.context().browser().newContext({ viewport: other.viewportSize(), locale: ko ? "ko-KR" : "en-US", colorScheme: theme, timezoneId: "Asia/Seoul" });
  await ctx.addCookies([cookie]);
  const page = await ctx.newPage();
  const me = await (await page.request.get(base + "/api/v1/auth/me")).json();
  await page.request.put(base + "/api/v1/auth/prefs", {
    headers: { "X-CSRF-Token": me.csrf, "Content-Type": "application/json", "If-Match": `"${me.user.version}"` },
    data: { display_name: me.user.display_name, locale, theme },
  });
  const take = (name, full) => shot(name, full, page);
  const sheet = page.locator("aside[role=dialog]");
  // One that ends in ten days.
  await page.route("**/api/v1/identity-providers", async (r) => {
    if (r.request().method() !== "GET") return r.continue();
    const real = await r.fetch();
    const body = await real.json();
    for (const p of body.items) for (const c of p.saml?.certificates ?? []) c.not_after = new Date(Date.now() + 10 * 86_400_000).toISOString();
    await r.fulfill({ response: real, json: body });
  });
  await page.route("**/api/v1/identity-providers/*/tries/*", (r) => r.fulfill({ json: r.request().url().endsWith("refused") ? { done: true, ok: false, encrypted: false, attributes: [], detail: 'the answer is from "http://www.okta.com/exk9other", and the entity ID here is "http://www.okta.com/exk1fcia6d6EMsf3"' } : answer }));
  await page.goto(base + "/users/providers");
  await page.getByText("Company account").first().waitFor();
  await take("signin-providers", true);
  const id = (await (await page.request.get(base + "/api/v1/identity-providers")).json()).items.find((p) => p.kind === "saml").id;
  await page.getByText("Company account").first().click();
  await sheet.waitFor();
  await take("signin-saml");
  await sheet.getByText(L("Attributes", "속성"), { exact: true }).scrollIntoViewIfNeeded();
  await sheet.getByLabel(L("Everyone else", "그 외 사용자")).scrollIntoViewIfNeeded();
  await take("signin-saml-names");
  await sheet.getByRole("button", { name: L("Advanced", "고급 설정") }).click();
  await sheet.getByText(L("Certificate of dcimsum", "dcimsum의 인증서")).scrollIntoViewIfNeeded();
  await take("signin-saml-more");
  await page.goto(`${base}/users/providers?provider=${id}&try=came`);
  await sheet.getByText("Mina Seo").first().waitFor();
  await take("signin-saml-tried");
  await page.goto(`${base}/users/providers?provider=${id}&try=refused`);
  await sheet.getByText("exk9other").waitFor();
  await take("signin-saml-refused");
  await page.goto(base + "/users/providers");
  await page.getByRole("button", { name: L("Add provider", "연동 추가") }).click();
  await sheet.getByLabel(L("Type", "종류"), { exact: true }).click();
  await take("signin-kinds");
  await page.getByRole("option", { name: /SAML/ }).click();
  await sheet.getByLabel("ACS").waitFor();
  await take("signin-saml-new");
  await ctx.close();
  // What everyone sees.
  const out = await other.context().browser().newContext({ viewport: other.viewportSize(), locale: ko ? "ko-KR" : "en-US", colorScheme: theme });
  const front = await out.newPage();
  await front.goto(base + "/");
  await front.getByRole("link", { name: /Company account/ }).waitFor();
  await shot("signin-page", false, front);
  await out.close();
}
