import { describe, expect, it } from "vitest";
import { canPick, counts, credentialOf, halves, idOfMachine, shutOut, tidy, wayOf, type Machine } from "./found";

const machine = (state: Machine["state"], ssh?: number, bmc?: number) => ({ state, ssh: ssh ? { id: ssh } : null, bmc: bmc ? { id: bmc } : null }) as unknown as Machine;

describe("machines of a scan", () => {
  it("are told by their operating system's find, else by the BMC's", () => {
    expect(idOfMachine(machine("new", 3, 7))).toBe(3);
    expect(idOfMachine(machine("new", undefined, 7))).toBe(7);
  });
  it("are counted by what they are to the records", () => {
    expect(counts([machine("new", 1), machine("new", 2), machine("moved", 3)])).toEqual({ new: 2, moved: 1, recorded: 0 });
    expect([machine("new", 1), machine("moved", 2), machine("recorded", 3)].map(canPick)).toEqual([true, true, false]);
    // Not before the scan has said who it is.
    expect(canPick({ ...machine("new", 1), pending: true })).toBe(false);
  });
});

describe("where and how to look", () => {
  it("goes from the form to a credential and back", () => {
    for (const [on, id] of [[false, null], [true, null], [true, 12]] as const) expect(credentialOf(wayOf(on, id))).toBe(id);
    expect(wayOf(false, 12)).toBe("off");
  });
  it("puts a pasted list on one line", () => {
    expect(tidy(" 192.0.2.0/24\n192.0.2.10-40;web01,\tweb02 ")).toBe("192.0.2.0/24, 192.0.2.10-40, web01, web02");
  });
});

describe("a server and its BMC that are two machines yet", () => {
  // Each with how signing in came out, undefined where that side did not answer.
  const m = (ssh?: string, bmc?: string) => ({ state: "new", ssh: ssh === undefined ? null : { id: 1, sign_in: ssh }, bmc: bmc === undefined ? null : { id: 2, sign_in: bmc } }) as unknown as Machine;
  const left = (...list: Machine[]) => list.map((x) => halves(list).has(x));
  it("is shut out where it refused, and where it was not tried any more", () => {
    expect([m(undefined, "refused"), m(undefined, "held"), m("ok", "held"), m("failed"), m("")].map(shutOut)).toEqual([true, true, false, false, false]);
  });
  it("leaves the BMCs that nobody signed in to", () => {
    expect(left(m("ok"), m("ok"), m(undefined, "refused"), m(undefined, "held"))).toEqual([false, false, true, true]);
    // With an account for SSH only, and with none at all.
    expect(left(m("ok"), m(undefined, ""))).toEqual([false, true]);
    expect(left(m(""), m(undefined, ""))).toEqual([false, true]);
  });
  it("leaves the hosts where the BMCs are known", () => {
    expect(left(m(""), m(undefined, "ok"))).toEqual([true, false]);
  });
  it("takes all of a network that has one kind only, and those that are one machine", () => {
    expect(left(m(undefined, ""), m(undefined, ""))).toEqual([false, false]);
    expect(left(m("ok", "ok"), m("ok", "ok"))).toEqual([false, false]);
  });
});
