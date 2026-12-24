import { describe, expect, it } from "vitest";
import type { S } from "../api/client";
import type { Found } from "./reserve";
import { addressOf, askedOf, feedsShown, queryOf, reasonsShown, whyText } from "./space";

describe("the address of the search", () => {
  it("holds what was typed and nothing that goes without saying", () => {
    const from = "count=8&u=2&w=800&kg=25&model=EX-2200&room=3&into=racks&per=2&rooms=any&feeds=2";
    expect(addressOf(askedOf(new URLSearchParams(from))).toString()).toBe(from);
    expect(addressOf(askedOf(new URLSearchParams("count=1&bays=1&face=rear&per=3&rooms=any"))).toString()).toBe("");
  });
  it("takes nothing that is no number, and no more than the server does", () => {
    const a = askedOf(new URLSearchParams("count=9000&u=-2&w=abc&kg=0&room=x&device=4,x,9"));
    expect(a).toMatchObject({ count: 500, height: undefined, power: undefined, weight: undefined, room: 0, devices: [4, 9] });
  });
  it("asks for racks that are not too warm until someone says otherwise", () => {
    expect(queryOf(askedOf(new URLSearchParams("")), 24)).toMatchObject({ count: 1, cool: true, limit: 24 });
    expect(queryOf(askedOf(new URLSearchParams("warm=1")), 24).cool).toBeUndefined();
  });
  it("asks for the devices named by what they are, and not by a number and a height", () => {
    const q = queryOf(askedOf(new URLSearchParams("device=4,9&count=3&u=2&w=300")), 24);
    expect(q).toMatchObject({ device: [4, 9], power_w: 300 });
    expect(q).not.toHaveProperty("count");
    expect(q).not.toHaveProperty("height_u");
  });
  it("says how many go into a rack only where they are spread", () => {
    expect(queryOf(askedOf(new URLSearchParams("per=2")), 24).per_rack).toBeUndefined();
    expect(queryOf(askedOf(new URLSearchParams("into=racks&per=2")), 24)).toMatchObject({ spread: true, per_rack: 2 });
  });
});

const feed = (level: string, name: string, holds = true) => ({ level, id: 1, name, holds }) as unknown as S["SpaceFeed"];

it("draws the circuits, and of the rest what would be over its rating", () => {
  const names = (feeds: S["SpaceFeed"][]) => feedsShown({ feeds } as unknown as Found).map((f) => f.name);
  expect(names([feed("pdu", "pdu-a"), feed("circuit", "A1"), feed("panel", "PP-A"), feed("circuit", "B1"), feed("source", "UPS-A", false)])).toEqual(["A1", "B1", "UPS-A"]);
  // A PDU over its rating as its circuit is would be the same bar twice.
  const over = (level: string, name: string, fails_w: number) => ({ ...feed(level, name, false), rated_w: 7400, fails_w });
  expect(names([over("pdu", "pdu-a", 9000), over("circuit", "A1", 9000), over("pdu", "pdu-b", 9500)])).toEqual(["A1", "pdu-b"]);
  // A PDU on no circuit that is on record is what the rack hangs on.
  expect(names([feed("pdu", "pdu-a"), feed("pdu", "pdu-b")])).toEqual(["pdu-a", "pdu-b"]);
});

it("says of the parts that are over their ratings the one with the least left", () => {
  const part = (name: string, left: number) => ({ code: "power", what: "circuit", name, need: 3000, left }) as S["SpaceReason"];
  const rack = { code: "power", what: "rack", need: 6000, left: 100 } as S["SpaceReason"];
  const units = { code: "no_units", need: 16, left: 4 } as S["SpaceReason"];
  const pdu = { ...part("pdu-b", 200), what: "pdu" } as S["SpaceReason"];
  expect(reasonsShown([rack, pdu, part("B1", 200)])).toEqual([rack, part("B1", 200)]);
  expect(reasonsShown([units, rack, part("A1", 900), part("B1", 200), part("PP-B", 200)])).toEqual([units, rack, part("B1", 200)]);
});

it("says why a rack does not take them, with what is left of which limit", () => {
  const t = (key: string, vars?: Record<string, unknown>) => `${key} ${JSON.stringify(vars ?? {})}`;
  const say = (r: Partial<S["SpaceReason"]>) => whyText(t as never, "en", r as S["SpaceReason"]);
  expect(say({ code: "power", what: "rack", need: 6400, left: 1200 })).toBe('space.why.power.rack {"need":"6.4","left":"1.2"}');
  expect(say({ code: "power", what: "circuit", name: "A1", need: 3200, left: -100 })).toContain('"left":"0","name":"A1"');
  expect(say({ code: "no_units", need: 16, left: 9 })).toContain('"need":16,"left":9');
  // Over it as it is, whatever comes.
  expect(say({ code: "power", what: "rack", left: -9641 })).toBe('space.over.power {"over":"9.6"}');
  expect(say({ code: "weight", left: -14 })).toBe('space.over.weight {"over":"14"}');
});
