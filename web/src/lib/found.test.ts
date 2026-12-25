import { describe, expect, it } from "vitest";
import { canPick, counts, credentialOf, idOfMachine, tidy, wayOf, type Machine } from "./found";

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
