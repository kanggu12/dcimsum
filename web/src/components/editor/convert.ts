// Between the tree of a text (lib/markdown.ts) and the document of the editor. What one has and the other has not is a name
// of a page in the words: a link of the tree that leads into the app, and a thing of its own in the document.
import { Fragment, type Mark as DocMark, type Node as Doc, type Slice } from "prosemirror-model";
import { joined, read, write, type Align, type Block, type Callout, type Item, type Mark, type Run } from "../../lib/markdown";
import { schema } from "./schema";

const { nodes, marks } = schema;
const markOf: Record<Mark, DocMark> = { strong: marks.strong.create(), em: marks.em.create(), strike: marks.strike.create(), code: marks.mono.create() };
const nameOf: Record<string, Mark> = { strong: "strong", em: "em", strike: "strike", mono: "code" };

// Whether a link is the name of a thing of the app, and no words that lead there.
export const isMention = (r: Run): boolean => r.href !== undefined && r.marks.length === 0 && /^\/[a-z]/.test(r.href) && r.text.length <= 120 && !r.text.includes("\n");

function inlineOf(runs: Run[]): Doc[] {
  const out: Doc[] = [];
  runs.forEach((r, i) => {
    // One of several parts of the same link is words with looks of their own.
    if (isMention(r) && runs[i - 1]?.href !== r.href && runs[i + 1]?.href !== r.href) {
      out.push(nodes.mention.create({ href: r.href, text: r.text }));
      return;
    }
    const on = [...(r.href !== undefined ? [marks.link.create({ href: r.href })] : []), ...(r.marks.includes("code") ? [markOf.code] : r.marks.map((m) => markOf[m]))];
    r.text.split("\n").forEach((line, k) => {
      if (k > 0) out.push(nodes.break.create());
      if (line) out.push(schema.text(line, on.reduce<readonly DocMark[]>((all, m) => m.addToSet(all), [])));
    });
  });
  return out;
}

const para = (runs: Run[]): Doc => nodes.para.create(null, inlineOf(runs));

function blockOf(b: Block): Doc {
  switch (b.is) {
    case "text":
      return para(b.runs);
    case "heading":
      return nodes.heading.create({ level: b.level }, inlineOf(b.runs));
    case "quote":
      return nodes.quote.create(null, blocksOf(b.blocks));
    case "callout":
      return nodes.callout.create({ kind: b.kind }, blocksOf(b.blocks));
    case "code":
      return nodes.code.create({ lang: b.lang }, b.text ? schema.text(b.text) : null);
    case "list": {
      const items = b.items.map((i) => {
        const inner = i.blocks.map(blockOf);
        // An item begins with words, if only with none.
        if (inner[0]?.type !== nodes.para) inner.unshift(nodes.para.create());
        return nodes.item.create({ checked: i.checked }, inner);
      });
      return b.ordered ? nodes.numbers.create({ start: b.start }, items) : nodes.list.create(null, items);
    }
    case "table": {
      const row = (cells: Run[][], head: boolean) => nodes.row.create(null, b.head.map((_, i) => (head ? nodes.head : nodes.cell).create({ align: b.align[i] ?? null }, para(cells[i] ?? []))));
      return nodes.table.create(null, [row(b.head, true), ...b.rows.map((r) => row(r, false))]);
    }
    case "picture":
      return nodes.picture.create({ src: b.src, alt: b.alt, width: b.width });
    case "rule":
      return nodes.rule.create();
  }
}
const blocksOf = (list: Block[]): Doc[] => (list.length ? list.map(blockOf) : [nodes.para.create()]);

// docOf makes the document of a text.
export const docOf = (text: string): Doc => nodes.doc.create(null, blocksOf(read(text)));

function runsOf(n: Doc | Fragment): Run[] {
  const out: Run[] = [];
  n.forEach((c) => {
    if (c.type === nodes.mention) return void out.push({ text: c.attrs.text as string, marks: [], href: c.attrs.href as string });
    const link = c.marks.find((m) => m.type === marks.link);
    const on = c.marks.map((m) => nameOf[m.type.name]).filter((m): m is Mark => !!m);
    if (c.type === nodes.break) out.push({ text: "\n", marks: on.filter((m) => m !== "code"), ...(link && { href: link.attrs.href as string }) });
    else if (c.isText) out.push({ text: c.text!, marks: on, ...(link && { href: link.attrs.href as string }) });
  });
  return joined(out);
}

function treeOf(n: Doc | Fragment): Block[] {
  const out: Block[] = [];
  n.forEach((c) => {
    switch (c.type) {
      case nodes.para:
        return void out.push({ is: "text", runs: runsOf(c) });
      case nodes.heading:
        return void out.push({ is: "heading", level: c.attrs.level as 1 | 2 | 3 | 4 | 5 | 6, runs: runsOf(c) });
      case nodes.quote:
        return void out.push({ is: "quote", blocks: treeOf(c) });
      case nodes.callout:
        return void out.push({ is: "callout", kind: c.attrs.kind as Callout, blocks: treeOf(c) });
      case nodes.code:
        return void out.push({ is: "code", lang: c.attrs.lang as string, text: c.textContent });
      case nodes.list:
      case nodes.numbers: {
        const items: Item[] = [];
        c.forEach((i) => void items.push({ checked: i.attrs.checked as boolean | null, blocks: treeOf(i) }));
        const last = out.at(-1);
        const ordered = c.type === nodes.numbers;
        // Two lists that stand right below each other are read as one, and so they are written as one.
        if (last?.is === "list" && last.ordered === ordered && (!ordered || c.attrs.start === last.start + last.items.length)) return void last.items.push(...items);
        return void out.push({ is: "list", ordered, start: ordered ? (c.attrs.start as number) : 1, items });
      }
      case nodes.table: {
        const rows: Run[][][] = [];
        const align: Align[] = [];
        c.forEach((r, _, i) => {
          const cells: Run[][] = [];
          r.forEach((x) => {
            if (i === 0) align.push(x.attrs.align as Align);
            cells.push(runsOf(x.child(0)));
          });
          rows.push(cells);
        });
        return void out.push({ is: "table", align, head: rows[0] ?? [], rows: rows.slice(1) });
      }
      case nodes.picture:
        return void out.push({ is: "picture", src: c.attrs.src as string, alt: c.attrs.alt as string, width: c.attrs.width as number | null });
      case nodes.rule:
        return void out.push({ is: "rule" });
      default:
        // A piece that was copied may begin inside of a list or a table.
        if (c.isInline) {
          const last = out.at(-1);
          const runs = runsOf(Fragment.from(c));
          if (last?.is === "text") last.runs = joined([...last.runs, ...runs]);
          else out.push({ is: "text", runs });
        } else out.push(...treeOf(c));
    }
  });
  return out;
}

// textOf writes what a document says, without the empty lines below its end.
export function textOf(n: Doc): string {
  return write(treeOf(n));
}

// What is copied is the same text, for a place that takes only words; a few words alone are only words.
export function textOfSlice(s: Slice): string {
  const only = s.content.childCount === 1 && s.content.firstChild!.isTextblock ? s.content.firstChild! : null;
  return only && (only.type === nodes.code || (s.openStart > 0 && s.openEnd > 0)) ? only.textBetween(0, only.content.size, "\n", (l) => (l.type === nodes.break ? "\n" : ((l.attrs.text as string | undefined) ?? ""))) : write(treeOf(s.content));
}
