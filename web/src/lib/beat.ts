// The one beat of what goes on for as long as a page stands there: the lights of machines at work (components/Lamps.tsx)
// and what breathes (lib/breath.ts). Eight times a second is enough for the eye, and all of it falls into one frame. By
// an animation of the styles each asked for every frame of the screen, also for those in which nothing was another: on a
// screen of 240 a second that took more than all else of a page at rest. In a tab that is not seen, and where nothing is
// to move (motion.ts), it stands still, and those that listen are told so once.
import { calm } from "./motion";

export const BEATS = 8;
type Beat = (beat: number | null) => void;
const listening = new Set<Beat>();
let timer: ReturnType<typeof setInterval> | undefined;

const still = () => document.hidden || calm();
// now is the beat that it is, or null where it stands still.
export const beatNow = () => (still() ? null : Math.floor((performance.now() * BEATS) / 1000));

function look() {
  const on = listening.size > 0 && !still();
  if (on && timer === undefined)
    timer = setInterval(() => {
      const beat = beatNow();
      if (beat === null) look();
      else listening.forEach((f) => f(beat));
    }, 1000 / BEATS);
  if (!on && timer !== undefined) {
    clearInterval(timer);
    timer = undefined;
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
