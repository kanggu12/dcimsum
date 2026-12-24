import { expect, it } from "vitest";
import { keyIn } from "./Tickets";

// A link to any system is called by the key it ends with, and one without a key by the word for it.
it("reads the key of a ticket out of its address", () => {
  const of = (a: string) => keyIn(a);
  expect(of("https://tickets.example.net/browse/OPS-1051")).toBe("OPS-1051");
  expect(of("https://tickets.example.net/browse/OPS-7?focusedId=1")).toBe("OPS-7");
  expect(of("https://desk.example.net/t/INC0010422/")).toBe("INC0010422");
  expect(of("https://git.example.net/ops/issues/12")).toBeUndefined();
  expect(of("https://tickets.example.net/browse/OPS-12-notes")).toBeUndefined();
});
