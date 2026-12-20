// What the fields with a list under them have in common: which Enter is meant, and which row the
// pointer points at.
import { useRef } from "react";

// composing is whether a key belongs to the input method still: the Enter that ends a syllable of
// Korean is no Enter yet. Safari ends the composition before that key, and tells it by its code
// alone, 229.
export const composing = (e: React.KeyboardEvent) => e.nativeEvent.isComposing || e.keyCode === 229;

// usePointed gives a row its onMouseMove, which lights the row the pointer is moved over. A row
// that comes up under a pointer at rest is not pointed at: Enter took the one it happened to lie
// on, in place of the first one found or of what had been typed.
export function usePointed(light: (i: number) => void) {
  const last = useRef("");
  return (i: number) => (e: React.MouseEvent) => {
    const at = `${e.clientX},${e.clientY}`;
    if (last.current && last.current !== at) light(i);
    last.current = at;
  };
}
