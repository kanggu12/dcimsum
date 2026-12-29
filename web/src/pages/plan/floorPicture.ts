// The floor of a room seen from straight above, for the hall that is drawn with light on it
// (hall.ts): the corners of its tiles, the air in front of the racks, the areas, doors, arrows and
// words, and the dark under what stands on it. It is the drawing without what stands, laid on the
// floor as a picture.
import type { S } from "../../api/client";
import type { Item, TextSize } from "../../lib/draft";
import { doorWord, footprint, type Pos } from "../../lib/floor";
import type { Look } from "./paint";

// How tall words on the floor are, in millimetres.
const words: Record<TextSize, number> = { small: 190, normal: 250, large: 360, huge: 540 };

export function floorPicture({
  room,
  items,
  posOf,
  looks,
  flipped,
  colour,
  font,
  word,
}: {
  room: S["Room"];
  items: Item[];
  posOf: (i: Item) => Pos;
  looks: Map<number, Look>;
  // flipped is for an eye on the far side of the room: the words are then turned half round.
  flipped: boolean;
  colour: (css: string, rack?: boolean) => string;
  font: string;
  word: (i: Item) => string;
}): HTMLCanvasElement {
  const [W, D] = [room.width_mm, room.depth_mm];
  // Five millimetres to a point, and no more points than any graphics card takes.
  const s = Math.min(0.2, 4096 / Math.max(W, D));
  const el = document.createElement("canvas");
  el.width = Math.max(1, Math.round(W * s));
  el.height = Math.max(1, Math.round(D * s));
  const c = el.getContext("2d")!;
  c.scale(el.width / W, el.height / D);
  c.fillStyle = colour("var(--floor)");
  c.fillRect(0, 0, W, D);

  // Where four tiles meet, as on the drawing; in a big hall every other one, or fewer.
  const tile = room.tile_mm || 600;
  const step = tile * Math.max(1, Math.ceil(Math.max(W, D) / tile / 80));
  c.strokeStyle = colour("color-mix(in oklab, var(--ink) 26%, var(--floor))");
  c.lineWidth = Math.max(10, 1.2 / s);
  c.beginPath();
  for (let x = step; x < W; x += step)
    for (let y = step; y < D; y += step) {
      c.moveTo(x - 55, y);
      c.lineTo(x + 55, y);
      c.moveTo(x, y - 55);
      c.lineTo(x, y + 55);
    }
  c.stroke();

  // turned draws in a thing's own frame, its middle at the origin.
  const turned = (i: Item, draw: (w: number, d: number) => void) => {
    const p = posOf(i);
    const f = footprint(p, i.size);
    c.save();
    c.translate(f.x + f.w / 2, f.y + f.d / 2);
    c.rotate((p.rotation * Math.PI) / 180);
    draw(i.size.w, i.size.d);
    c.restore();
  };

  for (const i of items) {
    const kind = i.obj?.kind;
    if (kind === "zone")
      turned(i, (w, d) => {
        c.fillStyle = colour("color-mix(in oklab, var(--ink-3) 11%, transparent)");
        c.fillRect(-w / 2, -d / 2, w, d);
        c.strokeStyle = colour("var(--ink-3)");
        c.lineWidth = 14;
        c.setLineDash([110, 80]);
        c.strokeRect(-w / 2, -d / 2, w, d);
        c.setLineDash([]);
      });
    if (kind === "tile")
      turned(i, (w, d) => {
        c.fillStyle = colour("var(--block)");
        c.fillRect(-w / 2, -d / 2, w, d);
        c.fillStyle = colour("var(--ink-3)");
        for (let x = -w / 2 + 60; x <= w / 2 - 40; x += 75) for (let y = -d / 2 + 60; y <= d / 2 - 40; y += 75) c.fillRect(x - 13, y - 13, 26, 26);
      });
    // The air at the racks' fronts, in the colour of its degrees (Drawing.tsx).
    const look = i.rack ? looks.get(i.id) : undefined;
    if (look?.heat && look.tint)
      turned(i, (w, d) => {
        c.fillStyle = colour(look.tint!, true);
        [0.5, 0.3, 0.14].forEach((a, k) => {
          c.globalAlpha = a;
          c.fillRect(-w / 2, d / 2 + 300 * k, w, 300);
        });
        c.globalAlpha = 1;
      });
    if (kind === "door")
      turned(i, (w, d) => {
        const r = Math.min(w, d);
        c.strokeStyle = colour("var(--ink-3)");
        c.lineWidth = 16;
        c.beginPath();
        c.moveTo(-w / 2, d / 2);
        c.lineTo(-w / 2, d / 2 - r);
        c.arc(-w / 2, d / 2, r, -Math.PI / 2, 0);
        c.stroke();
      });
    if (kind === "arrow")
      turned(i, (w, d) => {
        const [l, half] = [w / 2, d / 2];
        const head = Math.min(l, half * 1.6);
        const n = half * 0.35;
        c.fillStyle = colour("var(--ink-3)");
        c.beginPath();
        for (const [x, y] of [[-l, -n], [l - head, -n], [l - head, -half], [l, 0], [l - head, half], [l - head, n], [-l, n]] as const) c.lineTo(x, y);
        c.fill();
      });
  }

  // The dark in the corner between the floor and what stands on it, which a lamp alone leaves out.
  c.save();
  c.shadowColor = "rgb(0 0 0 / 0.55)";
  c.shadowBlur = 260 * s;
  c.fillStyle = "#000";
  for (const i of items) {
    if (i.obj && ["zone", "tile", "door", "arrow", "label", "tray"].includes(i.obj.kind)) continue;
    if (i.rack && looks.get(i.id)?.dashed) continue;
    const f = footprint(posOf(i), i.size);
    c.fillRect(f.x, f.y, f.w, f.d);
  }
  c.restore();

  // The words last, upright for the eye.
  c.textAlign = "center";
  c.textBaseline = "middle";
  for (const i of items) {
    const kind = i.obj?.kind;
    if (kind !== "label" && kind !== "door" && kind !== "tile" && kind !== "arrow") continue;
    const text = word(i);
    if (!text) continue;
    const f = footprint(posOf(i), i.size);
    const write = (px: number) => (c.font = `${kind === "label" ? 600 : 400} ${px}px ${font}`);
    write(kind === "label" ? words[i.obj!.text_size ?? "normal"] : 170);
    // A door's stands on the floor its leaf swings over, smaller where that is narrow: in the middle it lay on the arc.
    let off: { x: number; y: number } | null = { x: 0, y: 0 };
    if (kind === "door")
      for (const px of [170, 140, 115]) {
        write(px);
        off = doorWord(i.size, posOf(i).rotation, 16, c.measureText(text).width, px * 0.75);
        if (off) break;
      }
    if (!off) continue;
    c.save();
    c.translate(f.x + f.w / 2 + off.x, f.y + f.d / 2 + off.y);
    if (flipped) c.rotate(Math.PI);
    c.fillStyle = colour("var(--ink-2)");
    c.fillText(text, 0, 0);
    c.restore();
  }
  return el;
}
