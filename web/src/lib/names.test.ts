import { describe, expect, it } from "vitest";
import { nameOf } from "./names";

describe("the name of who did something", () => {
  const names = new Map([
    ["admin", "강진구"],
    ["olive", "olive"],
  ]);
  it("is that of the account, and the user name without one", () => {
    expect(nameOf(names, "admin")).toBe("강진구");
    expect(nameOf(names, "olive")).toBe("olive");
    expect(nameOf(names, "gone")).toBe("gone");
    expect(nameOf(names, "")).toBe("");
  });
  it("goes before the name of a token of theirs", () => {
    expect(nameOf(names, "admin (backups)")).toBe("강진구 (backups)");
    expect(nameOf(names, "administrator")).toBe("administrator");
  });
});
