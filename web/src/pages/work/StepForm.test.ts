import { describe, expect, it } from "vitest";
import { nextOf } from "./StepForm";

const form: Parameters<typeof nextOf>[0] = {
  kind: "connect",
  text: "left tray",
  device: -1,
  deviceName: "node-01",
  rack: null,
  unit: "",
  face: "front",
  del: false,
  port: "eth0",
  other: 40,
  otherName: "leaf-1",
  otherPort: "Ethernet9",
  cableKind: "dac",
  label: "C-09",
  length: "2",
  rest: { status: "connected", color: "", description: "" },
  cable: null,
};
const coming = [
  { id: -1, name: "node-01", hint: "" },
  { id: -2, name: "node-02", hint: "" },
];

describe("nextOf", () => {
  it("goes on from one server to the next, and to the next port of the switch", () => {
    expect(nextOf(form, coming)).toMatchObject({ device: -2, deviceName: "node-02", port: "eth0", other: 40, otherPort: "Ethernet10", label: "C-10", cableKind: "dac", length: "2", text: "" });
  });

  it("leaves the device to be picked where no step puts the next one in", () => {
    expect(nextOf({ ...form, device: -2, deviceName: "node-02" }, coming)).toMatchObject({ device: null, deviceName: "", otherPort: "Ethernet10" });
    // A device on record says nothing of which is next.
    expect(nextOf({ ...form, device: 7 }, coming)).toMatchObject({ device: null, deviceName: "" });
  });

  it("keeps the rack of a move, and not the unit it filled", () => {
    expect(nextOf({ ...form, kind: "move", rack: 3, unit: "12", device: 7 }, coming)).toMatchObject({ rack: 3, unit: "", device: null, port: "" });
  });
});
