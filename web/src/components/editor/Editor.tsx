// The editor of every text that people write (components/Write.tsx): a document that looks as it will be read, with a bar of
// tools over it, "/" for what can be put in and "@" for the devices and everything else that has a name here. What it gives
// back is Markdown (lib/markdown.ts), which is what is stored.
import {
  AlignCenter,
  AlignLeft,
  AlignRight,
  ArrowDownToLine,
  ArrowRightToLine,
  AtSign,
  Bold,
  CalendarDays,
  Clock,
  Code,
  Columns3,
  ExternalLink,
  Heading1,
  Heading2,
  Heading3,
  ImagePlus,
  Info,
  Italic,
  Lightbulb,
  Link2,
  Link2Off,
  List,
  ListChecks,
  ListOrdered,
  Maximize2,
  Minus,
  OctagonAlert,
  Plus,
  Quote,
  Rows3,
  SquareCode,
  Strikethrough,
  Table,
  Trash2,
  TriangleAlert,
  Type,
  type LucideIcon,
} from "lucide-react";
import { setBlockType } from "prosemirror-commands";
import { Slice } from "prosemirror-model";
import { EditorState, NodeSelection, TextSelection, type Command } from "prosemirror-state";
import { addColumnAfter, addRowAfter, deleteColumn, deleteRow, deleteTable, isInTable, setCellAttr, CellSelection } from "prosemirror-tables";
import { Decoration, DecorationSet, EditorView } from "prosemirror-view";
import { Fragment, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import "../../styles/prose.css";
import "../../styles/write.css";
import { useT } from "../../i18n";
import { at as addressOf } from "../../lib/base";
import { pictureTypes } from "../../lib/file";
import { safeHref, type Callout } from "../../lib/markdown";
import { useWidth } from "../Chart";
import { DropPane } from "../DropPane";
import { Combo } from "../Fields";
import { Dialog, useEscape } from "../Layer";
import { useListPlace } from "../listPlace";
import { MoreMenu, type Action } from "../MoreMenu";
import type { WriteProps } from "../Write";
import { docOf, textOf, textOfSlice } from "./convert";
import { Names } from "./Names";
import { pastedHTML } from "./pasted";
import { schema } from "./schema";
import { addBlock, around, asked, chord, linkAt, listAt, marked, outOfBox, plugins, tableOf, toBlock, toCallout, toLink, toList, toMark, toQuote, withEnd } from "./setup";
import { useSend } from "./send";
import { ItemView, PictureView } from "./views";

const { nodes, marks } = schema;

// What a tool does and how it stands now. first is how early one is kept in a bar that has not the room for all of them.
type Tool = { key: string; icon: LucideIcon; first: number; keys?: string; on?: boolean; run: () => void };
// What is put in with "/" or from the menu of the plus: find are more words it is looked for by, sign is what one types for it.
type Insert = { key: string; icon: LucideIcon; label: string; find?: string; sign?: string; rule?: boolean; run: () => void };

// along goes from tool to tool of a bar with the arrows.
const along = (e: React.KeyboardEvent<HTMLDivElement>) => {
  const step = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
  const stops = [...e.currentTarget.querySelectorAll<HTMLElement>("button:not(:disabled), input")];
  const at = stops.indexOf(e.target as HTMLElement);
  // In a field they are the cursor's.
  if (!step || at < 0 || e.target instanceof HTMLInputElement) return;
  e.preventDefault();
  stops[(at + step + stops.length) % stops.length]?.focus();
};

const pad = (n: number) => String(n).padStart(2, "0");
const day = (d = new Date()) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
const time = (d = new Date()) => `${pad(d.getHours())}:${pad(d.getMinutes())}`;

const calloutIcons: [Callout, LucideIcon][] = [
  ["note", Info],
  ["tip", Lightbulb],
  ["warning", TriangleAlert],
  ["caution", OctagonAlert],
];

const begin = (text: string) => EditorState.create({ doc: withEnd(docOf(text)), plugins });

// First is the text that it began with, and the same as it is written from here: whoever undoes what they wrote has changed
// nothing, also where the two differ.
type First = { text: string; written: string };
const firstOf = (text: string, s: EditorState): First => ({ text, written: textOf(s.doc) });

export default function Editor({ id, value, onChange, max = 10_000, label, placeholder, disabled, invalid, autoFocus, rows = 3, describedBy }: WriteProps) {
  const { t } = useT();
  const [state, setState] = useState(() => begin(value));
  const view = useRef<EditorView | null>(null);
  const [opening] = useState(() => firstOf(value, state));
  const first = useRef(opening);
  // The text as it was given on last: another one that comes from outside takes the place of what is here.
  const sent = useRef(value);
  // As it is written from here, which can be longer than what was stored: whoever takes a letter away is let.
  const length = useRef(opening.written.length);
  const [full, setFull] = useState<number | null>(null);
  const [large, setLarge] = useState(false);
  const [within, setWithin] = useState(false);
  const [linking, setLinking] = useState<{ href: string; text: string; picked: boolean; old: boolean } | null>(null);
  const slot = useRef<HTMLDivElement>(null);
  const box = useRef<HTMLDivElement>(null);
  const spot = useRef<HTMLSpanElement>(null);
  const chooser = useRef<HTMLInputElement>(null);
  const [bar, width] = useWidth<HTMLDivElement>();

  // What the view calls is what the last drawing knows.
  const now = useRef({ onChange, max, t, disabled, menu: (_e: KeyboardEvent): boolean => false, link: () => {} });
  // The same object for good: a list that closes takes its keys out of the one it put them in.
  Object.assign(now.current, { onChange, max, t, disabled });

  const send = useSend(view);

  useLayoutEffect(() => {
    const v: EditorView = new EditorView(null, {
      state,
      editable: () => !now.current.disabled,
      nodeViews: {
        item: (n, vw, pos) => new ItemView(n, vw, pos, now.current.t("write.tick_this")),
        picture: (n) => new PictureView(n),
      },
      dispatchTransaction(tr) {
        const next = v.state.apply(tr);
        if (tr.docChanged) {
          const written = textOf(next.doc);
          const text = written === first.current.written ? first.current.text : written;
          // Like a field that is full: what does not go in any more stays out, and it is said.
          if (text.length > now.current.max && text.length > length.current) {
            setFull(text.length);
            return v.updateState(v.state);
          }
          length.current = written.length;
          setFull(null);
          v.updateState(next);
          setState(next);
          if (text !== sent.current) {
            sent.current = text;
            now.current.onChange(text);
          }
          return;
        }
        v.updateState(next);
        setState(next);
      },
      handleDOMEvents: {
        // ProseMirror takes every Enter for its own. With Ctrl or Cmd it saves, as in any other field: the form that the
        // text is in, or the sheet around it, which hears of it by itself.
        keydown(vw, e) {
          if (e.key !== "Enter" || !(e.ctrlKey || e.metaKey)) return false;
          const form = vw.dom.closest("form");
          if (form) {
            e.preventDefault();
            form.querySelector<HTMLButtonElement>("button[type=submit]:not(:disabled)")?.click();
          }
          return true;
        },
      },
      handleKeyDown(vw, e) {
        if (now.current.menu(e)) return true;
        if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && e.key.toLowerCase() === "k") {
          now.current.link();
          e.stopPropagation();
          return true;
        }
        // To the tools: those of what the cursor is in, or the others. Tab is a key of the text in a table and in code.
        if (e.key === "F10" && e.altKey) {
          const all = vw.dom.closest(".write");
          (all?.querySelector(".write-around") ?? all?.querySelector(".write-bar"))?.querySelector<HTMLElement>("button:not(:disabled), input")?.focus();
          return true;
        }
        return false;
      },
      // What was copied from elsewhere as words alone is read as Markdown, as the texts of most tools are.
      clipboardTextParser(text, _at, plain) {
        if (plain) return null as unknown as Slice;
        const doc = docOf(text.replace(/\r\n?/g, "\n").replace(/^\n+|\s+$/g, ""));
        return new Slice(doc.content, doc.firstChild?.type === nodes.para ? 1 : 0, doc.lastChild?.type === nodes.para ? 1 : 0);
      },
      clipboardTextSerializer: (s) => textOfSlice(s),
      transformPastedHTML: pastedHTML,
      handlePaste(vw, e) {
        const files = [...(e.clipboardData?.files ?? [])].filter((f) => pictureTypes.includes(f.type));
        const words = e.clipboardData?.getData("text/plain").trim() ?? "";
        // A sheet of numbers is copied with a picture of it: the numbers are meant.
        if (files.length && !words) {
          void send(files);
          return true;
        }
        // An address over words that are picked is where they lead.
        if (/^https?:\/\/\S+$/i.test(words) && !vw.state.selection.empty && vw.state.selection instanceof TextSelection && safeHref(words) && !vw.state.selection.$from.parent.type.spec.code) return toLink(words)(vw.state, vw.dispatch);
        return false;
      },
      handleDrop(vw, e) {
        const files = [...(e.dataTransfer?.files ?? [])].filter((f) => pictureTypes.includes(f.type));
        if (!files.length) return false;
        void send(files, vw.posAtCoords({ left: e.clientX, top: e.clientY })?.pos);
        return true;
      },
    });
    view.current = v;
    return () => {
      view.current = null;
      v.destroy();
    };
    // Once: everything it needs later is read from now.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // The same document in the field or in the large layer, wherever its place is now.
  const moved = useRef(false);
  useLayoutEffect(() => {
    const v = view.current;
    if (!v || !slot.current) return;
    slot.current.append(v.dom);
    if (moved.current || autoFocus) v.focus();
    moved.current = true;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [large]);

  useLayoutEffect(() => {
    const empty = state.doc.childCount === 1 && state.doc.firstChild!.type === nodes.para && state.doc.firstChild!.content.size === 0;
    view.current?.setProps({
      attributes: {
        class: `prose write-page${empty ? " write-empty" : ""}`,
        role: "textbox",
        "aria-multiline": "true",
        "aria-keyshortcuts": "Alt+F10",
        "data-words": placeholder ?? t("write.hint"),
        ...(id ? { id } : {}),
        ...(label ? { "aria-label": label } : id ? { "aria-labelledby": `${id}-label` } : {}),
        ...(invalid ? { "aria-invalid": "true" } : {}),
        ...(disabled ? { "aria-disabled": "true" } : {}),
        ...(describedBy ? { "aria-describedby": describedBy } : {}),
      },
      // What a link is being made of stays seen while its address is typed.
      decorations: (s) => (linking && !s.selection.empty ? DecorationSet.create(s.doc, [Decoration.inline(s.selection.from, s.selection.to, { class: "write-held" })]) : null),
    });
  }, [id, label, invalid, disabled, placeholder, describedBy, t, linking, state.doc]);

  // Another text from outside: a form that is begun anew, or has what somebody else saved.
  useLayoutEffect(() => {
    if (value === sent.current) return;
    sent.current = value;
    const next = begin(value);
    first.current = firstOf(value, next);
    length.current = first.current.written.length;
    view.current?.updateState(next);
    setState(next);
  }, [value]);

  const run = (c: Command) => () => {
    const v = view.current;
    if (!v || disabled) return;
    v.focus();
    c(v.state, v.dispatch, v);
  };
  const words = (text: string) => run((s, d) => (d?.(s.tr.insertText(text).scrollIntoView()), true));
  // A sign that opens its list, as if it had been typed.
  const ask = (sign: "@") =>
    run((s, d) => {
      const { from, to, $from } = s.selection;
      const gap = $from.parentOffset > 0 && !/\s$/.test($from.parent.textBetween(Math.max(0, $from.parentOffset - 1), $from.parentOffset, " ", "x")) ? " " : "";
      d?.(s.tr.insertText(gap + sign, from, to).setMeta(asked, { sign, from: from + gap.length }));
      return true;
    });
  const link = () => {
    const s = view.current!.state;
    if (s.selection.$from.parent.type.spec.code || s.selection instanceof CellSelection) return;
    const old = linkAt(s);
    setLinking({ href: old?.href ?? "", text: "", picked: !s.selection.empty || !!old, old: !!old });
  };
  now.current.link = link;

  const inCode = state.selection.$from.parent.type === nodes.code;
  const list = listAt(state);
  const tools: (Tool | null)[] = [
    { key: "strong", icon: Bold, first: 1, keys: "Mod-b", on: marked(state, marks.strong), run: run(toMark(marks.strong)) },
    { key: "em", icon: Italic, first: 6, keys: "Mod-i", on: marked(state, marks.em), run: run(toMark(marks.em)) },
    { key: "strike", icon: Strikethrough, first: 9, keys: "Mod-Shift-x", on: marked(state, marks.strike), run: run(toMark(marks.strike)) },
    { key: "mono", icon: Code, first: 7, keys: "Mod-e", on: marked(state, marks.mono), run: run(toMark(marks.mono)) },
    null,
    { key: "list", icon: List, first: 2, keys: "Mod-Shift-8", on: list === "list", run: run(toList("list")) },
    { key: "numbers", icon: ListOrdered, first: 8, keys: "Mod-Shift-7", on: list === "numbers", run: run(toList("numbers")) },
    { key: "check", icon: ListChecks, first: 3, keys: "Mod-Shift-9", on: list === "check", run: run(toList("check")) },
    null,
    { key: "link", icon: Link2, first: 5, keys: "Mod-k", on: !!linkAt(state), run: () => link() },
    { key: "mention", icon: AtSign, first: 4, run: ask("@") },
    { key: "picture", icon: ImagePlus, first: 4.5, run: () => chooser.current?.click() },
  ];
  const styles: { level: 0 | 1 | 2 | 3; icon: LucideIcon }[] = [
    { level: 0, icon: Type },
    { level: 1, icon: Heading1 },
    { level: 2, icon: Heading2 },
    { level: 3, icon: Heading3 },
  ];
  const level = state.selection.$from.parent.type === nodes.heading ? (Math.min(3, state.selection.$from.parent.attrs.level as number) as 1 | 2 | 3) : 0;
  const toLevel = (n: 0 | 1 | 2 | 3) => run(n === 0 ? setBlockType(nodes.para) : setBlockType(nodes.heading, { level: n }));

  const inserts: Insert[] = [
    { key: "table", icon: Table, label: t("write.put.table"), find: t("write.find.table"), run: run(addBlock(() => tableOf(3, 3))) },
    { key: "picture", icon: ImagePlus, label: t("write.tool.picture"), find: t("write.find.picture"), run: () => chooser.current?.click() },
    { key: "code", icon: SquareCode, label: t("write.put.code"), find: t("write.find.code"), sign: "```", run: run(toBlock(nodes.code)) },
    { key: "quote", icon: Quote, label: t("write.put.quote"), find: t("write.find.quote"), sign: ">", run: run(toQuote) },
    { key: "rule", icon: Minus, label: t("write.put.rule"), find: t("write.find.rule"), sign: "---", run: run(addBlock(() => nodes.rule.create())) },
    ...calloutIcons.map(([kind, icon], i) => ({ key: kind, icon, label: t(`write.callout.${kind}`), find: t("write.find.callout"), rule: i === 0, run: run(toCallout(kind)) })),
    { key: "today", icon: CalendarDays, label: t("write.put.today"), find: t("write.find.today"), sign: day(), rule: true, run: () => words(day())() },
    { key: "time", icon: Clock, label: t("write.put.time"), find: t("write.find.time"), sign: time(), run: () => words(time())() },
  ];
  // With "/" everything is there, also what has a tool of its own.
  const all: Insert[] = [
    ...styles.slice(1).map((s) => ({ key: `h${s.level}`, icon: s.icon, label: t(`write.style.${s.level}`), find: t("write.find.heading"), sign: "#".repeat(s.level), run: run(toBlock(nodes.heading, { level: s.level })) })),
    { key: "list", icon: List, label: t("write.tool.list"), find: t("write.find.list"), sign: "-", run: run(toList("list")) },
    { key: "numbers", icon: ListOrdered, label: t("write.tool.numbers"), find: t("write.find.list"), sign: "1.", run: run(toList("numbers")) },
    { key: "check", icon: ListChecks, label: t("write.tool.check"), find: t("write.find.check"), sign: "[]", run: run(toList("check")) },
    ...inserts.map((i) => ({ ...i, rule: false })),
  ];

  // ---------------------------------------------------------------- what the bar has room for

  const coarse = typeof matchMedia === "function" && matchMedia("(pointer: coarse)").matches;
  const TOOL = coarse ? 38 : 28;
  const named = width >= 420;
  const room = Math.floor((width - (named ? 92 : TOOL + 8) - 2 * TOOL - 24) / TOOL);
  const ranked = tools.filter((x): x is Tool => !!x).sort((a, b) => a.first - b.first);
  const shown = new Set(ranked.slice(0, Math.max(3, width ? room : 99)).map((x) => x.key));
  const hidden = ranked.filter((x) => !shown.has(x.key) && x.key !== "picture");
  const more: Action[] = [...hidden.map((x) => ({ label: t(`write.tool.${x.key}`), icon: x.icon, run: x.run, on: x.on || undefined })), ...inserts.map((i, n) => ({ label: i.label, icon: i.icon, run: i.run, rule: i.rule || (n === 0 && hidden.length > 0) }))];

  // ---------------------------------------------------------------- the lists of "/" and "@"

  const a = disabled ? null : (asked.getState(state) ?? null);
  const open = !!a || !!linking;
  // Where the sign stands, or what the link is made of.
  useLayoutEffect(() => {
    const v = view.current;
    if (!v || !spot.current || !box.current || !open) return;
    const c = v.coordsAtPos(a ? a.from : state.selection.from);
    const b = box.current.getBoundingClientRect();
    Object.assign(spot.current.style, { left: `${c.left - b.left}px`, top: `${c.top - b.top}px`, height: `${c.bottom - c.top}px` });
  }, [open, a?.from, state.selection.from]); // eslint-disable-line react-hooks/exhaustive-deps
  const shut = () => view.current?.dispatch(view.current.state.tr.setMeta(asked, null));
  // instead puts something in the place of the sign and of what was typed behind it.
  const instead = (then: (from: number, to: number) => void) => {
    const v = view.current;
    const q = v && asked.getState(v.state);
    if (v && q) then(q.from, q.to);
  };
  const found = a?.sign === "/" ? all.filter((i) => `${i.label} ${i.find ?? ""} ${i.key}`.toLowerCase().includes(a.text.trim().toLowerCase())) : [];

  const tool = (x: Tool) => {
    const name = t(`write.tool.${x.key}`);
    return (
      <button
        key={x.key}
        type="button"
        className="write-tool"
        tabIndex={-1}
        aria-pressed={x.on ?? undefined}
        disabled={disabled || (inCode && x.key !== "picture")}
        aria-label={name}
        title={x.keys ? `${name} (${chord(x.keys)})` : name}
        // The words keep the keyboard and what is picked in them.
        onMouseDown={(e) => e.preventDefault()}
        onClick={x.run}
      >
        <x.icon size={16} />
      </button>
    );
  };
  const count = length.current;
  const near = count > max * 0.8 || full !== null;
  const home = () => view.current?.focus();
  const style = styles[level]!;

  const frame = (
    <div
      ref={box}
      className="write"
      data-large={large || undefined}
      data-invalid={invalid || undefined}
      data-disabled={disabled || undefined}
      style={{ "--rows": rows } as React.CSSProperties}
      onFocus={() => setWithin(true)}
      onBlur={(e) => !e.currentTarget.contains(e.relatedTarget as Node | null) && setWithin(false)}
      // The room under the last line is part of the text.
      onMouseDown={(e) => {
        if (e.target !== slot.current) return;
        e.preventDefault();
        home();
      }}
    >
      {/* Before the tools for the Tab key, and under them on the page. */}
      <div ref={slot} className="write-slot" />
      <div ref={bar} className="write-bar" role="toolbar" aria-label={t("write.tools")} onKeyDown={along}>
        <MoreMenu label={t(`write.style.${level}`)} bare={!named} title={t("write.style")} icon={style.icon} className="write-tool write-style" disabled={disabled || inCode} home={home} actions={styles.map((s) => ({ label: t(`write.style.${s.level}`), icon: s.icon, on: s.level === level, run: toLevel(s.level) }))} />
        <span className="write-gap" />
        {tools.map((x, i) => (x ? shown.has(x.key) && tool(x) : <span key={i} className="write-gap" />))}
        <span className="write-gap" />
        <MoreMenu label={t("write.more")} bare icon={Plus} className="write-tool" disabled={disabled} home={home} actions={more} />
        {!large && (
          <button type="button" className="write-tool ml-auto" tabIndex={-1} aria-label={t("write.large")} title={t("write.large")} onMouseDown={(e) => e.preventDefault()} onClick={() => setLarge(true)}>
            <Maximize2 size={14} />
          </button>
        )}
      </div>
      {within && !disabled && !open && view.current && <Around view={view.current} state={state} box={box} run={run} onLink={link} home={home} />}
      {near && (
        <div className="write-foot" role={full !== null ? "alert" : undefined} data-full={full !== null || undefined}>
          {full !== null ? t("write.full", { n: full.toLocaleString(), max: max.toLocaleString() }) : `${count.toLocaleString()} / ${max.toLocaleString()}`}
        </div>
      )}
      <span ref={spot} className="write-spot" aria-hidden />
      <input
        ref={chooser}
        type="file"
        accept={pictureTypes.join()}
        multiple
        hidden
        tabIndex={-1}
        onChange={(e) => {
          const files = [...(e.target.files ?? [])];
          e.target.value = "";
          void send(files);
        }}
      />
      {a?.sign === "/" && found.length > 0 && (
        <Choices
          by={spot}
          label={t("write.more")}
          words={view.current?.dom}
          keys={now}
          onClose={shut}
          rows={found.map((i) => ({
            key: i.key,
            icon: i.icon,
            label: i.label,
            hint: i.sign,
            run: () =>
              instead((from, to) => {
                const v = view.current!;
                v.dispatch(v.state.tr.delete(from, to));
                i.run();
              }),
          }))}
        />
      )}
      {a?.sign === "@" && (
        <Names text={a.text}>
          {(names, waiting) =>
            names.length > 0 || waiting ? (
              <Choices
                by={spot}
                label={t("write.tool.mention")}
                words={view.current?.dom}
                keys={now}
                onClose={shut}
                waiting={waiting}
                rows={names.map((n) => ({
                  key: n.href,
                  icon: n.icon,
                  label: n.name,
                  hint: n.where,
                  run: () =>
                    instead((from, to) => {
                      const v = view.current!;
                      const tr = v.state.tr.replaceWith(from, to, nodes.mention.create({ href: n.href, text: n.name }));
                      // No space behind it: in Korean the name goes on with what it is in the sentence.
                      v.dispatch(tr.setSelection(TextSelection.create(tr.doc, from + 1)).scrollIntoView());
                      v.focus();
                    }),
                }))}
              />
            ) : null
          }
        </Names>
      )}
      {linking && (
        <LinkBox
          by={spot}
          of={linking}
          onClose={() => {
            setLinking(null);
            home();
          }}
          onDone={(href, text) => {
            setLinking(null);
            run(toLink(href, text))();
          }}
        />
      )}
    </div>
  );
  if (!large) return frame;
  return (
    <>
      <div className="write" data-away="" style={{ "--rows": rows } as React.CSSProperties} />
      <Dialog
        title={label ?? (id && document.getElementById(`${id}-label`)?.firstChild?.textContent) ?? t("write.text")}
        width={1040}
        cross
        onClose={() => setLarge(false)}
        actions={
          <button type="button" className="btn btn-primary" onClick={() => setLarge(false)}>
            {t("write.done")}
          </button>
        }
      >
        {frame}
      </Dialog>
    </>
  );
}

// ---------------------------------------------------------------- the lists

type Row = { key: string; icon: LucideIcon; label: string; hint?: ReactNode; run: () => void };
type Keys = React.RefObject<{ menu: (e: KeyboardEvent) => boolean }>;

// Choices is the list under "/" or "@". The words keep the keyboard, as one goes on typing; the arrows and Enter are the list's.
function Choices({ by, words, label, rows, keys, onClose, waiting }: { by: React.RefObject<HTMLElement | null>; words?: HTMLElement; label: string; rows: Row[]; keys: Keys; onClose: () => void; waiting?: boolean }) {
  const list = useRef<HTMLDivElement>(null);
  const pos = useListPlace(true, onClose, by, list, undefined, true);
  const [lit, setLit] = useState(0);
  const names = rows.map((r) => r.key).join();
  useEffect(() => setLit(0), [names]);
  useEscape(onClose);
  useLayoutEffect(() => {
    const k = keys.current;
    k.menu = (e) => {
      if (e.isComposing || e.keyCode === 229 || e.ctrlKey || e.metaKey || e.altKey) return false;
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        setLit((i) => (rows.length ? (i + (e.key === "ArrowDown" ? 1 : -1) + rows.length) % rows.length : 0));
        return true;
      }
      if ((e.key === "Enter" || e.key === "Tab") && !e.shiftKey && rows[lit]) {
        // Not for the form, which Enter would send.
        e.stopPropagation();
        rows[lit].run();
        return true;
      }
      return false;
    };
    return () => void (k.menu = () => false);
  });
  return (
    <DropPane ref={list} at={pos} by={by} words={words} role="listbox" lit={lit} aria-label={label} min={280} fixed className="write-choices" onMouseDown={(e) => e.preventDefault()}>
      {rows.map((r, i) => (
        <button key={r.key} type="button" role="option" aria-selected={i === lit} tabIndex={-1} className="drop-row" data-active={i === lit || undefined} onMouseMove={() => setLit(i)} onClick={r.run}>
          <r.icon size={14} />
          <span className="min-w-0 flex-1 truncate">{r.label}</span>
          {r.hint && <span className="drop-hint mono">{r.hint}</span>}
        </button>
      ))}
      {waiting && !rows.length && <div className="skeleton m-2 h-4" />}
    </DropPane>
  );
}

function LinkBox({ by, of, onClose, onDone }: { by: React.RefObject<HTMLElement | null>; of: { href: string; text: string; picked: boolean; old: boolean }; onClose: () => void; onDone: (href: string, text?: string) => void }) {
  const { t } = useT();
  const pane = useRef<HTMLDivElement>(null);
  const pos = useListPlace(true, onClose, by, pane, undefined, true);
  const [href, setHref] = useState(of.href);
  const [text, setText] = useState(of.text);
  useEscape(onClose);
  // An address as people type one: without its beginning, or that of a mailbox.
  const typed = href.trim();
  const whole = safeHref(typed) ? typed : /^[^\s@/]+@[^\s@/]+\.[^\s@/]+$/.test(typed) ? `mailto:${typed}` : /^[\w-]+(\.[\w-]+)+([:/?#]\S*)?$/.test(typed) ? `https://${typed}` : "";
  const go = () => whole && onDone(whole, text.trim() || undefined);
  return (
    <DropPane
      ref={pane}
      at={pos}
      by={by}
      role="dialog"
      aria-label={t("write.tool.link")}
      min={320}
      fixed
      className="write-link"
      onKeyDown={(e) => {
        if (e.key !== "Enter" || e.nativeEvent.isComposing) return;
        e.preventDefault();
        e.stopPropagation();
        go();
      }}
    >
      <input className="field" autoFocus value={href} onChange={(e) => setHref(e.target.value)} placeholder="https://" aria-label={t("write.link.address")} inputMode="url" spellCheck={false} />
      {!of.picked && <input className="field" value={text} onChange={(e) => setText(e.target.value)} placeholder={t("write.link.text")} aria-label={t("write.link.text")} />}
      <div className="flex justify-end gap-2">
        {of.old && (
          <button type="button" className="btn btn-sm mr-auto" onClick={() => onDone("")}>
            <Link2Off size={14} /> {t("write.link.off")}
          </button>
        )}
        <button type="button" className="btn btn-sm" onClick={onClose}>
          {t("action.cancel")}
        </button>
        <button type="button" className="btn btn-sm btn-primary" disabled={!whole} onClick={go}>
          {t("action.apply")}
        </button>
      </div>
    </DropPane>
  );
}

// ---------------------------------------------------------------- the tools of what the cursor is in

const langs = ["", "bash", "json", "yaml", "log"];

// inSight is from where to where something inside of this element is seen: the bar over the text is over it too.
function inSight(el: HTMLElement): { top: number; bottom: number } {
  let [top, bottom] = [el.querySelector(".write-bar")?.getBoundingClientRect().bottom ?? 0, window.innerHeight];
  for (let p = el.parentElement; p; p = p.parentElement) {
    if (!/auto|scroll/.test(getComputedStyle(p).overflowY)) continue;
    const r = p.getBoundingClientRect();
    top = Math.max(top, r.top);
    bottom = Math.min(bottom, r.bottom);
  }
  return { top, bottom };
}

// Around is the small bar under a table, a box, code, a picture or a link that the cursor is in, with what can be done to it.
function Around({ view, state, box, run, onLink, home }: { view: EditorView; state: EditorState; box: React.RefObject<HTMLDivElement | null>; run: (c: Command) => () => void; onLink: () => void; home: () => void }) {
  const { t } = useT();
  const pane = useRef<HTMLDivElement>(null);
  const link = linkAt(state);
  const block = around(state, nodes.picture, nodes.table, nodes.code, nodes.callout);
  const kind = link ? "link" : block?.node.type.name;
  const pos = link ? link.from : (block?.pos ?? -1);
  const [at, setAt] = useState<{ left: number; top: number } | null>(null);
  // Escape goes back to the text from here, and does not close what this is in.
  const [inside, setInside] = useState(false);
  useEscape(home, inside);
  useLayoutEffect(() => {
    const place = () => {
      const b = box.current?.getBoundingClientRect();
      const h = pane.current?.offsetHeight ?? 0;
      if (!b || !pane.current || !kind) return setAt(null);
      const dom = link ? null : view.nodeDOM(pos);
      const r = link ? (({ left, top, bottom }) => ({ left, top, bottom, width: 0 }))(view.coordsAtPos(link.from)) : dom instanceof HTMLElement ? dom.getBoundingClientRect() : null;
      if (!r) return setAt(null);
      const w = pane.current.offsetWidth;
      const left = link ? r.left - b.left : r.left - b.left + (Math.min(r.width, b.width) - w) / 2;
      // Under it; over it where there is no room in sight; and of one higher than what is in sight, at the lower edge of that.
      const seen = inSight(box.current!);
      const top = r.bottom + h + 12 <= seen.bottom ? r.bottom + 6 : r.top - h - 6 >= seen.top ? r.top - h - 6 : Math.max(r.top + 6, seen.bottom - h - 8);
      const next = { left: Math.round(Math.max(6, Math.min(left, b.width - w - 6))), top: Math.round(top - b.top) };
      setAt((was) => (was && was.left === next.left && was.top === next.top ? was : next));
    };
    place();
    window.addEventListener("resize", place);
    window.addEventListener("scroll", place, { capture: true, passive: true });
    return () => {
      window.removeEventListener("resize", place);
      window.removeEventListener("scroll", place, { capture: true });
    };
  });
  if (!kind) return null;
  const set = (attrs: Record<string, unknown>) =>
    run((s, d) => {
      if (!block) return false;
      const tr = s.tr.setNodeMarkup(block.pos, undefined, { ...block.node.attrs, ...attrs });
      if (s.selection instanceof NodeSelection) tr.setSelection(NodeSelection.create(tr.doc, block.pos));
      d?.(tr);
      return true;
    });
  const tool = (name: string, Icon: LucideIcon, go: () => void, on?: boolean, danger?: boolean) => (
    <button key={name} type="button" className="write-tool" aria-label={name} title={name} aria-pressed={on} data-danger={danger || undefined} onMouseDown={(e) => e.preventDefault()} onClick={go}>
      <Icon size={14} />
    </button>
  );
  const gap = <span className="write-gap" />;
  const drop = run((s, d) => (block && d?.(s.tr.delete(block.pos, block.pos + block.node.nodeSize).scrollIntoView()), true));
  const side = (align: string | null) =>
    run((s, d) => {
      if (!isInTable(s)) return false;
      // The cell under the cursor says it for its column (setup.ts keeps the rest to the first row).
      const cell = around(s, nodes.cell, nodes.head);
      const table = around(s, nodes.table);
      if (!cell || !table) return setCellAttr("align", align)(s, d);
      const column = s.doc.resolve(cell.pos).index();
      const top = table.node.child(0);
      let p = table.pos + 2;
      for (let i = 0; i < column; i++) p += top.child(i).nodeSize;
      d?.(s.tr.setNodeMarkup(p, undefined, { ...top.child(column).attrs, align }));
      return true;
    });
  const aligned = (around(state, nodes.cell, nodes.head)?.node.attrs.align as string | null) ?? null;
  const pic = kind === "picture" ? (block!.node.attrs as { src: string; alt: string; width: number | null }) : null;
  const inner: Record<string, () => ReactNode> = {
    link: () => (
      <>
        <span className="write-said mono">{link!.href}</span>
        {tool(t("write.link.edit"), Link2, onLink)}
        {tool(t("write.link.open"), ExternalLink, () => window.open(link!.href.startsWith("/") ? addressOf(link!.href) : link!.href, "_blank", "noreferrer"))}
        {tool(t("write.link.off"), Link2Off, run(toLink("")))}
      </>
    ),
    table: () => (
      <>
        {tool(t("write.table.row"), ArrowDownToLine, run(addRowAfter))}
        {tool(t("write.table.column"), ArrowRightToLine, run(addColumnAfter))}
        {gap}
        {tool(t("write.table.left"), AlignLeft, side(null), aligned === null || aligned === "left")}
        {tool(t("write.table.center"), AlignCenter, side("center"), aligned === "center")}
        {tool(t("write.table.right"), AlignRight, side("right"), aligned === "right")}
        {gap}
        {tool(t("write.table.row_off"), Rows3, run(deleteRow), undefined, true)}
        {tool(t("write.table.column_off"), Columns3, run(deleteColumn), undefined, true)}
        {tool(t("write.table.off"), Trash2, run(deleteTable), undefined, true)}
      </>
    ),
    code: () => (
      <>
        <Combo<string> label={t("write.code.of")} value={langs.includes(block!.node.attrs.lang as string) ? (block!.node.attrs.lang as string) : ""} onChange={(lang) => set({ lang })()} options={langs.map((l) => ({ value: l, label: l ? l : t("write.code.plain") }))} />
        {gap}
        {tool(t("write.block.off"), Trash2, drop, undefined, true)}
      </>
    ),
    callout: () => (
      <>
        {calloutIcons.map(([k, icon]) => tool(t(`write.callout.${k}`), icon, run((s, d) => (around(s, nodes.callout)?.node.attrs.kind === k ? true : toCallout(k)(s, d))), block!.node.attrs.kind === k))}
        {gap}
        {tool(t("write.callout.off"), Type, run(outOfBox))}
        {tool(t("write.block.off"), Trash2, drop, undefined, true)}
      </>
    ),
    picture: () => (
      <>
        {[25, 50, 75, 100].map((w) => (
          <button key={w} type="button" className="write-tool write-wide" aria-pressed={(pic!.width ?? 100) === w} onMouseDown={(e) => e.preventDefault()} onClick={set({ width: w === 100 ? null : w })}>
            {w}%
          </button>
        ))}
        {gap}
        <Called key={pic!.src} value={pic!.alt} onDone={(alt) => set({ alt })()} home={home} />
        {gap}
        {tool(t("write.picture.open", { name: pic!.alt || t("write.picture") }), ExternalLink, () => window.open(addressOf(`/api/v1${pic!.src}`), "_blank", "noreferrer"))}
        {tool(t("write.block.off"), Trash2, drop, undefined, true)}
      </>
    ),
  };
  return (
    <div ref={pane} className="write-around" role="toolbar" aria-label={t(`write.around.${kind}`)} onKeyDown={along} onFocus={() => setInside(true)} onBlur={(e) => setInside(e.currentTarget.contains(e.relatedTarget))} style={at ? { left: at.left, top: at.top } : { visibility: "hidden", left: 0, top: 0 }}>
      <Fragment key={kind}>{inner[kind]?.()}</Fragment>
    </div>
  );
}

// Called is what a picture is called, under it and for who cannot see it.
function Called({ value, onDone, home }: { value: string; onDone: (v: string) => void; home: () => void }) {
  const { t } = useT();
  const [text, setText] = useState(value);
  const give = () => text.trim() !== value && onDone(text.trim());
  return (
    <input
      className="write-called"
      value={text}
      maxLength={200}
      placeholder={t("write.picture.name")}
      aria-label={t("write.picture.name")}
      onChange={(e) => setText(e.target.value)}
      onBlur={give}
      onKeyDown={(e) => {
        if (e.key !== "Enter" || e.nativeEvent.isComposing) return;
        e.preventDefault();
        e.stopPropagation();
        give();
        home();
      }}
    />
  );
}
