import { describe, expect, it } from "vitest";
import { nearestName } from "./colour";

describe("nearestName", () => {
  it("names a code by its hue", () => {
    expect(nearestName("#2f6fb3")).toBe("blue");
    expect(nearestName("#d33")).toBe("red");
    expect(nearestName("#2e9d4f")).toBe("green");
    expect(nearestName("#f5c400")).toBe("yellow");
    expect(nearestName("#ff8a00")).toBe("orange");
    expect(nearestName("#6b3e1c")).toBe("brown");
    expect(nearestName("#18b4c9")).toBe("aqua");
    expect(nearestName("#7b3fc4")).toBe("purple");
    expect(nearestName("#e04c9a")).toBe("pink");
  });
  it("names a grey by how light it is", () => {
    expect(nearestName("#111111")).toBe("black");
    expect(nearestName("#808080")).toBe("grey");
    expect(nearestName("#FAFAFA")).toBe("white");
  });
  it("leaves words and other forms as they are", () => {
    expect(nearestName("blue")).toBe("");
    expect(nearestName("rgb(0, 0, 255)")).toBe("");
    expect(nearestName("#12345")).toBe("");
  });
});
