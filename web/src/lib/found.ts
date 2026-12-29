// What a look around the network found, as the pages need it: which of the machines to show, what
// can be done with each, and the words a person typed about where to look.
import type { S } from "../api/client";

export type Machine = S["Machine"];
export type Show = "" | "new" | "moved" | "recorded";
export const shows = ["new", "moved", "recorded"] as const;

// idOfMachine tells a machine from the others of a scan. A machine found by its BMC first gets its
// operating system's find later, and is then told by that one: the page drops a tick that no
// machine has any more.
export const idOfMachine = (m: Machine) => m.ssh?.id ?? m.bmc?.id ?? 0;

export const counts = (list: Machine[]) => {
  const n = { new: 0, moved: 0, recorded: 0 };
  for (const m of list) n[m.state]++;
  return n;
};

// canPick is whether something can be done with a machine from here: a new one is recorded, a moved
// one gets its address put right. One recorded as it was found needs nothing, and a new one that the scan is still to
// sign in to may be the BMC of another: two servers that were added too soon were four devices.
export const canPick = (m: Machine) => m.state === "moved" || (m.state === "new" && !m.pending);

const ways = (m: Machine) => [m.ssh?.sign_in, m.bmc?.sign_in];
const letIn = (m: Machine) => ways(m).includes("ok");

// shutOut is whether a machine let nobody in: refused, or not tried any more as others had refused, and signed in to on
// neither side.
export const shutOut = (m: Machine) => !letIn(m) && ways(m).some((w) => w === "refused" || w === "held");

// halves are the new machines that may be the other side of one that is on the list as well. What an address belongs to is
// known once it was signed in to: until then a server and its BMC are two machines here, and both recorded would be two
// devices. Of such two the one that is known goes first, and else the one that answers over SSH.
export function halves(list: readonly Machine[]): ReadonlySet<Machine> {
  const bmcs = list.filter((m) => m.bmc && !m.ssh);
  const hosts = list.filter((m) => m.ssh && !m.bmc);
  const known = bmcs.some(letIn);
  return new Set([...list.filter(shutOut), ...(hosts.length ? bmcs.filter((m) => !letIn(m)) : []), ...(known ? hosts.filter((m) => !letIn(m)) : [])]);
}

// itemOf is a machine as the server takes one to record.
export const itemOf = (m: Machine): S["AddItem"] => ({ ssh: m.ssh?.id ?? 0, bmc: m.bmc?.id ?? 0 });

// How one side of the machines is looked for: not at all, from outside, or with a credential.
export type Way = "off" | "look" | `c${number}`;
export const wayOf = (on: boolean, credential: number | null | undefined): Way => (!on ? "off" : credential ? `c${credential}` : "look");
export const credentialOf = (w: Way): number | null => (w === "off" || w === "look" ? null : Number(w.slice(1)));

// tidy is what was typed or pasted about where to look, one line of it: the server takes spaces,
// commas and new lines alike, and a list pasted from a spreadsheet has all three.
export const tidy = (s: string) => s.split(/[\s,;]+/).filter(Boolean).join(", ");
