import { describe, expect, it } from "vitest";
import { ownKind } from "./cablekind";

describe("the kind of a cable by its ends", () => {
  it("is power into an outlet", () => {
    expect(ownKind([{ kind: "server", port: "PSU1" }, { kind: "pdu", port: "" }])).toBe("power");
    expect(ownKind([{ kind: "ups", port: "Outlet 3" }])).toBe("power");
  });
  it("is not power between others, nor at a PDU's own network port", () => {
    expect(ownKind([{ kind: "server", port: "eno1" }, { kind: "switch", port: "Ethernet1/1" }])).toBeUndefined();
    expect(ownKind([{ kind: "pdu", port: "eth0" }, { kind: "switch", port: "7" }])).toBeUndefined();
    expect(ownKind([{ port: "1" }])).toBeUndefined();
  });
});
