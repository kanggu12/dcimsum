import { describe, expect, it } from "vitest";
import { WHOLE, below, isOf, treeRows, wiresOf, type Level, type Node } from "./tree";

const node = (level: Level, id: number, parent: number | null, more: Partial<Node> = {}): Node => ({ level, id, name: `${level}-${id}`, parent_id: parent, load_w: 0, rated_w: 1000, known: true, measured: false, devices: 0, read: 0, ...more }) as Node;

// chain is panels of one source, each with some circuits and a PDU on each of them.
function chain(panels: number, circuits: number): Node[] {
  const out = [node("source", 1, null)];
  for (let p = 1; p <= panels; p++) {
    out.push(node("panel", p, 1));
    for (let c = 0; c < circuits; c++) {
      const id = p * 1000 + c;
      out.push(node("circuit", id, p), node("pdu", id, id));
    }
  }
  return out.sort((a, b) => ["source", "panel", "circuit", "pdu"].indexOf(a.level) - ["source", "panel", "circuit", "pdu"].indexOf(b.level));
}
const keys = (nodes: Node[], o = {}) => treeRows(nodes, o).rows.map((r) => r.key);

describe("the tree of the power chain", () => {
  it("draws a small one whole, each part under the one above it", () => {
    const small = chain(2, 2);
    // The one PDU of a circuit stands in its row.
    expect(keys(small)).toEqual(["source:1", "panel:1", "circuit:1000", "circuit:1001", "panel:2", "circuit:2000", "circuit:2001"]);
    expect(treeRows(small).rows.map((r) => r.pdu?.id ?? 0)).toEqual([0, 0, 1000, 1001, 0, 2000, 2001]);
    // Two of them have a row each, and so has one that is in another state than its circuit.
    expect(keys([...small, node("pdu", 9, 1000)]).slice(2, 5)).toEqual(["circuit:1000", "pdu:1000", "pdu:9"]);
    small.find((n) => n.level === "pdu" && n.id === 2001)!.worst_w = 1100;
    expect(keys(small).slice(-2)).toEqual(["circuit:2001", "pdu:2001"]);
    expect(treeRows(small).rows.every((r) => !r.foldable && !r.hidden)).toBe(true);
  });
  it("folds the panels of a large one, and says what is in them", () => {
    const large = chain(4, 40);
    large.find((n) => n.level === "circuit" && n.id === 2003)!.load_w = 1200;
    large.find((n) => n.level === "pdu" && n.id === 2005)!.worst_w = 1100;
    expect(large.length).toBeGreaterThan(WHOLE);
    const t = treeRows(large);
    expect(t.rows.map((r) => r.key)).toEqual(["source:1", "panel:1", "panel:2", "panel:3", "panel:4"]);
    expect(t.rows[2]).toMatchObject({ foldable: true, hidden: { circuit: 40, pdu: 40, over: 1, would: 1 } });
    // One opened by hand shows its circuits, with their PDUs; one folded by hand stays folded.
    expect(keys(large, { folds: new Map([["panel:3", true]]) }).length).toBe(5 + 40);
    expect(keys(large, { folds: new Map([["source:1", false]]) })).toEqual(["source:1"]);
  });
  it("opens what stands over a part that is pointed at", () => {
    const large = chain(4, 40);
    const at = treeRows(large, { reach: ["pdu:3007"] }).rows;
    expect(at.filter((r) => isOf(r, "pdu:3007")).map((r) => r.key)).toEqual(["circuit:3007"]);
    expect(at.length).toBe(5 + 40);
    expect(keys(large, { reach: ["pdu:99"] }).length).toBe(5);
  });
  it("shows the parts in trouble alone, with what is above them", () => {
    const large = chain(4, 40);
    large.find((n) => n.level === "pdu" && n.id === 2005)!.worst_w = 1100;
    expect(keys(large, { only: true })).toEqual(["source:1", "panel:2", "circuit:2005", "pdu:2005"]);
  });
  it("puts what lacks the part above it in a group of its own", () => {
    const t = treeRows([node("panel", 1, null), node("circuit", 1, 1), node("pdu", 5, null), node("panel", 2, 77)]);
    expect(t.rows).toEqual([]);
    expect(t.loosePanels.map((r) => r.key)).toEqual(["panel:1", "circuit:1", "panel:2"]);
    expect(t.loosePDUs.map((r) => r.key)).toEqual(["pdu:5"]);
  });
  it("finds what goes with a part", () => {
    expect([...below(chain(2, 1), "panel", 1)]).toEqual(["panel:1", "circuit:1000", "pdu:1000"]);
  });
});

describe("the lines of the tree", () => {
  const drawn = (...depths: number[]) => wiresOf(depths.map((depth) => ({ depth }))).map((w) => (w ? `${w.through.join("")}${w.on ? "+" : "."}` : ""));
  it("go on to the next part under the same one, and end at the last", () => {
    // A source with two panels, the first with two circuits and a PDU on each.
    expect(drawn(0, 1, 2, 3, 2, 3, 1, 2, 3)).toEqual(["", "+", "1+", "12.", "1.", "1.", ".", ".", "."]);
  });
  it("stop where the next source begins", () => {
    expect(drawn(0, 1, 0, 1, 1)).toEqual(["", ".", "", "+", "."]);
  });
  it("hang from nothing where nothing stands over them", () => {
    expect(drawn(1, 2, 2, 1, 2)).toEqual(["", "+", ".", "", "."]);
  });
});
