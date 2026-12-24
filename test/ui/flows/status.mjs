// How the devices are doing, on the example's machines: the faults on the overview, their list
// and a device's page, saying that one has been seen, and the graphs of a device.
import { Api, password, waitFor } from "./lib.mjs";

export const fresh = true;

export default async function (t) {
  const r = await fetch(t.base + "/api/v1/setup/admin", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code: t.server.setupCode(), username: "admin", display_name: "", password, locale: "en" }),
  });
  if (!r.ok) throw new Error(`setup admin: ${r.status}`);
  const api = new Api(t.base, r.headers.getSetCookie()[0].split(";")[0], (await r.json()).csrf);
  await api.put("/setup/install", { name: "Test", timezone: "UTC" });
  await api.post("/setup/finish", { start: "example" });
  const devices = (await api.get("/devices?limit=500")).items;
  const id = (name) => devices.find((d) => d.name === name).id;

  await t.step("overview", async () => {
    const { page } = await t.open("admin", "/");
    const tile = page.getByRole("link", { name: /Devices with a critical issue/ });
    await tile.waitFor();
    const critical = devices.filter((d) => d.health === "critical").length;
    const said = await tile.innerText();
    await tile.click();
    // The list's placeholder has rows too, so the count is waited for.
    let rows = 0;
    const same = await waitFor(async () => (rows = await page.locator("main tbody tr").count()) === critical, 5000);
    await t.check("overview: the tile counts the devices with a critical issue and leads to them", said.includes(String(critical)) && same, `tile "${said.replaceAll("\n", " ")}", ${rows} rows, ${critical} devices`);
  });

  await t.step("acknowledge", async () => {
    const { page } = await t.open("admin", "/issues");
    const row = page.locator("main tbody tr", { hasText: "cn005" });
    await row.waitFor();
    const before = await page.locator("main tbody tr").count();
    await row.getByRole("button", { name: "Acknowledge" }).click();
    await page.getByRole("alertdialog").getByRole("textbox").fill("Asked the owner to clean up");
    await page.getByRole("alertdialog").getByRole("button", { name: "Acknowledge" }).click();
    const seen = await waitFor(async () => (await row.innerText()).includes("admin"), 5000);
    // A list of what nobody has seen yet leaves it out.
    await page.getByRole("switch").click();
    const gone = await waitFor(async () => (await page.locator("main tbody tr").count()) === before - 1 && !(await row.isVisible()), 5000);
    await t.check("issues: one that was acknowledged says by whom, and is out of the list of the others", seen && gone, `seen=${seen}, gone=${gone}`);
    const { page: device } = await t.open("admin", `/devices/${id("cn005")}`);
    const note = await waitFor(() => device.getByText("Asked the owner to clean up").first().isVisible(), 5000);
    await t.check("device: the note of who has seen an issue is on its page", note);
  });

  await t.step("a device's issue", async () => {
    const { page } = await t.open("admin", `/devices/${id("gpu05")}`);
    await page.getByRole("link", { name: /High GPU temperature/ }).first().waitFor();
    const heat = page.locator("main section a", { hasText: "GPU 6" }).first();
    await heat.click();
    await page.waitForURL(/\/trends/);
    // The picker of the cards, and that card's row in each strip under it.
    const picked = page.getByRole("radio", { name: /GPU 6/, checked: true }).first();
    await t.check("device: an issue of a GPU leads to its graphs with that GPU picked", await waitFor(() => picked.isVisible(), 5000), page.url());
  });

  await t.step("from an issue to its part", async () => {
    const { page } = await t.open("admin", "/issues");
    await page.locator("main tbody tr", { hasText: "nvme1n1" }).first().getByRole("link", { name: /nvme1n1/ }).click();
    await page.waitForURL(/\/hardware#/);
    const row = page.locator(".row-marked");
    const marked = await waitFor(async () => (await row.count()) > 0 && (await row.first().innerText()).includes("nvme1n1"));
    const seen = marked && (await row.first().evaluate((e) => e.getBoundingClientRect().top > 48 && e.getBoundingClientRect().bottom < innerHeight));
    await t.check("issues: a disk's issue leads to the row of the disk, marked and in sight", marked && seen, `${page.url()} marked=${marked} seen=${seen}`);
  });

  await t.step("from an issue of every kind", async () => {
    // One issue of each kind that names a part: its link ends at a row that is marked, or at a graph.
    const open = (await api.get("/issues?limit=500")).items;
    const kinds = [...new Map(open.filter((i) => i.device_id && (i.subject || i.detail)).map((i) => [i.code, i])).values()];
    const { page } = await t.open("admin", "/issues");
    const lost = [];
    let marked = 0;
    for (const i of kinds) {
      await page.goto(`${t.base}/issues?q=${i.device_name}`);
      // A tab of the device, or its first tab (which has no name in the address) with a part of it.
      const link = page.locator("main tbody tr", { hasText: i.subject || undefined }).locator(`a[href*="/devices/${i.device_id}/"], a[href*="/devices/${i.device_id}#"]`).filter({ hasText: i.subject }).first();
      const to = await link.getAttribute("href");
      await link.click();
      await page.waitForURL((u) => u.href.endsWith(to));
      const [, part] = to.split("#");
      // Without a part it is the history, and with a word alone one of the graphs, or on the first
      // tab the panel of that name.
      const first = !to.split("#")[0].slice(`/devices/${i.device_id}`.length);
      const there = !part || (part.includes("/") ? page.locator(".row-marked").first() : page.locator(first ? `#${part}` : `#trend-${part}`));
      if (there !== true && !(await waitFor(() => there.isVisible(), 5000))) lost.push(`${i.code} ${to}`);
      if (part?.includes("/")) marked++;
    }
    await t.check("issues: an issue of every kind leads to the row of its part or to its graph", lost.length === 0 && marked >= 5, `${kinds.map((i) => i.code).join(", ")}: ${marked} rows; lost ${lost.join(", ") || "none"}`);
  });

  await t.step("what is wrong with a rack itself", async () => {
    // By its own words in the list of racks, whatever kind it is.
    const words = { "rack.weight_over": "Too heavy", "rack.power_over": "Over budget", "space.reservation_over": "Reservation due", "check.overdue": "Check due" };
    const racks = (await api.get("/racks?limit=500")).items.filter((r) => r.own_issues.length > 0);
    const { page } = await t.open("admin", "/racks");
    const wrong = [];
    for (const r of racks) {
      const row = page.locator("main tbody tr", { has: page.getByRole("link", { name: r.name, exact: true }) }).first();
      const said = await row.innerText();
      if (!said.includes(words[r.own_issues[0]])) wrong.push(`${r.name} ${r.own_issues}: ${said}`);
    }
    await t.check("racks: each says what is wrong with it", racks.length >= 1 && wrong.length === 0, `${racks.map((r) => `${r.name} ${r.own_issues}`).join(", ")}; wrong: ${wrong.join(" | ") || "none"}`);
  });

  await t.step("a reservation past its day", async () => {
    // It is an issue of its rack, where it is drawn with its light, and is given another day by one press.
    const late = async () => (await api.get("/issues?limit=500")).items.find((i) => i.code === "space.reservation_over");
    const was = await late();
    const { page } = await t.open("admin", "/issues?q=Reservation");
    await page.goto(`${t.base}/issues`);
    await page.locator("main tbody tr", { hasText: "Reservation past its day" }).first().getByRole("link").first().click();
    await page.waitForURL(`${t.base}/racks/${was.rack_id}`);
    await page.locator('section[aria-label="Front"] [data-kept]').first().click();
    const sheet = page.getByRole("dialog");
    await t.check("reservation: its sheet says how long its day has passed", await waitFor(async () => /\d+ days? past/.test(await sheet.locator("[data-late]").innerText())));
    await sheet.getByRole("button", { name: "2 weeks" }).click();
    await sheet.getByRole("button", { name: "Save" }).click();
    await t.check("reservation: with another day the issue is over", await waitFor(async () => !(await late())), JSON.stringify(await late()));
  });

  await t.step("connection", async () => {
    const { page } = await t.open("admin", `/devices/${id("cn001")}`);
    // This server collects from nothing, and says so; the answer of one that does is given here.
    await page.getByRole("button", { name: "Test connection" }).click();
    const off = await waitFor(() => page.getByText("Scheduled collection is off in the server settings.").first().isVisible(), 5000);
    await t.check("device: a server that does not collect says so when asked to try a connection", off);
    await page.route("**/api/v1/devices/*/check", (route) =>
      route.fulfill({
        json: {
          items: [
            { source: "ssh", address: "198.51.100.11:22", via: [], state: "open", took_ms: 3, says: "SSH-2.0-OpenSSH_9.6" },
            { source: "redfish", address: "192.0.2.111:443", via: [], state: "no_answer", took_ms: 5000 },
          ],
        },
      }),
    );
    await page.getByRole("button", { name: "Test connection" }).click();
    const said = await waitFor(async () => {
      const text = await page.locator("main section", { hasText: "Collection" }).last().innerText();
      return /SSH 22[\s\S]*Open[\s\S]*OpenSSH_9\.6[\s\S]*Redfish 443[\s\S]*No response[\s\S]*firewall/.test(text);
    }, 5000);
    await t.check("device: trying the connection says of each way in whether it opened", said);
  });

  await t.step("trends", async () => {
    const { page } = await t.open("admin", `/devices/${id("gpu05")}/trends`);
    const graph = page.locator("main svg[role=img]").first();
    await graph.waitFor();
    await graph.focus();
    await page.keyboard.press("ArrowLeft");
    const box = page.locator("main div.panel", { hasText: "I/O wait" }).last();
    await t.check("trends: the arrow keys read a graph", await waitFor(async () => (await box.innerText()).includes("%"), 3000));
    await page.keyboard.press("Escape");
    await page.getByRole("radio", { name: "7 d" }).or(page.getByRole("button", { name: "7 d" })).or(page.getByRole("tab", { name: "7 d" })).first().click();
    const kept = await waitFor(() => page.url().includes("h=168"), 3000);
    await page.reload();
    await graph.waitFor();
    await t.check("trends: the range stays with the address of the page", kept && page.url().includes("h=168"), page.url());
    const [file] = await Promise.all([page.waitForEvent("download"), page.getByRole("button", { name: /CSV/ }).click()]);
    const text = await (await import("node:fs/promises")).readFile(await file.path(), "utf8");
    const lines = text.trim().split("\r\n");
    await t.check("trends: the CSV has a column for each line and a row for each time", lines[0].startsWith("time,") && lines.length > 100 && lines.every((l) => l.split(",").length === lines[0].split(",").length), `${file.suggestedFilename()}, ${lines.length} lines`);
  });

  await t.step("tables", async () => {
    const { page } = await t.open("admin", `/devices/${id("st03")}/hardware`);
    const head = page.locator("main th", { hasText: "Size" }).first();
    await head.waitFor();
    const table = page.locator("main table").filter({ has: page.locator("th", { hasText: "Mount point" }) });
    const first = () => table.locator("tbody tr").first().innerText();
    await table.getByRole("button", { name: "Usage" }).click();
    const down = await first();
    await table.getByRole("button", { name: "Usage" }).click();
    const up = await first();
    await t.check("hardware: a table is ordered by the column pressed, and turned round by the next press", down.startsWith("/srv/pool") && up.startsWith("/boot/efi"), `${down.split("\n")[0]} then ${up.split("\n")[0]}`);
  });
}
