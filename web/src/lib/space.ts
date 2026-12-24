// What a place is looked for, as it stands in the address of the page and as the server is asked, and what
// the answer says in short. Pure functions with a test.
import type { S } from "../api/client";
import type { Locale } from "../i18n";
import { kwText, numberText, type Translate } from "./facts";
import type { Found } from "./reserve";
import { kgText } from "./weight";

// Asked is what a person typed. What is left out is not said: an empty height is as the model has it.
export type Asked = {
  count: number;
  height?: number;
  power?: number;
  weight?: number;
  model: string;
  maker: string;
  shallow: boolean;
  face: "front" | "rear";
  bays?: number;
  room: number;
  spread: boolean;
  per?: number;
  any: boolean;
  two: boolean;
  // cool is on until someone turns it off: a rack that is too warm is no place for more.
  cool: boolean;
  devices: number[];
};

const num = (v: string | null): number | undefined => {
  const n = Number(v);
  return v && Number.isFinite(n) && n > 0 ? n : undefined;
};

export function askedOf(p: URLSearchParams): Asked {
  return {
    count: Math.min(500, Math.max(1, Math.floor(num(p.get("count")) ?? 1))),
    height: num(p.get("u")),
    power: num(p.get("w")),
    weight: num(p.get("kg")),
    model: p.get("model") ?? "",
    maker: p.get("maker") ?? "",
    shallow: p.get("shallow") === "1",
    face: p.get("face") === "rear" ? "rear" : "front",
    bays: num(p.get("bays")),
    room: num(p.get("room")) ?? 0,
    spread: p.get("into") === "racks",
    per: num(p.get("per")),
    any: p.get("rooms") === "any",
    two: p.get("feeds") === "2",
    cool: p.get("warm") !== "1",
    devices: (p.get("device") ?? "").split(",").flatMap((v) => num(v) ?? []),
  };
}

// addressOf is the other way round, with nothing that is as it is by itself.
export function addressOf(a: Asked): URLSearchParams {
  const p = new URLSearchParams();
  const set = (k: string, v: string | number | undefined | false) => v && p.set(k, String(v));
  set("device", a.devices.join(","));
  if (!a.devices.length) set("count", a.count > 1 && a.count);
  set("u", a.height);
  set("w", a.power);
  set("kg", a.weight);
  set("model", a.model);
  set("maker", a.maker);
  set("shallow", a.shallow && "1");
  set("face", a.shallow && a.face === "rear" && "rear");
  set("bays", (a.bays ?? 1) > 1 && a.bays);
  set("room", a.room);
  set("into", a.spread && "racks");
  set("per", a.spread && a.per);
  set("rooms", a.spread && a.any && "any");
  set("feeds", a.two && "2");
  set("warm", !a.cool && "1");
  return p;
}

// queryOf is what the server is asked.
export const queryOf = (a: Asked, limit: number) => ({
  ...(a.devices.length ? { device: a.devices } : { count: Math.max(1, a.count), height_u: a.height, model: a.model.trim() || undefined, manufacturer: a.maker.trim() || undefined, bays: a.bays }),
  power_w: a.power,
  weight_kg: a.weight,
  shallow: a.shallow || undefined,
  face: a.face,
  room: a.room || undefined,
  spread: a.spread || undefined,
  per_rack: a.spread ? a.per : undefined,
  any_room: (a.spread && a.any) || undefined,
  two_feeds: a.two || undefined,
  cool: a.cool || undefined,
  limit,
});

// feedsShown are the parts of the chain of power to be drawn: the circuits of a rack, or its PDUs where
// none is on record; and any other part that would be over its rating, which is what is to be known. A PDU
// that is over it as its circuit is says nothing more.
export function feedsShown(r: Found): S["SpaceFeed"][] {
  const circuits = r.feeds.filter((f) => f.level === "circuit");
  const level = circuits.length ? "circuit" : "pdu";
  const said = (f: S["SpaceFeed"]) => f.level === "pdu" && circuits.some((c) => c.rated_w === f.rated_w && c.fails_w === f.fails_w);
  return r.feeds.filter((f) => f.level === level || (!f.holds && !said(f)));
}

// reasonsShown are the reasons of a rack that are read: of the parts of the chain of power that are over their
// ratings the one with the least left, as they are all over for the same devices, and of a PDU and its circuit
// the circuit.
export function reasonsShown(reasons: S["SpaceReason"][]): S["SpaceReason"][] {
  const part = (r: S["SpaceReason"]) => r.code === "power" && r.what !== "rack";
  const spare = (r: S["SpaceReason"]) => (r.left ?? 0) - (r.need ?? 0) - (r.what === "circuit" ? 0.5 : 0);
  const least = reasons.filter(part).reduce<S["SpaceReason"] | undefined>((x, r) => (x && spare(x) <= spare(r) ? x : r), undefined);
  return reasons.filter((r) => !part(r) || r === least);
}

// whyText is why a rack does not take the devices, in a few words with its numbers.
export function whyText(t: Translate, locale: Locale, r: S["SpaceReason"]): string {
  const { need = 0, left = 0 } = { need: r.need ?? 0, left: r.left ?? 0 };
  if (r.need == null && left < 0) return r.code === "weight" ? t("space.over.weight", { over: kgText(locale, -left) }) : t("space.over.power", { over: kwText(locale, -left) });
  switch (r.code) {
    case "status":
      return t(`status.${r.what}`);
    case "power":
      // Of a part that others hang on too no more is known than that it does not take them.
      if (r.need == null && r.what !== "rack") return t("space.why.power.elsewhere", { name: r.name || t("teams.elsewhere.part") });
      return r.what === "rack" ? t("space.why.power.rack", { need: kwText(locale, need), left: kwText(locale, Math.max(0, left)) }) : t("space.why.power.part", { need: kwText(locale, need), left: kwText(locale, Math.max(0, left)), name: r.name ?? "" });
    case "weight":
      return t("space.why.weight", { need: kgText(locale, need), left: kgText(locale, Math.max(0, left)) });
    case "one_feed":
      return t("space.why.one_feed", { name: r.name || t("teams.elsewhere.part") });
    case "warm":
      return t("space.why.warm", { need: numberText(locale, need, 1), left: numberText(locale, left, 1) });
  }
  return t("space.why.no_units", { need, left });
}

// tightText is what a rack is nearest to with the devices in it.
export const tightText = (t: Translate, r: Found): string => t(`space.tight.${r.tightest.what}`, { pct: r.tightest.left_pct, name: r.tightest.name ?? "" });
