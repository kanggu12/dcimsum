import { EditorState, TextSelection } from "prosemirror-state";
import { describe, expect, it } from "vitest";
import { docOf, textOf, textOfSlice } from "./convert";
import { schema } from "./schema";
import { linkAt, moved, plugins, put, tableOf, toBlock, toCallout, toLink, toList, toQuote, withEnd } from "./setup";

const begin = (text: string, at?: number) => {
  const doc = withEnd(docOf(text));
  const s = EditorState.create({ doc, plugins });
  return s.apply(s.tr.setSelection(at === undefined ? TextSelection.atEnd(doc) : TextSelection.near(doc.resolve(at))));
};
// done is the state after a command.
const done = (s: EditorState, c: (s: EditorState, d: (tr: EditorState["tr"]) => void) => boolean) => {
  let next = s;
  expect(c(s, (tr) => (next = s.apply(tr)))).toBe(true);
  return next;
};

describe("a text in the editor", () => {
  const whole = [
    "## What was seen",
    "",
    "The **fan** of [cn017](/devices/23) ran *slow*, see `ipmitool sdr` and [the log](https://example.com/a_b).",
    "Line two.",
    "",
    "- one",
    "  - under it",
    "- two",
    "",
    "1. first",
    "2. second",
    "",
    "- [x] power off",
    "- [ ] swap",
    "",
    "> [!WARNING]",
    "> Two people.",
    "",
    "> said",
    "",
    "```bash",
    "systemctl status x",
    "```",
    "",
    "| Name | Watts |",
    "| --- | ---: |",
    "| a | 1 |",
    "",
    "![the rack](/pictures/1280x720-abcdefgh12345678#w50)",
    "",
    "---",
    "",
    "end",
  ].join("\n");

  it("comes out as it went in", () => {
    expect(textOf(docOf(whole))).toBe(whole);
    docOf(whole).check();
  });

  it("names a thing of the app as one", () => {
    const names: string[] = [];
    docOf(whole).descendants((n) => void (n.type === schema.nodes.mention && names.push(`${n.attrs.text} ${n.attrs.href}`)));
    expect(names).toEqual(["cn017 /devices/23"]);
  });

  it("has a place to go on under a table, which is not stored", () => {
    const t = "| a |\n| --- |\n| b |";
    const doc = withEnd(docOf(t));
    expect(doc.lastChild!.type.name).toBe("para");
    expect(textOf(doc)).toBe(t);
  });

  it("is copied as words, or as Markdown where it is more than that", () => {
    const doc = docOf("The **fan** of [cn017](/devices/23)\n\n- a\n- b");
    expect(textOfSlice(doc.slice(1, 9, true))).toBe("The fan ");
    expect(textOfSlice(doc.slice(1, doc.content.size - 3, true))).toBe("The **fan** of [cn017](/devices/23)\n\n- a\n- b");
  });

  it("makes a heading of a line, and words of it again", () => {
    const s = done(begin("a title"), toBlock(schema.nodes.heading, { level: 2 }));
    expect(textOf(s.doc)).toBe("## a title");
    expect(textOf(done(s, toBlock(schema.nodes.heading, { level: 2 })).doc)).toBe("a title");
  });

  it("goes from one kind of a list to another as a whole", () => {
    let s = done(begin("- a\n- b", 4), toList("check"));
    expect(textOf(s.doc)).toBe("- [ ] a\n- [ ] b");
    s = done(s, toList("numbers"));
    expect(textOf(s.doc)).toBe("1. a\n2. b");
    s = done(s, toList("list"));
    expect(textOf(s.doc)).toBe("- a\n- b");
  });

  it("puts a box and a quote around words, and takes them off", () => {
    let s = done(begin("mind the gap"), toCallout("warning"));
    expect(textOf(s.doc)).toBe("> [!WARNING]\n> mind the gap");
    s = done(s, toCallout("note"));
    expect(textOf(s.doc)).toBe("> [!NOTE]\n> mind the gap");
    expect(textOf(done(s, toCallout("note")).doc)).toBe("mind the gap");
    s = done(begin("mind"), toQuote);
    expect(textOf(s.doc)).toBe("> mind");
    expect(textOf(done(s, toQuote).doc)).toBe("mind");
  });

  it("puts a table below the words, and in the place of an empty line", () => {
    let s = begin("words");
    s = s.apply(put(s, tableOf(2, 2)));
    expect(textOf(s.doc)).toBe("words\n\n|  |  |\n| --- | --- |\n|  |  |");
    s = begin("");
    s = s.apply(put(s, tableOf(2, 1)));
    expect(s.doc.childCount).toBe(2);
    // The next thing that is put goes below the table, and not into its cell.
    s = s.apply(put(s, schema.nodes.rule.create()));
    expect(s.doc.child(1).type.name).toBe("rule");
  });

  it("links what is picked, and finds the link one is in", () => {
    let s = begin("see the log now");
    s = s.apply(s.tr.setSelection(TextSelection.create(s.doc, 5, 12)));
    s = done(s, toLink("https://example.com"));
    expect(textOf(s.doc)).toBe("see [the log](https://example.com) now");
    s = s.apply(s.tr.setSelection(TextSelection.create(s.doc, 8)));
    expect(linkAt(s)).toEqual({ from: 5, to: 12, href: "https://example.com", text: "the log" });
    expect(textOf(done(s, toLink("")).doc)).toBe("see the log now");
    expect(toLink("javascript:alert(1)")(s, () => {})).toBe(false);
  });

  it("moves a block and an item past its neighbour", () => {
    expect(textOf(done(begin("a\n\nb", 1), moved(1)).doc)).toBe("b\n\na");
    expect(textOf(done(begin("- a\n- b\n- c", 8), moved(-1)).doc)).toBe("- b\n- a\n- c");
    expect(moved(-1)(begin("a", 1))).toBe(false);
  });
});
