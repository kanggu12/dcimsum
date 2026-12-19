// The map of a small network: one cell for each of its addresses, with what has it.
import type { S } from "../api/client";
import { parseIP } from "./ip";

export type CellKind = "free" | "dhcp" | "host" | "bmc" | "seen" | "reserved" | "gateway" | "conflict" | "edge";
export type Cell = { address: string; last: number; kind: CellKind; use?: S["AddressUse"] };

// The most addresses a map is drawn for: a /22. A bigger one is a list to search.
export const MAPPED = 1024;

const text = (n: number) => [n >>> 24, (n >>> 16) & 255, (n >>> 8) & 255, n & 255].join(".");

// kindOf is the one thing a cell says of an address that several may be true of: what is wrong
// first, then what the network itself needs, then who has it.
export function kindOf(use: S["AddressUse"]): CellKind {
  const has = (k: string) => use.uses.some((u) => u.kind === k);
  if (use.conflict) return "conflict";
  if (has("gateway")) return "gateway";
  if (has("host") || has("snmp")) return "host";
  if (has("bmc")) return "bmc";
  if (has("reserved")) return "reserved";
  return "seen";
}

// cellsOf is the map, or null for a network that has none: IPv6, or one too big or too small.
export function cellsOf(p: Pick<S["Prefix"], "cidr" | "size" | "dhcp_start" | "dhcp_end">, used: S["AddressUse"][]): Cell[] | null {
  const base = parseIP(p.cidr.split("/")[0] ?? "");
  if (!base || base.bits !== 32 || p.size > MAPPED || p.size < 4) return null;
  const at = (s: string | undefined) => {
    const ip = s ? parseIP(s) : null;
    return ip && ip.bits === 32 ? Number(ip.n - base.n) : -1;
  };
  const [from, to] = [at(p.dhcp_start), at(p.dhcp_end)];
  const by = new Map(used.map((u) => [u.address, u]));
  return Array.from({ length: p.size }, (_, i) => {
    const n = Number(base.n) + i;
    const address = text(n);
    const use = by.get(address);
    // The first and the last address are the network's own and no machine's.
    const edge = i === 0 || i === p.size - 1;
    const kind = use ? kindOf(use) : edge ? "edge" : from >= 0 && i >= from && i <= to ? "dhcp" : "free";
    return { address, last: n & 255, kind, use };
  });
}

// dhcpPart is the share of a network its DHCP range begins at and ends with, or null without one.
export function dhcpPart(p: Pick<S["Prefix"], "cidr" | "size" | "dhcp_start" | "dhcp_end">): { from: number; to: number } | null {
  const base = parseIP(p.cidr.split("/")[0] ?? "");
  const [a, b] = [p.dhcp_start, p.dhcp_end].map((s) => (s ? parseIP(s) : null));
  if (!base || !a || !b || a.bits !== base.bits || p.size >= 2 ** 52) return null;
  return { from: Number(a.n - base.n) / p.size, to: (Number(b.n - base.n) + 1) / p.size };
}
