import { describe, expect, it } from "vitest";
import { byHand } from "./hall";

describe("what draws the hall", () => {
  it("knows a program that draws in the place of a card", () => {
    for (const name of [
      "ANGLE (Google, Vulkan 1.3.0 (SwiftShader Device (Subzero) (0x0000C0DE)), SwiftShader driver)",
      "llvmpipe (LLVM 19.1.7, 256 bits)",
      "ANGLE (Microsoft, Microsoft Basic Render Driver (0x0000008C) Direct3D11 vs_5_0 ps_5_0, D3D11)",
    ])
      expect(byHand(name), name).toBe(true);
  });
  it("takes a card for a card", () => {
    for (const name of [
      "ANGLE (NVIDIA, NVIDIA GeForce RTX 3060 (0x00002504) Direct3D11 vs_5_0 ps_5_0, D3D11)",
      "ANGLE (Intel, Mesa Intel(R) UHD Graphics 770 (ADL-S GT1), OpenGL 4.6)",
      "Apple GPU",
      "",
    ])
      expect(byHand(name), name).toBe(false);
  });
});
