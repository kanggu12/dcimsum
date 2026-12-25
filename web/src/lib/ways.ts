// The ways dcimsum collects from a device: over SSH from its operating system, from its BMC, and
// over SNMP from a switch or a PDU. A device can have any of them, and more than one.
import type { S } from "../api/client";

export const ways = ["ssh", "bmc", "snmp"] as const;
export type Way = (typeof ways)[number];

// What each run is called after: a BMC is read by one of two protocols.
export const sourceNames: Record<S["Run"]["source"], string> = { ssh: "SSH", redfish: "Redfish", ipmi: "IPMI", snmp: "SNMP" };

// wayOf is the way a run went.
export const wayOf = (source: string): Way => (source === "ssh" || source === "snmp" ? source : "bmc");

type Reached = Pick<S["Device"], "host_ip" | "bmc_address" | "bmc_protocol" | "snmp_enabled" | "snmp_address">;

// hasWay tells whether a device has what that way needs on record: an address, and for SNMP that
// it is turned on, as most devices with a host address do not answer it.
export function hasWay(d: Reached, way: Way): boolean {
  if (way === "ssh") return !!d.host_ip;
  if (way === "bmc") return !!d.bmc_address && d.bmc_protocol !== "none";
  return !!d.snmp_enabled && !!(d.snmp_address || d.host_ip);
}

// ownAgent are the kinds that say over SNMP all there is to know of them. One that has it turned on is read over SSH as
// well only when it has a credential for that of its own, or answered over SSH before; the server has the same list
// (internal/store/onlysnmp.go), and decides.
const ownAgent = ["switch", "pdu", "ups", "cooling", "sensor"];
export const hasOwnAgent = (kind: string) => ownAgent.includes(kind);

// bySNMP is whether a device is read over SNMP in the place of SSH.
export const bySNMP = (d: Pick<S["Device"], "kind" | "observed"> & Reached) => hasWay(d, "snmp") && hasOwnAgent(d.kind) && !d.observed.last_ssh_at && !d.observed.ssh_seen_at;

// isPassive is a patch panel that nothing reaches: it has cables and no electronics, so there is
// nothing to collect from it and none of what would be collected. One given an address, as the
// panels that watch their own ports have, is a device like any other.
export const isPassive = (d: Pick<S["Device"], "kind" | "observed"> & Reached) => d.kind === "patch_panel" && !ways.some((w) => hasWay(d, w) || lastTry(d.observed, w).at);

type Seen = { at: string | null; outcome: string; error: string };

// lastTry is how the last try of a way went.
export function lastTry(o: S["Glance"], way: Way): Seen {
  if (way === "ssh") return { at: o.last_ssh_at, outcome: o.last_ssh, error: o.last_ssh_error };
  if (way === "bmc") return { at: o.last_bmc_at, outcome: o.last_bmc, error: o.last_bmc_error };
  return { at: o.last_snmp_at, outcome: o.last_snmp, error: o.last_snmp_error };
}

// systemWay is the way that says what a device is and what its ports do: SSH, or SNMP for a
// switch or a PDU nobody signs in to. It is what a tab of facts goes by when it says how old they
// are or why there are none.
export function systemWay(d: S["Device"]): "ssh" | "snmp" {
  if (!hasWay(d, "snmp") || !d.observed.last_ssh_at) return hasWay(d, "snmp") ? "snmp" : "ssh";
  // Signed in to as well, and the last time it worked: the server goes by SSH then.
  return d.observed.last_ssh !== "failed" || !d.observed.last_snmp_at ? "ssh" : "snmp";
}
