import { expect, test } from "vitest";
import { queryClient } from "../api/queries";
import { add, before, minuteOf, newest, readNow, readsNow, recallReads, STEP, STEPS } from "./reads";

test("a device that was read twice in the minute counts where it was read last", () => {
  const [counts, of] = [new Map<number, number>(), new Map<number, number>()];
  add(counts, of, 1, 100);
  add(counts, of, 2, 100);
  add(counts, of, 1, 103);
  const m = minuteOf(counts, 104);
  expect(m).toHaveLength(STEPS);
  expect(m.slice(-5)).toEqual([1, 0, 0, 1, 0]);
});

test("the minute before the page was opened lies under what was heard since", () => {
  const counts = new Map<number, number>();
  const at = 500 * STEP + 10;
  // One of this step was heard before the server's answer came, which has it as well.
  add(counts, new Map(), 7, 500);
  before(counts, [...Array(STEPS - 2).fill(0), 3, 1], at);
  expect(minuteOf(counts, 500).slice(-3)).toEqual([0, 3, 1]);
  // Asked again, it is the server's again: one that was heard here in the step beside the one that it has there is one.
  add(counts, new Map(), 8, 499);
  before(counts, [...Array(STEPS - 2).fill(0), 3, 1], at);
  expect(minuteOf(counts, 500).slice(-3)).toEqual([0, 3, 1]);
  // It goes on as the time does.
  expect(minuteOf(counts, 502).slice(-4)).toEqual([3, 1, 0, 0]);
});

test("what is older than the minute is not kept", () => {
  const [counts, of] = [new Map<number, number>(), new Map<number, number>()];
  for (let i = 0; i < 3000; i++) add(counts, of, i, i);
  expect(counts.size).toBeLessThanOrEqual(2 * STEPS);
  expect(of.size).toBeLessThanOrEqual(STEPS);
});

test("the devices of the minute are looked through once in a step, and not for each that is read", () => {
  let walks = 0;
  const of = new (class extends Map<number, number> {
    [Symbol.iterator]() {
      walks++;
      return super[Symbol.iterator]();
    }
  })();
  const counts = new Map<number, number>();
  for (let i = 0; i < 6000; i++) add(counts, of, i, 100 + Math.floor(i / 2000));
  expect(of.size).toBe(6000);
  expect(walks).toBe(3);
});

const answer = (at: number, last: { id: number; name: string; at: number }[]) => ({ at: new Date(at).toISOString(), step: STEP, counts: Array(STEPS).fill(0), devices: 0, last: last.map((d) => ({ ...d, at: new Date(d.at).toISOString() })) });

test("the newest is by when it was read, whatever the server's clock says", () => {
  const now = 1_800_000_000_000;
  // The server is an hour ahead, and named one that was read 20 s before its answer.
  const given = answer(now + 3_600_000, [{ id: 2, name: "b", at: now + 3_580_000 }]);
  expect(newest(null, given, now)).toEqual({ id: 2, name: "b", at: now - 20_000 });
  expect(newest({ id: 1, at: now - 30_000 }, given, now)?.id).toBe(2);
  expect(newest({ id: 1, at: now - 10_000 }, given, now)?.id).toBe(1);
  // Nobody was read in the last minute: one that was heard hours ago is not one that was read just now.
  expect(newest({ id: 1, at: now - 10_000 }, answer(now, []), now)?.id).toBe(1);
  expect(newest({ id: 1, at: now - 7_200_000 }, answer(now, []), now)).toBeNull();
});

test("who signs in after another finds nothing of what that one saw read", () => {
  const said = () => `${readsNow().last?.id ?? "nobody"} ${[...readsNow().counts.values()].reduce((a, b) => a + b, 0)}`;
  const signs = (id: number) => queryClient.setQueryData(["me"], { user: { id } });
  signs(1);
  const now = Date.now();
  recallReads(answer(now, [{ id: 7, name: "of-the-first", at: now }]), now);
  readNow(7);
  expect(said()).toBe("7 1");
  // The same person again goes on where they were.
  signs(1);
  expect(said()).toBe("7 1");
  signs(2);
  expect(said()).toBe("nobody 0");
});
