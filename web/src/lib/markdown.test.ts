import { describe, expect, it } from "vitest";
import { boxes, joined, plain, read, readWords, safeHref, ticked, write, type Block, type Callout, type Mark, type Run } from "./markdown";

const text = (s: string, ...marks: Mark[]): Run => ({ text: s, marks });
const para = (...runs: Run[]): Block => ({ is: "text", runs });
const link = (s: string, href: string, ...marks: Mark[]): Run => ({ text: s, marks, href });

describe("words", () => {
  it("has marks between signs", () => {
    expect(readWords("a **b** *c* ~~d~~ `e`")).toEqual([text("a "), text("b", "strong"), text(" "), text("c", "em"), text(" "), text("d", "strike"), text(" "), text("e", "code")]);
    expect(readWords("***both***")).toEqual([text("both", "strong", "em")]);
    expect(readWords("**a *b* c**")).toEqual([text("a ", "strong"), text("b", "strong", "em"), text(" c", "strong")]);
    expect(readWords("__a__ _b_")).toEqual([text("a", "strong"), text(" "), text("b", "em")]);
  });
  it("goes on in Korean right after a sign", () => {
    expect(readWords('**"전원"**은 `cn017`에서')).toEqual([text('"전원"', "strong"), text("은 "), text("cn017", "code"), text("에서")]);
  });
  it("leaves what means nothing", () => {
    for (const s of ["rack_a_2 and node_b_3", "2 * 3 * 4", "a * b", "~5 min", "~/data and ~root", "SSD*4, RAM*8 and 5*3*2", "*.log and *.tmp", "/var/log/*/*.gz", "10.0.*.*", "D:\\data\\_old\\*.log", "\\\\nas\\iso\\*", "CORP\\svc\\_backup", "장비*3, 케이블*2", "50% ~ 60%", "**", "a ** b", "`", "x[3]", "[a]", "[](/devices/1)", "!", "C:\\temp\\logs", "\\\\server\\share", "5 < 6 > 4", "<b>no</b>", "&amp;"]) expect(readWords(s), s).toEqual([text(s)]);
  });
  it("takes the meaning from a sign with a backslash", () => {
    expect(readWords("\\*a\\* \\[b\\]")).toEqual([text("*a* [b]")]);
    expect(readWords("\\\\*a*")).toEqual([text("\\"), text("a", "em")]);
  });
  it("leans a whole word where it cannot lean a part of one", () => {
    const some = [text("a rack"), text("mount", "em"), text("ed one")];
    expect(readWords(write([para(...some)]))).toEqual([text("a "), text("rackmount", "em"), text("ed one")]);
    // The other marks stay where they are, in a word too.
    for (const m of ["strong", "strike", "code"] as Mark[]) {
      const in_ = [text("rack"), text("mount", m), text("ed")];
      expect(readWords(write([para(...in_)])), m).toEqual(in_);
    }
    expect(readWords("(*a*) *b*는 *c*")).toEqual([text("("), text("a", "em"), text(") "), text("b", "em"), text("는 "), text("c", "em")]);
  });
  it("links what is an address", () => {
    expect(readWords("see https://example.net/a_b_c?x=1.")).toEqual([text("see "), link("https://example.net/a_b_c?x=1", "https://example.net/a_b_c?x=1"), text(".")]);
    expect(readWords("(https://example.net/a(b))")).toEqual([text("("), link("https://example.net/a(b)", "https://example.net/a(b)"), text(")")]);
    expect(readWords("https://example.net/x에서")).toEqual([link("https://example.net/x", "https://example.net/x"), text("에서")]);
    expect(readWords("[the **rack**](/racks/4)")).toEqual([link("the ", "/racks/4"), link("rack", "/racks/4", "strong")]);
    expect(readWords('[a](https://e.net "t")')).toEqual([link("a", "https://e.net")]);
    expect(readWords("![far](https://e.net/x.png)")).toEqual([link("far", "https://e.net/x.png")]);
  });
  it("leads nowhere that it should not", () => {
    for (const s of ["javascript:alert(1)", "data:text/html,x", "//evil.net", "/\\evil.net", "vbscript:x", " https://e.net", "file:///etc/passwd", "JaVaScRiPt:x"]) expect(safeHref(s), s).toBe(false);
    for (const s of ["https://e.net", "http://10.0.0.1/", "mailto:a@e.net", "tel:+82 2 123", "/devices/3", "/"]) expect(safeHref(s), s).toBe(true);
    expect(readWords("[a](javascript:alert(1))")).toEqual([text("[a](javascript:alert(1))")]);
  });
});

describe("blocks", () => {
  it("reads each of them", () => {
    const s = `# One
## Two

Some words
on two lines

- a
- b
  1. c
  2. d
- [ ] to do
- [x] done

> said

> [!WARNING]
> careful
> - with this

\`\`\`sh
df -h
  # room
\`\`\`

| a | b |
| --- | ---: |
| 1 | **2** |
| x \\| y | l<br>m |

---

![The back](/pictures/1280x720-abcdefgh12345678#w50)`;
    const tree = read(s);
    expect(tree.map((b) => b.is)).toEqual(["heading", "heading", "text", "list", "quote", "callout", "code", "table", "rule", "picture"]);
    expect(tree[2]).toEqual(para(text("Some words\non two lines")));
    const list = tree[3] as Extract<Block, { is: "list" }>;
    expect(list.items.map((i) => i.checked)).toEqual([null, null, false, true]);
    expect(list.items[1]!.blocks).toEqual([para(text("b")), { is: "list", ordered: true, start: 1, items: [{ checked: null, blocks: [para(text("c"))] }, { checked: null, blocks: [para(text("d"))] }] }]);
    expect(tree[5]).toMatchObject({ kind: "warning", blocks: [para(text("careful")), { is: "list" }] });
    // The name of a file after the language, and a cell past those of the head.
    expect(read("```yaml title=a.yml\nx: 1\n```\n\n| a |\n| --- |\n| 1 | 2 |")).toMatchObject([{ is: "code", text: "x: 1" }, { is: "table", head: [[text("a")], []], rows: [[[text("1")], [text("2")]]] }]);
    expect(tree[6]).toEqual({ is: "code", lang: "sh", text: "df -h\n  # room" });
    expect(tree[7]).toMatchObject({ align: [null, "right"], rows: [[[text("1")], [text("2", "strong")]], [[text("x | y")], [text("l\nm")]]] });
    expect(tree[9]).toEqual({ is: "picture", src: "/pictures/1280x720-abcdefgh12345678", alt: "The back", width: 50 });
    expect(boxes(tree)).toEqual([false, true]);
    expect(read(write(tree))).toEqual(tree);
  });

  it("keeps a note from before as it was", () => {
    // Each of these is the same after it was read and written.
    for (const s of [
      "Serial on the left side\nKeys at the desk",
      "eth0  10.0.0.1\n  vlan 10\n  mtu 9000",
      "2027. 1. 3 점검함\n2027. 1. 4 교체함",
      "a\n\n\n\nb",
      "#3 rack, #4 rack",
      "1) not\nthis",
      "-5 C to 40 C",
      "path \\\\nas\\images\\old.iso", "C:\\.config\\-x",
      "a|b",
      "*.log",
      "cost: 5 * 3",
      "한 줄\n두 줄",
      "Feed A\n+ Feed B\n+ UPS",
      "PSU 1\n - swapped\n - tested\nPSU 2",
      "교체 내역\n   1. 전원\n   2. 팬",
      "D:\\data\\_old\\*.log\nSSD*4, RAM*8",
    ]) {
      const tree = read(s);
      expect(write(tree), s).toBe(s === "1) not\nthis" ? "1. not\n\nthis" : s);
      expect(read(write(tree)), s).toEqual(tree);
    }
  });

  it("does not count days as items", () => {
    const tree = read("12. 30 checked\n12. 31 replaced");
    expect(tree).toHaveLength(2);
    expect(tree).toMatchObject([{ start: 12, items: [{}] }, { start: 12, items: [{}] }]);
    expect(read(write(tree))).toEqual(tree);
    expect(read("1. a\n1. b\n1. c")).toMatchObject([{ items: [{}, {}, {}] }]);
    expect(read("3. a\n4. b")).toMatchObject([{ start: 3, items: [{}, {}] }]);
  });

  it("puts a backslash only where it is needed", () => {
    expect(write([para(text("# no heading"))])).toBe("\\# no heading");
    expect(write([para(text("- no list\n- of two"))])).toBe("\\- no list\n\\- of two");
    expect(write([para(text("1. no list"))])).toBe("1\\. no list");
    expect(write([para(text("> no quote"))])).toBe("\\> no quote");
    expect(write([para(text("a *b* c"))])).toBe("a \\*b\\* c");
    expect(write([para(text("| a | b |\n| --- | --- |"))])).toMatch(/\\/);
    expect(write([para(text("5 * 3 = 15 [x]"))])).toBe("5 * 3 = 15 [x]");
    expect(write([{ is: "list", ordered: false, start: 1, items: [{ checked: null, blocks: [para(text("[ ] words"))] }] }])).toBe("- \\[ ] words");
  });

  it("ends a list where words stand below it", () => {
    expect(read("- a\nb")).toEqual([{ is: "list", ordered: false, start: 1, items: [{ checked: null, blocks: [para(text("a"))] }] }, para(text("b"))]);
    expect(read("- a\n  b")).toMatchObject([{ items: [{ blocks: [para(text("a\nb"))] }] }]);
    expect(read("- a\n\n  b")).toMatchObject([{ items: [{ blocks: [para(text("a")), para(text("b"))] }] }]);
  });

  it("says it in one line", () => {
    expect(plain("# Power\n\n- **A** feed\n- B feed\n\n```\nx\ny\n```")).toBe("Power A feed B feed x y");
    expect(plain("a".repeat(50), 10)).toBe("a".repeat(9) + "…");
    expect(plain(null)).toBe("");
  });

  it("ticks one box and leaves the rest as it is", () => {
    const s = "* [ ] a\n* [x] b\n\n```\n- [ ] code\n```\n\n> - [ ] c\n>   1. [ ] d\n\n- \\[ ] e\n-  __f__";
    expect(boxes(read(s))).toEqual([false, true, false, false]);
    expect(ticked(s, 0)).toBe(s.replace("[ ] a", "[x] a"));
    expect(ticked(s, 1)).toBe(s.replace("[x] b", "[ ] b"));
    expect(ticked(s, 2)).toBe(s.replace("[ ] c\n", "[x] c\n"));
    expect(ticked(s, 3)).toBe(s.replace("[ ] d", "[x] d"));
    expect(ticked(s, 4)).toBe(s);
    // Two on one line, and many of them at once.
    expect(ticked("- [ ] - [ ] u\n- [ ] v", 1)).toBe("- [ ] - [x] u\n- [ ] v");
    const many = "- [ ] a\n".repeat(1200);
    const from = performance.now();
    expect(ticked(many, 1199)).toBe(many.slice(0, -5) + "x] a\n");
    expect(performance.now() - from).toBeLessThan(1000);
    // As a tool on Windows writes it.
    expect(ticked("- [ ] a\r\n- [ ]\r\n- [x] c\r\n", 1)).toBe("- [ ] a\r\n- [x]\r\n- [x] c\r\n");
  });

  it("is quick with a text that means to keep it busy", () => {
    const from = performance.now();
    for (const s of ["*".repeat(10_000), "[".repeat(10_000), "*a ".repeat(3300), "`a".repeat(5000), "> ".repeat(5000), "- ".repeat(5000) + "x", "a*b_c~~".repeat(1400), "[a](".repeat(2500), "|".repeat(5000) + "\n" + "|-".repeat(5000), "\\".repeat(10_000)]) {
      const tree = read(s);
      write(tree);
      plain(s);
    }
    expect(performance.now() - from).toBeLessThan(6000);
  });
});

// A small generator of numbers that are the same each time.
function dice(seed: number) {
  let a = seed;
  return (n: number) => {
    a = (a + 0x6d2b79f5) | 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) % n;
  };
}

describe("there and back", () => {
  const bits = ["rack", "cn017", "전원", "은 ", "*", "**", "_", "~~", "`", "``", "[", "]", "(", ")", "!", "#", "# ", "- ", "1. ", "1) ", "> ", "|", "\\", "\\\\", " ", "  ", "---", "```", "[ ] ", "[x] ", "[!NOTE]", "https://e.net/a_b", "<br>", "12. 30", ".", ":", "a", "b"];

  it("never changes a word of any text", () => {
    const d = dice(7);
    for (let n = 0; n < 6000; n++) {
      let s = "";
      for (let k = 1 + d(12); k > 0; k--) s += d(6) === 0 ? "\n" : bits[d(bits.length)];
      const tree = read(s);
      const out = write(tree);
      // Written once it stays as it is, and says what it said.
      expect(read(out), JSON.stringify([s, out])).toEqual(JSON.parse(JSON.stringify(read(write(read(out))))));
      expect(plain(out, 5000), JSON.stringify([s, out])).toBe(plain(s, 5000));
    }
  });

  // What the editor can make of words: marks anywhere, signs in the words, lists in lists.
  const marks: Mark[] = ["strong", "em", "strike", "code"];
  const doc = (d: (n: number) => number, wild: boolean) => {
    const runs = (lines: boolean): Run[] => {
      const out: Run[] = [];
      for (let k = 1 + d(4); k > 0; k--) {
        const word = wild ? Array.from({ length: 1 + d(4) }, () => bits[d(bits.length)]).join("") : ["feed A", "한국어 글", "cn017", "x_1", "(b)", "5 * 3"][d(6)]!;
        const r: Run = { text: word + (wild ? "" : " "), marks: marks.filter(() => d(4) === 0) };
        if (d(7) === 0) r.href = ["https://e.net/a", "/devices/7", "https://e.net/a_(b)"][d(3)]!;
        out.push(r);
        // Where words are words, what leans begins one: from the middle of a word it would be widened to all of it.
        if (lines && d(6) === 0) out.push({ text: wild ? "\nz" : "\nz ", marks: [] });
      }
      return out;
    };
    const blocks = (deep: number): Block[] =>
      Array.from({ length: 1 + d(3) }, (): Block => {
        switch (d(deep > 2 ? 3 : 9)) {
          case 3:
          case 4:
            return { is: "list", ordered: d(2) === 0, start: d(3) === 0 ? 1 + d(20) : 1, items: Array.from({ length: 1 + d(3) }, () => ({ checked: d(3) === 0 ? d(2) === 0 : null, blocks: [para(...runs(true)), ...(d(3) === 0 ? blocks(deep + 1) : [])] })) };
          case 5:
            return { is: "quote", blocks: blocks(deep + 1) };
          case 6:
            return { is: "callout", kind: (["note", "tip", "warning", "caution"] as Callout[])[d(4)]!, blocks: blocks(deep + 1) };
          case 7:
            return { is: "table", align: [null, "right"], head: [runs(false), runs(false)], rows: Array.from({ length: d(3) }, () => [runs(true), runs(true)]) };
          case 8:
            return { is: "code", lang: ["", "sh"][d(2)]!, text: ["df -h", "a\n  b\n\n```\nc", "", "> x"][d(4)]! };
          case 2:
            return { is: "heading", level: (1 + d(3)) as 1 | 2 | 3, runs: runs(false) };
          default:
            return para(...runs(true));
        }
      });
    return blocks(0);
  };
  // What a tree says, letter by letter and without the room between; look is with the marks and what stands around it.
  const room = (x: string) => x.replace(/\s+/g, "");
  const said = (bs: Block[], look: boolean): string =>
    bs
      .map((b): string => {
        const r = (x: Run[]) => (look ? joined(x.map((y) => ({ ...y, text: room(y.text) }))).map((y) => `${y.href ?? ""}<${y.marks.join()}>${y.text}`).join("") : room(x.map((y) => y.text).join("")));
        switch (b.is) {
          case "text":
          case "heading":
            return r(b.runs) && (look ? (b.is === "text" ? "P" : `H${b.level}`) : "") + r(b.runs);
          case "code":
            return (look ? `C${b.lang}` : "") + b.text;
          case "quote":
          case "callout":
            return look ? `${b.is}(${said(b.blocks, look)})` : said(b.blocks, look);
          case "list":
            return b.items.filter((i) => i.checked !== null || said(i.blocks, false)).map((i) => (look ? `-${i.checked}` : "") + said(i.blocks, look)).join("");
          case "table":
            return [b.head, ...b.rows].map((x) => x.map(r).join(look ? "|" : "")).join("");
          default:
            return "";
        }
      })
      .join("");

  it("keeps every word of what the editor made, whatever stands in it", () => {
    const d = dice(11);
    for (let n = 0; n < 4000; n++) {
      const tree = doc(d, true);
      const out = write(tree);
      const back = read(out);
      expect(said(back, false), JSON.stringify([tree, out])).toBe(said(tree, false));
      expect(said(read(write(back)), true), out).toBe(said(back, true));
    }
  });

  it("keeps how it looks too, where words are words", () => {
    const d = dice(23);
    let other = 0;
    for (let n = 0; n < 4000; n++) {
      const tree = doc(d, false);
      if (said(read(write(tree)), true) !== said(tree, true)) other++;
    }
    // Two kinds of marks that meet inside of a word, and not at its end, cannot always be said; the words stay.
    expect(other).toBeLessThan(12);
  });
});
