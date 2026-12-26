// Lamps is the lights of the machines in a drawing of a rack, or on the front of one: those of its disks and ports, lit by
// the work that each has now (lib/lamps.ts). They are one canvas over the drawing for all of them, drawn eight times a
// second and only while it can be seen; from afar one sees that they are at work, and from near which.
import { useQuery } from "@tanstack/react-query";
import { useEffect, useLayoutEffect, useRef } from "react";
import { ask } from "../api/ask";
import type { S } from "../api/client";
import { lampsOf, type Lamp } from "../lib/front";
import { BEATS, litAt, workOf, type Work } from "../lib/lamps";
import { calm } from "../lib/motion";

type Lit = { id: number; x: number; y: number; w: number; h: number; lamps: Lamp[]; work: NonNullable<Work> };

// All of them are drawn at one beat, so that the page has one frame for it and not one for each rack.
const drawings = new Set<(beat: number) => void>();
let timer = 0;
function goOn() {
  const on = drawings.size > 0 && !document.hidden && !calm();
  if (on && !timer) timer = window.setInterval(() => (document.hidden || calm() ? goOn() : drawings.forEach((f) => f(Math.floor((performance.now() * BEATS) / 1000)))), 1000 / BEATS);
  if (!on && timer) {
    window.clearInterval(timer);
    timer = 0;
    // Where nothing moves they stay lit.
    drawings.forEach((f) => f(-1));
  }
}
if (typeof document !== "undefined") document.addEventListener("visibilitychange", goOn);

export function Lamps({ devices, rack, dark }: { devices: readonly S["Device"][]; rack: number | null; dark?: boolean }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const activity = useQuery({ ...ask.activity(rack ?? 0), enabled: rack != null }).data?.items;
  const lit = useRef<Lit[]>([]);
  // The ice of what is picked in a rack, as the cabinet has it.
  const ice = useRef("#fff");
  const draw = useRef((_: number) => {});

  // Where the fronts are drawn now, and what each has to do.
  const look = useRef(() => {});
  look.current = () => {
    const el = canvas.current;
    const box = el?.parentElement;
    if (!el || !box) return;
    ice.current = getComputedStyle(el).getPropertyValue("--accent") || "#fff";
    const at = box.getBoundingClientRect();
    const of = new Map((dark ? [] : devices).map((d) => [d.id, d]));
    const by = new Map(activity?.map((a) => [a.device_id, a]));
    lit.current = [...box.querySelectorAll<SVGElement>("[data-front]")].flatMap((svg) => {
      const d = of.get(Number(svg.dataset.front));
      const work = d && workOf(d, by.get(d.id));
      if (!work) return [];
      const r = svg.getBoundingClientRect();
      const lamps = lampsOf(d.kind, d.height_u, Math.round(r.width), Math.round(r.height), { gpu: d.observed.gpu_busy != null, bays: d.bays });
      return lamps.length ? [{ id: d.id, x: r.left - at.left - box.clientLeft, y: r.top - at.top - box.clientTop, w: r.width, h: r.height, lamps, work }] : [];
    });
    // As large as the fronts go and no larger: all of it goes to the screen anew with each beat.
    const k = window.devicePixelRatio || 1;
    const [x0, y0] = [Math.floor(Math.min(...lit.current.map((l) => l.x))), Math.floor(Math.min(...lit.current.map((l) => l.y)))];
    const [w, h] = lit.current.length ? [Math.ceil(Math.max(...lit.current.map((l) => l.x + l.w))) - x0, Math.ceil(Math.max(...lit.current.map((l) => l.y + l.h))) - y0] : [0, 0];
    for (const l of lit.current) [l.x, l.y] = [l.x - x0, l.y - y0];
    Object.assign(el.style, { left: `${w && x0}px`, top: `${h && y0}px`, width: `${w}px`, height: `${h}px` });
    if (el.width !== Math.round(w * k) || el.height !== Math.round(h * k)) [el.width, el.height] = [Math.round(w * k), Math.round(h * k)];
    draw.current(calm() || document.hidden ? -1 : Math.floor((performance.now() * BEATS) / 1000));
  };
  draw.current = (beat) => {
    const c = lit.current.length ? canvas.current?.getContext("2d") : null;
    if (!c) return;
    const k = window.devicePixelRatio || 1;
    c.setTransform(1, 0, 0, 1, 0, 0);
    c.clearRect(0, 0, c.canvas.width, c.canvas.height);
    c.setTransform(k, 0, 0, k, 0, 0);
    for (const { id, x, y, lamps, work } of lit.current)
      lamps.forEach((l, n) => {
        if (work.links && work.links[l.port!] !== "1") return;
        const on = beat < 0 || litAt(id, n, work, beat);
        // One that is at rest is there and hardly seen, as the green eye of a disk; a port's says that there is a link.
        c.globalAlpha = on ? (beat < 0 ? 0.7 : 0.95) : 0.3;
        c.fillStyle = work.links || !on ? ice.current : "#fff";
        c.fillRect(Math.round(x + l.x), Math.round(y + l.y), l.w, l.h);
      });
  };
  useLayoutEffect(() => look.current());
  useEffect(() => {
    const el = canvas.current!;
    const own = (beat: number) => draw.current(beat);
    const size = new ResizeObserver(() => look.current());
    size.observe(el.parentElement!);
    const seen = new IntersectionObserver((list) => {
      if (list.at(-1)!.isIntersecting) drawings.add(own);
      else drawings.delete(own);
      goOn();
    });
    seen.observe(el);
    // Whether anything moves can be picked while it is there.
    const calmed = new MutationObserver(goOn);
    calmed.observe(document.documentElement, { attributeFilter: ["data-calm"] });
    return () => {
      size.disconnect();
      seen.disconnect();
      calmed.disconnect();
      drawings.delete(own);
      goOn();
    };
  }, []);
  return <canvas ref={canvas} data-lamps="" data-drawing aria-hidden="true" className="pointer-events-none absolute z-[2]" />;
}
