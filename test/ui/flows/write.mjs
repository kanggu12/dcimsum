// The editor of texts, in the form of a work order: what is typed with the signs of Markdown, the list of "/", a device found
// with "@", a link, a table and its keys, a box, code and its language, a picture sent, pasted and made smaller, all of it
// stored as Markdown and read again on the page, where a box is ticked; the large window, undo, the most that goes in, what is
// pasted from elsewhere, the keys that leave it, and who may only read.
import { Api, password, png, user, waitFor } from "./lib.mjs";

// A device to name: the example has some.
export const fresh = true;

const first = async (t) => {
  const r = await fetch(t.base + "/api/v1/setup/admin", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code: t.server.setupCode(), username: "admin", display_name: "Avery Admin", password, locale: "en" }),
  });
  if (!r.ok) throw new Error(`setup admin: ${r.status}`);
  const api = new Api(t.base, r.headers.getSetCookie()[0].split(";")[0], (await r.json()).csrf);
  await api.put("/setup/install", { name: "Test", timezone: "UTC" });
  await api.post("/setup/finish", { start: "example" });
  return api;
};

export default async function (t) {
  const api = await first(t);
  const { page } = await t.open("admin", "/work");
  const sheet = page.getByRole("dialog").last();
  const notes = sheet.getByLabel("Notes");
  const bar = sheet.getByRole("toolbar", { name: "Text tools" });
  const keys = page.keyboard;
  const list = page.getByRole("listbox", { name: "Insert" });
  const device = (await api.get("/devices?q=cn017")).items.find((d) => d.name === "cn017");
  const question = () => page.getByRole("alertdialog");
  const begin = async (title) => {
    // What was saved is on its own page now.
    if (!page.url().endsWith("/work")) await page.goto(t.base + "/work");
    await page.getByRole("button", { name: "New work order" }).first().click();
    await sheet.getByLabel("Title").fill(title);
    await notes.click();
  };
  const save = async () => {
    await sheet.getByRole("button", { name: /^(Create|Save)$/ }).click();
    await sheet.waitFor({ state: "hidden" });
  };
  const stored = async (title) => (await api.get(`/work-orders?q=${encodeURIComponent(title)}`)).items.find((w) => w.title === title);
  const order = async (title) => api.get(`/work-orders/${(await stored(title)).id}`);
  // What is stored once it is saved, for a form that has only this in its notes.
  let nr = 0;
  const written = async (what, does, want) => {
    const title = `Write ${++nr}`;
    await begin(title);
    await does();
    await save();
    const got = (await order(title)).notes ?? "";
    await t.check(`${what}: it is stored as it is meant`, got === want, JSON.stringify(got));
  };

  await t.step("signs as they are typed", async () => {
    await written(
      "signs",
      async () => {
        await keys.type("## Before");
        await keys.press("Enter");
        await keys.type("Take **both** feeds of `cn017` *down*, not ~~one~~.");
        await keys.press("Enter");
        await keys.type("- first");
        await keys.press("Enter");
        await keys.press("Tab");
        await keys.type("under it");
        await keys.press("Enter");
        await keys.press("Enter");
        await keys.type("second");
        await keys.press("Enter");
        await keys.press("Enter");
        await keys.type("1. one");
        await keys.press("Enter");
        await keys.type("two");
        await keys.press("Enter");
        await keys.press("Enter");
        await keys.type("[] spare");
        await keys.press("Enter");
        await keys.type("picture");
      },
      "## Before\n\nTake **both** feeds of `cn017` *down*, not ~~one~~.\n\n- first\n  - under it\n- second\n\n1. one\n2. two\n\n- [ ] spare\n- [ ] picture",
    );
    await written("signs that mean nothing", () => keys.type("5 * 3 * 2 and a_b_c, rack #4"), "5 * 3 * 2 and a_b_c, rack #4");
  });

  await t.step("tools and keys", async () => {
    await written(
      "tools",
      async () => {
        await keys.press("Control+b");
        await keys.type("now");
        await t.check("tools: the bar says that it is bold", (await bar.getByRole("button", { name: /^Bold/ }).getAttribute("aria-pressed")) === "true");
        await keys.press("Control+b");
        await keys.type(" or later");
        await keys.press("Enter");
        await bar.getByRole("button", { name: /^Checklist/ }).click();
        await keys.type("a");
      },
      "**now** or later\n\n- [ ] a",
    );
    await begin("Undo");
    await keys.type("one");
    await bar.getByRole("button", { name: /^Bulleted list/ }).click();
    await t.check("undo: it is a list", (await notes.locator("li").count()) === 1);
    await keys.press("Control+z");
    await t.check("undo: and is none again", (await notes.locator("li").count()) === 0 && (await notes.innerText()).includes("one"), await notes.innerText());
    await keys.press("Control+y");
    await t.check("undo: and again one", (await notes.locator("li").count()) === 1);
    await keys.press("Escape");
    await question().getByRole("button", { name: "Leave" }).click();
  });

  await t.step("the list of what can be put in", async () => {
    await begin("Insert");
    await keys.type("/");
    await list.waitFor();
    const all = await list.getByRole("option").count();
    const lit = () => notes.evaluate((e) => document.getElementById(e.getAttribute("aria-activedescendant") ?? "")?.textContent ?? "");
    const begun = await lit();
    await keys.press("ArrowDown");
    await t.check("insert: who cannot see the list is told of the row that is lit", begun.startsWith("Heading 1") && (await waitFor(async () => (await lit()).startsWith("Heading 2"))) && (await notes.evaluate((e) => !!document.getElementById(e.getAttribute("aria-controls") ?? ""))), `${begun}, ${await lit()}`);
    await keys.type("warn");
    await t.check("insert: it narrows as one types", all > 10 && (await waitFor(async () => (await list.getByRole("option").count()) === 1)), `${all} ${await list.getByRole("option").count()}`);
    await keys.press("Escape");
    await t.check("insert: Escape closes the list and nothing else", (await waitFor(async () => (await list.count()) === 0)) && (await sheet.isVisible()) && (await notes.innerText()).includes("/warn"));
    for (let i = 0; i < 5; i++) await keys.press("Backspace");
    await keys.type("/warn");
    await keys.press("Enter");
    await keys.type("Two people.");
    await t.check("insert: the box is there, and what was typed for it is not", (await notes.locator(".callout, [data-callout]").count()) === 1 && !(await notes.innerText()).includes("/warn"), await notes.innerHTML());
    await keys.press("Escape");
    await question().getByRole("button", { name: "Leave" }).click();
    await written("a slash in a word", () => keys.type("A/B feed 1/2"), "A/B feed 1/2");
  });

  await t.step("a device by its name", async () => {
    await written(
      "mention",
      async () => {
        await keys.type("See @cn017");
        const found = page.getByRole("listbox", { name: "Mention a device or a page" }).getByRole("option").filter({ hasText: "cn017" });
        await found.first().waitFor();
        await found.first().click();
        await keys.type(" first.");
      },
      `See [cn017](/devices/${device.id}) first.`,
    );
    await written("an address of mail", () => keys.type("ops@example.com "), "ops@example.com");
  });

  await t.step("a link", async () => {
    await begin("Link");
    await keys.type("see the log");
    await keys.press("Control+a");
    await keys.press("Control+k");
    const address = page.getByLabel("Address");
    await address.fill("javascript:alert(1)");
    await keys.press("Enter");
    await t.check("link: what is no address is not taken", await address.isVisible());
    await address.fill("example.com/log");
    await keys.press("Enter");
    await address.waitFor({ state: "hidden" });
    await save();
    await t.check("link: an address without its beginning gets one", (await order("Link")).notes === "[see the log](https://example.com/log)", (await order("Link")).notes);
    await page.goto(`${t.base}/work/${(await stored("Link")).id}`);
    const a = page.getByRole("link", { name: "see the log" });
    await a.waitFor();
    await t.check("link: it opens beside the page", (await a.getAttribute("target")) === "_blank" && /noopener|noreferrer/.test((await a.getAttribute("rel")) ?? ""), (await a.getAttribute("rel")) ?? "");
    await page.goto(t.base + "/work");
  });

  await t.step("a table", async () => {
    await written(
      "table",
      async () => {
        await keys.type("/table");
        await keys.press("Enter");
        for (const [i, w] of ["Part", "Watts", "", "PSU 1", "1100", "", "PSU 2", "800", "", "All", "1900"].entries()) {
          if (i) await keys.press("Tab");
          if (w) await keys.type(w);
        }
        await t.check("table: Tab in the last cell makes a row", (await notes.locator("tr").count()) === 4, String(await notes.locator("tr").count()));
        const around = page.getByRole("toolbar", { name: "Table tools" });
        await around.getByRole("button", { name: "Align right" }).click();
        await keys.press("Tab");
        await around.getByRole("button", { name: "Delete column" }).click();
      },
      "| Part | Watts |\n| --- | ---: |\n| PSU 1 | 1100 |\n| PSU 2 | 800 |\n| All | 1900 |",
    );
    // Tab is a key of the table there: to its tools by the keys alone.
    await written(
      "table by the keys",
      async () => {
        await keys.type("/table");
        await keys.press("Enter");
        await keys.type("A");
        await keys.press("Alt+F10");
        const at = () => page.evaluate(() => document.activeElement?.getAttribute("aria-label"));
        const first = await at();
        await keys.press("ArrowRight");
        const second = await at();
        await keys.press("ArrowLeft");
        await keys.press("Escape");
        await t.check("table: Alt+F10 goes to its tools, the arrows along them, and Escape back", first === "Add a row below" && second === "Add a column to the right" && (await sheet.isVisible()) && (await notes.evaluate((e) => e === document.activeElement)), `${first}, ${second}, ${await at()}`);
        // The last of them, from the first one back: it takes the table away.
        await keys.press("Alt+F10");
        await keys.press("ArrowLeft");
        await keys.press("Enter");
      },
      "",
    );
    // What was put in and taken back again is no change, also of a text that is written otherwise from here.
    const w = await api.post("/work-orders", { title: "Undone", kind: "other", state: "planned", notes: "* a\n* b" });
    await page.goto(`${t.base}/work/${w.id}`);
    await page.getByRole("button", { name: "Edit", exact: true }).click();
    await notes.click();
    await keys.press("Control+End");
    await bar.getByRole("button", { name: "Insert" }).click();
    await page.getByRole("menuitem", { name: "Table" }).click();
    await t.check("table: it is put in", (await notes.locator("table").count()) === 1);
    await keys.press("Control+z");
    await t.check("table: and taken back", await waitFor(async () => (await notes.locator("table").count()) === 0));
    await keys.press("Escape");
    await t.check("table: that is no change to ask about", (await waitFor(async () => (await sheet.count()) === 0)) && !(await question().isVisible()));
  });

  await t.step("code", async () => {
    await written(
      "code",
      async () => {
        await keys.type("```bash ");
        await keys.type("ipmitool sdr | grep '**'");
        await keys.press("Enter");
        await keys.type("echo done");
        // A second Enter on its empty last line goes on under the box.
        await keys.press("Enter");
        await keys.press("Enter");
        await keys.type("Then wait.");
      },
      "```bash\nipmitool sdr | grep '**'\necho done\n```\n\nThen wait.",
    );
  });

  const file = png(160, 80, (x, y) => (Math.floor(x / 20) % 2 === Math.floor(y / 20) % 2 ? [60, 74, 84] : [200, 214, 222]));
  await t.step("a picture", async () => {
    await begin("Picture");
    await keys.type("The rack:");
    const [chooser] = await Promise.all([page.waitForEvent("filechooser"), bar.getByRole("button", { name: "Picture" }).click()]);
    await chooser.setFiles({ name: "rack front.png", mimeType: "image/png", buffer: file });
    await notes.locator("img").waitFor();
    await t.check("picture: it is drawn", await waitFor(() => notes.locator("img").evaluate((i) => i.complete && i.naturalWidth > 0)));
    await save();
    const got = (await order("Picture")).notes;
    await t.check("picture: it stands on a line of its own", /^The rack:\n\n!\[\]\(\/pictures\/\d+x\d+-[a-z0-9]{20}\)$/.test(got), got);
    await page.goto(`${t.base}/work/${(await stored("Picture")).id}`);
    const shown = page.locator("main .prose img");
    await shown.waitFor();
    await t.check("picture: and is on the page", await waitFor(() => shown.evaluate((i) => i.complete && i.naturalWidth > 0)));
    await page.goto(t.base + "/work");
    await begin("No picture");
    const [other] = await Promise.all([page.waitForEvent("filechooser"), bar.getByRole("button", { name: "Picture" }).click()]);
    await other.setFiles({ name: "notes.png", mimeType: "image/png", buffer: Buffer.from("not a picture") });
    await t.check("picture: what is none is refused and said", await page.locator(".toast").filter({ hasText: "notes.png" }).waitFor().then(() => true, () => false));
    await t.check("picture: and nothing of it stays", (await notes.locator("img, .write-sending").count()) === 0);
    await keys.press("Escape");
    if (await question().isVisible()) await question().getByRole("button", { name: "Leave" }).click();
  });

  await t.step("what is pasted", async () => {
    const paste = (data) =>
      notes.evaluate((el, d) => {
        const c = new DataTransfer();
        for (const [k, v] of Object.entries(d)) c.setData(k, v);
        el.dispatchEvent(new ClipboardEvent("paste", { clipboardData: c, bubbles: true, cancelable: true }));
      }, data);
    // Only there can a page say what the clipboard holds.
    if ((process.env.BROWSER || "chromium") !== "chromium") return;
    await written("pasted Markdown", () => paste({ "text/plain": "# Steps\n\n- [x] one\n- [ ] two\n" }), "# Steps\n\n- [x] one\n- [ ] two");
    await written(
      "a pasted sheet",
      () => paste({ "text/html": "<table><tr><td>Name</td><td>W</td></tr><tr><td>a</td><td>1</td></tr></table>", "text/plain": "Name\tW\na\t1" }),
      "| Name | W |\n| --- | --- |\n| a | 1 |",
    );
    await written(
      "a pasted table with joined cells",
      () =>
        paste({
          "text/html": "<table><thead><tr><th>Rack</th><th>Device</th><th>Port</th></tr></thead><tbody><tr><td rowspan=2>A01</td><td><p>cn001</p><p>spare</p></td><td>1</td></tr><tr><td>cn002</td><td>2</td></tr><tr><td colspan=2><ul><li>all</li><li>others</li></ul></td><td>3</td></tr></tbody></table><p>after</p>",
          "text/plain": "x",
        }),
      "| Rack | Device | Port |\n| --- | --- | --- |\n| A01 | cn001<br>spare | 1 |\n|  | cn002 | 2 |\n| all<br>others |  | 3 |\n\nafter",
    );
    await written(
      "a pasted mail that is laid out with tables",
      () => paste({ "text/html": "<table><tr><td><p>Hello,</p></td></tr><tr><td><table><tr><th>Part</th><th>W</th></tr><tr><td>PSU</td><td>800</td></tr></table></td></tr><tr><td>Regards</td></tr></table>", "text/plain": "x" }),
      "Hello,\n\n| Part | W |\n| --- | --- |\n| PSU | 800 |\n\nRegards",
    );
    await written(
      "a pasted page",
      () => paste({ "text/html": '<h1 style="color:red">Title</h1><p onclick="x()">Some <b>bold</b> <a href="javascript:alert(1)">words</a><script>alert(1)</script></p><img src="https://example.com/x.png" onerror="alert(1)">', "text/plain": "Title" }),
      "# Title\n\nSome **bold** words",
    );
  });

  await t.step("copied from where it is read", async () => {
    if ((process.env.BROWSER || "chromium") !== "chromium") return;
    const file = (await order("Picture")).notes.match(/\/pictures\/[^)]+/)[0];
    const text = [
      "#### Before",
      "",
      `Look at [cn017](/devices/${device.id}) and [the log](https://example.com/log).`,
      "",
      "- [x] spare",
      "- [ ] picture",
      "  1. front",
      "",
      "> [!WARNING]",
      "> Two people.",
      "",
      "```bash",
      "ipmitool sdr",
      "```",
      "",
      "| Part | Watts |",
      "| --- | ---: |",
      "| PSU 1 | 1100 |",
      "",
      `![The rack](${file}#w50)`,
    ].join("\n");
    const w = await api.post("/work-orders", { title: "Copied", kind: "other", state: "planned", notes: text });
    await page.goto(`${t.base}/work/${w.id}`);
    const read = page.locator("main .prose");
    await read.locator("img").waitFor();
    await t.check("copy: a box is called what it stands before", (await read.locator("input[type=checkbox]").first().getAttribute("aria-label")) === "spare");
    // As a browser puts it on the clipboard: with the whole address of each link and picture.
    const html = await read.evaluate((el) => {
      const c = el.cloneNode(true);
      c.querySelectorAll("a").forEach((a) => a.setAttribute("href", a.href));
      c.querySelectorAll("img").forEach((i) => i.setAttribute("src", i.src));
      return c.innerHTML;
    });
    await written("copied", () => notes.evaluate((el, d) => {
      const c = new DataTransfer();
      c.setData("text/html", d);
      el.dispatchEvent(new ClipboardEvent("paste", { clipboardData: c, bubbles: true, cancelable: true }));
    }, html), text);
  });

  await t.step("the most that goes in", async () => {
    await begin("Full");
    await notes.fill("x".repeat(9990));
    await keys.press("End");
    await keys.type("0123456789abc");
    await t.check("full: what does not fit stays out, and it is said", await waitFor(async () => /10,?000/.test(await sheet.locator(".write-foot").innerText())), await sheet.locator(".write-foot").innerText());
    await save();
    // One that is longer as it is written from here than as it was stored: letters can be taken away.
    const w = await api.post("/work-orders", { title: "Longer", kind: "other", state: "planned", notes: "|a|b|\n|-|-|\n" + "|1|2|\n".repeat(1500) + "\nend" });
    await page.goto(`${t.base}/work/${w.id}`);
    await page.getByRole("button", { name: "Edit", exact: true }).click();
    await notes.getByText("end", { exact: true }).click();
    await keys.press("End");
    await keys.press("Backspace");
    await t.check("full: a text that is too long can be made shorter", await waitFor(async () => (await notes.locator("p").last().innerText()) === "en"), await notes.locator("p").last().innerText());
    await keys.press("Escape");
    await question().getByRole("button", { name: "Leave" }).click();
    await t.check("full: what was there is stored", (await order("Full")).notes.length === 10_000, String((await order("Full")).notes.length));
  });

  await t.step("the large window", async () => {
    await written(
      "large",
      async () => {
        await keys.type("begun in the form");
        await bar.getByRole("button", { name: "Write in a large window" }).click();
        const large = page.getByRole("alertdialog");
        await large.getByRole("button", { name: "Done" }).waitFor();
        await keys.type(", gone on in the window");
        await keys.press("Escape");
        await large.getByRole("button", { name: "Done" }).waitFor({ state: "hidden" });
        await t.check("large: Escape goes back to the form with what was written", (await notes.innerText()).trim() === "begun in the form, gone on in the window", await notes.innerText());
        await keys.type(", and ended here");
      },
      "begun in the form, gone on in the window, and ended here",
    );
  });

  await t.step("the keys of the form", async () => {
    await begin("Keys");
    await keys.type("saved by keys");
    await keys.press("Control+Enter");
    await sheet.waitFor({ state: "hidden" });
    await t.check("keys: Ctrl+Enter saves from within it", (await order("Keys")).notes === "saved by keys", (await order("Keys")).notes);
    await begin("Out");
    await keys.press("Tab");
    await t.check("keys: Tab goes on to the tools", await bar.evaluate((b) => b.contains(document.activeElement)));
    await keys.press("Escape");
    if (await question().isVisible()) await question().getByRole("button", { name: "Leave" }).click();
  });

  await t.step("read, and ticked", async () => {
    const title = "Ticked";
    const w = await api.post("/work-orders", { title, kind: "other", state: "planned", notes: "Before:\n\n- [x] spare\n- [ ] picture\n\n```\n- [ ] no box\n```" });
    await page.goto(`${t.base}/work/${w.id}`);
    const boxes = page.locator("main .prose input[type=checkbox]");
    await boxes.nth(1).waitFor();
    await t.check("tick: a box in code is none", (await boxes.count()) === 2);
    await boxes.nth(1).click();
    await t.check("tick: it is stored at once, and nothing else is written anew", await waitFor(async () => (await order(title)).notes === "Before:\n\n- [x] spare\n- [x] picture\n\n```\n- [ ] no box\n```"), (await order(title)).notes);
    await user(api, "vera", "viewer");
    const { page: other } = await t.open("vera", `/work/${w.id}`);
    await other.locator("main .prose input[type=checkbox]").first().waitFor();
    await t.check("tick: whoever may only read ticks nothing", (await other.locator("main .prose input[type=checkbox]:enabled").count()) === 0);
  });
}
