// The moment a device is read, a light passes over it once wherever it is drawn: on the wall of racks, in its rack, on
// the plan, among the machines of monitoring. It is a white light over the colour that the cell has, and moves by its
// transform alone, on a layer over the drawing, so that nothing of the drawing is drawn anew for it.
import { calm } from "./motion";
import { onRead } from "./reads";

// Cell is where a device is drawn, in pixels of the layer; turn is by how many degrees, about its middle.
export type Cell = { x: number; y: number; w: number; h: number; turn?: number };
// look gives what finds a device in the drawing as it is now: asked for once for all that are lit together.
type Place = { sky: HTMLElement; look: () => (id: number) => Cell | null };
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
  const views = [...places]
    .map((p) => ({ sky: p.sky, look: p.look, box: p.sky.getBoundingClientRect() }))
    .filter(({ box }) => box.bottom > 48 && box.top < window.innerHeight && box.width > 0)
    .map(({ sky, look, box }) => ({ sky, box, find: look() }));
  for (const id of sampled(ids, free * 4))
    for (const { sky, find, box } of views) {
      const cell = find(id);
      if (cell && box.top + cell.y < window.innerHeight && box.top + cell.y + cell.h > 48 && cell.x < box.width && cell.x + cell.w > 0) found.push({ sky, cell });
    }
  sampled(found, free).forEach(({ sky, cell }, i) => pass(sky, cell, i * APART));
}

// The lights of a layer that are out, to be lit again: put in and taken out each time, they had the browser look through
// the styles of all of the page for each (a rule with :has asks whether anything was put into it), a tenth of a second in
// a hall of a thousand machines.
const out = new WeakMap<HTMLElement, HTMLElement[]>();

function pass(sky: HTMLElement, cell: Cell, delay: number) {
  const box = out.get(sky)?.pop() ?? sky.appendChild(document.createElement("div"));
  const ray = (box.firstElementChild as HTMLElement | null) ?? box.appendChild(document.createElement("i"));
  box.style.cssText = `left:${cell.x}px;top:${cell.y}px;width:${cell.w}px;height:${cell.h}px;${cell.turn ? `transform:rotate(${cell.turn}deg);` : ""}`;
  box.dataset.lit = "";
  lit++;
  // Sixty times a second: on a screen that is drawn four times as often it took four times as much, and looked the same.
  ray.animate([{ transform: "translateX(-100%)" }, { transform: "translateX(100%)" }], { duration: LASTS, delay, easing: "steps(36)", fill: "backwards" });
  // By a clock and not by the end of the motion: a drawing can go away under it.
  window.setTimeout(() => {
    lit--;
    delete box.dataset.lit;
    out.set(sky, [...(out.get(sky) ?? []), box]);
  }, delay + LASTS);
}

let off: (() => void) | undefined;
// place has the devices of a drawing lit in a layer over it, until the function that it gives is called.
export function place(sky: HTMLElement, look: Place["look"]): () => void {
  const p = { sky, look };
  places.add(p);
  off ??= onRead((id) => {
    if (!places.size) return;
    waiting.add(id);
    timer ||= window.setTimeout(light, GATHER);
  });
  return () => void places.delete(p);
}
