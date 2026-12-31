// What stands beside each other on the pages of the devices stands on one line: the figures of the
// cells of a device's state, the heads of its panes, the feet of its two columns, the words of a list
// with the words of the panes, and the numbers of a row with the rest of it. The layout checks of the
// pictures (measure.mjs) see words and boxes that nearly meet; these are far apart.
import { Api, password } from "./lib.mjs";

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
  const spread = (v) => (v.length ? Math.max(...v) - Math.min(...v) : Infinity);
  // open goes to a page and waits until it has stopped moving: the charts draw themselves in.
  const open = async (path, ready, ctx) => {
    const { page } = await t.open("admin", path, { ctx });
    await page.locator(ready).first().waitFor();
    await page.waitForTimeout(1200);
    return page;
  };
  // Where the first line of words in a box stands: its top, its left and its right.
  const words = `(e) => {
    const w = document.createTreeWalker(e, NodeFilter.SHOW_TEXT);
    for (let n = w.nextNode(); n; n = w.nextNode()) {
      if (!n.data.trim() || n.parentElement.closest(".sr-only")) continue;
      const g = document.createRange();
      g.selectNodeContents(n);
      const b = g.getClientRects()[0];
      if (b && b.width) return { top: b.top, mid: (b.top + b.bottom) / 2, left: b.left, right: b.right };
    }
    return null;
  }`;

  // A GPU server with every cell, a switch, and a machine that is off, which says so in a word.
  for (const name of ["gpu05", "leaf-a07", "cn007"]) await t.step(`the state of ${name}`, async () => {
    const page = await open(`/devices/${id(name)}`, "main svg[data-drawing]");
    // The foot of the digits: a word of no width with its foot on the line of the figure.
    const feet = await page.evaluate(() =>
      [...document.querySelectorAll("main section li a")].map((cell) => {
        const f = cell.querySelector(".readout");
        // A link without a figure, such as that of an RMA of the device, is no cell.
        const label = f && cell.firstElementChild.textContent;
        if (!label || label.startsWith("CPU")) return null;
        const mark = document.createElement("span");
        mark.style.cssText = "display:inline-block;width:0;height:0";
        f.append(mark);
        const at = mark.getBoundingClientRect().bottom - cell.getBoundingClientRect().top;
        mark.remove();
        return { label, at: Math.round(at * 10) / 10 };
      }).filter(Boolean),
    );
    await t.check(`device ${name}: the figures of the cells stand on one line`, feet.length >= 2 && spread(feet.map((f) => f.at)) <= 1, JSON.stringify(feet));

    const heads = await page.evaluate(() => [...document.querySelectorAll("main section.panel")].map((s) => [s.querySelector("h2")?.textContent, Math.round(s.querySelector("h2").getBoundingClientRect().top - s.getBoundingClientRect().top)]));
    await t.check(`device ${name}: the names of its panes stand as far from their tops`, heads.length >= 5 && spread(heads.map((h) => h[1])) <= 1, JSON.stringify(heads));
  });

  // The two columns end together, for devices with much and with little to say of themselves.
  for (const name of ["gpu05", "cn007", "leaf-a07"]) {
    await t.step(`the columns of ${name}`, async () => {
      const page = await open(`/devices/${id(name)}`, "main section.panel table");
      const at = await page.evaluate(() => {
        // What goes from side to side under the two of them is in the same grid.
        const cols = [...document.querySelector("main section.panel table").closest("section").parentElement.parentElement.children].slice(0, 2);
        return cols.map((c) => {
          const pane = c.lastElementChild;
          const last = [...pane.querySelectorAll("td, dd, dt, button")].filter((e) => e.offsetHeight).map((e) => e.getBoundingClientRect().bottom);
          return { foot: Math.round(pane.getBoundingClientRect().bottom), empty: Math.round(pane.getBoundingClientRect().bottom - Math.max(...last)) };
        });
      });
      await t.check(`device ${name}: its two columns end on one line, and neither in an empty pane`, at.length === 2 && Math.abs(at[0].foot - at[1].foot) <= 1 && at.every((c) => c.empty <= 40), JSON.stringify(at));
    });
  }

  // A cable's end is a device and its port: the ports stand under one another, however long the names before them are.
  // In each of its columns the signs, the words and the numbers stand under each other, and the numbers end where the times of
  // the pane over it do.
  await t.step("what needs attention", async () => {
    const page = await open("/", "main section:has(> .pane-head) > ul.grid a .readout", { viewport: { width: 1440, height: 900 } });
    const look = await page.evaluate(() => {
      const box = (e) => e.getBoundingClientRect();
      const list = [...document.querySelectorAll("main section:has(> .pane-head) > ul.grid")].find((u) => u.querySelector("a > :first-child > .dot"));
      const rows = [...list.querySelectorAll("a")].map((a) => ({ sign: (box(a.querySelector(".dot")).left + box(a.querySelector(".dot")).right) / 2, word: box(a.children[1]).left, end: box(a.querySelector(".readout")).right, col: Math.round(box(a).left) }));
      const pane = box(list.closest("section"));
      return { rows, room: rows.map((r) => pane.right - r.end) };
    });
    const cols = [...new Set(look.rows.map((r) => r.col))].map((c) => look.rows.filter((r) => r.col === c));
    const off = cols.flatMap((c) => ["sign", "word", "end"].filter((k) => spread(c.map((r) => r[k])) > 1).map((k) => `${k}: ${c.map((r) => r[k].toFixed(1)).join(" ")}`));
    await t.check("overview: signs, words and numbers of what needs attention stand in columns", cols.length === 2 && off.length === 0, off.join(" | ") || String(cols.length));
    await t.check("overview: the numbers end 20 px from the pane's edge", Math.abs(Math.min(...look.room) - 21) <= 1.5, String(Math.min(...look.room)));
    await page.context().close();
  });

  await t.step("the ends of the cables", async () => {
    const page = await open("/cables?q=leaf-a01", "main tbody tr");
    const at = await page.evaluate(() => [0, 1].map((end) => [...document.querySelectorAll("main tbody tr")].map((row) => [...row.querySelectorAll("td span:has(> a[href^='/devices/'])")][end]).filter(Boolean).map((e) => [e.querySelector("a").textContent.length, Math.round(e.querySelector(".mono").getBoundingClientRect().left)])));
    await t.check("cables: the ports stand in a column", at.every((side) => side.length > 5 && spread(side.map((x) => x[1])) <= 1) && at.some((side) => new Set(side.map((x) => x[0])).size > 1), JSON.stringify(at));
  });

  await t.step("the names and values of a pane", async () => {
    const page = await open(`/devices/${id("leaf-a07")}`, "main #life");
    const off = await page.evaluate((words) => {
      const at = eval(words);
      return [...document.querySelectorAll("main #life dt, main dl dt")].map((dt) => {
        const a = at(dt);
        const b = at(dt.nextElementSibling);
        return a && b ? [dt.textContent, Math.round(b.mid - a.mid)] : null;
      }).filter((x) => x && Math.abs(x[1]) > 1.5);
    }, words);
    await t.check("device: each name stands on the first line of its value", off.length === 0, JSON.stringify(off));
  });

  await t.step("the lists", async () => {
    for (const [path, width, edge] of [["/devices", 1280, 20], ["/issues", 1280, 20], ["/cables", 1280, 20], ["/drift", 1280, 20], ["/devices", 360, 16], ["/cables", 360, 16]]) {
      const page = await open(path, "main table.table tbody tr", { viewport: { width, height: 800 } });
      const got = await page.evaluate(() => {
        const table = document.querySelector("main table.table");
        const pane = table.closest(".panel").getBoundingClientRect();
        const first = [...table.tHead.rows[0].cells].find((c) => c.offsetWidth);
        const g = document.createRange();
        g.selectNodeContents(first);
        const box = first.querySelector("input")?.getBoundingClientRect();
        return Math.round((box?.left ?? g.getBoundingClientRect().left) - pane.left - 1);
      });
      await t.check(`${path} at ${width}: its first column stands where the words of a pane do`, got === edge, `${got} px`);
    }
  });

  await t.step("the ends of rows", async () => {
    // A row ends in a word or in the edge of a button: both 20 px from the edge of the pane.
    const page = await open("/drift", "main table.table tbody .btn-quiet:visible");
    const ends = await page.evaluate(() => {
      const table = document.querySelector("main table.table");
      const edge = table.closest(".panel").getBoundingClientRect().right - 1;
      return [...table.querySelectorAll("tbody td:last-child .btn-quiet")].filter((b) => b.offsetWidth).map((b) => {
        const g = document.createRange();
        g.selectNodeContents(b);
        return Math.round(edge - g.getBoundingClientRect().right);
      });
    });
    await t.check("drift: its rows end where the words of a pane do", ends.length >= 5 && ends.every((e) => Math.abs(e - 20) <= 1), `${ends.length} rows, ${[...new Set(ends)].join(", ")} px`);
  });

  await t.step("a row of the devices", async () => {
    const page = await open("/devices?q=cn00", "main table.table tbody tr");
    const rows = await page.evaluate((words) => {
      const at = eval(words);
      return [...document.querySelectorAll("main table.table tbody tr")].map((tr) => [...tr.cells].filter((c) => c.offsetWidth).map(at).filter(Boolean).map((w) => Math.round(w.mid * 2) / 2));
    }, words);
    const worst = Math.max(...rows.map(spread));
    await t.check("devices: the numbers of a row stand on the line of its words", rows.length >= 5 && worst <= 1.5, `${rows.length} rows, ${worst} px apart at most`);
  });

  // A list is as wide as its pane in English too, whose words are the longer ones: what goes past it is
  // seen only by who thinks of moving it.
  const inPane = async (paths, what) => {
    for (const path of paths) {
      for (const width of [1024, 1280, 1366, 1440, 1536, 1640, 1920, 2048, 2560]) {
        const page = await open(path, "main tbody tr td", { viewport: { width, height: 800 } });
        const over = await page.locator("main table").first().evaluate((e) => {
          let box = e.parentElement;
          while (box && getComputedStyle(box).overflowX === "visible") box = box.parentElement;
          return e.scrollWidth - box.clientWidth;
        });
        await t.check(`lists: ${path} is as wide as its pane at ${width}${what}`, over <= 0, `${over} px more`);
        await page.close();
      }
    }
  };
  await t.step("lists in their panes", () => inPane(["/devices", "/racks", "/issues"], ""));
  // Without a cluster the list of devices has other columns in the place of the nodes.
  await t.step("lists in their panes, without a cluster", async () => {
    for (const c of (await api.get("/clusters")).items) await api.del(`/clusters/${c.id}`, c.version);
    await inPane(["/devices"], ", without a cluster");
  });

  // The heading of a column stands at the edge its cells have in common, or over their middle. A column that
  // begins with a bar is told by where the bar begins, and a dash for nothing tells of no edge.
  for (const [width, paths] of [[1440, ["/racks", "/devices", "/cables", "/ip", "/issues", "/clusters", "/models", "/models/firmware", "/spares", "/rma", "/disposals"]], [1700, ["/racks", "/models", "/models/firmware", "/clusters", "/rma", "/disposals"]]])
    await t.step(`the headings of the lists at ${width}`, async () => {
      const ctx = { viewport: { width, height: 900 } };
      for (const path of paths) {
        const page = await open(path, "main table tbody tr", ctx);
        const off = await page.evaluate(() => {
          const edges = (cell) => {
            const at = [];
            const w = document.createTreeWalker(cell, NodeFilter.SHOW_TEXT | NodeFilter.SHOW_ELEMENT);
            for (let n = w.nextNode(); n; n = w.nextNode()) {
              if (n.nodeType === 3 && n.data.trim()) {
                const g = document.createRange();
                g.selectNodeContents(n);
                at.push(...g.getClientRects());
              } else if (n.nodeType === 1 && (n.matches("svg, input, img") || getComputedStyle(n).backgroundImage !== "none" || getComputedStyle(n).backgroundColor !== "rgba(0, 0, 0, 0)")) at.push(n.getBoundingClientRect());
            }
            const seen = at.filter((b) => b.width > 0.5 && b.height > 0.5);
            return seen.length ? [Math.min(...seen.map((b) => b.left)), Math.max(...seen.map((b) => b.right))] : null;
          };
          return [...document.querySelectorAll("main table")].flatMap((table) => {
            const heads = [...table.querySelectorAll("thead th")];
            const rows = [...table.querySelectorAll("tbody tr")].filter((r) => r.children.length === heads.length);
            return heads.flatMap((h, i) => {
              const head = h.textContent.trim() && edges(h);
              const cells = rows.map((r) => r.children[i]).filter((c) => !/^-?$/.test(c.textContent.trim()) || c.querySelector("svg")).map(edges).filter(Boolean);
              if (!head || !cells.length) return [];
              const [l, r] = [head[0] - Math.min(...cells.map((c) => c[0])), head[1] - Math.max(...cells.map((c) => c[1]))];
              return Math.min(Math.abs(l), Math.abs(r), Math.abs(l + r) / 2) > 1.5 ? [`${h.textContent.trim()}: ${l.toFixed(1)} at the left, ${r.toFixed(1)} at the right`] : [];
            });
          });
        });
        await t.check(`${path} at ${width}: each heading stands at the edge of what is under it`, off.length === 0, off.join("; "));
        await page.close();
      }
    });

  // The switch of what the plan shows ends the legend: its sign stands on the line of the swatches, and the ring that the
  // keyboard puts round it is whole. The pane cut it at the left, most of all while the plan is edited.
  for (const [name, view] of [["wide", { viewport: { width: 1440, height: 900 } }], ["editing", { viewport: { width: 1280, height: 800 } }], ["phone", { viewport: { width: 390, height: 844 }, hasTouch: true }]])
    await t.step(`the foot of the legend, ${name}`, async () => {
      const page = await open("/plan/1", "main [data-legend] button[aria-haspopup=dialog]", view);
      if (name === "editing") {
        await page.keyboard.press("e");
        await page.waitForTimeout(900);
      }
      const at = await page.evaluate(() => {
        const box = document.querySelector("main [data-legend]");
        const button = box.querySelector("button[aria-haspopup=dialog]");
        const [o, b] = [box.getBoundingClientRect(), button.getBoundingClientRect()];
        const swatches = [...box.querySelectorAll(".cabinet")].map((e) => e.getBoundingClientRect().left);
        return { room: [b.left - o.left, o.right - b.right, b.top - o.top, o.bottom - b.bottom].map(Math.round), sign: Math.round(button.querySelector("svg").getBoundingClientRect().left - Math.min(...swatches)) };
      });
      // The ring is 2 px wide and 2 px off, inside of the pane's line.
      await t.check(`legend, ${name}: the ring of its last button has its room`, at.room.every((n) => n >= 5), JSON.stringify(at));
      if (name === "wide") await t.check("legend: the sign of its last button stands under the swatches", Math.abs(at.sign) <= 1, JSON.stringify(at));
      await page.close();
    });
}
