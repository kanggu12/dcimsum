// Under a path of a name that other programs share (https://example.com/dcim), behind a proxy that
// passes the path on and behind one that takes it away. Everything a page asks for has to be below
// the path: what is not goes to the other program, which is here to notice.
import { readFileSync } from "node:fs";
import http from "node:http";
import { cutOff, device, place, sleep, waitFor } from "./lib.mjs";

// proxy leads what is under /dcim to the server, as nginx does with and without a path in
// proxy_pass, and answers everything else itself. strays are the paths that came to it.
function proxy(port, to, { strip }) {
  const strays = [];
  const srv = http.createServer((req, res) => {
    const inside = /^\/dcim(?=[/?]|$)/.test(req.url);
    if (!inside) {
      strays.push(req.url);
      res.writeHead(200, { "content-type": "text/html" }).end("<title>another program</title>");
      return;
    }
    const path = strip ? req.url.replace(/^\/dcim/, "").replace(/^(?=\?|$)/, "/") : req.url;
    const up = http.request({ host: "127.0.0.1", port: to, path, method: req.method, headers: req.headers }, (r) => {
      res.writeHead(r.statusCode, r.headers);
      r.pipe(res);
    });
    up.on("error", () => res.destroy());
    // An event stream that its page has left ends at the server too.
    res.on("close", () => up.destroy());
    req.pipe(up);
  });
  return new Promise((ok) => srv.listen(port, "127.0.0.1", () => ok({ strays, close: () => (srv.closeAllConnections(), srv.close()) })));
}

export default async function (t) {
  const { rack } = await place(t.api);
  const web = await t.api.post("/devices", device("web-01", { rack_id: rack.id, position_u: 10, face: "front" }));
  await t.api.post("/photos", { device_id: web.id, caption: "Front", file: readFileSync(new URL("./photo.jpg", import.meta.url)).toString("base64") });
  await t.server.stop();
  await t.server.start({ env: { DCIMSUM_PUBLIC_URL: "http://127.0.0.1:9311/dcim" } });

  for (const [port, strip] of [[9311, false], [9312, true]]) {
    const how = strip ? "path taken away" : "path passed on";
    await t.step(how, async () => {
      const px = await proxy(port, t.server.port, { strip });
      const ctx = await t.browser.newContext({ viewport: { width: 1280, height: 800 }, locale: "en-US" });
      const page = await ctx.newPage();
      const wrong = [];
      page.on("pageerror", (e) => cutOff(e) || wrong.push(e.message));
      page.on("response", (r) => r.status() >= 400 && r.status() !== 401 && wrong.push(`${r.status()} ${r.url()}`));
      const at = `http://127.0.0.1:${port}/dcim`;

      // The sign-in, at a page deep in: its files are named from the top and not from there.
      await page.goto(`${at}/racks/${rack.id}`);
      await page.getByLabel("User name").fill("admin");
      await page.getByLabel("Password", { exact: true }).fill(t.password);
      await page.getByRole("button", { name: "Sign in", exact: true }).click();
      await page.getByRole("heading", { name: /RK1/ }).first().waitFor();
      await t.check(`${how}: signed in at the page asked for`, new URL(page.url()).pathname === `/dcim/racks/${rack.id}`, page.url());
      const cookie = (await ctx.cookies()).find((c) => c.name === "dcimsum_session");
      await t.check(`${how}: the session is for the path alone`, cookie?.path === "/dcim", cookie?.path);

      // A link of the app, and the same page after a reload.
      await page.getByRole("navigation").first().getByRole("link", { name: "Devices" }).click();
      await page.getByRole("heading", { name: "Devices", exact: true }).waitFor();
      await page.getByText("web-01").first().waitFor();
      await t.check(`${how}: the app's links stay below the path`, new URL(page.url()).pathname === "/dcim/devices", page.url());
      await page.reload();
      await page.getByText("web-01").first().waitFor();

      // A change made elsewhere comes over the event stream.
      await t.api.post("/devices", device(`new-${port}`));
      await page.getByText(`new-${port}`).first().waitFor({ timeout: 5000 });
      await t.check(`${how}: a change reaches the open page`, true);

      // Pictures are asked for by the browser itself, and not by the app's own client.
      await page.goto(`${at}/devices/${web.id}?part=photos`);
      const img = page.locator("[data-photo] img");
      await img.waitFor();
      await t.check(`${how}: a photo shows`, await waitFor(() => img.evaluate((i) => i.naturalWidth > 0)), await img.getAttribute("src"));
      await page.locator("[data-photo]").click();
      const large = page.locator(".stage img").last();
      await large.waitFor();
      await t.check(`${how}: and its file`, await waitFor(() => large.evaluate((i) => i.naturalWidth === 32)), await large.getAttribute("src"));

      // A file to keep, which is a link past the router.
      await page.goto(`${at}/import`);
      await page.locator("a[download]").first().waitFor();
      const hrefs = await page.locator("a[download]").evaluateAll((l) => l.map((a) => a.getAttribute("href")));
      await t.check(`${how}: downloads are below the path`, hrefs.length > 0 && hrefs.every((h) => h.startsWith("/dcim/api/v1/")), hrefs.join(" "));

      // The front page, with and without a slash at its end.
      for (const end of ["", "/"]) {
        await page.goto(at + end);
        await page.getByRole("navigation").first().waitFor();
      }
      await sleep(300);
      await t.check(`${how}: nothing was asked of the other program`, px.strays.filter((p) => p !== "/favicon.ico").length === 0, px.strays.join(" "));
      await t.check(`${how}: no page failed`, wrong.length === 0, wrong.join(" | "));
      await ctx.close();
      px.close();
    });
  }

  await t.step("without the path", async () => {
    // At the server itself, where a person on the machine looks: the page goes on to the path.
    const { page } = await t.open("admin", "/devices?q=web");
    await page.waitForURL((u) => u.pathname === "/dcim/devices" && u.search === "?q=web");
    await page.getByText("web-01").first().waitFor();
    await t.check("the server's own address leads to the path", true);
    const probe = await fetch(`${t.server.base}/api/v1/info`);
    await t.check("a probe asks without the path", probe.ok, String(probe.status));
    const missing = await fetch(`${t.server.base}/dcimsum`);
    await t.check("a name that begins the same is not the path", (await missing.text()).includes('data-base="/dcim"'));
  });
}
