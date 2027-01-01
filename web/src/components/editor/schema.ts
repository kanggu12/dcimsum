// What a text in the editor is made of: the same blocks and words that lib/markdown.ts reads, drawn with the same elements
// and classes as components/Prose.tsx draws them, so that a text looks the same while it is written as when it is read.
import { Schema, type DOMOutputSpec, type Node as Doc } from "prosemirror-model";
import { at } from "../../lib/base";
import { callouts, pictureOf, safeHref, type Align, type Callout } from "../../lib/markdown";

const sideOf = (el: HTMLElement): Align => {
  const a = el.style.textAlign || el.getAttribute("align");
  return a === "left" || a === "center" || a === "right" ? a : null;
};
const sideAttrs = (n: Doc) => (n.attrs.align ? { style: `text-align: ${n.attrs.align as string}` } : {});
// Cells that are joined in what is pasted come apart: a table of Markdown has none.
const cellAttrs = { colspan: { default: 1 }, rowspan: { default: 1 }, colwidth: { default: null }, align: { default: null } };

export const schema = new Schema({
  nodes: {
    doc: { content: "block+" },
    para: {
      content: "inline*",
      group: "block",
      parseDOM: [
        { tag: "p" },
        // What a text that is read has around its blocks (components/Prose.tsx).
        { tag: ".prose-item, .prose-table, .code-block", skip: true, priority: 60 },
        { tag: "div", priority: 10, getAttrs: (el) => (el.querySelector("p, div, ul, ol, table, pre, blockquote, h1, h2, h3, h4, h5, h6, figure") ? false : null) },
      ],
      toDOM: () => ["p", 0],
    },
    heading: {
      attrs: { level: { default: 1 } },
      content: "inline*",
      group: "block",
      defining: true,
      // The page has h1 and h2 of its own; those of a text begin under them.
      parseDOM: [1, 2, 3, 4, 5, 6].map((n) => ({ tag: `h${n}`, getAttrs: (el: HTMLElement) => ({ level: Number(el.dataset.level) || (el.closest(".prose") ? Math.max(1, n - 2) : Math.min(3, n)) }) })),
      toDOM: (n) => [`h${Math.min(3, n.attrs.level as number) + 2}`, { "data-level": String(n.attrs.level) }, 0],
    },
    quote: { content: "block+", group: "block", defining: true, parseDOM: [{ tag: "blockquote" }], toDOM: () => ["blockquote", 0] },
    callout: {
      attrs: { kind: { default: "note" } },
      content: "block+",
      group: "block",
      defining: true,
      parseDOM: [
        {
          tag: "div.callout",
          getAttrs: (el) => ({ kind: callouts.includes(el.dataset.kind as Callout) ? el.dataset.kind : "note" }),
          contentElement: ".callout-body",
        },
      ],
      toDOM: (n): DOMOutputSpec => ["div", { class: "callout", "data-kind": n.attrs.kind as string }, ["div", { class: "callout-body" }, 0]],
    },
    code: {
      attrs: { lang: { default: "" } },
      content: "text*",
      marks: "",
      group: "block",
      code: true,
      defining: true,
      parseDOM: [{ tag: "pre", preserveWhitespace: "full", getAttrs: (el) => ({ lang: el.dataset.lang ?? /language-([\w+#.-]+)/.exec(el.innerHTML.slice(0, 200))?.[1] ?? "" }) }],
      toDOM: (n) => ["pre", { class: "prose-code", "data-lang": n.attrs.lang as string, spellcheck: "false" }, ["code", 0]],
    },
    list: { content: "item+", group: "block", parseDOM: [{ tag: "ul" }], toDOM: () => ["ul", 0] },
    numbers: {
      attrs: { start: { default: 1 } },
      content: "item+",
      group: "block",
      parseDOM: [{ tag: "ol", getAttrs: (el) => ({ start: Math.min(999, Math.max(0, Number(el.getAttribute("start") ?? 1) || 1)) }) }],
      toDOM: (n) => ["ol", n.attrs.start === 1 ? {} : { start: n.attrs.start as number }, 0],
    },
    item: {
      attrs: { checked: { default: null } },
      content: "para block*",
      defining: true,
      parseDOM: [
        {
          tag: "li",
          getAttrs: (el) => {
            if (el.dataset.checked) return { checked: el.dataset.checked === "true" };
            const box = el.querySelector<HTMLInputElement>(":scope > input[type=checkbox], :scope > label > input[type=checkbox], :scope > p > input[type=checkbox]");
            return { checked: box ? box.hasAttribute("checked") : null };
          },
        },
      ],
      toDOM: (n): DOMOutputSpec => (n.attrs.checked === null ? ["li", 0] : ["li", { "data-checked": String(n.attrs.checked) }, 0]),
    },
    table: {
      content: "row+",
      group: "block",
      tableRole: "table",
      isolating: true,
      parseDOM: [{ tag: "table" }],
      toDOM: () => ["div", { class: "prose-table" }, ["table", ["tbody", 0]]],
    },
    row: { content: "(head | cell)*", tableRole: "row", parseDOM: [{ tag: "tr" }], toDOM: () => ["tr", 0] },
    head: {
      attrs: cellAttrs,
      content: "para",
      tableRole: "header_cell",
      isolating: true,
      parseDOM: [{ tag: "th", getAttrs: (el) => ({ align: sideOf(el) }) }],
      toDOM: (n) => ["th", sideAttrs(n), 0],
    },
    cell: {
      attrs: cellAttrs,
      content: "para",
      tableRole: "cell",
      isolating: true,
      parseDOM: [{ tag: "td", getAttrs: (el) => ({ align: sideOf(el) }) }],
      toDOM: (n) => ["td", sideAttrs(n), 0],
    },
    picture: {
      attrs: { src: {}, alt: { default: "" }, width: { default: null } },
      group: "block",
      draggable: true,
      parseDOM: [
        {
          tag: "img[data-src]",
          getAttrs: (el) => (pictureOf(el.dataset.src ?? "") ? { src: el.dataset.src, alt: el.getAttribute("alt") ?? "", width: Number(el.dataset.width) || null } : false),
        },
        // What a picture is called stands under it where it is read, and is in its alt already.
        { tag: ".prose-picture figcaption", ignore: true, priority: 60 },
      ],
      toDOM: (n) => ["img", { src: at(`/api/v1${n.attrs.src as string}`), alt: n.attrs.alt as string, "data-src": n.attrs.src as string, ...(n.attrs.width ? { "data-width": String(n.attrs.width) } : {}) }],
    },
    rule: { group: "block", parseDOM: [{ tag: "hr" }], toDOM: () => ["hr"] },
    text: { group: "inline" },
    break: { inline: true, group: "inline", selectable: false, linebreakReplacement: true, parseDOM: [{ tag: "br" }], toDOM: () => ["br"] },
    // A device, a rack or anything else of the app that is named in the words: one thing, which goes as a whole.
    mention: {
      attrs: { href: {}, text: {} },
      inline: true,
      group: "inline",
      draggable: true,
      parseDOM: [
        {
          tag: "a.mention",
          priority: 60,
          getAttrs: (el) => {
            const href = el.dataset.href ?? "";
            return href.startsWith("/") && safeHref(href) && el.textContent ? { href, text: el.textContent } : false;
          },
        },
      ],
      toDOM: (n) => ["a", { class: "mention", "data-href": n.attrs.href as string, "data-kind": (n.attrs.href as string).split("/")[1] ?? "" }, n.attrs.text as string],
      leafText: (n) => n.attrs.text as string,
    },
  },
  marks: {
    link: {
      attrs: { href: {} },
      inclusive: false,
      parseDOM: [
        {
          tag: "a[href]",
          getAttrs: (el) => {
            const href = el.dataset.href ?? el.getAttribute("href") ?? "";
            return safeHref(href) ? { href } : false;
          },
        },
      ],
      toDOM: (m) => ["a", { href: m.attrs.href as string, rel: "noreferrer" }, 0],
    },
    strong: {
      parseDOM: [{ tag: "strong" }, { tag: "b", getAttrs: (el) => (el.style.fontWeight === "normal" ? false : null) }, { style: "font-weight", getAttrs: (v) => (/^(bold(er)?|[6-9]\d\d)$/.test(v) ? null : false) }],
      toDOM: () => ["strong", 0],
    },
    em: { parseDOM: [{ tag: "em" }, { tag: "i" }, { style: "font-style=italic" }], toDOM: () => ["em", 0] },
    strike: { parseDOM: [{ tag: "s" }, { tag: "del" }, { tag: "strike" }, { style: "text-decoration=line-through" }, { style: "text-decoration-line=line-through" }], toDOM: () => ["s", 0] },
    // Words in it are as they are typed: nothing else marks them but a link around.
    mono: { code: true, excludes: "strong em strike", parseDOM: [{ tag: "code" }, { tag: "kbd" }, { tag: "tt" }], toDOM: () => ["code", { class: "code", spellcheck: "false" }, 0] },
  },
});

export type Nodes = keyof typeof schema.nodes;
