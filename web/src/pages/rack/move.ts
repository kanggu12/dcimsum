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

// useMoveDevices moves devices and says so, with a button that moves them back. rack is where they
// went, when it is another rack than the page is about.
export function useMoveDevices() {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const problem = useProblemText();
  const refresh = () => Promise.all(rackKeys.map((k) => qc.invalidateQueries({ queryKey: [k] })));
  return async (devices: Device[], to: Place[], opts: { rack?: string; force?: boolean; overlapped?: boolean } = {}) => {
    const was = devices.filter((d) => to.some((p) => p.id === d.id)).map(placeOf);
    let moved: Device[];
    try {
      moved = await sendMove(devices, to, !!opts.force);
    } catch (e) {
      // Someone moved or changed one of them meanwhile: the page shows where they are now.
      if (e instanceof ApiError && e.code === "version_conflict") void refresh();
      throw e;
    }
    await refresh();
    const back = async () => {
      try {
        // Where they were they may have overlapped something: that is how they go back. What came
        // to stand there since is not put under them.
        await sendMove(moved, was, !!opts.overlapped);
        await refresh();
        toast(t("rack.undone"));
      } catch (e) {
        void refresh();
        toast(t("rack.undo.refused", { why: problem(e) }), "bad");
      }
    };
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
    toast(text, "ok", { action: { label: t("rack.undo"), run: () => void back() } });
  };
}

// Refused is a move the server did not make: what was asked, why not, and the same again with
// force, when only other devices were in the way.
// bad is what was in the way, and ghosts where the devices would have stood, to be drawn until
// the person has chosen.
export type Refused = { error: unknown; names: string[]; devices: Device[]; to: Place[]; bad: Set<number>; ghosts: (Mount & { name: string })[] };

// useMover holds a move under way in the drawing. What is picked moves along with the device that
// is held; everything that would be in the way is marked before it is put down.
export function useMover(rackId: number, height: number, devices: Device[], picked: Set<number>) {
  const [state, setState] = useState<{ shift: Shift; sent: boolean } | null>(null);
  const [refused, setRefused] = useState<Refused | null>(null);
  const move = useMoveDevices();
  // The drawing puts a device down in the same breath as it last moved it: the newest shift and
  // devices are read from here, not from the last render.
  const now = useRef<Shift | null>(null);
  const seen = useRef({ devices, picked, sending: false });
  seen.current.devices = devices;
  seen.current.picked = picked;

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
      await move(going, to, { force, overlapped: going.some((d) => inWay(all, d).length > 0) });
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
      return [d.id, ...devices.filter((x) => x.id !== d.id && picked.has(x.id) && x.position_u != null).map((x) => x.id)];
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
