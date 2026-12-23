// How much of the time an answer took was the way to the server and back. The server says how long it
// worked on each (Server-Timing); what is left is the line. An open page is fetched again at a pace set by
// what that costs the server (live.ts), and over a line of 300 ms every answer looked like dear work: what
// others changed came to the page 6 seconds late.
type Answer = { from: number; to: number; way: number };

// The last answers, for whoever asks right after one came.
const KEEP = 40;
const answers: Answer[] = [];

// noteAnswer keeps one that was asked for at from and came at to, by the page's clock. served is what the
// server says of it.
export function noteAnswer(from: number, to: number, served: string | null) {
  const work = Number(served?.match(/\bapp;dur=([\d.]+)/)?.[1] ?? NaN);
  if (!Number.isFinite(work)) return;
  answers.push({ from, to, way: Math.max(0, to - from - work) });
  if (answers.length > KEEP) answers.shift();
}

// onTheWay is how much of the time from one moment to another was the way of the answer that was asked for
// at the one and came at the other; 0 when none is known.
export function onTheWay(from: number, to: number): number {
  let best: Answer | null = null;
  // A page asks for a dozen at once: the one that also came then is the one meant.
  const off = (a: Answer) => Math.abs(a.from - from) + Math.abs(a.to - to);
  for (const a of answers) if (a.from >= from - 2 && a.to <= to + 2 && (!best || off(a) < off(best))) best = a;
  return best ? Math.min(best.way, to - from) : 0;
}
