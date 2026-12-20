// Devices beside each other: which ones an address asks for, which lines are shown to begin with,
// and what is written of a part (a memory module, a disk, a GPU) in its cell.
import type { S } from "../api/client";
import type { Locale } from "../i18n";
import { cellText, columnLabel, rowsOf, tableColumns, type CatalogFact, type Translate } from "./facts";

export type Line = S["CompareRow"];
export type Cell = S["CompareCell"];

// As many as are still read beside each other, which is also what the server takes.
export const MOST = 8;

// idsIn are the devices of an address, each once; what is no id is passed over.
export function idsIn(text: string | null): number[] {
  const all = (text ?? "").split(",").map(Number);
  return [...new Set(all.filter((n) => Number.isSafeInteger(n) && n > 0))].slice(0, MOST);
}

export const comparePath = (ids: number[]) => `/devices/compare?ids=${ids.join(",")}`;

// onlyDiffering tells whether a comparison starts with only the lines that differ: where more than
// two are alike for each that is not, the few are hard to find among the many.
export const onlyDiffering = (same: number, different: number) => same > 2 * different;

// What tells one part from another in a word or two. The rest of its columns is in the cell only
// where the devices differ in it.
const brief: Record<string, string[]> = {
  "memory.dimms": ["size_bytes", "type", "speed_mts", "manufacturer", "part_number"],
  "storage.disks": ["model", "size_bytes", "transport"],
  "storage.volumes": ["type", "size_bytes", "fstype"],
  "storage.filesystems": ["size_bytes", "fstype"],
  "storage.smart": ["health"],
  "storage.raid_controllers": ["model", "health", "firmware"],
  "storage.raid_arrays": ["state", "level", "size_bytes", "disks"],
  "storage.raid_disks": ["state", "model", "size_bytes"],
  "cpu.packages": ["model", "cores", "threads"],
  "gpu.devices": ["name", "memory_bytes"],
  "pci.devices": ["vendor", "device"],
  "ib.ports": ["ca_type", "state", "rate_gbps"],
  "net.interfaces": ["state", "speed_mbps", "driver"],
  "bmc.drives": ["model", "capacity_bytes", "health"],
};

export type Word = { key: string; text: string; odd: boolean };

// wordsOf writes a part as the few words it is told by, with those that are not like the others
// marked. A number or a yes that does not say what it is of has the name of its column.
export function wordsOf(line: Line, cell: Cell, fact: CatalogFact, locale: Locale, t: Translate): Word[] {
  const [row] = rowsOf([cell.value]);
  if (!row) return [];
  const differ = new Set(line.cells.flatMap((c) => c.odd_in ?? []));
  const { columns, rowUnit } = tableColumns(fact);
  const few = brief[line.key];
  const out: Word[] = [];
  for (const c of columns) {
    const v = row[c.key];
    if (v === undefined || (few && !few.includes(c.key) && !differ.has(c.key))) continue;
    // A settings file is told by a letter: those with the same one have the same file.
    const bare = (c.type === "integer" || c.type === "number" || c.type === "bool") && !c.unit;
    const text = cellText(row, c, rowUnit, locale, t);
    if (!text) continue;
    out.push({ key: c.key, text: bare || c.key === "content" ? `${columnLabel(t, c.key)} ${text}` : text, odd: !!cell.odd_in?.includes(c.key) });
  }
  return out;
}

// whyNot are the words for a cell without a value.
export const whyNot = (why: string, t: Translate) => (why === "none" || why === "not_collected" ? t(`compare.${why}`) : t(`missing.${why}`));
