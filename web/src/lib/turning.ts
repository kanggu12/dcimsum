// The digits of a figure, as the wheels of a counter: each knows its place in the number, so that when it changes only
// those turn that are another digit now, the way that the number went.
export type Digit = { place: number; sign: string };

// placed is the signs of a number as it is written, each with its place: 0 the ones, 1 the tens, -1 the tenths. What is
// no digit (a point, a comma, a minus) has the place of the digit before it, and half a step more.
export function placed(text: string, point = "."): Digit[] {
  const whole = text.split(point)[0]!.replace(/\D/g, "").length;
  let place = whole;
  return [...text].map((sign) => (/\d/.test(sign) ? { place: --place, sign } : { place: place - 0.5, sign }));
}

// wheel is what goes past on the way from one digit to another, up or down: 8, 9, 0, 1.
export function wheel(from: number, to: number, up: boolean): number[] {
  const n = up ? (to - from + 10) % 10 : (from - to + 10) % 10;
  return Array.from({ length: n + 1 }, (_, i) => (((from + (up ? i : -i)) % 10) + 10) % 10);
}
