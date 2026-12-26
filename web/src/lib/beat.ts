// The one beat of what goes on for as long as a page stands there: the lights of machines at work (components/Lamps.tsx)
// and what breathes (lib/breath.ts). Eight times a second is enough for the eye, and all of it falls into one frame. By
// an animation of the styles each asked for every frame of the screen, also for those in which nothing was another: on a
// screen of 240 a second that took more than all else of a page at rest. In a tab that is not seen, and where nothing is
// to move (motion.ts), it stands still, and those that listen are told so once. Where a frame takes long to draw, as on a
// machine without a graphics card, there are fewer of them.
import { calm } from "./motion";

export const BEATS = 8;
type Beat = (beat: number | null) => void;
const listening = new Set<Beat>();
let timer: ReturnType<typeof setInterval> | undefined;

// How long a beat may take until it is on the screen, in milliseconds, by the mean of some of them; and how many beats lie
// between two that are drawn, at the most one in two seconds.
const LONG = 70;
const SOME = 6;
let every = 1;
let drawn = -Infinity;
let took = { sum: 0, n: 0 };
function measure() {
  const from = performance.now();
  const of = took;
  // After what is drawn in the frame.
  requestAnimationFrame(() =>
    setTimeout(() => {
      // Of a time that is over, or with the time in it that the tab was out of sight.
      if (of !== took || document.hidden) return;
      took.sum += performance.now() - from;
      if (++took.n < SOME) return;
      const mean = took.sum / took.n;
      // Back again where it was slow for a while: a screen on a wall stands there for weeks.
      if (mean > LONG && every < 2 * BEATS) every *= 2;
      else if (mean < LONG / 2 && every > 1) every /= 2;
      took = { sum: 0, n: 0 };
    }),
  );
}
// slow is whether beats are left out now.
export const slow = () => every > 1;

const still = () => document.hidden || calm();
// now is the beat that it is, or null where it stands still.
export const beatNow = () => (still() ? null : Math.floor((performance.now() * BEATS) / 1000));

function look() {
  const on = listening.size > 0 && !still();
  if (on && timer === undefined)
    timer = setInterval(() => {
      const beat = beatNow();
      if (beat === null) return look();
      if (beat - drawn < every) return;
      drawn = beat;
      listening.forEach((f) => f(beat));
      measure();
    }, 1000 / BEATS);
  if (!on && timer !== undefined) {
    clearInterval(timer);
    timer = undefined;
    // Another page may be drawn sooner.
    every = 1;
    took = { sum: 0, n: 0 };
    listening.forEach((f) => f(null));
  }
}

let watched = false;
// onBeat has f told of each beat, until the function that it gives is called.
export function onBeat(f: Beat): () => void {
  if (!watched) {
    watched = true;
    document.addEventListener("visibilitychange", look);
    new MutationObserver(look).observe(document.documentElement, { attributeFilter: ["data-calm"] });
  }
  listening.add(f);
  look();
  return () => {
    listening.delete(f);
    look();
  };
}
