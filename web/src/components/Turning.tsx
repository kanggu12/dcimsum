// Turning is the digits of a figure, which turn as the wheels of a counter do: into their places when the figure is first
// seen, the first digit first, and later those that change, and no other. All digits are as wide as each other, so that
// nothing beside them moves. What is written is in the styles (app.css, .digit), so that neither a screen reader nor a
// search in the page finds the wheel.
import { useLayoutEffect, useRef } from "react";
import { comes } from "../lib/enter";
import { calm } from "../lib/motion";
import { placed, wheel } from "../lib/turning";

const GLIDE = "cubic-bezier(0.22, 1, 0.36, 1)";
const LASTS = 420;
// By how much the next digit is later than the one before it, and how many go past as they first come.
const APART = 40;
const PAST = 4;

function turn(box: Element, list: number[], up: boolean, delay = 0) {
  const strip = box.firstElementChild as HTMLElement;
  // Written from the top down: turning up, the next digit comes from below.
  strip.dataset.wheel = (up ? list : [...list].reverse()).join("\n");
  box.setAttribute("data-turns", "");
  const far = `translateY(${(-100 * (list.length - 1)) / list.length}%)`;
  strip.getAnimations().forEach((a) => a.cancel());
  const run = strip.animate(up ? [{ transform: "none" }, { transform: far }] : [{ transform: far }, { transform: "none" }], { duration: LASTS, delay, easing: GLIDE, fill: "both" });
  run.onfinish = () => {
    box.removeAttribute("data-turns");
    run.cancel();
  };
}

export function Turning({ text, value }: { text: string; value: number }) {
  const box = useRef<HTMLSpanElement>(null);
  const was = useRef({ text, value });
  const signs = placed(text);
  const digits = () => [...box.current!.querySelectorAll<HTMLElement>("[data-place]")];
  useLayoutEffect(() => {
    const el = box.current!;
    return comes(el, (late) => {
      // Not at all where nothing moves.
      if (late < 0) return;
      let n = 0;
      let at = late;
      // Not seen standing there until its turn. A point comes with the digit before it, and the unit with the last one.
      const show = (e: Element) => e.animate({ opacity: [0, 1] }, { duration: 160, delay: at, fill: "backwards" });
      for (const d of el.children as Iterable<Element> as Iterable<HTMLElement>) {
        if (d.dataset.place !== undefined) {
          const to = Number(d.dataset.sign);
          at = late + n++ * APART;
          turn(d, wheel((to + 10 - PAST) % 10, to, true), true, at);
        }
        show(d);
      }
      if (el.nextElementSibling) show(el.nextElementSibling);
    });
  }, []);
  useLayoutEffect(() => {
    const old = was.current;
    was.current = { text, value };
    if (old.text === text || calm() || document.hidden || box.current!.hasAttribute("data-held")) return;
    const had = new Map(placed(old.text).map((d) => [d.place, d.sign]));
    for (const d of digits()) {
      const from = had.get(Number(d.dataset.place));
      const to = d.dataset.sign!;
      // One that was not there comes from nothing.
      if (from !== to) turn(d, wheel(Number(from ?? 0), Number(to), value > old.value), value > old.value);
    }
  }, [text, value]);
  return (
    <span ref={box} aria-hidden="true" data-comes="" className="figure">
      {signs.map(({ place, sign }) =>
        Number.isInteger(place) ? (
          <span key={place} data-place={place} data-sign={sign} className="digit">
            <span />
          </span>
        ) : (
          <span key={`${place}`} data-sign={sign} className="sign" />
        ),
      )}
    </span>
  );
}
