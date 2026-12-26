// The form of the next of several devices that are added one after another: what it keeps of the last one, and what a
// model brought to it. Pure functions with a test, as what stays by mistake is stored without a word.
import type { S } from "../api/client";

type In = S["DeviceInput"];

// nextDevice is the last device without what only one can have: its addresses, its numbers and its unit. The address that
// SNMP is asked at was kept, and the second switch showed what the first one read.
export const nextDevice = (last: In, name: string): In => ({
  ...last,
  name,
  host_ip: null,
  bmc_address: null,
  snmp_address: null,
  recorded_serial: "",
  recorded_hostname: "",
  asset_tag: "",
  position_u: null,
});

// unfilled is a form without what its model brought, where nobody changed that since: bare is what stood there before.
export function unfilled(f: In, brought: Partial<In>, bare: In): In {
  const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);
  const back = (Object.keys(brought) as (keyof In)[]).filter((k) => same(f[k], brought[k]));
  return { ...f, ...Object.fromEntries(back.map((k) => [k, bare[k]])) };
}
