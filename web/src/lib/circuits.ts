// What a new circuit starts with: the panel's circuits are alike but for their names and breakers, so
// the next one counts on from the last. The server takes the same for what is left out
// (store.AddCircuits).
import { namesFrom } from "./rackfit";
import { inOrder } from "./text";

type Circuit = { id: number; panel_id: number; name: string; breaker?: string; volts: number; amps: number; phases?: number };
type Panel = { id: number; volts?: number | null; phases?: number };

// The voltage between a phase and neutral of the three-phase systems that have a name for it: what a
// circuit of one phase has on a panel of three.
const phaseVolts: Record<number, number> = { 380: 220, 400: 230, 415: 240 };

export type Next = { name: string; breaker: string; volts: string; amps: string; phases: number };

// nextCircuit is what the next circuit of a panel is most likely to be. usual is the voltage of a site
// where nothing says one, and picked the phases chosen by hand: with others than the last circuit's,
// its voltage is no guide.
export function nextCircuit(circuits: Circuit[], panel: Panel | undefined, usual: number, picked: number | null = null): Next {
  const own = circuits.filter((c) => c.panel_id === panel?.id).sort((a, b) => inOrder(a.name, b.name));
  const names = new Set(own.map((c) => c.name.toLowerCase()));
  const last = own[own.length - 1];
  // The one added last is the one the next is like; the highest name is the one it counts on from.
  const like = own.reduce<Circuit | undefined>((a, b) => (a && a.id > b.id ? a : b), undefined);
  const newest = circuits.reduce<Circuit | undefined>((a, b) => (a && a.id > b.id ? a : b), undefined);
  const phases = picked ?? like?.phases ?? 1;
  const ofPanel = panel?.volts ? (phases === 1 && (panel.phases ?? 3) === 3 ? (phaseVolts[panel.volts] ?? panel.volts) : panel.volts) : undefined;
  return {
    name: last && /\d/.test(last.name) ? (namesFrom(last.name, own.length + 2).find((x) => !names.has(x.toLowerCase())) ?? "") : "",
    breaker: last?.breaker ? (breakersFrom(last.breaker, 2)[1] ?? "") : "",
    volts: String((like && (like.phases ?? 1) === phases ? like.volts : undefined) ?? ofPanel ?? like?.volts ?? newest?.volts ?? usual),
    amps: like ? String(like.amps) : "",
    phases,
  };
}

// breakersFrom are the breakers of n circuits in a row: the numbers after the first, each circuit as
// many poles on as it has (1, 2, 3 and 1,3,5, then 7,9,11). A breaker that is no numbers is that of
// the first alone.
export function breakersFrom(first: string, n: number): string[] {
  const rest = (f: (i: number) => string) => Array.from({ length: n }, (_, i) => (i ? f(i) : first.trim()));
  const poles = first.split(",").map((x) => (/^\s*\d+\s*$/.test(x) ? Number(x) : NaN));
  if (!first.trim() || poles.some(Number.isNaN)) return rest(() => "");
  const step = poles.length > 1 ? poles[poles.length - 1]! - poles[0]! + poles[1]! - poles[0]! : 1;
  return rest((i) => poles.map((p) => p + i * step).join(","));
}
