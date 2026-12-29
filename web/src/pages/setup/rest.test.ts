import { expect, test } from "vitest";
import { moved, settled, standOf, steps, type Stand } from "./rest";

const at = (step: Stand["step"], more: Partial<Stand> = {}): Stand => ({ step, begun: "new", far: step, passed: [], ...more });

test("what was kept is read, by an older page too", () => {
  expect(standOf("room new")).toEqual(at("room"));
  expect(standOf("room new find power,collect")).toEqual(at("room", { far: "find", passed: ["power", "collect"] }));
  expect(standOf("collect file")).toEqual(at("collect", { begun: "file" }));
  expect(standOf("")).toBeNull();
  expect(standOf("nowhere new")).toBeNull();
});

test("a step that is passed over is marked, and done later it is not", () => {
  const over = moved(at("collect"), "over");
  expect(over).toEqual(at("find", { passed: ["collect"] }));
  const back = moved(over, "back");
  expect(back).toEqual(at("collect", { far: "find", passed: ["collect"] }));
  expect(moved(back, "on")).toEqual(at("find", { passed: [] }));
});

test("without the room there is no power to ask about, and with it there is again", () => {
  const over = moved(at("room"), "over");
  expect(over).toEqual(at("collect", { passed: ["room", "power"] }));
  const back = moved(over, "back");
  expect(back).toEqual(at("room", { far: "collect", passed: ["room", "power"] }));
  expect(moved(back, "over")).toEqual(over);
  expect(moved(back, "on")).toEqual(at("power", { far: "collect", passed: ["power"] }));
});

test("each way goes through its own steps to the end and no further", () => {
  for (const begun of ["new", "file"] as const) {
    let s = at("start", { begun });
    const seen: string[] = [];
    while (s.step !== "ready") {
      s = moved(s, "on");
      seen.push(s.step);
    }
    expect(["admin", "install", "start", ...seen]).toEqual(steps[begun]);
    expect(moved(s, "on").step).toBe("ready");
  }
  // Before how to begin are the server's own steps.
  expect(moved(at("start"), "back").step).toBe("start");
});

test("a save that ends after its step was left marks that step, and opens none", () => {
  const s = at("collect", { far: "find", passed: ["power", "collect"] });
  expect(settled(s, "power", "on")).toEqual(at("collect", { far: "find", passed: ["collect"] }));
  expect(settled(at("collect", { far: "find" }), "power", "over")).toEqual(at("collect", { far: "find", passed: ["power"] }));
});
