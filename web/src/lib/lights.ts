// The moment a device is read, a light passes over it once wherever it is drawn: on the wall of racks, in its rack, on
// the plan, among the machines of monitoring. It is a white light over the colour that the cell has, and moves by its
// transform alone, on a layer over the drawing, so that nothing of the drawing is drawn anew for it.
import { calm } from "./motion";
import { onRead } from "./reads";

// Cell is where a device is drawn, in pixels of the layer; turn is by how many degrees, about its middle.
export type Cell = { x: number; y: number; w: number; h: number; turn?: number };
type Place = { sky: HTMLElement; find: (id: number) => Cell | null };
const places = new Set<Place>();

// So many at a time: of more, a part from all over.
const MOST = 16;
const LASTS = 600;
// Reads come in bunches: those of so many ms are looked at together, and lit one after the other.
const GATHER = 60;
const APART = 45;

// sampled is n of a list, from all over it.
export function sampled<T>(list: readonly T[], n: number): T[] {
  if (list.length <= n) return [...list];
  return Array.from({ length: Math.max(0, n) }, (_, i) => list[Math.floor(((i + 0.5) * list.length) / n)]!);
}

let waiting = new Set<number>();
let timer = 0;
let lit = 0;

function light() {
  timer = 0;
  const ids = [...waiting];
  waiting = new Set();
  if (calm() || document.hidden || !places.size) return;
  const free = MOST - lit;
  if (free <= 0) return;
  // Only what is in sight, and of thousands not each is looked for.
  const found: { sky: HTMLElement; cell: Cell }[] = [];
  const views = [...places].map((p) => ({ ...p, box: p.sky.getBoundingClientRect() })).filter(({ box }) => box.bottom > 48 && box.top < window.innerHeight && box.width > 0);
  for (const id of sampled(ids, free * 4))
    for (const { sky, find, box } of views) {
      const cell = find(id);
      if (cell && box.top + cell.y < window.innerHeight && box.top + cell.y + cell.h > 48 && cell.x < box.width && cell.x + cell.w > 0) found.push({ sky, cell });
    }
  sampled(found, free).forEach(({ sky, cell }, i) => pass(sky, cell, i * APART));
}

function pass(sky: HTMLElement, cell: Cell, delay: number) {
  const box = document.createElement("div");
  box.style.cssText = `left:${cell.x}px;top:${cell.y}px;width:${cell.w}px;height:${cell.h}px;${cell.turn ? `transform:rotate(${cell.turn}deg);` : ""}`;
  const ray = box.appendChild(document.createElement("i"));
  sky.append(box);
  lit++;
  ray.animate([{ transform: "translateX(-100%)" }, { transform: "translateX(100%)" }], { duration: LASTS, delay, easing: "cubic-bezier(0.4, 0, 0.3, 1)", fill: "both" });
  // By a clock and not by the end of the motion: a drawing can go away under it.
  window.setTimeout(() => (lit--, box.remove()), delay + LASTS + 30);
}

let off: (() => void) | undefined;
// place has the devices of a drawing lit in a layer over it, until the function that it gives is called.
export function place(sky: HTMLElement, find: Place["find"]): () => void {
  const p = { sky, find };
  places.add(p);
  off ??= onRead((id) => {
    if (!places.size) return;
    waiting.add(id);
    timer ||= window.setTimeout(light, GATHER);
  });
  return () => void places.delete(p);
}
