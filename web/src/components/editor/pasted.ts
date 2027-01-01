// What is pasted from a page, a mail or a sheet, made ready for a text: a table of Markdown has as many cells in each row as in
// its head, none of them joined, and words alone in them.

const blocks = "p, div, li, ul, ol, dl, dt, dd, h1, h2, h3, h4, h5, h6, pre, blockquote, tr, section, article, header, footer, table";

// flat leaves the words of a cell, with a line of their own for each of the blocks that they stood in.
function flat(cell: Element) {
  const doc = cell.ownerDocument;
  cell.querySelectorAll("img, hr").forEach((el) => el.remove());
  const said = (from: Node | null, to: (n: Node) => Node | null): boolean => {
    for (let n = from; n; n = to(n)) if (n.textContent?.trim() || (n instanceof Element && n.matches("br"))) return true;
    return false;
  };
  for (const b of [...cell.querySelectorAll(blocks)]) {
    // Before it, unless it is the first of what it is in, which has its line already; and behind it, where words go on.
    if (said(b.previousSibling, (n) => n.previousSibling) && !(b.previousSibling instanceof Element && b.previousSibling.matches("br"))) b.before(doc.createElement("br"));
    const next = b.nextSibling;
    if (next && said(next, (n) => n.nextSibling) && !(next instanceof Element && next.matches(blocks))) b.after(doc.createElement("br"));
    b.replaceWith(...b.childNodes);
  }
}

// whole gives a table each of its cells: one that goes over several of them has its words in the first, and the others are empty.
function whole(table: HTMLTableElement) {
  const doc = table.ownerDocument;
  const grid: Element[][] = [];
  const rows = [...table.rows];
  rows.forEach((row, r) => {
    const line = (grid[r] ??= []);
    let c = 0;
    for (const cell of [...row.cells]) {
      while (line[c]) c++;
      const wide = Math.min(60, Math.max(1, cell.colSpan));
      // 0 is down to the last row.
      const high = Math.min(rows.length - r, cell.rowSpan || rows.length);
      for (let y = 0; y < high; y++)
        for (let x = 0; x < wide; x++) {
          const empty = doc.createElement(cell.localName);
          if (cell.style.textAlign) empty.style.textAlign = cell.style.textAlign;
          (grid[r + y] ??= [])[c + x] = y || x ? empty : cell;
        }
      cell.removeAttribute("colspan");
      cell.removeAttribute("rowspan");
      flat(cell);
      c += wide;
    }
  });
  const most = Math.max(0, ...grid.map((l) => l.length));
  rows.forEach((row, r) => row.replaceChildren(...Array.from({ length: most }, (_, c) => grid[r]![c] ?? doc.createElement("td"))));
}

export function pastedHTML(html: string): string {
  if (!/<table/i.test(html)) return html;
  // In a document of its own nothing of it runs and nothing is fetched.
  const doc = new DOMParser().parseFromString(html, "text/html");
  for (const t of [...doc.querySelectorAll("table")]) {
    // One with tables in it is how a mail is laid out: what stands in its cells is the text.
    if (t.querySelector("table")) {
      t.replaceWith(
        ...[...t.rows].flatMap((r) =>
          [...r.cells].map((c) => {
            const d = doc.createElement("div");
            d.append(...c.childNodes);
            return d;
          }),
        ),
      );
    } else whole(t);
  }
  return doc.body.innerHTML;
}
