// Moving devices from a rack's page: the move itself, with the way back in its note, and a move
// under way in the drawing, by the pointer or by the keys.
import { useQueryClient } from "@tanstack/react-query";
import { useMemo, useRef, useState } from "react";
import { ApiError, api, call, type S } from "../../api/client";
import { useProblemText } from "../../components/Bits";
import type { Grip, Moving } from "../../components/Elevation";
import { useToast } from "../../components/Layer";
import { useT } from "../../i18n";
import { blockers, inWay, keepIn, shifted, type Mount, type Shift } from "../../lib/rackfit";
import { kgText, tooHeavy, weigh } from "../../lib/weight";

type Device = S["Device"];

// Place is where a device goes: units of a rack, or no rack at all.
export type Place = Pick<Mount, "id" | "position_u" | "face" | "bays" | "bay"> & { rack_id: number | null };

const placeOf = (d: Device): Place => ({ id: d.id, rack_id: d.rack_id ?? null, position_u: d.position_u ?? null, face: d.face, bays: d.bays, bay: d.bay });

// rackKeys are what a move changes: the devices, what their racks hold, and what is drawn of them.
export const rackKeys = ["devices", "device", "racks", "rack", "uplinks", "overview", "rack-reservations", "space"];

// sendMove asks the server to move devices, all of them or none.
async function sendMove(devices: Device[], to: Place[], force: boolean) {
  const version = new Map(devices.map((d) => [d.id, d.version]));
  const items = to.map((p) => ({ ...p, version: version.get(p.id)! }));
  return (await call(api.POST("/devices/move", { body: { items, force } }))).items;
}

// Step is a move that was made: where its devices stood before and where they were put. over and
// overNow are whether they lay over another device there, which is how they go back to it.
type Step = { names: Map<number, string>; was: Place[]; now: Place[]; over: boolean; overNow: boolean };
type Steps = { past: Step[]; future: Step[] };
const none: Steps = { past: [], future: [] };

const samePlace = (a: Place, b: Place) => a.rack_id === b.rack_id && (a.position_u ?? null) === (b.position_u ?? null) && a.face === b.face && a.bay === b.bay && a.bays === b.bays;

// asTheyAre reads the devices of places as they are stored now, from the racks they are said to
// be in: their versions have moved on since, by a change of a status or an address, which is no
// reason not to put them back.
async function asTheyAre(places: Place[]): Promise<Map<number, Device>> {
  const racks = [...new Set(places.map((p) => p.rack_id))].filter((r) => r !== null);
  const lists = await Promise.all([
    ...racks.map(async (rack) => (await call(api.GET("/devices", { params: { query: { rack, limit: 5000, sort: "name" } } }))).items),
    // Those in no rack one by one: there may be thousands of them.
    ...places.filter((p) => p.rack_id === null).map(async (p) => [await call(api.GET("/devices/{id}", { params: { path: { id: p.id } } }))]),
  ]);
  return new Map(lists.flat().map((d) => [d.id, d]));
}

export type Move = (devices: Device[], to: Place[], opts?: { rack?: string; note?: string; force?: boolean; overlapped?: boolean }) => Promise<void>;

// useMoves moves devices and says so, with a button that moves them back, and keeps what was done
// on this page, to be taken back and done again one after another. rack is where they went, when
// it is another rack than they were in, and note what is to be said of it there.
export function useMoves() {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const problem = useProblemText();
  const [steps, setSteps] = useState<Steps>(none);
  const [busy, setBusy] = useState(false);
  // The steps as they are, also between a change and the render that shows it: a step asked for
  // right after another is read from here.
  const now = useRef({ steps: none });
  const keep = (f: (s: Steps) => Steps) => {
    now.current.steps = f(now.current.steps);
    setSteps(now.current.steps);
  };
  // Moves, and steps taken back or done again, one at a time, each after the one before: pressed
  // twice at once, the keys take two steps back, and pressed as a device is put down, they take
  // that move back once it is made. The one asked for second was lost: while the page read its
  // racks again after the first, or before the server had answered the move.
  const queue = useRef<Promise<unknown>>(Promise.resolve());
  const inTurn = <T>(f: () => Promise<T>): Promise<T> => {
    const run = queue.current.then(f);
    queue.current = run.catch(() => undefined);
    return run;
  };
  const refresh = () => Promise.all(rackKeys.map((k) => qc.invalidateQueries({ queryKey: [k] })));
  const without = (list: Step[], s: Step) => list.filter((x) => x !== s);

  // take moves the devices of a step the other way: back to where they stood, or there again.
  // Devices someone else has moved since stay where they were put, and the step is forgotten.
  const take = async (step: Step, undo: boolean) => {
    setBusy(true);
    const [from, to, force] = undo ? [step.now, step.was, step.over] : [step.was, step.now, step.overNow];
    try {
      const here = await asTheyAre(from);
      const astray = from.filter((p) => !here.has(p.id) || !samePlace(placeOf(here.get(p.id)!), p));
      if (astray.length) {
        keep((s) => ({ past: without(s.past, step), future: without(s.future, step) }));
        toast(t("rack.undo.astray", { names: astray.map((p) => step.names.get(p.id)).join(", ") }), "bad");
        return;
      }
      await sendMove([...here.values()], to, force);
      keep((s) => (undo ? { past: without(s.past, step), future: [...s.future, step] } : { past: [...s.past, step], future: without(s.future, step) }));
      toast(t(undo ? "rack.undone" : "rack.redone"));
    } catch (e) {
      toast(t(undo ? "rack.undo.refused" : "rack.redo.refused", { why: problem(e) }), "bad");
    } finally {
      await refresh();
      setBusy(false);
    }
  };

  const moveNow: Move = async (devices, to, opts = {}) => {
    const moved = devices.filter((d) => to.some((p) => p.id === d.id));
    try {
      await sendMove(devices, to, !!opts.force);
    } catch (e) {
      // Someone moved or changed one of them meanwhile: the page shows where they are now.
      if (e instanceof ApiError && e.code === "version_conflict") void refresh();
      throw e;
    }
    const step: Step = { names: new Map(moved.map((d) => [d.id, d.name])), was: moved.map(placeOf), now: to, over: !!opts.overlapped, overNow: !!opts.force };
    // A new move ends what could be done again.
    keep((s) => ({ past: [...s.past, step], future: [] }));
    await refresh();
    const one = to.length === 1 ? devices.find((d) => d.id === to[0]!.id) : undefined;
    const u = to[0]!.position_u;
    const text =
      to[0]!.rack_id === null
        ? t("rack.moved.out", { n: to.length })
        : one && opts.rack
          ? u
            ? t("rack.moved.to", { name: one.name, rack: opts.rack, u })
            : t("rack.moved.in", { name: one.name, rack: opts.rack })
          : one && u
            ? t("rack.moved", { name: one.name, u: (one.bays ?? 1) > 1 ? `${u} (${to[0]!.bay}/${to[0]!.bays})` : u })
            : opts.rack
              ? t("rack.moved.n_to", { n: to.length, rack: opts.rack })
              : t("rack.moved.n", { n: to.length });
    // Pressed after the step was taken back by the keys, the button has nothing left to do.
    toast(opts.note ? `${text} ${opts.note}` : text, "ok", { action: { label: t("rack.undo"), run: () => void inTurn(async () => void (now.current.steps.past.includes(step) && (await take(step, true)))) } });
  };
  const move: Move = (devices, to, opts) => inTurn(() => moveNow(devices, to, opts));
  const last = (list: Step[]) => list[list.length - 1];
  // The step is the last one when its turn comes, which may be another than when it was asked.
  const back = () => void inTurn(async () => void (last(now.current.steps.past) && (await take(last(now.current.steps.past)!, true))));
  const again = () => void inTurn(async () => void (last(now.current.steps.future) && (await take(last(now.current.steps.future)!, false))));
  return {
    move,
    busy,
    // For the buttons, which are there when there is a step to take.
    undo: last(steps.past) && back,
    redo: last(steps.future) && again,
    // For the keys, which may be pressed while a move is under way: it is taken back once made.
    back,
    again,
  };
}

// Stand is a rack devices are moved in, or to: the one the page is about, or each of its row.
export type Stand = { id: number; name: string; height: number; devices: Device[]; limit?: number | null };

// Refused is a move the server did not make: what was asked, why not, and the same again with
// force, when only other devices were in the way.
// rack is where they were to go, bad is what was in the way there, and ghosts where the devices
// would have stood, to be drawn until the person has chosen.
export type Refused = { error: unknown; rack: Stand; names: string[]; devices: Device[]; to: Place[]; force: () => void; bad: Set<number>; ghosts: Device[] };

// Drawn is what a move puts in the drawing of one rack.
export type Drawn = { moving: Moving | null; ghosts?: Device[] };

// Over is the rack a pointer is over, and for a device that takes a part of the width the bay of
// it there. The page tells it, as it knows where its racks are drawn.
export type Over = (x: number, d: Device) => { rack: number; bay?: number } | null;

// Going is a move under way: the devices that go, the one that is held first, from a rack to the
// same or another one, and whether the keys carry them.
type Going = Shift & { from: number; to: number; keys?: boolean };

const still: Drawn = { moving: null };

// useMover holds a move under way in the drawing. What is picked in the same rack moves along with
// the device that is held; everything that would be in the way is marked before it is put down.
// With several racks beside each other a device goes from one to another as it is carried there, or
// by the left and right arrows.
export function useMover(stands: Stand[], picked: Set<number>, move: Move, over?: Over) {
  const { t, locale } = useT();
  const [state, setState] = useState<{ shift: Going; sent: boolean } | null>(null);
  const [refused, setRefused] = useState<Refused | null>(null);
  // The drawing puts a device down in the same breath as it last moved it: the newest shift and
  // devices are read from here, not from the last render.
  const now = useRef<Going | null>(null);
  const seen = useRef({ stands, picked, over, move, t, locale, sending: false });
  Object.assign(seen.current, { stands, picked, over, move, t, locale });

  const set = (s: Going | null, sent = false) => {
    now.current = s;
    setState(s && { shift: s, sent });
  };
  const standOf = (id: number) => seen.current.stands.find((s) => s.id === id);
  const send = async (from: Stand, to: Stand, places: Place[], force: boolean) => {
    const { t, locale } = seen.current;
    const ids = new Set(places.map((p) => p.id));
    const going = from.devices.filter((d) => ids.has(d.id));
    const rest = to.devices.filter((d) => !ids.has(d.id));
    const there = from.id !== to.id;
    // Another rack may hold less than it would now: said with the move, which is made all the same.
    const { kg } = weigh([...rest, ...going]);
    const note = there && tooHeavy(kg, to.limit) ? t("rack.weight.over", { rack: to.name, now: kgText(locale, kg!), limit: kgText(locale, to.limit!) }) : undefined;
    seen.current.sending = true;
    setRefused(null);
    try {
      await seen.current.move(going, places, { rack: there ? to.name : undefined, note, force, overlapped: going.some((d) => inWay(from.devices, d).length > 0) });
    } catch (error) {
      const at = new Map(places.map((p) => [p.id, p]));
      const ghosts = going.map((d) => ({ ...d, ...at.get(d.id)! }));
      const inTheWay = blockers(rest, ghosts);
      setRefused({ error, rack: to, names: inTheWay.map((d) => d.name), devices: going, to: places, force: () => void send(from, to, places, true), bad: new Set(inTheWay.map((d) => d.id)), ghosts });
    } finally {
      seen.current.sending = false;
      set(null);
    }
  };
  const grip = useMemo<Grip>(() => {
    // The devices that go together: those picked when the one held is one of them, it first.
    const going = (d: Device) => {
      const { picked } = seen.current;
      if (!picked.has(d.id)) return [d.id];
      return [d.id, ...(standOf(d.rack_id!)?.devices ?? []).filter((x) => x.id !== d.id && picked.has(x.id) && x.position_u != null && x.height_u > 0).map((x) => x.id)];
    };
    const to = (d: Device, ids: number[], rack: number, du: number, bay?: number, keys = false) => {
      const [from, there] = [standOf(d.rack_id!), standOf(rack)];
      if (seen.current.sending || !from || !there) return;
      const next: Going = { ids, from: from.id, to: there.id, du: keepIn(there.height, from.devices, ids, du, from !== there), keys, ...(ids.length === 1 && bay ? { bay } : {}) };
      const was = now.current;
      if (was && was.ids[0] === d.id && was.du === next.du && was.bay === next.bay && was.to === next.to) return;
      setRefused(null);
      set(next);
    };
    return {
      // The racks stand on one floor and have units of one height, so a unit is at the same height
      // in all of them, and the units a device has come count in each.
      move: (d, du, bay, x) => {
        const at = seen.current.over?.(x, d);
        to(d, going(d), at?.rack ?? d.rack_id!, du, at && at.rack !== d.rack_id ? at.bay : bay);
      },
      step: (d, du, dx, face) => {
        const was = now.current?.ids[0] === d.id ? now.current : { ids: going(d), from: d.rack_id!, to: d.rack_id!, du: 0, bay: d.bay };
        // Left and right are the reader's; from behind, the bays run the other way.
        const way = face === "rear" ? -dx : dx;
        const bay = (was.bay ?? d.bay) + (was.ids.length === 1 ? way : 0);
        if (d.bays > 1 && was.ids.length === 1 && bay >= 1 && bay <= d.bays) return to(d, was.ids, was.to, was.du + du, bay, true);
        // Past the last bay, or as wide as the rack: to the one beside it, whose nearest bay it is.
        const list = seen.current.stands;
        const next = dx ? list[list.findIndex((s) => s.id === was.to) + dx] : undefined;
        to(d, was.ids, next?.id ?? was.to, was.du + du, next ? (way > 0 ? 1 : d.bays) : was.bay, true);
      },
      cancel: () => !seen.current.sending && set(null),
      drop: () => {
        const s = now.current;
        if (!s || seen.current.sending) return;
        const [from, there] = [standOf(s.from), standOf(s.to)];
        const held = from?.devices.find((d) => d.id === s.ids[0]);
        // Put down where it was: nothing to ask the server.
        if (!from || !there || !held || (from === there && s.du === 0 && (!s.bay || s.bay === held.bay))) return set(null);
        set(s, true);
        void send(
          from,
          there,
          shifted(from.devices, s).map((m) => ({ ...placeOf(m), rack_id: there.id })),
          false,
        );
      },
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // What is on the move and where it would stand, the one that is held first: its unit is the one
  // written beside the pointer.
  const held = useMemo(() => {
    const [from, to] = [stands.find((s) => s.id === state?.shift.from), stands.find((s) => s.id === state?.shift.to)];
    if (!state || !from || !to) return null;
    const at = shifted(from.devices, state.shift).sort((a, b) => Number(b.id === state.shift.ids[0]) - Number(a.id === state.shift.ids[0]));
    return at.length ? { from, to, at, bad: blockers(to.devices, at), sent: state.sent, keys: !!state.shift.keys } : null;
  }, [state, stands]);

  // in is what is drawn of it in a rack. A rack it has nothing to do with gets the same nothing
  // each time, so that a row of them is not drawn anew with every step.
  const drawn = useMemo(() => {
    const out = new Map<number, Drawn>();
    if (held) {
      const { from, to, at, sent } = held;
      const bad = new Set(held.bad.map((d) => d.id));
      const places = new Map(at.map((m) => [m.id, m]));
      if (from === to) out.set(to.id, { moving: { at: places, bad, sent } });
      else {
        out.set(from.id, { moving: { at: new Map(), away: new Set(places.keys()), bad: new Set(), sent } });
        out.set(to.id, { moving: { at: places, bad, sent }, ghosts: at });
      }
    } else if (refused?.bad.size) {
      // A refused move stays drawn, what was in the way in red, while the person decides.
      out.set(refused.rack.id, { moving: { at: new Map(), bad: refused.bad }, ghosts: refused.ghosts });
    }
    return out;
  }, [held, refused]);

  return { held, drawn: (rack: number) => drawn.get(rack) ?? still, grip, refused, drop: () => setRefused(null), force: () => refused?.force() };
}
