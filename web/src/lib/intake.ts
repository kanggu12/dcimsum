// Which temperatures of a machine are told as its intake, and which as what it is like inside.

type Heat = { label: string; avg: (number | null)[] };

// apart is how far two lines are from each other, on average, where both have a reading.
function apart(a: Heat, b: Heat): number {
  const gaps = a.avg.flatMap((v, i) => (v != null && b.avg[i] != null ? [Math.abs(v - b.avg[i]!)] : []));
  return gaps.length ? gaps.reduce((x, y) => x + y, 0) / gaps.length : Infinity;
}

// heatOfMachine: the intake is the reading a BMC gives as that, and that sensor is in the list of
// its sensors once more: the one that reads the same is drawn once. Any other sensor with inlet in
// its name is of a part (the inlet of a power supply, of a GPU tray) and belongs inside: all of
// them were left out together with the first, and were drawn nowhere.
export function heatOfMachine<T extends Heat>(intake: T[] | undefined, sensors: T[]): { air: T[]; inside: T[] } {
  const named = sensors.filter((s) => /inlet/i.test(s.label));
  if (!intake?.length) return { air: named, inside: sensors.filter((s) => !named.includes(s)) };
  const same = named.map((s) => ({ s, gap: Math.min(...intake.map((i) => apart(i, s))) })).sort((a, b) => a.gap - b.gap)[0];
  return { air: intake, inside: sensors.filter((s) => !(same && same.gap <= 1 && s === same.s)) };
}
