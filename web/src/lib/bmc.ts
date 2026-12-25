// What dcimsum knows of the BMCs of the large makers, by what a BMC or the record says of itself. The
// server has the same list for the serial port (internal/collect/serialssh.go) and decides; here it is
// what the pages offer, and say why not, before anything is asked.
import type { S } from "../api/client";

export type Maker = "openbmc" | "dell" | "hpe" | "lenovo";

// OpenBMC first, as machines of the others may run it.
const makers: [Maker, RegExp][] = [
  ["openbmc", /openbmc/i],
  ["dell", /\bdell\b|idrac/i],
  ["hpe", /^\s*hpe?\b|hewlett|\bilo\b/i],
  ["lenovo", /lenovo|xclarity/i],
];

// makerOf is the first of the names given that is known.
export function makerOf(...names: unknown[]): Maker | undefined {
  for (const n of names) {
    const m = typeof n === "string" && makers.find(([, re]) => re.test(n));
    if (m) return m[0];
  }
  return undefined;
}

type Known = Pick<S["Device"], "observed" | "recorded_manufacturer">;

// ofBMC is what a BMC said of itself, its model before its maker: OpenBMC names itself in its model alone,
// and names no maker or that of the machine it runs on.
export const ofBMC = (fact: (key: string) => unknown) => [fact("bmc.model"), fact("bmc.vendor")];

// deviceMaker is who made the BMC of a device: what the BMC said, when that is at hand, what the
// machine did, and what is on record.
export const deviceMaker = (d: Known, said: unknown[] = []) => makerOf(...said, d.observed.manufacturer, d.recorded_manufacturer);

// behindHosts tells whether a device's BMC is reached by an access path, through jump hosts or a gateway. A browser goes
// through neither. IPMI, which is UDP, goes through a gateway and not through a host: bmc_behind_hosts of the device.
export const behindHosts = (d: Pick<S["Device"], "bmc_access_path_id">) => d.bmc_access_path_id != null;

// webPage is the address of the BMC's own page: on the port Redfish was given, if it was given one,
// as they are one service. IPMI's port is not that of a page. A bare IPv6 address takes brackets.
export const webPage = (d: Pick<S["Device"], "bmc_address" | "bmc_protocol">) => {
  let host = d.bmc_address!;
  if (host.split(":").length > 2 && !host.startsWith("[")) host = `[${host}]`;
  else if (d.bmc_protocol === "ipmi") host = host.replace(/:\d+$/, "");
  return `https://${host}`;
};

// vncPort is where a BMC has VNC when nobody says. An iDRAC has its own viewer at the usual port.
export const vncPort = (maker: Maker | undefined) => (maker === "dell" ? 5901 : 5900);
