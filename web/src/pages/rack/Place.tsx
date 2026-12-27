// Giving devices a place in a rack, in a sheet with the rack drawn beside the fields: sending
// devices to another rack, mounting those that are in none, and adding several at once. Where they
// would stand is drawn over what is there, and what is in the way is red before anything is asked
// of the server.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { MapPinned, Search } from "lucide-react";
import { useMemo, useRef, useState, type ReactNode } from "react";
import { ask } from "../../api/ask";
import { ApiError, api, call, type S } from "../../api/client";
import { useMe } from "../../api/queries";
import { BayField } from "../../components/BayField";
import { ErrorNote, Status, StatusDot } from "../../components/Bits";
import { blankDevice } from "../../components/DeviceForm";
import { Elevation, type Spot } from "../../components/Elevation";
import { Combo, Field, Segmented, Toggle, useDebounced, type Option } from "../../components/Fields";
import { KindIcon } from "../../components/KindIcon";
import { Sheet, useToast } from "../../components/Layer";
import { MakerField, ModelField } from "../../components/ModelField";
import { fromFacts, whatText, type Taken } from "../../lib/models";
import { RackLoad } from "../../components/RackLoad";
import { useT } from "../../i18n";
import { useKept } from "../../components/kept";
import { addressesFrom } from "../../lib/ip";
import { kinds } from "../../lib/kinds";
import { blockers, fitRack, inWay, othersIn, placeAll, roomFor, rowPlaces, type Face, type Mount } from "../../lib/rackfit";
import { isKept, type Fill, type Kept } from "../../lib/reserve";
import { reasonsShown, whyText } from "../../lib/space";
import { useSheetUnit } from "../../lib/unit";
import { everywhere, mayAt, racksFor } from "../../lib/where";
import { useUnsaved } from "../../components/Unsaved";
import { Levels } from "../space/Levels";
import { PickPlace } from "../space/PickPlace";
import { rackKeys, type Move, type Place } from "./move";

type Device = S["Device"];
type Ghost = Mount & { name: string };

export const useRackDevices = (id: number | null) => useQuery({ ...ask.devicesOf(id), enabled: !!id });

// PlaceDrawing is the rack with the devices drawn where they would stand. A free unit pressed is
// where they start. A move step of a work order draws its device with it too.
// kept is the units reserved in it; one that is being given another place is left out by who draws it.
export function PlaceDrawing({ rack, inRack, ghosts, face, kept, onStart }: { rack: Pick<S["Rack"], "name" | "height_u" | "taken">; inRack: Device[]; ghosts: Ghost[]; face: Face; kept?: readonly Kept[]; onStart: (s: Spot) => void }) {
  const { t } = useT();
  const fit = useMemo(() => fitRack(rack.height_u, [...inRack, ...othersIn(rack.taken)]), [rack.height_u, rack.taken, inRack]);
  const byId = useMemo(() => new Map(inRack.map((d) => [d.id, d])), [inRack]);
  const bad = useMemo(() => new Set(blockers(inRack, ghosts).map((d) => d.id)), [inRack, ghosts]);
  const moving = useMemo(() => ({ at: new Map<number, Mount>(), bad }), [bad]);
  // The whole rack beside the fields without scrolling, and units no higher than they need.
  const uh = useSheetUnit(rack.height_u);
  return (
    <div>
      <div className="mb-1.5 flex items-baseline gap-2 pl-7">
        <span className="mono">{rack.name}</span>
        <span className="text-ink-3">{t(`rack.${face}`)}</span>
      </div>
      <Elevation height={rack.height_u} fit={fit} devices={byId} face={face} uh={uh} compact moving={moving} ghosts={ghosts} kept={kept} onAdd={onStart} addWords={t("rack.place.here")} />
    </div>
  );
}

// wayOf parts what is in the way: the devices, and the reservations of others.
export const wayOf = (list: Ghost[]) => ({ names: list.filter((d) => !isKept(d)).map((d) => d.name), reserved: list.filter(isKept).map((d) => d.name) });

// Why is what stands in the way of the devices where they are drawn, with the switch that puts
// them there anyway.
function Why({ names, reserved = [], above, none, force, onForce }: { names: string[]; reserved?: string[]; above: boolean; none?: string; force: boolean; onForce: (v: boolean) => void }) {
  const { t } = useT();
  if (!names.length && !reserved.length && !above && !none) return null;
  return (
    <div className="flex flex-col gap-2.5" role="status">
      <div className="flex items-start gap-2.5">
        <span className={`dot mt-1.5 ${none ? "dot-warn" : "dot-bad"}`} />
        <span className="min-w-0 [overflow-wrap:anywhere]">
          {none ?? (above ? t("rack.place.above") : [names.length && t("rack.place.blocked", { names: names.join(", ") }), reserved.length && t("rack.place.reserved", { names: reserved.join(", ") })].filter(Boolean).join(" "))}
        </span>
      </div>
      {!none && !above && <Toggle checked={force} onChange={onForce} label={t(reserved.length && !names.length ? "rack.force.reserved" : "rack.place.force")} />}
    </div>
  );
}

const faces = (t: (k: string) => string) => (["front", "rear"] as const).map((v) => ({ value: v, label: t(`rack.${v}`) }));

// Two columns, the fields and the rack; on a phone the rack under the fields.
export function Sides({ fields, drawing }: { fields: ReactNode; drawing: ReactNode }) {
  return (
    <div className={`grid gap-x-6 gap-y-5 ${drawing ? "sm:grid-cols-[minmax(0,1fr)_300px]" : ""}`}>
      <div className="flex min-w-0 flex-col gap-4">{fields}</div>
      {drawing && <div className="min-w-0">{drawing}</div>}
    </div>
  );
}

// StartField is the first unit, typed; the drawing beside it takes it by a press.
function StartField({ value, onChange, max }: { value: number | null; onChange: (v: number | null) => void; max: number }) {
  const { t } = useT();
  return (
    <Field label={t("rack.place.start")}>
      {(id) => <input id={id} className="field mono" type="number" min={1} max={max} value={value ?? ""} onChange={(e) => onChange(e.target.value === "" ? null : Number(e.target.value))} />}
    </Field>
  );
}

// PLACED is how many devices the server looks for a place for at once.
const PLACED = 100;

// After is what the rack has with the devices in it: its units, its power, its weight and the circuits it hangs on, or what of
// that it has too little of. The units that are taken are said beside the drawing, and too much weight over this (RackLoad).
function After({ devices, rack }: { devices: Device[]; rack: number }) {
  const { t, locale } = useT();
  const query = { device: devices.map((d) => d.id), rack, limit: 1 };
  const q = useQuery({ queryKey: ["space", query], queryFn: () => call(api.GET("/space", { params: { query } })), placeholderData: (was) => (was?.racks[0]?.rack_id === rack || was?.refused[0]?.rack_id === rack ? was : undefined) });
  const found = q.data?.racks[0];
  const short = reasonsShown(q.data?.refused[0]?.reasons ?? []).filter((r) => !["no_units", "status", "weight"].includes(r.code));
  if (found)
    return (
      <div data-after className="border-t border-line pt-4">
        <Levels found={found} />
      </div>
    );
  if (short.length === 0) return null;
  return (
    <ul data-after className="flex flex-col gap-1.5" role="status">
      {short.map((r, i) => (
        <li key={i} className="flex items-start gap-2.5">
          <span className="dot dot-warn mt-1.5" />
          <span className="min-w-0 [overflow-wrap:anywhere]">{whyText(t, locale, r)}</span>
        </li>
      ))}
    </ul>
  );
}

// reaches is whether any of them would stand above the rack's top.
const reaches = (placed: Mount[], height: number) => placed.some((d) => d.position_u != null && d.height_u > 0 && d.position_u + d.height_u - 1 > height);

// SendSheet moves devices of a rack to another one, to other units of theirs, or out of it. Without
// from they are in no rack yet, or in several.
export function SendSheet({ devices, from, move, onClose, onDone }: { devices: Device[]; from?: Pick<S["Rack"], "id">; move: Move; onClose: () => void; onDone: () => void }) {
  const { t } = useT();
  const me = useMe().data;
  const racks = useQuery({ queryKey: ["racks"], queryFn: () => call(api.GET("/racks")) });
  // The rack they are in at first: its units are there to choose from at once.
  const [to, setTo] = useState<number | null>(from?.id ?? null);
  const [out, setOut] = useState(false);
  // Null until the person says otherwise: the first place they fit.
  const [start, setStart] = useState<number | null | undefined>(undefined);
  // Null while they face both ways and nobody has said otherwise: each keeps its own.
  const [face, setFace] = useState<Face | null>(devices.every((d) => d.face === devices[0]!.face) ? devices[0]!.face : null);
  const [force, setForce] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const [finding, setFinding] = useState(false);
  // spots are where the search of a rack has a place for each, for a rack without one for all of them as they stand.
  const [spots, setSpots] = useState<ReadonlyMap<number, S["SpacePlace"]> | null>(null);
  const rack = racks.data?.items.find((r) => r.id === to);
  const there = useRackDevices(to);
  const mates = useRackDevices(from?.id ?? null).data?.items;
  // One that stands upright beside the units has none to choose.
  const inUnits = devices.some((d) => d.height_u > 0);
  // What stays in the rack: those that move are not in their own way.
  const stays = useMemo(() => (there.data?.items ?? []).filter((d) => !devices.some((x) => x.id === d.id)), [there.data, devices]);
  // The bay pressed, for one device that takes a part of the width.
  const [bay, setBay] = useState<number | null>(null);
  // Where units are reserved no place is offered; those of others are in the way.
  const kept = useKept(to);
  const turned = useMemo(() => devices.map((d) => ({ ...d, face: face ?? d.face, bay: (devices.length === 1 && bay) || d.bay })), [devices, face, bay]);
  // Those of one rack keep the way they stand to each other; of several they may stand at the same
  // units, and go one over the other.
  const together = devices.every((d) => d.rack_id === devices[0]!.rack_id);
  const first = useMemo(() => (rack && there.data ? roomFor(rack.height_u, [...stays, ...kept.mounts], turned, together) : null), [rack, there.data, stays, kept.mounts, turned, together]);
  // In their own rack they start where they are, so that nothing moves until a unit is chosen.
  const own = from && to === from.id ? Math.min(...devices.map((d) => (d.height_u > 0 && d.position_u) || Infinity)) : Infinity;
  const at = start === undefined ? (Number.isFinite(own) ? own : first) : start;
  const placed = useMemo(() => (at ? placeAll(turned, at, together) : spots ? turned.map((d) => ({ ...d, position_u: spots.get(d.id)?.position_u ?? null, bay: spots.get(d.id)?.bay ?? d.bay })) : []), [turned, at, together, spots]);
  const same = !out && !!from && to === from.id && placed.every((p) => devices.some((d) => d.id === p.id && (d.position_u ?? null) === (p.position_u ?? null) && d.face === p.face && d.bay === p.bay));
  const { names: bad, reserved } = useMemo(() => wayOf(blockers<Ghost>([...stays, ...kept.theirs], placed)), [stays, kept.theirs, placed]);
  const above = !!rack && reaches(placed, rack.height_u);
  const options: Option<number>[] = [
    ...(devices.some((d) => d.rack_id != null) && devices.every((d) => everywhere(me, "operator") || (!!me && !!d.team && !d.team.inherited && mayAt(me, "operator", { team: d.team }))) ? [{ value: 0, label: t("rack.place.out"), text: t("rack.place.out") }] : []),
    ...racksFor(me, racks.data?.items ?? []).map((r) => ({ value: r.id, label: r.name, text: `${r.name} ${r.room_name}`, hint: r.room_name })),
  ];
  const go = async () => {
    setBusy(true);
    setErr(null);
    try {
      const places: Place[] = out
        ? devices.map((d) => ({ id: d.id, rack_id: null, position_u: null, face: d.face, bays: d.bays, bay: d.bay }))
        : placed.map((d) => ({ id: d.id, rack_id: rack!.id, position_u: d.position_u ?? null, face: d.face, bays: d.bays, bay: d.bay }));
      await move(devices, places, { rack: rack && rack.id !== from?.id ? rack.name : undefined, force, overlapped: devices.some((d) => inWay(mates ?? [], d).length > 0) });
      onDone();
      onClose();
    } catch (e) {
      setErr(e);
      setBusy(false);
    }
  };
  const ready = out || (!!rack && placed.length > 0 && !same && !above && (bad.length + reserved.length === 0 || force));
  return (
    <Sheet
      title={devices.length === 1 ? t("rack.place.title", { name: devices[0]!.name }) : t("rack.place.title.n", { n: devices.length })}
      onClose={onClose}
      hold={() => busy}
      width={720}
      footer={
        <>
          <button className="btn" onClick={onClose} disabled={busy}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" onClick={go} disabled={!ready || busy}>
            {t("rack.place.go")}
          </button>
        </>
      }
    >
      <Sides
        fields={
          <>
            {err != null && <ErrorNote error={err} />}
            <Field label={t("rack.place.to")} hint={out ? t("rack.place.outside") : undefined}>
              {(id) => (
                <Combo
                  id={id}
                  value={out ? 0 : (to ?? -1)}
                  placeholder={t("device.rack")}
                  options={options}
                  onChange={(v) => {
                    setOut(v === 0);
                    setTo(v > 0 ? v : null);
                    setStart(undefined);
                    setSpots(null);
                    setBay(null);
                    setForce(false);
                  }}
                />
              )}
            </Field>
            {/* The racks that take them, the best first: a list of names said nothing of which has the power for them. */}
            {inUnits && devices.length <= PLACED && (racks.data?.items.length ?? 0) > 1 && (
              <div className="-mt-1.5">
                <button type="button" className="btn btn-sm" onClick={() => setFinding(true)}>
                  <MapPinned size={14} /> {t("rack.place.find")}
                </button>
              </div>
            )}
            {rack && inUnits && (
              <div className="grid grid-cols-2 gap-4">
                <StartField value={at} onChange={setStart} max={rack.height_u} />
                <Field label={t("device.face")}>{() => <Segmented<Face | ""> value={face ?? ""} onChange={(v) => v && setFace(v)} options={faces(t)} />}</Field>
              </div>
            )}
            {rack && there.data && <Why names={bad} reserved={reserved} above={above} none={placed.length === 0 && start === undefined ? t("rack.place.none", { rack: rack.name }) : undefined} force={force} onForce={setForce} />}
            {rack && there.data && rack.id !== from?.id && <RackLoad rack={rack} devices={[...stays, ...devices]} />}
            {rack && rack.id !== from?.id && inUnits && devices.length <= PLACED && <After devices={devices} rack={rack.id} />}
            <DeviceNames devices={devices} placed={placed} />
          </>
        }
        drawing={
          rack && there.data ? (
            <PlaceDrawing
              rack={rack}
              inRack={stays}
              ghosts={placed}
              face={face ?? "front"}
              kept={kept.all}
              onStart={(s) => {
                setStart(s.position_u);
                if (s.bays > 1 && s.bays === devices[0]!.bays) setBay(s.bay);
              }}
            />
          ) : null
        }
      />
      {finding && (
        <PickPlace
          moving={devices.map((d) => d.id)}
          not={from?.id}
          onPick={(p) => {
            setOut(false);
            setTo(p.rack_id);
            // Several go as they stand to each other where the rack has room for that, and else each where it found a place.
            setStart(devices.length === 1 ? p.position_u : undefined);
            setSpots(new Map(p.places.flatMap((x) => (x.device_id ? [[x.device_id, x] as const] : []))));
            setBay(devices.length === 1 ? p.bay : null);
            setForce(false);
            setFinding(false);
          }}
          onClose={() => setFinding(false)}
        />
      )}
    </Sheet>
  );
}

// DeviceNames lists what is being placed, each with the unit it would have.
function DeviceNames({ devices, placed }: { devices: { id: number; name: string; kind: string }[]; placed: Mount[] }) {
  const at = new Map(placed.map((p) => [p.id, p]));
  return (
    <ul className="max-h-[360px] overflow-y-auto border-t border-line">
      {devices.map((d) => {
        const p = at.get(d.id);
        return (
          <li key={d.id} className="flex h-8 items-center gap-2.5 border-b border-line-soft">
            <KindIcon kind={d.kind} className="text-ink-3" />
            <span className="min-w-0 flex-1 truncate">{d.name}</span>
            <span className="mono text-ink-3">{p?.position_u ? `U${p.position_u}${(p.bays ?? 1) > 1 ? ` ${p.bay}/${p.bays}` : ""}` : ""}</span>
          </li>
        );
      })}
    </ul>
  );
}

// Adding to a rack is one of four: a new device (the device form), one that is in no rack yet,
// several new ones, or units kept for what is to come. Each is a sheet of its own with the choice at its top.
export const addModes = ["new", "outside", "many", "keep"] as const;
export type AddMode = (typeof addModes)[number];

export function AddModes({ mode, onMode }: { mode: AddMode; onMode: (m: AddMode) => void }) {
  const { t } = useT();
  return (
    <div className="mb-4 border-b border-line pb-3">
      <Segmented value={mode} onChange={onMode} options={addModes.map((m) => ({ value: m, label: t(`rack.add.${m}`) }))} />
    </div>
  );
}

// MountSheet puts devices that are in no rack into this one, or those of it that are in no unit.
export function MountSheet({ rack, inRack, spot, mode, move, onMode, onClose }: { rack: S["Rack"]; inRack: Device[]; spot: Spot | null; mode: AddMode; move: Move; onMode: (m: AddMode) => void; onClose: () => void }) {
  const { t } = useT();
  const [text, setText] = useState("");
  const q = useDebounced(text.trim(), 200);
  const found = useQuery({
    queryKey: ["devices", { unplaced: true, q, limit: 200 }],
    queryFn: () => call(api.GET("/devices", { params: { query: { unplaced: true, q: q || undefined, limit: 200, sort: "name" } } })),
  });
  const [chosen, setChosen] = useState<Device[]>([]);
  const [start, setStart] = useState<number | null | undefined>(spot?.position_u);
  const [bay, setBay] = useState(spot?.bay ?? 1);
  const [face, setFace] = useState<Face>(spot?.face ?? "front");
  const [force, setForce] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  // Those in this rack without a unit come first: they are here already, and only lack a place.
  const loose = inRack.filter((d) => d.position_u == null && d.height_u > 0 && (!q || d.name.toLowerCase().includes(q.toLowerCase())));
  const list = [...loose, ...(found.data?.items ?? []).filter((d) => d.rack_id == null)];
  const stays = useMemo(() => inRack.filter((d) => !chosen.some((x) => x.id === d.id)), [inRack, chosen]);
  const turned = useMemo(() => chosen.map((d) => ({ ...d, face, position_u: null })), [chosen, face]);
  const kept = useKept(rack.id);
  const first = useMemo(() => (turned.length ? roomFor(rack.height_u, [...stays, ...kept.mounts], turned, false) : null), [rack.height_u, stays, kept.mounts, turned]);
  const at = start === undefined ? first : start;
  const placed = useMemo(() => (at ? placeAll(turned, at, false, start === undefined ? 1 : bay) : []), [turned, at, start, bay]);
  const { names: bad, reserved } = useMemo(() => wayOf(blockers<Ghost>([...stays, ...kept.theirs], placed)), [stays, kept.theirs, placed]);
  const above = reaches(placed, rack.height_u);
  const { hold, close, swap, question } = useUnsaved(chosen.length > 0, busy, onClose);
  // The list stops at the first 200: said, as the one looked for may be after them.
  const more = found.data && found.data.total > found.data.items.length ? found.data.total : 0;
  const toggle = (d: Device) => setChosen((c) => (c.some((x) => x.id === d.id) ? c.filter((x) => x.id !== d.id) : [...c, d]));
  const go = async () => {
    setBusy(true);
    setErr(null);
    try {
      await move(
        chosen,
        placed.map((d) => ({ id: d.id, rack_id: rack.id, position_u: d.position_u ?? null, face, bays: d.bays, bay: d.bay })),
        { force },
      );
      onClose();
    } catch (e) {
      setErr(e);
      setBusy(false);
    }
  };
  return (
    <Sheet
      title={t("devices.add")}
      onClose={onClose}
      hold={hold}
      width={720}
      footer={
        <>
          <button className="btn" onClick={close} disabled={busy}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" onClick={go} disabled={busy || !chosen.length || at == null || above || (bad.length + reserved.length > 0 && !force)}>
            {t("rack.mount.go")}
          </button>
        </>
      }
    >
      <AddModes mode={mode} onMode={(m) => m !== mode && swap(() => onMode(m))} />
      <Sides
        fields={
          <>
            {err != null && <ErrorNote error={err} />}
            {found.error && !found.data && <ErrorNote error={found.error} retry={() => found.refetch()} />}
            <div>
              <div className="relative">
                <Search size={14} className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-ink-3" />
                <input data-find="" className="field pl-8" autoFocus placeholder={t("rack.mount.find")} aria-label={t("rack.mount.find")} value={text} onChange={(e) => setText(e.target.value)} />
              </div>
              {found.data && list.length === 0 && <p className="mt-3 text-ink-3">{q ? t("rack.mount.none_match") : t("rack.mount.none")}</p>}
              {/* The boxes and the heights stand under the ends of the fields, and the tone of the row under
                  the pointer reaches past them. */}
              <ul className="-mx-2 mt-3 max-h-[280px] overflow-y-auto px-2">
                {list.map((d) => (
                  <li key={d.id} className="border-b border-line-soft">
                    <label className="relative isolate flex h-9 cursor-pointer items-center gap-2.5 before:absolute before:-inset-x-2 before:inset-y-0 before:-z-10 before:content-[''] hover:before:bg-[var(--hover)]">
                      <input type="checkbox" className="check" checked={chosen.some((x) => x.id === d.id)} onChange={() => toggle(d)} />
                      <StatusDot status={d.status} />
                      <KindIcon kind={d.kind} className="text-ink-3" />
                      <span className="min-w-0 flex-1 truncate">{d.name}</span>
                      <span className="max-w-[140px] truncate text-ink-3">{d.observed.model || d.recorded_model}</span>
                      <span className="mono w-7 text-right text-ink-3">{d.height_u}U</span>
                    </label>
                  </li>
                ))}
              </ul>
              {more > 0 && <p className="mt-2 text-ink-3">{t("rack.mount.more", { n: found.data!.items.length, total: more })}</p>}
            </div>
            <div className="grid grid-cols-2 gap-4">
              <StartField value={at ?? null} onChange={setStart} max={rack.height_u} />
              <Field label={t("device.face")}>{() => <Segmented value={face} onChange={setFace} options={faces(t)} />}</Field>
            </div>
            {chosen.length > 0 && <Why names={bad} reserved={reserved} above={above} none={at == null && start === undefined ? t("rack.place.none", { rack: rack.name }) : undefined} force={force} onForce={setForce} />}
            {chosen.some((d) => d.rack_id !== rack.id) && <RackLoad rack={rack} devices={[...stays, ...chosen]} />}
          </>
        }
        drawing={
          <PlaceDrawing
            rack={rack}
            inRack={stays}
            ghosts={placed}
            face={face}
            kept={kept.all}
            onStart={(s) => {
              setStart(s.position_u);
              setBay(s.bay);
            }}
          />
        }
      />
      {question}
    </Sheet>
  );
}

const statuses = ["active", "planned", "staged", "offline", "decommissioning", "failed"] as const;

// The most added in one go, as the server takes them.
const MOST = 500;
// The ids of the places of a row, apart from those of what a plan brings, which are below 0 too:
// two of one id were one device, and the one in the way of the other was not said to be.
const AHEAD = -1_000_000;

// ManySheet adds a row of devices: names that count on from the first, units that follow on from
// the first, the nodes of a chassis side by side. All of them are added or none is.
// ManyPlan takes them into steps of a work order instead, one each: under its title, with what
// stands over the form (the kind of step, and the rack, which is chosen there) and what the other
// steps bring to the rack and take out of it.
export type ManyPlan = {
  title: string;
  subtitle: string;
  // head is given a way to leave the form that asks first when something was typed.
  head: (leave: (go: () => void) => void) => ReactNode;
  comes: Ghost[];
  goes: Set<number>;
  save: (items: S["DeviceInput"][]) => Promise<void>;
};

// fill is what it starts with when the devices of a reservation come: it ends once they are stored.
export function ManySheet({ rack: to, inRack: there, spot, mode, onMode, onClose, plan, fill }: { rack: S["Rack"] | null; inRack: Device[]; spot: Spot | null; mode: AddMode; onMode: (m: AddMode) => void; onClose: () => void; plan?: ManyPlan; fill?: Fill }) {
  const { t, locale } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const roles = useQuery({ queryKey: ["roles"], queryFn: () => call(api.GET("/roles")) });
  // Until a rack is chosen for a plan there is none to stand in: one of no units, in which nothing
  // fits.
  const rack = to ?? { id: 0, name: "", height_u: 0 };
  const stays = useMemo(() => (plan ? there.filter((d) => !plan.goes.has(d.id)) : there), [there, plan]);
  const inRack: Ghost[] = useMemo(() => (plan ? [...stays, ...plan.comes] : stays), [stays, plan]);
  // The units of the reservation they come for are theirs; the others are in the way, but for one's own.
  const kept = useKept(to?.id ?? null, fill?.reservation);
  const [name, setName] = useState(fill?.name ?? "");
  const [count, setCount] = useState<number | null>(fill?.count ?? 4);
  const [kind, setKind] = useState<(typeof kinds)[number]>(fill?.kind ?? "server");
  const [status, setStatus] = useState<(typeof statuses)[number]>("active");
  const [role, setRole] = useState<number | null>(null);
  const [maker, setMaker] = useState(fill?.maker ?? "");
  const [model, setModel] = useState(fill?.model ?? "");
  // The addresses of the first; those after it have the ones that follow.
  const [host, setHost] = useState("");
  const [bmc, setBmc] = useState("");
  const [height, setHeight] = useState<number | null>(fill?.height ?? spot?.height_u ?? 1);
  const [weight, setWeight] = useState<number | null>(fill?.weight ?? null);
  const [bays, setBays] = useState(fill?.bays ?? spot?.bays ?? 1);
  const [bay, setBay] = useState(spot?.bay ?? 1);
  const [deep, setDeep] = useState(fill?.deep ?? true);
  // The power supplies of each; the outlets, of a PDU; the paired ports, of a patch panel.
  const [inlets, setInlets] = useState<number | null>(fill?.inlets ?? null);
  const [outlets, setOutlets] = useState<number | null>(null);
  const [pairs, setPairs] = useState<number | null>(null);
  // A model that is picked brings what is known of it. One that was typed whole is asked for as its field is
  // left, and brings only what nobody has set.
  const [filled, setFilled] = useState<{ from: Taken["from"]; what: string } | null>(null);
  const asked = useRef("");
  // What the last model brought: that is not what somebody set, and goes when another takes its place.
  const brought = useRef<Partial<Taken>>({});
  const take = (m: Taken, typed = false) => {
    const was = brought.current;
    const free = <T,>(now: T, blank: T, before: T | undefined) => !typed || now === blank || (before !== undefined && now === before);
    const u = spot?.height_u ?? 1;
    if (!typed) {
      setModel(m.model);
      setMaker(m.manufacturer);
    }
    // got is what of it goes into the form, which is said under the field.
    const got: Partial<Taken> = {};
    if (free(kind, "server", was.kind) && (m.kind || was.kind)) setKind(((got.kind = m.kind) ?? "server") as typeof kind);
    if (free(height, u, was.height_u) && (m.height_u != null || was.height_u != null)) setHeight((got.height_u = m.height_u) ?? u);
    if (free(deep, true, was.full_depth) && (m.full_depth != null || was.full_depth != null)) setDeep((got.full_depth = m.full_depth) ?? true);
    if (free(bays, 1, was.bays)) {
      setBays((got.bays = m.bays));
      setBay(1);
    }
    if (free(weight, null, was.weight_kg)) setWeight((got.weight_kg = m.weight_kg) ?? null);
    if (free(inlets, null, was.power_inlets)) setInlets((got.power_inlets = m.power_inlets) ?? null);
    if (free(outlets, null, was.pdu_outlets)) setOutlets((got.pdu_outlets = m.pdu_outlets) ?? null);
    if (free(pairs, null, was.panel_ports)) setPairs((got.panel_ports = m.panel_ports) ?? null);
    brought.current = got;
    const what = whatText(t, locale, { ...got, kind: got.kind ?? kind });
    setFilled(what ? { from: m.from, what } : null);
  };
  const lookUp = async () => {
    const key = `${maker.trim()}\n${model.trim()}`;
    if (!model.trim() || filled || asked.current === key) return;
    asked.current = key;
    const known = await call(api.GET("/device-models/facts", { params: { query: { manufacturer: maker.trim() || undefined, model: model.trim() } } })).catch(() => undefined);
    if (known && asked.current === key) take(fromFacts(known) ?? { manufacturer: maker, model, bays: 1, from: "library" }, true);
  };
  const [face, setFace] = useState<Face>(fill?.face ?? spot?.face ?? "front");
  const [step, setStep] = useState<number | null>(null);
  const [start, setStart] = useState<number | null | undefined>(fill?.start ?? spot?.position_u);
  const [force, setForce] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<ApiError | null>(null);
  // sent is what the last press asked for: a refusal speaks of it, not of what the fields say by now.
  const [sent, setSent] = useState<S["DeviceInput"][]>([]);
  // Vertical PDUs stand beside the units, in none of them.
  const standing = height === 0;
  const h = height ?? 1;
  const n = Math.min(MOST, Math.max(0, Math.floor(count ?? 0)));
  const like = { height_u: h, face, full_depth: deep, bays };
  const apart = Math.max(1, step ?? h);
  // Each place of the row from a unit up, as devices that are not there yet.
  const from = (u: number) => rowPlaces({ name: name.trim(), count: n, position_u: u, step: apart, bay, ...like }).map((p, i) => ({ ...like, ...p, name: name.trim() && p.name, id: AHEAD - i }));
  const first = useMemo(() => {
    for (let u = 1; u <= rack.height_u; u++) {
      const row = from(u);
      if (reaches(row, rack.height_u)) return null;
      if (blockers<Ghost>([...inRack, ...kept.mounts], row).length === 0) return u;
    }
    return null;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [rack.height_u, inRack, kept.mounts, n, apart, bay, h, face, deep, bays]);
  const at = standing ? 1 : start === undefined ? first : start;
  const row = at ? from(at) : [];
  // Set closer than they are high they would lie over each other, which the server refuses.
  const tight = !standing && apart < h && n > bays - Math.min(bay, bays) + 1;
  // A field that the kind of device does not have says nothing, also when something was typed in it.
  const asks = { host: kind !== "patch_panel", bmc: ["server", "storage", "other"].includes(kind) };
  const hosts = asks.host && host.trim() ? addressesFrom(host, n) : [];
  const bmcs = asks.bmc && bmc.trim() ? addressesFrom(bmc, n) : [];
  const typed = JSON.stringify([name.trim(), count, kind, status, role, maker.trim(), model.trim(), host.trim(), bmc.trim(), height, weight, step, inlets, outlets, pairs]);
  const [blank] = useState(typed);
  const { hold, close, swap, question } = useUnsaved(typed !== blank, busy, onClose);
  const { names: bad, reserved } = wayOf(blockers<Ghost>([...inRack, ...kept.theirs], row));
  const above = reaches(row, rack.height_u);
  const add = async () => {
    setBusy(true);
    setErr(null);
    const items = row.map((p, i) => ({
      ...blankDevice(),
      ...like,
      name: p.name,
      kind,
      status,
      role_id: role,
      rack_id: rack.id,
      position_u: standing ? null : p.position_u,
      bay: p.bay,
      host_ip: hosts?.[i] ?? null,
      bmc_address: bmcs?.[i] ?? null,
      recorded_manufacturer: maker.trim(),
      recorded_model: model.trim(),
      weight_kg: weight || null,
      power_inlets: kind === "pdu" || kind === "patch_panel" ? null : inlets || null,
      pdu_outlets: kind === "pdu" ? outlets || null : null,
      panel_ports: kind === "patch_panel" ? pairs || null : null,
    }));
    setSent(items);
    try {
      if (plan) await plan.save(items);
      else {
        await call(api.POST("/devices/batch", { body: { items, force, ...(fill?.reservation ? { reservations: [fill.reservation] } : {}) } }));
        for (const k of rackKeys) void qc.invalidateQueries({ queryKey: [k] });
        toast(t("rack.many.done", { n: items.length }));
      }
      onClose();
    } catch (e) {
      setErr(e instanceof ApiError ? e : new ApiError(0, { status: 0, title: "", detail: "", code: "internal" } as S["Problem"]));
      setBusy(false);
    }
  };
  // What is taken already, of the devices that were sent: names, or addresses.
  const refused = (what: "name" | "host_ip" | "bmc_address") =>
    (err?.problem.fields ?? [])
      .filter((f) => f.code === "taken" && f.field.endsWith(`.${what}`))
      .map((f) => sent[Number(/^items\[(\d+)\]/.exec(f.field)?.[1] ?? -1)]?.[what])
      .filter((x): x is string => !!x);
  const taken = refused("name");
  const used = [...refused("host_ip"), ...refused("bmc_address")];
  const address = (first: string, set: (v: string) => void, list: string[] | null, label: string) => (
    <Field label={label} optional className={asks.host && asks.bmc ? "" : "col-span-2"} error={first.trim() && !list && n > 0 ? t("field.ip") : undefined} hint={list && n > 1 && list.length > 1 ? t("rack.many.names", { first: list[0]!, last: list[n - 1]! }) : undefined}>
      {(id) => <input id={id} className="field mono" spellCheck={false} autoComplete="off" value={first} onChange={(e) => set(e.target.value)} aria-invalid={(!!first.trim() && !list) || undefined} />}
    </Field>
  );
  const number = (v: number | null, set: (v: number | null) => void, min: number, max: number, placeholder?: string) => (id: string) => (
    <input id={id} className="field mono" type="number" min={min} max={max} placeholder={placeholder} value={v ?? ""} onChange={(e) => set(e.target.value === "" ? null : Number(e.target.value))} />
  );
  return (
    <Sheet
      title={plan?.title ?? t("devices.add")}
      subtitle={plan?.subtitle}
      onClose={onClose}
      hold={hold}
      problem={err}
      width={720}
      footer={
        <>
          <button className="btn" onClick={close} disabled={busy}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" onClick={add} disabled={busy || !to || !name.trim() || n < 1 || !hosts || !bmcs || at == null || above || tight || (bad.length + reserved.length > 0 && !force)}>
            {t(plan ? "work.step.plan_many" : "rack.many.go", { n })}
          </button>
        </>
      }
    >
      {plan ? plan.head(swap) : fill ? null : <AddModes mode={mode} onMode={(m) => m !== mode && swap(() => onMode(m))} />}
      <Sides
        fields={
          <>
            {err &&
              (taken.length > 0 ? (
                <p className="text-bad">{t("rack.many.taken", { names: taken.join(", ") })}</p>
              ) : used.length > 0 ? (
                <p className="text-bad">{t("rack.many.address_taken", { names: used.join(", ") })}</p>
              ) : (
                <ErrorNote error={err} />
              ))}
            <div className="grid grid-cols-2 gap-4">
              <Field label={t("rack.many.first")} hint={n > 1 && name.trim() ? t("rack.many.names", { first: row[0]?.name ?? name.trim(), last: row[n - 1]?.name ?? "" }) : undefined}>
                {(id) => <input id={id} className="field mono" autoFocus spellCheck={false} placeholder="cn001" value={name} onChange={(e) => setName(e.target.value)} />}
              </Field>
              <Field label={t("rack.many.count")}>{number(count, setCount, 1, MOST)}</Field>
              <Field label={t("device.kind")}>{(id) => <Combo id={id} value={kind} onChange={setKind} options={kinds.map((k) => ({ value: k, label: t(`kind.${k}`), icon: <KindIcon kind={k} plain className="text-ink-3" /> }))} />}</Field>
              <Field label={t("device.status")}>
                {(id) => <Combo id={id} value={status} onChange={setStatus} options={statuses.map((s) => ({ value: s, label: <Status status={s} />, text: t(`status.${s}`) }))} />}
              </Field>
              <Field label={t("device.manufacturer")}>{(id) => <MakerField id={id} value={maker} onChange={(v) => (setMaker(v), setFilled(null))} onLeave={() => void lookUp()} />}</Field>
              <Field label={t("device.model")} hint={filled ? t(`model.filled.${filled.from}`, { what: filled.what }) : undefined}>
                {(id) => (
                  <ModelField
                    id={id}
                    maker={maker}
                    value={model}
                    onChange={(v) => {
                      asked.current = "";
                      setModel(v);
                      setFilled(null);
                    }}
                    onTake={(m) => take(m)}
                    onLeave={() => void lookUp()}
                  />
                )}
              </Field>
              <Field label={t("device.role")}>
                {(id) => <Combo id={id} value={role} onChange={setRole} options={[{ value: null, label: t("device.no_role") }, ...(roles.data?.items ?? []).map((r) => ({ value: r.id as number | null, label: r.name }))]} />}
              </Field>
              {/* What of its power or its ports is counted, by the kind it is. */}
              {kind === "pdu" ? (
                <Field label={t("device.pdu_outlets")} optional>{number(outlets, setOutlets, 1, 200)}</Field>
              ) : kind === "patch_panel" ? (
                <Field label={t("device.panel_ports")} optional>{number(pairs, setPairs, 1, 512)}</Field>
              ) : (
                <Field label={t("device.power_inlets")} optional>{number(inlets, setInlets, 1, 32)}</Field>
              )}
              {!standing && <Field label={t("device.height")}>{number(height, setHeight, 0, rack.height_u, "1")}</Field>}
              <Field label={t("device.weight")} optional className={standing ? "col-span-2" : ""}>
                {(id) => (
                  <div className="with-unit">
                    <input id={id} className="field mono" type="number" min={0} max={10_000} step="any" value={weight ?? ""} onChange={(e) => setWeight(e.target.value === "" ? null : Number(e.target.value))} />
                    <span className="unit">kg</span>
                  </div>
                )}
              </Field>
              {to && <RackLoad className="col-span-2" rack={to} devices={[...stays, ...Array.from({ length: n }, () => ({ weight_kg: weight || null }))]} />}
              {asks.host && address(host, setHost, hosts, t("rack.many.host"))}
              {asks.bmc && address(bmc, setBmc, bmcs, t("rack.many.bmc"))}
              {(kind === "pdu" || standing) && (
                <Field label={t("device.stands")} hint={standing ? t("device.stands.hint") : undefined} className="col-span-2">
                  {() => <Segmented value={standing ? "beside" : "units"} onChange={(v) => setHeight(v === "beside" ? 0 : 1)} options={(["units", "beside"] as const).map((v) => ({ value: v, label: t(`device.stands.${v}`) }))} />}
                </Field>
              )}
              {!standing && (
                <>
                  <StartField value={at ?? null} onChange={setStart} max={rack.height_u} />
                  <Field label={t("rack.many.step")} error={tight ? t("rack.many.tight", { h }) : undefined}>
                    {(id) => (
                      <div className="with-unit">
                        {number(step, setStep, 1, rack.height_u, String(h))(id)}
                        <span className="unit">U</span>
                      </div>
                    )}
                  </Field>
                  <Field label={t("device.bays")} className="col-span-2">
                    {(id) => (
                      <BayField
                        id={id}
                        bays={bays}
                        bay={bay}
                        onChange={(b, at) => {
                          setBays(b);
                          setBay(at);
                        }}
                      />
                    )}
                  </Field>
                  <Field label={t("device.face")}>{() => <Segmented value={face} onChange={setFace} options={faces(t)} />}</Field>
                  <Field label={t("device.full_depth")}>{(id) => <Toggle id={id} checked={deep} onChange={setDeep} />}</Field>
                </>
              )}
            </div>
            {to && <Why names={bad} reserved={reserved} above={above} none={at == null && start === undefined ? t("rack.place.none", { rack: rack.name }) : undefined} force={force} onForce={setForce} />}
          </>
        }
        drawing={
          to && (
            <PlaceDrawing
              rack={to}
              inRack={stays}
              ghosts={[...(plan?.comes ?? []), ...(standing ? [] : row)]}
              face={face}
              kept={kept.all}
              onStart={(s) => {
                setStart(s.position_u);
                if (s.bays > 1 && s.bays === bays) setBay(s.bay);
              }}
            />
          )
        }
      />
      {question}
    </Sheet>
  );
}
