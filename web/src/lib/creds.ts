// What a credential is for: each way of collecting, and switching a PDU's outlets, which takes an SNMP credential that may set,
// apart from the one that reads. And which kinds of credential serve each.
import { ways } from "./ways";

export const purposes = [...ways, "snmp_write"] as const;
export type Purpose = (typeof purposes)[number];

// kindsFor are the kinds that can do the job of a rule or of a device's own choice: a BMC password for SSH would fail at every
// collection.
export const kindsFor: Record<Purpose, string[]> = { ssh: ["ssh_password", "ssh_key"], bmc: ["bmc"], snmp: ["snmp_v2c", "snmp_v3"], snmp_write: ["snmp_v2c", "snmp_v3"] };
