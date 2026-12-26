// The one clock of the pages: whoever says how long ago something was looks at it (components/Ago.tsx). It goes on every
// ten seconds, while somebody looks at it and the page is seen, and at once when the page is seen again.
const EVERY = 10_000;
const told = new Set<() => void>();
let timer: ReturnType<typeof setInterval> | undefined;

const tell = () => told.forEach((f) => f());
const run = () => {
  clearInterval(timer);
  timer = undefined;
  if (!told.size || document.hidden) return;
  timer = setInterval(tell, EVERY);
};
const seen = () => {
  run();
  if (!document.hidden) tell();
};

export function onClock(f: () => void): () => void {
  told.add(f);
  if (told.size === 1) {
    run();
    document.addEventListener("visibilitychange", seen);
  }
  return () => {
    told.delete(f);
    if (told.size) return;
    run();
    document.removeEventListener("visibilitychange", seen);
  };
}
