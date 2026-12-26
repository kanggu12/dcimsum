import { expect, test } from "vitest";
import { lettersOf } from "./letters";

test("the letters on the plate of a person", () => {
  expect(lettersOf("Avery Admin")).toBe("AA");
  expect(lettersOf("mina")).toBe("M");
  expect(lettersOf("  noor  van  aziz ")).toBe("NA");
  expect(lettersOf("riley.operator")).toBe("RO");
  // The given name of a Korean name, with or without a space after the family name.
  expect(lettersOf("홍길동")).toBe("길동");
  expect(lettersOf("홍 길동")).toBe("길동");
  expect(lettersOf("이담")).toBe("이담");
  expect(lettersOf("")).toBe("");
  // A letter of more than one code unit is one letter.
  expect(lettersOf("𝒜da")).toBe("𝒜");
});
