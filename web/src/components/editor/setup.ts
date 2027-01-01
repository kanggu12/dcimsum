// What the keys, the signs of Markdown and the buttons do to a text in the editor.
import { baseKeymap, chainCommands, createParagraphNear, exitCode, liftEmptyBlock, newlineInCode, setBlockType, splitBlock, toggleMark, wrapIn } from "prosemirror-commands";
import { dropCursor } from "prosemirror-dropcursor";
import { gapCursor } from "prosemirror-gapcursor";
import { history, redo, undo } from "prosemirror-history";
import { InputRule, inputRules, textblockTypeInputRule, undoInputRule, wrappingInputRule } from "prosemirror-inputrules";
import { keymap } from "prosemirror-keymap";
import { Fragment, type MarkType, type Node as Doc, type NodeType, type ResolvedPos } from "prosemirror-model";
import { liftListItem, sinkListItem, splitListItem, wrapInList } from "prosemirror-schema-list";
import { NodeSelection, Plugin, PluginKey, Selection, TextSelection, type Command, type EditorState, type Transaction } from "prosemirror-state";
import { addRowAfter, goToNextCell, isInTable, tableEditing } from "prosemirror-tables";
import { Decoration, DecorationSet } from "prosemirror-view";
import { safeHref, type Callout } from "../../lib/markdown";
import { coloured, colours, inWords } from "../../lib/shell";
import { schema } from "./schema";

const { nodes, marks } = schema;

// ---------------------------------------------------------------- what stands around the cursor

export type Around = { node: Doc; pos: number; depth: number };

// around is the nearest block of a kind that the cursor is in.
export function around(state: EditorState, ...types: NodeType[]): Around | null {
  const sel = state.selection;
  if (sel instanceof NodeSelection && types.includes(sel.node.type)) return { node: sel.node, pos: sel.from, depth: sel.$from.depth + 1 };
  const at = (r: ResolvedPos) => {
    for (let d = r.depth; d > 0; d--) if (types.includes(r.node(d).type)) return { node: r.node(d), pos: r.before(d), depth: d };
    return null;
  };
  return at(sel.$from);
}

// toMark gives what is picked a mark, and takes it away only where all of it has it.
export const toMark = (type: MarkType): Command => toggleMark(type, null, { removeWhenPresent: false });

// marked is whether all that is picked has a mark, or what is typed next will.
export function marked(state: EditorState, type: MarkType): boolean {
  const { from, to, empty, $from } = state.selection;
  if (empty) return !!type.isInSet(state.storedMarks ?? $from.marks());
  let [some, all] = [false, true];
  state.doc.nodesBetween(from, to, (n, _, parent) => {
    if (!n.isText || !parent?.type.allowsMarkType(type) || !/\S/.test(n.text ?? "")) return;
    if (type.isInSet(n.marks)) some = true;
    else all = false;
  });
  return some && all;
}

export type ListKind = "list" | "numbers" | "check";
export function listAt(state: EditorState): ListKind | null {
  const list = around(state, nodes.list, nodes.numbers);
  const item = around(state, nodes.item);
  if (!list || !item) return null;
  return item.node.attrs.checked !== null ? "check" : list.node.type === nodes.numbers ? "numbers" : "list";
}

// ---------------------------------------------------------------- commands

export const toBlock =
  (type: NodeType, attrs?: Record<string, unknown>): Command =>
  (state, dispatch) => {
    // The same once more makes plain words of it.
    const { $from } = state.selection;
    const on = $from.parent.type === type && Object.entries(attrs ?? {}).every(([k, v]) => $from.parent.attrs[k] === v);
    return setBlockType(on ? nodes.para : type, on ? undefined : attrs)(state, dispatch);
  };

// toList makes a list of what is picked, one of another kind of a list, and words of one that is of this kind already.
export const toList =
  (kind: ListKind): Command =>
  (state, dispatch, view) => {
    const now = listAt(state);
    if (now === kind) return liftListItem(nodes.item)(state, dispatch, view);
    const type = kind === "numbers" ? nodes.numbers : nodes.list;
    if (now) {
      if (!dispatch) return true;
      const list = around(state, nodes.list, nodes.numbers)!;
      const tr = state.tr;
      if (list.node.type !== type) tr.setNodeMarkup(list.pos, type);
      // All of the list, as it is one of boxes or it is none.
      list.node.forEach((item, offset) => {
        const checked = kind === "check" ? ((item.attrs.checked as boolean | null) ?? false) : null;
        if (item.attrs.checked !== checked) tr.setNodeMarkup(list.pos + 1 + offset, undefined, { checked });
      });
      dispatch(tr.scrollIntoView());
      return true;
    }
    return wrapInList(type)(
      state,
      dispatch &&
        ((tr) => {
          if (kind === "check") tr.doc.nodesBetween(tr.selection.from, tr.selection.to, (n, pos) => void (n.type === nodes.item && n.attrs.checked === null && tr.setNodeMarkup(pos, undefined, { checked: false })));
          dispatch(tr);
        }),
    );
  };

// lifted takes what stands in a box or a quote out of it.
const lifted = (state: EditorState, box: Around): Transaction => {
  const tr = state.tr.replaceWith(box.pos, box.pos + box.node.nodeSize, box.node.content);
  return tr.setSelection(TextSelection.near(tr.doc.resolve(Math.max(0, state.selection.from - 1)), 1)).scrollIntoView();
};

export const toQuote: Command = (state, dispatch) => {
  const box = around(state, nodes.quote);
  if (box) return dispatch?.(lifted(state, box)), true;
  return wrapIn(nodes.quote)(state, dispatch);
};

export const toCallout =
  (kind: Callout): Command =>
  (state, dispatch) => {
    const box = around(state, nodes.callout);
    if (box) {
      dispatch?.(box.node.attrs.kind === kind ? lifted(state, box) : state.tr.setNodeMarkup(box.pos, undefined, { kind }));
      return true;
    }
    return wrapIn(nodes.callout, { kind })(state, dispatch);
  };

export const outOfBox: Command = (state, dispatch) => {
  const box = around(state, nodes.callout);
  if (!box) return false;
  dispatch?.(lifted(state, box));
  return true;
};

// place sets a block where pos is: in the place of an empty line, or under the words it stands in. It gives where it went.
export function place(tr: Transaction, pos: number, node: Doc): number {
  const $from = tr.doc.resolve(pos);
  let at: number;
  if ($from.depth > 0 && $from.parent.type === nodes.para && $from.parent.content.size === 0 && $from.node(-1).canReplaceWith($from.index(-1), $from.indexAfter(-1), node.type)) {
    at = $from.before();
    tr.replaceWith(at, $from.after(), node);
  } else {
    // Under the nearest block that one may stand under: below the table and not in its cell.
    let d = $from.depth;
    while (d > 0 && !$from.node(d - 1).canReplaceWith($from.indexAfter(d - 1), $from.indexAfter(d - 1), node.type)) d--;
    at = d > 0 ? $from.after(d) : pos;
    tr.insert(at, node);
  }
  return at;
}

// put does so at the cursor, which goes on in the block, or behind one that has no words.
export function put(state: EditorState, node: Doc): Transaction {
  const tr = state.tr;
  const at = place(tr, state.selection.to, node);
  const inside = node.isTextblock || node.type === nodes.table || node.type === nodes.callout;
  const sel = inside ? TextSelection.near(tr.doc.resolve(at + 1), 1) : Selection.findFrom(tr.doc.resolve(Math.min(tr.doc.content.size, at + node.nodeSize)), 1);
  if (sel) tr.setSelection(sel);
  tr.scrollIntoView();
  return tr;
}

export const tableOf = (rows: number, cols: number): Doc =>
  nodes.table.create(
    null,
    Array.from({ length: rows }, (_, r) => nodes.row.create(null, Array.from({ length: cols }, () => (r === 0 ? nodes.head : nodes.cell).create(null, nodes.para.create())))),
  );

export const addBlock =
  (make: () => Doc): Command =>
  (state, dispatch) => {
    dispatch?.(put(state, make()));
    return true;
  };

// toLink makes a link of what is picked, or takes it away with an empty address. With nothing picked the address is written
// out, or what it is called.
export const toLink =
  (href: string, name?: string): Command =>
  (state, dispatch) => {
    if (href && !safeHref(href)) return false;
    const { from, to, empty, $from } = state.selection;
    const tr = state.tr;
    const old = linkAt(state);
    if (!href) {
      if (!old) return false;
      dispatch?.(tr.removeMark(old.from, old.to, marks.link));
      return true;
    }
    const mark = marks.link.create({ href });
    if (old && empty) tr.removeMark(old.from, old.to, marks.link).addMark(old.from, old.to, mark);
    else if (!empty) tr.addMark(from, to, mark).setSelection(TextSelection.create(tr.doc, to));
    else {
      const text = schema.text(name ?? href, mark.addToSet($from.marks()));
      tr.insert(from, text).removeStoredMark(mark);
    }
    dispatch?.(tr.scrollIntoView());
    return true;
  };

// linkAt is the link the cursor is in, from its first letter to its last.
export function linkAt(state: EditorState): { from: number; to: number; href: string; text: string } | null {
  const { $from, empty } = state.selection;
  const parent = $from.parent;
  if (!parent.isTextblock) return null;
  const near = empty ? [$from.nodeBefore, $from.nodeAfter] : [$from.nodeAfter];
  // At the end of a link, and right before one, the cursor is not in it.
  const found = near.map((n) => n && marks.link.isInSet(n.marks));
  const mark = empty ? (found[0] && found[1] && found[0].eq(found[1]) ? found[0] : null) : found[0];
  if (!mark) return null;
  let from = $from.start();
  let to = from;
  let text = "";
  let pos = $from.start();
  let done = false;
  parent.forEach((n) => {
    const end = pos + n.nodeSize;
    if (mark.isInSet(n.marks)) {
      if (!text && !done) from = pos;
      if (!done) {
        text += n.text ?? "";
        to = end;
      }
    } else if (text && !done) {
      if ($from.pos >= from && $from.pos <= to) done = true;
      else text = "";
    }
    pos = end;
  });
  return { from, to, href: mark.attrs.href as string, text };
}

// Enter in an item begins the next, with a box of its own where this has one, and ends the list in one that is empty.
const nextItem: Command = (state, dispatch, view) => {
  const item = around(state, nodes.item);
  return !!item && splitListItem(nodes.item, item.node.attrs.checked === null ? undefined : { checked: false })(state, dispatch, view);
};

const newLine: Command = (state, dispatch) => {
  if (!state.selection.$from.parent.inlineContent || state.selection.$from.parent.type.spec.code) return false;
  dispatch?.(state.tr.replaceSelectionWith(nodes.break.create(), true).scrollIntoView());
  return true;
};

// Enter in a cell is a new line in it: a cell has one piece of words.
const lineInCell: Command = (state, dispatch, view) => isInTable(state) && newLine(state, dispatch, view);

// Two empty lines at the end of code are the way out of it.
const outOfCode: Command = (state, dispatch, view) => {
  const { $from, empty } = state.selection;
  if (!empty || $from.parent.type !== nodes.code || $from.parentOffset !== $from.parent.content.size || !$from.parent.textContent.endsWith("\n")) return false;
  if (!dispatch) return true;
  const tr = state.tr.delete($from.pos - 1, $from.pos);
  dispatch(tr);
  return view ? exitCode(view.state, view.dispatch) : true;
};

// Backspace at the beginning of a heading, of code or of a box makes plain words of it, before it joins anything above.
const plainFirst: Command = (state, dispatch, view) => {
  const { $from, empty } = state.selection;
  if (!empty || $from.parentOffset > 0) return false;
  if ($from.parent.type === nodes.heading || ($from.parent.type === nodes.code && $from.parent.content.size === 0)) return setBlockType(nodes.para)(state, dispatch);
  const item = around(state, nodes.item);
  if (item && $from.depth === item.depth + 1 && $from.index(item.depth) === 0) return liftListItem(nodes.item)(state, dispatch, view);
  const box = around(state, nodes.callout, nodes.quote);
  if (box && $from.depth === box.depth + 1 && $from.index(box.depth) === 0) return dispatch?.(lifted(state, box)), true;
  return false;
};

const nextCell: Command = (state, dispatch, view) => {
  if (!isInTable(state)) return false;
  if (goToNextCell(1)(state, dispatch)) return true;
  // Past the last cell there is a new row.
  if (!addRowAfter(state, dispatch)) return false;
  return view ? goToNextCell(1)(view.state, view.dispatch) : true;
};

const indentCode: Command = (state, dispatch) => {
  if (state.selection.$from.parent.type !== nodes.code) return false;
  dispatch?.(state.tr.insertText("  ").scrollIntoView());
  return true;
};

// moved takes the block that the cursor is in, or an item of a list, past the one over or under it.
export const moved =
  (by: 1 | -1): Command =>
  (state, dispatch) => {
    const { $from } = state.selection;
    if (isInTable(state)) return false;
    const item = around(state, nodes.item);
    const depth = item ? item.depth : 1;
    if ($from.depth < depth) return false;
    const parent = $from.node(depth - 1);
    const index = $from.index(depth - 1);
    const other = parent.maybeChild(index + by);
    const node = parent.child(index);
    // The empty line at the end of a text is no block to go past.
    if (!other || (depth === 1 && by === 1 && index + 2 === parent.childCount && other.type === nodes.para && other.content.size === 0)) return false;
    if (!dispatch) return true;
    const from = $from.before(depth);
    const start = by === 1 ? from : from - other.nodeSize;
    const two = by === 1 ? [other, node] : [node, other];
    const tr = state.tr.replaceWith(start, start + node.nodeSize + other.nodeSize, Fragment.from(two));
    const to = by === 1 ? from + other.nodeSize : start;
    dispatch(tr.setSelection(TextSelection.near(tr.doc.resolve(to + ($from.pos - from)))).scrollIntoView());
    return true;
  };

const mac = typeof navigator !== "undefined" && /Mac|iP(hone|[oa]d)/.test(navigator.platform);
// chord is how a key is written for whoever reads it: Ctrl+B, or ⌘B.
export const chord = (key: string): string =>
  mac
    ? key.replace("Mod-", "⌘").replace("Alt-", "⌥").replace("Shift-", "⇧").replace(/[a-z]$/, (c) => c.toUpperCase())
    : key.replace("Mod-", "Ctrl+").replace("Alt-", "Alt+").replace("Shift-", "Shift+").replace(/[a-z]$/, (c) => c.toUpperCase());

const keys: Record<string, Command> = {
  "Mod-b": toMark(marks.strong),
  "Mod-i": toMark(marks.em),
  "Mod-Shift-x": toMark(marks.strike),
  "Mod-e": toMark(marks.mono),
  "Mod-Alt-0": setBlockType(nodes.para),
  "Mod-Alt-1": toBlock(nodes.heading, { level: 1 }),
  "Mod-Alt-2": toBlock(nodes.heading, { level: 2 }),
  "Mod-Alt-3": toBlock(nodes.heading, { level: 3 }),
  "Mod-Shift-7": toList("numbers"),
  "Mod-Shift-8": toList("list"),
  "Mod-Shift-9": toList("check"),
  "Mod-z": undo,
  "Mod-y": redo,
  "Mod-Shift-z": redo,
  "Alt-ArrowUp": moved(-1),
  "Alt-ArrowDown": moved(1),
  Enter: chainCommands(outOfCode, newlineInCode, lineInCell, nextItem, createParagraphNear, liftEmptyBlock, splitBlock),
  "Shift-Enter": chainCommands(newlineInCode, newLine),
  Backspace: chainCommands(undoInputRule, plainFirst),
  Tab: chainCommands(nextCell, indentCode, sinkListItem(nodes.item)),
  "Shift-Tab": chainCommands(goToNextCell(-1), liftListItem(nodes.item)),
};

// The keys that belong to what the editor stands in: Ctrl+Enter saves the form, and Escape closes it.
const { "Mod-Enter": _save, Escape: _close, ...basics } = baseKeymap;

// ---------------------------------------------------------------- the signs of Markdown, as they are typed

// around a word: **bold** and the like, which is so once the last sign is typed.
const signed = (pattern: RegExp, type: MarkType) =>
  new InputRule(pattern, (state, m, start, end) => {
    const text = m.at(-1)!;
    const from = start + m[0].indexOf(text, m[0].length - text.length * 2 > 0 ? m[0].length - text.length * 2 - 4 : 0);
    const before = m[0].search(/[*~`]/);
    const tr = state.tr;
    tr.delete(from + text.length, end);
    tr.delete(start + before, from);
    const at = start + before;
    return tr.addMark(at, at + text.length, type.create()).removeStoredMark(type);
  });

const rules = inputRules({
  rules: [
    textblockTypeInputRule(/^(#{1,3})\s$/, nodes.heading, (m) => ({ level: m[1]!.length })),
    textblockTypeInputRule(/^```([\w+#.-]*)\s$/, nodes.code, (m) => ({ lang: m[1] ?? "" })),
    wrappingInputRule(/^\s*>\s$/, nodes.quote),
    new InputRule(/^\s*\[([ xX]?)\]\s$/, (state, m, start, end) => {
      const $at = state.doc.resolve(start);
      const checked = /x/i.test(m[1]!);
      // In an item already, the item gets the box.
      if ($at.depth > 1 && $at.node(-1).type === nodes.item && $at.index(-1) === 0) return state.tr.delete(start, end).setNodeMarkup($at.before(-1), undefined, { checked });
      const range = state.tr.delete(start, end).doc.resolve(start).blockRange();
      if (!range || $at.parent.type !== nodes.para) return null;
      return state.tr.delete(start, end).wrap(range, [{ type: nodes.list }, { type: nodes.item, attrs: { checked } }]);
    }),
    wrappingInputRule(/^\s*([-*+])\s$/, nodes.list),
    wrappingInputRule(
      /^\s*(\d{1,3})[.)]\s$/,
      nodes.numbers,
      (m) => ({ start: Number(m[1]) }),
      (m, n) => n.childCount + (n.attrs.start as number) === Number(m[1]),
    ),
    new InputRule(/^---$/, (state, _m, start, end) => {
      const $at = state.doc.resolve(start);
      if ($at.parent.type !== nodes.para || $at.parent.content.size > 2 || !$at.node(-1).canReplaceWith($at.index(-1), $at.indexAfter(-1), nodes.rule)) return null;
      const tr = state.tr.replaceWith($at.before(), $at.after(), [nodes.rule.create(), nodes.para.create()]);
      void end;
      return tr.setSelection(TextSelection.near(tr.doc.resolve($at.before() + 2)));
    }),
    signed(/(?:^|[^*])\*\*([^*\s](?:[^*]*[^*\s])?)\*\*$/, marks.strong),
    signed(/(?:^|[^*\p{L}\p{N}])\*([^*\s](?:[^*]*[^*\s])?)\*$/u, marks.em),
    signed(/~~([^~\s](?:[^~]*[^~\s])?)~~$/, marks.strike),
    signed(/(?:^|[^`])`([^`]+)`$/, marks.mono),
    // An address is a link once the word after it begins.
    new InputRule(/(?:^|[\s(])(https?:\/\/[^\s<>`\\]+[^\s<>`\\.,;:!?'")\]])[.,;:!?'")\]]*(\s)$/, (state, m, start, end) => {
      const from = start + m[0].indexOf(m[1]!);
      const mark = marks.link.create({ href: m[1] });
      if (!safeHref(m[1]!) || state.doc.rangeHasMark(from, from + m[1]!.length, marks.link)) return null;
      return state.tr.insertText(m[2]!, end).addMark(from, from + m[1]!.length, mark);
    }),
  ],
});

// ---------------------------------------------------------------- what is being asked for with / and @

// "/" asks for a block to put in, "@" for the name of a device or another thing. from is where the sign stands, and what was
// typed behind it is what is looked for.
export type Asked = { sign: "/" | "@"; from: number; to: number; text: string };
export const asked = new PluginKey<Asked | null>("asked");

const asks = new Plugin<Asked | null>({
  key: asked,
  state: {
    init: () => null,
    apply(tr, was, _old, state) {
      const said = tr.getMeta(asked) as { sign: "/" | "@"; from: number } | null | undefined;
      if (said === null) return null;
      const now = said ?? (was && { sign: was.sign, from: tr.mapping.map(was.from, -1) });
      if (!now || !state.selection.empty) return null;
      const { $from } = state.selection;
      const start = $from.start();
      if (now.from < start || $from.pos <= now.from || !$from.parent.isTextblock) return null;
      const text = $from.parent.textBetween(now.from - start, $from.parentOffset, "\n", "\ufffc");
      // A new line, a space right behind the sign or a whole sentence is none of it.
      if (text[0] !== now.sign || /^.\s|[\n\ufffc]|\s\S*\s/.test(text) || text.length > 40) return null;
      return { ...now, to: $from.pos, text: text.slice(1) };
    },
  },
  props: {
    handleTextInput(view, from, to, text) {
      if (text !== "/" && text !== "@") return false;
      const $from = view.state.doc.resolve(from);
      if ($from.parent.type === nodes.code || marked(view.state, marks.mono)) return false;
      const before = $from.parent.textBetween(Math.max(0, $from.parentOffset - 1), $from.parentOffset, "\n", "\n");
      if (before && !/[\s(]/.test(before)) return false;
      view.dispatch(view.state.tr.insertText(text, from, to).setMeta(asked, { sign: text, from }).scrollIntoView());
      return true;
    },
  },
});

// ---------------------------------------------------------------- what keeps a text in the form it is stored in

const isLast = (n: Doc | null): boolean => n?.type === nodes.para;
// withEnd is a document with words at its end: under a table or a picture there has to be a place to go on.
export const withEnd = (doc: Doc): Doc => (isLast(doc.lastChild) ? doc : doc.copy(doc.content.addToEnd(nodes.para.create())));

const kept = new Plugin({
  appendTransaction(trs, _old, state) {
    if (!trs.some((tr) => tr.docChanged)) return null;
    const tr = state.tr;
    state.doc.descendants((n, pos) => {
      if (n.type !== nodes.table) return n.isBlock && !n.isTextblock;
      // The first row is the head of a table, whatever was put over it or taken away, and a column has one side.
      const sides: unknown[] = [];
      n.forEach((row, r, i) =>
        row.forEach((cell, c, k) => {
          if (i === 0) sides.push(cell.attrs.align);
          const type = i === 0 ? nodes.head : nodes.cell;
          const align = sides[k] ?? null;
          if (cell.type !== type || cell.attrs.align !== align || cell.attrs.colspan !== 1 || cell.attrs.rowspan !== 1) tr.setNodeMarkup(pos + 1 + r + 1 + c, type, { ...cell.attrs, align, colspan: 1, rowspan: 1, colwidth: null });
        }),
      );
      return false;
    });
    if (!isLast(state.doc.lastChild)) tr.insert(tr.doc.content.size, nodes.para.create());
    return tr.docChanged ? tr.setMeta("addToHistory", false) : null;
  },
});

// ---------------------------------------------------------------- pictures on their way

// A picture that is being sent has a box in its place, which goes with the words around it.
export const sending = new PluginKey<DecorationSet>("sending");
const onTheWay = new Plugin<DecorationSet>({
  key: sending,
  state: {
    init: () => DecorationSet.empty,
    apply(tr, set) {
      let now = set.map(tr.mapping, tr.doc);
      const m = tr.getMeta(sending) as { add?: { id: object; pos: number; el: HTMLElement }; remove?: object } | undefined;
      if (m?.add) now = now.add(tr.doc, [Decoration.widget(m.add.pos, m.add.el, { id: m.add.id, side: -1 })]);
      if (m?.remove) now = now.remove(now.find(undefined, undefined, (s: { id?: object }) => s.id === m.remove));
      return now;
    },
  },
  props: { decorations: (s) => sending.getState(s) },
});
export const placeOf = (state: EditorState, id: object): number | null => sending.getState(state)?.find(undefined, undefined, (s: { id?: object }) => s.id === id)[0]?.from ?? null;

// ---------------------------------------------------------------- the colours of code

// The same as where it is read (components/Code.tsx). A piece that has not changed keeps those it had.
const known = new WeakMap<Doc, [from: number, to: number, kind: string][]>();
function partsOf(n: Doc): [number, number, string][] {
  const had = known.get(n);
  if (had) return had;
  const out: [number, number, string][] = [];
  let at = 0;
  for (const k of n.type === nodes.code ? coloured(n.textContent) : inWords(n.text ?? "")) {
    if (k.kind) out.push([at, at + k.text.length, k.kind]);
    at += k.text.length;
  }
  known.set(n, out);
  return out;
}
const painted = new WeakMap<Doc, DecorationSet>();
const paint = new Plugin({
  props: {
    decorations({ doc }) {
      const had = painted.get(doc);
      if (had) return had;
      const all: Decoration[] = [];
      doc.descendants((n, pos) => {
        const from = n.type === nodes.code && colours(n.attrs.lang as string) ? pos + 1 : n.isText && marks.mono.isInSet(n.marks) ? pos : -1;
        if (from >= 0) for (const [a, b, kind] of partsOf(n)) all.push(Decoration.inline(from + a, from + b, { class: `tok tok-${kind}` }));
        return n.type !== nodes.code;
      });
      const set = DecorationSet.create(doc, all);
      painted.set(doc, set);
      return set;
    },
  },
});

export const plugins = [
  asks,
  paint,
  rules,
  keymap(keys),
  keymap(basics),
  history(),
  dropCursor({ class: "drop-here", width: 2 }),
  gapCursor(),
  tableEditing(),
  kept,
  onTheWay,
];
