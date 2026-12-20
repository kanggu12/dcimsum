// What a machine carries in all, worked out from the lines of its ports.

type PortLine = { label: string; avg: (number | null)[]; last?: number | null };
type Interface = { name?: unknown; kind?: unknown };

// Ports made of others, by their usual names, for where nothing says what a port is.
const madeOf = /^(bond|team|br|ovs|vlan)\d|^[^.]+\.\d+$/;

// ownPorts are the lines of the ports that carry traffic themselves. A bond counts what its members
// carry once more, and a VLAN on it a third time: a machine with both was told of as three times as
// busy as it was. Where every port is of that kind, they are all there is and stay.
export function ownPorts<T extends PortLine>(lines: T[], interfaces: unknown): T[] {
  const rows = (Array.isArray(interfaces) ? interfaces : []) as Interface[];
  const kinds = new Map(rows.map((r) => [r.name, r.kind]));
  // Only a system that names kinds at all can say by leaving one out that a port is a real one.
  const told = rows.some((r) => !!r.kind);
  const own = lines.filter((l) => (told && kinds.has(l.label) ? !kinds.get(l.label) : !madeOf.test(l.label)));
  return own.length ? own : lines;
}

// carriedNow adds up what each port said last, of the ports that still say something. One whose
// cable was pulled in the morning kept its last reading in the sum for a day.
export function carriedNow(lines: PortLine[]): number | null {
  const at = Math.max(-1, ...lines.map((l) => l.avg.findLastIndex((v) => v != null)));
  if (at < 0) return null;
  return lines.filter((l) => l.avg[at] != null).reduce((sum, l) => sum + (l.last ?? l.avg[at]!), 0);
}
