import { describe, expect, it } from "vitest";
import { covers, firstOf, nextTurn, quietNow, readTime, shortTime, spanOf, wallOf } from "./quiet";

const at = (iso: string) => new Date(iso);

describe("times as they are typed", () => {
  const after = at("2027-03-04T08:00:00Z"); // 17:00 in Seoul
  it("are in the installation's time zone", () => {
    expect(wallOf(after, "Asia/Seoul")).toBe("2027-03-04 17:00");
    expect(readTime("2027-03-05 09:30", "Asia/Seoul", after)?.toISOString()).toBe("2027-03-05T00:30:00.000Z");
    expect(readTime("2027-3-5 9:30", "UTC", after)?.toISOString()).toBe("2027-03-05T09:30:00.000Z");
  });
  it("take a time of day as the next one", () => {
    expect(readTime("18:00", "Asia/Seoul", after)?.toISOString()).toBe("2027-03-04T09:00:00.000Z");
    expect(readTime("9:00", "Asia/Seoul", after)?.toISOString()).toBe("2027-03-05T00:00:00.000Z");
    expect(readTime("17:00", "Asia/Seoul", after)?.toISOString()).toBe("2027-03-05T08:00:00.000Z");
  });
  it("follow the clock through a change to summer time", () => {
    // Berlin goes from +1 to +2 at 02:00 on 2027-03-28.
    expect(readTime("2027-03-28 01:30", "Europe/Berlin", after)?.toISOString()).toBe("2027-03-28T00:30:00.000Z");
    expect(readTime("2027-03-28 03:30", "Europe/Berlin", after)?.toISOString()).toBe("2027-03-28T01:30:00.000Z");
    // 02:30 is not on the clock that night: it is the time an hour later.
    expect(readTime("2027-03-28 02:30", "Europe/Berlin", after)?.toISOString()).toBe("2027-03-28T01:30:00.000Z");
    // West of Greenwich as well, and where the hour that is skipped is the first of the day.
    expect(readTime("2027-03-14 02:30", "America/New_York", after)?.toISOString()).toBe("2027-03-14T07:30:00.000Z");
    expect(readTime("2027-03-14 01:30", "America/New_York", after)?.toISOString()).toBe("2027-03-14T06:30:00.000Z");
    expect(readTime("2027-03-14 00:00", "America/Havana", after)?.toISOString()).toBe("2027-03-14T05:00:00.000Z");
    expect(readTime("12:00", "Europe/Berlin", at("2027-03-27T11:30:00Z"))?.toISOString()).toBe("2027-03-28T10:00:00.000Z");
  });
  it("are refused when they are none", () => {
    for (const s of ["", "later", "25:00", "18:60", "2027-02-30 10:00", "2027-13-01 10:00", "18"]) expect(readTime(s, "UTC", after), s).toBeNull();
  });
  it("are said short on the same day", () => {
    expect(shortTime("2027-03-04T09:00:00Z", "Asia/Seoul", after)).toBe("18:00");
    expect(shortTime("2027-03-04T15:00:00Z", "Asia/Seoul", after)).toBe("2027-03-05 00:00");
    expect(spanOf("2027-03-06T01:00:00Z", "2027-03-06T03:00:00Z", "Asia/Seoul", after)).toEqual({ from: "2027-03-06 10:00", to: "12:00" });
    expect(spanOf("2027-03-04T09:00:00Z", "2027-03-04T16:00:00Z", "Asia/Seoul", after)).toEqual({ from: "18:00", to: "2027-03-05 01:00" });
    // From another day to today: the time alone would be taken for that day's.
    expect(spanOf("2027-03-03T09:00:00Z", "2027-03-04T09:00:00Z", "Asia/Seoul", after)).toEqual({ from: "2027-03-03 18:00", to: "2027-03-04 18:00" });
  });
});

describe("what a quiet time covers", () => {
  const q = (o: object) => ({ scope: "device" as const, starts_at: "2027-03-04T08:00:00Z", ends_at: "2027-03-04T10:00:00Z", ...o });
  const now = Date.parse("2027-03-04T09:00:00Z");
  const here = { device: 5, rack: 3, room: 1 };
  it("is a device, its rack, its room or everything", () => {
    expect(covers(q({ device_id: 5 }), here)).toBe(true);
    expect(covers(q({ device_id: 6 }), here)).toBe(false);
    expect(covers(q({ scope: "rack", rack_id: 3 }), here)).toBe(true);
    expect(covers(q({ scope: "room", room_id: 2 }), here)).toBe(false);
    expect(covers(q({ scope: "all" }), {})).toBe(true);
    // A device's quiet time is not its rack's, and a device with no rack is in no rack.
    expect(covers(q({ device_id: 5 }), { rack: 3, room: 1 })).toBe(false);
    expect(covers(q({ scope: "rack", rack_id: 3 }), { device: 5, rack: null, room: null })).toBe(false);
  });
  it("is said by the one that lasts longest, while it runs", () => {
    const list = [q({ device_id: 5 }), q({ scope: "rack", rack_id: 3, ends_at: "2027-03-04T12:00:00Z" }), q({ scope: "all", starts_at: "2027-03-04T09:30:00Z", ends_at: "2027-03-05T00:00:00Z" })];
    expect(quietNow(list, here, now)).toBe(list[1]);
    expect(quietNow(list, here, Date.parse("2027-03-06T00:00:00Z"))).toBeUndefined();
    expect(nextTurn(list, now)).toBe(30 * 60_000 + 500);
    expect(nextTurn(list, Date.parse("2027-03-06T00:00:00Z"))).toBe(false);
  });
});

describe("one that comes every week", () => {
  const span = (from: string, till: string, days: number[], zone: string) => firstOf(at(from), at(till), days, zone).map((d) => wallOf(d, zone));
  it("begins on the first of its days", () => {
    // 4 March 2027 is a Thursday, and 17:00 in Seoul.
    expect(span("2027-03-04T08:00:00Z", "2027-03-04T10:00:00Z", [4], "Asia/Seoul")).toEqual(["2027-03-04 17:00", "2027-03-04 19:00"]);
    expect(span("2027-03-04T08:00:00Z", "2027-03-04T10:00:00Z", [7], "Asia/Seoul")).toEqual(["2027-03-07 17:00", "2027-03-07 19:00"]);
    // The clocks in New York are set forward on Sunday 14 March 2027.
    expect(span("2027-03-12T22:00:00Z", "2027-03-12T23:00:00Z", [1], "America/New_York")).toEqual(["2027-03-15 17:00", "2027-03-15 18:00"]);
  });
});
