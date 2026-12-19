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

type Device = S["Device"];

// Place is where a device goes: units of a rack, or no rack at all.
export type Place = Pick<Mount, "id" | "position_u" | "face" | "bays" | "bay"> & { rack_id: number | null };

const placeOf = (d: Device): Place => ({ id: d.id, rack_id: d.rack_id ?? null, position_u: d.position_u ?? null, face: d.face, bays: d.bays, bay: d.bay });

// rackKeys are what a move changes: the devices, what their racks hold, and what is drawn of them.
export const rackKeys = ["devices", "device", "racks", "rack", "uplinks", "overview"];

// sendMove asks the server to move devices, all of them or none.
async function sendMove(devices: Device[], to: Place[], force: boolean) {
  const version = new Map(devices.map((d) => [d.id, d.version]));
  const items = to.map((p) => ({ ...p, version: version.get(p.id)! }));
  return (await call(api.POST("/devices/move", { body: { items, force } }))).items;
}

// Step is a move that was made: where its devices stood before and where they were put. over and
// overNow are whether they lay over another device there, which is how they go back to it.
type Step = { names: Map<number, string>; was: Place[]; now: Place[]; over: boolean; overNow: boolean };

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

export type Move = (devices: Device[], to: Place[], opts?: { rack?: string; force?: boolean; overlapped?: boolean }) => Promise<void>;

// useMoves moves devices and says so, with a button that moves them back, and keeps what was done
// on this page, to be taken back and done again one after another. rack is where they went, when
// it is another rack than the page is about.
export function useMoves() {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const problem = useProblemText();
  const [steps, setSteps] = useState<{ past: Step[]; future: Step[] }>({ past: [], future: [] });
  const [busy, setBusy] = useState(false);
  const now = useRef({ steps, busy: false });
  now.current.steps = steps;
  const refresh = () => Promise.all(rackKeys.map((k) => qc.invalidateQueries({ queryKey: [k] })));
  const without = (list: Step[], s: Step) => list.filter((x) => x !== s);

  // take moves the devices of a step the other way: back to where they stood, or there again.
  // Devices someone else has moved since stay where they were put, and the step is forgotten.
  const take = async (step: Step, undo: boolean) => {
    if (now.current.busy) return;
    now.current.busy = true;
    setBusy(true);
    const [from, to, force] = undo ? [step.now, step.was, step.over] : [step.was, step.now, step.overNow];
    try {
      const here = await asTheyAre(from);
      const astray = from.filter((p) => !here.has(p.id) || !samePlace(placeOf(here.get(p.id)!), p));
      if (astray.length) {
        setSteps((s) => ({ past: without(s.past, step), future: without(s.future, step) }));
        toast(t("rack.undo.astray", { names: astray.map((p) => step.names.get(p.id)).join(", ") }), "bad");
        return;
      }
      await sendMove([...here.values()], to, force);
      setSteps((s) => (undo ? { past: without(s.past, step), future: [...s.future, step] } : { past: [...s.past, step], future: without(s.future, step) }));
      toast(t(undo ? "rack.undone" : "rack.redone"));
    } catch (e) {
      toast(t(undo ? "rack.undo.refused" : "rack.redo.refused", { why: problem(e) }), "bad");
    } finally {
      await refresh();
      now.current.busy = false;
      setBusy(false);
    }
  };

  const move: Move = async (devices, to, opts = {}) => {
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
    setSteps((s) => ({ past: [...s.past, step], future: [] }));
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
            : t("rack.moved.n", { n: to.length });
    // Pressed after the step was taken back by the keys, the button has nothing left to do.
    toast(text, "ok", { action: { label: t("rack.undo"), run: () => void (now.current.steps.past.includes(step) && take(step, true)) } });
  };
  const last = (list: Step[]) => list[list.length - 1];
  return {
    move,
    busy,
    undo: last(steps.past) && (() => void take(last(now.current.steps.past)!, true)),
    redo: last(steps.future) && (() => void take(last(now.current.steps.future)!, false)),
  };
}

// Refused is a move the server did not make: what was asked, why not, and the same again with
// force, when only other devices were in the way.
// bad is what was in the way, and ghosts where the devices would have stood, to be drawn until
// the person has chosen.
export type Refused = { error: unknown; names: string[]; devices: Device[]; to: Place[]; bad: Set<number>; ghosts: (Mount & { name: string })[] };

// useMover holds a move under way in the drawing. What is picked moves along with the device that
// is held; everything that would be in the way is marked before it is put down.
export function useMover(rackId: number, height: number, devices: Device[], picked: Set<number>, move: Move) {
  const [state, setState] = useState<{ shift: Shift; sent: boolean } | null>(null);
  const [refused, setRefused] = useState<Refused | null>(null);
  // The drawing puts a device down in the same breath as it last moved it: the newest shift and
  // devices are read from here, not from the last render.
  const now = useRef<Shift | null>(null);
  const seen = useRef({ devices, picked, sending: false });
  seen.current.devices = devices;
  seen.current.picked = picked;
  const mover = useRef(move);
  mover.current = move;

  const set = (s: Shift | null, sent = false) => {
    now.current = s;
    setState(s && { shift: s, sent });
  };
  const send = async (to: Place[], force: boolean) => {
    const all = seen.current.devices;
    const ids = new Set(to.map((p) => p.id));
    const going = all.filter((d) => ids.has(d.id));
    const rest = all.filter((d) => !ids.has(d.id));
    seen.current.sending = true;
    setRefused(null);
    try {
      await mover.current(going, to, { force, overlapped: going.some((d) => inWay(all, d).length > 0) });
    } catch (error) {
      const at = new Map(to.map((p) => [p.id, p]));
      const ghosts = going.map((d) => ({ ...d, ...at.get(d.id)! }));
      const inTheWay = blockers(rest, ghosts);
      setRefused({ error, names: inTheWay.map((d) => d.name), devices: going, to, bad: new Set(inTheWay.map((d) => d.id)), ghosts });
    } finally {
      seen.current.sending = false;
      set(null);
    }
  };
  const grip = useMemo<Grip>(() => {
    // The devices that go together: those picked when the one held is one of them, it first.
    const going = (d: Device) => {
      const { picked, devices } = seen.current;
      if (!picked.has(d.id)) return [d.id];
      return [d.id, ...devices.filter((x) => x.id !== d.id && picked.has(x.id) && x.position_u != null && x.height_u > 0).map((x) => x.id)];
    };
    const to = (d: Device, ids: number[], du: number, bay?: number) => {
      if (seen.current.sending) return;
      const next: Shift = { ids, du: keepIn(height, seen.current.devices, ids, du), ...(ids.length === 1 && bay ? { bay } : {}) };
      const was = now.current;
      if (was && was.ids[0] === d.id && was.du === next.du && was.bay === next.bay) return;
      setRefused(null);
      set(next);
    };
    return {
      move: (d, du, bay) => to(d, going(d), du, bay),
      step: (d, du, dbay) => {
        const was = now.current?.ids[0] === d.id ? now.current : { ids: going(d), du: 0, bay: d.bay };
        to(d, was.ids, was.du + du, Math.min(d.bays, Math.max(1, (was.bay ?? d.bay) + dbay)));
      },
      cancel: () => !seen.current.sending && set(null),
      drop: () => {
        const s = now.current;
        if (!s || seen.current.sending) return;
        const held = seen.current.devices.find((d) => d.id === s.ids[0]);
        // Put down where it was: nothing to ask the server.
        if (!held || (s.du === 0 && (!s.bay || s.bay === held.bay))) return set(null);
        set(s, true);
        void send(
          shifted(seen.current.devices, s).map((m) => ({ ...placeOf(m), rack_id: rackId })),
          false,
        );
      },
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [rackId, height]);

  const moving = useMemo<Moving | null>(() => {
    if (!state) return null;
    const at = shifted(devices, state.shift);
    // The one that is held first: its unit is the one written beside the pointer.
    at.sort((a, b) => Number(b.id === state.shift.ids[0]) - Number(a.id === state.shift.ids[0]));
    return { at: new Map(at.map((m) => [m.id, m])), bad: new Set(blockers(devices, at).map((d) => d.id)), sent: state.sent };
  }, [state, devices]);

  // A refused move stays drawn, what was in the way in red, while the person decides.
  const asked = useMemo<Moving | null>(() => (refused?.bad.size ? { at: new Map(), bad: refused.bad } : null), [refused]);

  return { moving: moving ?? asked, ghosts: moving || !asked ? undefined : refused!.ghosts, grip, refused, drop: () => setRefused(null), force: () => refused && void send(refused.to, true) };
}
