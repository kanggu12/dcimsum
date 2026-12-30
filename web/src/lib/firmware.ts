// The firmware versions of a model as a strip: how long each piece is, how it is coloured and which are named under it.
import type { S } from "../api/client";

export type FirmwareRow = S["FirmwareModel"];
export type FirmwareVersion = S["FirmwareVersion"];

// The kinds of parts, in the order of the list.
export const parts = ["bios", "bmc", "system", "nic", "gpu", "raid", "disk"] as const;
export type Part = (typeof parts)[number];

// SLAT is how far one slat is from the next, as in every strip of the pages: three pixels of it, and two between.
export const SLAT = 5;
// A piece is so wide at least: it is something to press.
const LEAST = 3;

export type Piece = { version: FirmwareVersion; at: number; slats: number };

// piecesOf cuts a strip of a width into the versions, each as long as many devices have it, with the place of one slat left
// free between two. One device of a thousand has a piece too, as that is the one somebody looks for, and so has a wanted
// version that no device has yet.
export function piecesOf(versions: readonly FirmwareVersion[], width: number): Piece[] {
  const n = versions.length;
  const all = Math.floor((width + SLAT - LEAST) / SLAT);
  if (n === 0 || all <= 0) return [];
  // With very many versions there is no room between them, or for more than a slat of each.
  const gap = all >= n * (LEAST + 1) ? 1 : 0;
  const least = Math.max(1, Math.min(LEAST, Math.floor((all - gap * (n - 1)) / n)));
  const room = Math.max(n * least, all - gap * (n - 1));
  const total = versions.reduce((a, v) => a + v.devices, 0);
  const exact = versions.map((v) => (total ? (v.devices / total) * room : room / n));
  const slats = exact.map((e) => Math.max(least, Math.floor(e)));
  // What rounding left over goes to the pieces that lost the most, and what the short ones got too much comes off the longest.
  for (let left = room - slats.reduce((a, b) => a + b, 0); left !== 0; left -= Math.sign(left)) {
    const score = left > 0 ? exact.map((e, i) => e - slats[i]!) : slats;
    slats[score.indexOf(Math.max(...score))]! += Math.sign(left);
  }
  let at = 0;
  return versions.map((version, i) => {
    const piece = { version, at, slats: slats[i]! };
    at += slats[i]! + gap;
    return piece;
  });
}

// colourOf is the colour of a version. With a baseline it says one thing alone: amber differs. Without one the versions go
// from the oldest to the newest in one tone, the newest the strongest.
export function colourOf(row: Pick<FirmwareRow, "versions" | "want">, v: FirmwareVersion): string {
  if (row.want) return v.differs ? "var(--warn-dot)" : "var(--steel)";
  const n = row.versions.length;
  const share = n > 1 ? 22 + (78 * row.versions.indexOf(v)) / (n - 1) : 62;
  return `color-mix(in oklab, var(--steel-lo), var(--steel-hi) ${Math.round(share)}%)`;
}

// namedOf are the versions that are named under a strip, in its order: all of a few, and of more the wanted one and those that
// most devices have.
export function namedOf(versions: readonly FirmwareVersion[], most: number): FirmwareVersion[] {
  if (versions.length <= most) return [...versions];
  const first = [...versions].sort((a, b) => Number(b.wanted) - Number(a.wanted) || b.devices - a.devices).slice(0, most - 1);
  return versions.filter((v) => first.includes(v));
}

// Opened is what of the list is open beside it: a model, and a version of it or what differs from its baseline.
export type Opened = { part: string; maker: string; model: string; show: "" | "differ" | "version"; version: string };

// openOf and openText are that in the address. The parts of it are apart by a line's end, which no name has.
export function openText(o: Pick<Opened, "part" | "maker" | "model"> & Partial<Opened>): string {
  return [o.part, o.maker, o.model, ...(o.show ? [o.show] : []), ...(o.show === "version" ? [o.version ?? ""] : [])].join("\n");
}

export function openOf(text: string): Opened | null {
  const [part = "", maker = "", model, show = "", version = ""] = text.split("\n");
  if (model === undefined) return null;
  return { part, maker, model, show: show === "differ" || show === "version" ? show : "", version };
}

// rowOf is the row of the list that is open.
export const rowOf = (rows: readonly FirmwareRow[], o: Opened) => rows.find((r) => r.part === o.part && r.manufacturer === o.maker && r.model === o.model);

// newestOf is the version a new baseline begins with: the newest there is.
export const newestOf = (row: Pick<FirmwareRow, "versions">) => row.versions.at(-1)?.version ?? "";

type Row = Record<string, unknown>;
export type FirmwareOff = S["FirmwareDevice"];

// Where a device's facts say the version of each kind of part: one fact, or a column of a table whose rows a part is found in.
const said: Record<Part, { facts?: string[]; table?: string; column?: string; slot?: string; kind?: string }> = {
  bios: { facts: ["bios.version", "bmc.bios.version"] },
  bmc: { facts: ["bmc.firmware", "system.bmc_firmware"] },
  system: { facts: ["snmp.firmware"] },
  nic: { table: "ib.ports", column: "firmware", slot: "ca", kind: "ca_type" },
  gpu: { table: "gpu.devices", column: "vbios_version", slot: "index" },
  raid: { table: "storage.raid_controllers", column: "firmware", slot: "name" },
  disk: { table: "storage.disks", column: "revision", slot: "name" },
};

// offAt is what a fact's version is off by: the part whose version it is, when another one is wanted for that.
export const offAt = (off: readonly FirmwareOff[], fact: string) => off.find((d) => said[d.part].facts?.includes(fact));

// offRow is the same of a row of a table, for the column that has the version.
export function offRow(off: readonly FirmwareOff[], fact: string, column: string, r: Row, rows: readonly Row[]): FirmwareOff | undefined {
  return off.find((d) => {
    const w = said[d.part];
    if (w.table !== fact || w.column !== column) return false;
    if (d.slots.includes(String(r[w.slot!]))) return true;
    // A card with two ports is one part, by the name of its first.
    return !!w.kind && rows.some((x) => d.slots.includes(String(x[w.slot!])) && x[w.kind!] === r[w.kind!] && x[column] === r[column]);
  });
}
