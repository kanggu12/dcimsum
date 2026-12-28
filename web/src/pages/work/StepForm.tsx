// A step of a work order in a side sheet, planned with the app's own pickers: the device, the rack
// and its unit, the ports. A move draws the rack beside the fields, as moving a device from the
// rack page does: where it would stand, and what is in the way, before anything is saved. New
// devices to put in are filled in on the forms that add them, one or several at once, which take
// them into steps instead of adding them; the sheet keeps its width and title then. A cable may go
// to a device that a step before it puts in, which is not on record yet. Nothing changes in the
// records until the step is marked done.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { ApiError, api, call, ifMatch, type S } from "../../api/client";
import { useMe } from "../../api/queries";
import { WireKind, cableKinds, type CableKind } from "../../components/CableForm";
import { DeviceForm, inputOf } from "../../components/DeviceForm";
import { DevicePicker, type Extra } from "../../components/DevicePicker";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Combo, Field, Segmented, Toggle } from "../../components/Fields";
import { useKept } from "../../components/kept";
import { useToast } from "../../components/Layer";
import { PortField } from "../../components/PortField";
import { useT } from "../../i18n";
import { ownKind } from "../../lib/cablekind";
import { blockers, namesFrom, roomFor, type Face, type Mount } from "../../lib/rackfit";
import { plannedAt, stepKinds, type Order, type Step } from "../../lib/work";
import { racksFor } from "../../lib/where";
import { ManySheet, PlaceDrawing, Sides, useRackDevices, wayOf } from "../rack/Place";

type Kind = (typeof stepKinds)[number];
type StepCable = NonNullable<S["WorkStepInput"]["cable"]>;

// Form is a step as the sheet holds it. The device at an end of a cable is a device on record, or
// one that an install step puts in, by the step's id below 0: no device has such an id. cableKind
// is null while nobody has picked one, and rest is what the cable of the step has that the sheet
// does not ask, which goes back as it came.
type Form = {
  kind: Kind;
  text: string;
  device: number | null;
  deviceName: string;
  rack: number | null;
  unit: string;
  face: "front" | "rear";
  del: boolean;
  port: string;
  other: number | null;
  otherName: string;
  otherPort: string;
  cableKind: CableKind | null;
  label: string;
  length: string;
  rest: Pick<StepCable, "status" | "color" | "description">;
  cable: number | null;
};

// endId is the device of an end as the form has it, and endOf the end as the API takes it.
const endId = (e?: S["StepEnd"]) => (e?.step_id ? -e.step_id : (e?.device_id ?? null));
const endOf = (id: number, port: string): S["StepEnd"] => (id < 0 ? { step_id: -id, port: port.trim() } : { device_id: id, port: port.trim() });

function formOf(s: Step | undefined, kind: Kind): Form {
  const c = s?.cable;
  return {
    kind: (s?.kind as Kind) ?? kind,
    text: s?.text ?? "",
    device: s?.device_id ?? endId(c?.a),
    deviceName: s?.kind === "move" || s?.kind === "remove" ? s.subject : (c?.a.device_name ?? ""),
    rack: s?.rack_id ?? null,
    unit: s?.position_u != null ? String(s.position_u) : "",
    face: (s?.face as Form["face"]) || "front",
    del: !!s?.delete_record,
    port: c?.a.port ?? "",
    other: endId(c?.b),
    otherName: c?.b?.device_name ?? "",
    otherPort: c?.b?.port ?? "",
    cableKind: (c?.kind as CableKind) ?? null,
    label: c?.label ?? "",
    length: c?.length_m != null ? String(c.length_m) : "",
    rest: { status: c?.status ?? "connected", color: c?.color, description: c?.description },
    cable: s?.cable_id ?? null,
  };
}

// firstKind is the kind a new step starts as: what the work order is for, or else what its last step
// was, as steps of one kind come after each other.
const firstKind = (w: Order): Kind => {
  if (w.kind === "install" || w.kind === "remove" || w.kind === "move") return w.kind;
  return (w.steps?.at(-1)?.kind as Kind) ?? "move";
};

// What a planned step changes on the pages: the work order, and the list's racks and counts.
const touched = ["work-order", "work-orders", "calendar"];

// The sheet's width whatever the kind: a put-in is the device form, as wide, and a move has the
// rack beside its fields.
const WIDTH = 720;
// How many of a device's cables a move names; the rest are counted.
const NAMED = 6;

export function StepForm({ order, step, onClose }: { order: Order; step?: Step; onClose: () => void }) {
  const { t } = useT();
  const qc = useQueryClient();
  const toast = useToast();
  const [start, setStart] = useState<Form>(() => formOf(step, firstKind(order)));
  const [f, setF] = useState(start);
  const set = (v: Partial<Form>) => setF((x) => ({ ...x, ...v }));
  const who = useMe().data;
  const racks = useQuery({ queryKey: ["racks"], queryFn: () => call(api.GET("/racks")) });
  // Several devices put in at once, each a step.
  const [many, setMany] = useState(false);
  // A move to another rack plans the steps for the cables of its device too, unless told not to.
  const [withCables, setWithCables] = useState(true);
  // A cable to disconnect being changed: its first end is where the form starts from. It is no change
  // of the person's: left as it opened, the sheet closes without asking.
  const was = useQuery({
    queryKey: ["cables", step?.cable_id],
    queryFn: () => call(api.GET("/cables/{id}", { params: { path: { id: step!.cable_id! } } })),
    enabled: step?.kind === "disconnect" && !!step.cable_id,
  });
  const [filled, setFilled] = useState(false);
  if (was.data && !filled) {
    setFilled(true);
    const end = { device: was.data.a.device_id, port: was.data.a.port };
    setStart((x) => ({ ...x, ...end }));
    setF((x) => ({ ...x, ...end }));
  }
  // The ports of the device of a disconnect, the same list the port field shows: a port typed in
  // full names its cable as one picked from the list does.
  const ports = useQuery({
    queryKey: ["device", f.device, "ports", { free: true }],
    queryFn: () => call(api.GET("/devices/{id}/ports", { params: { path: { id: f.device! }, query: { free: true } } })),
    enabled: f.kind === "disconnect" && !!f.device && f.device > 0,
  });
  const cableAt = ports.data?.items.find((p) => p.port.toLowerCase() === f.port.trim().toLowerCase())?.cable?.id ?? null;
  // cableOf is the cable of a disconnect: that of the port, or the step's own while the port is the
  // one it came with, or is not said (what a newer version of the step brings).
  const cableOf = (v: Form) => cableAt ?? (!v.port.trim() || (v.port === start.port && v.device === start.device) ? v.cable : null);
  const cable = f.kind === "disconnect" && f.port.trim() ? cableOf(f) : null;

  // What the install steps still to be done put in: the ends of a cable may be at them.
  const coming: Extra[] = useMemo(
    () => (order.steps ?? []).filter((s) => s.kind === "install" && !s.done_at && s.id !== step?.id && s.device).map((s) => ({ id: -s.id, name: s.device!.name, hint: t("work.step.coming", { n: s.seq }) })),
    [order.steps, step?.id, t],
  );
  // A cable into an outlet is a power cable until somebody says otherwise, as on the cable form.
  const kindOf = (id: number | null) => (id && id < 0 ? order.steps?.find((s) => s.id === -id)?.device?.kind : undefined);
  const endKind = (id: number | null) => ({ queryKey: ["device", id], queryFn: () => call(api.GET("/devices/{id}", { params: { path: { id: id! } } })), enabled: f.kind === "connect" && !!id && id > 0 });
  const ends = [useQuery(endKind(f.device)).data?.kind ?? kindOf(f.device), useQuery(endKind(f.other)).data?.kind ?? kindOf(f.other)];
  const cableKind = f.cableKind ?? ownKind([{ kind: ends[0], port: f.port }, { kind: ends[1], port: f.otherPort }]) ?? "copper";

  const refresh = () => Promise.all(touched.map((k) => qc.invalidateQueries({ queryKey: [k] })));
  // another keeps the sheet open for the next step of the kind.
  const another = useRef(false);
  const first = useRef<HTMLDivElement>(null);
  const done = async (s: Step) => {
    toast(t(step ? "work.step.saved" : "work.step.added", { n: s.seq }));
    if (!another.current) {
      void refresh();
      return onClose();
    }
    another.current = false;
    state.ended.current = false;
    const next = nextOf(f, coming);
    setStart(next);
    setF(next);
    setSeek(true);
    // To the device, which is what the next one is another of; before the list comes again, when somebody may be typing.
    requestAnimationFrame(() => first.current?.querySelector("button")?.focus());
    await refresh();
  };
  const send = (version: number, body: S["WorkStepInput"], cables = false) =>
    step
      ? call(api.PUT("/work-orders/{id}/steps/{step}", { params: { path: { id: order.id, step: step.id } }, body, headers: ifMatch(version) }))
      : call(api.POST("/work-orders/{id}/steps", { params: { path: { id: order.id }, query: { cables: cables || undefined } }, body }));

  const state = useSave<Step, Form>({
    version: step?.version ?? 0,
    // What someone else changed of the step meanwhile stays, but for what was changed here.
    form: { start, value: f, set: setF, from: (s: Step) => formOf(s, f.kind), of: [["kind", "device", "rack", "unit", "face", "del", "port", "other", "otherPort"]] },
    run: (version, f) => {
      const body: S["WorkStepInput"] = { kind: f.kind, text: f.text.trim(), face: f.face };
      if (f.kind === "move" || f.kind === "remove") body.device_id = f.device;
      if (f.kind === "move") Object.assign(body, { rack_id: f.rack, position_u: f.unit.trim() ? Number(f.unit) : null });
      if (f.kind === "remove") body.delete_record = f.del;
      if (f.kind === "connect")
        body.cable = {
          ...f.rest,
          kind: f.cableKind ?? cableKind,
          label: f.label.trim(),
          length_m: f.length.trim() ? Number(f.length) : null,
          a: endOf(f.device ?? 0, f.port),
          ...(f.other ? { b: endOf(f.other, f.otherPort) } : {}),
        } as StepCable;
      if (f.kind === "disconnect") body.cable_id = cableOf(f);
      // Asked whether or not its cables have been read: the server knows which it has.
      return send(version, body, f.kind === "move" && withCables);
    },
    done: (s) => void done(s),
    words: (field) => (field === "cable.length_m" ? t("cables.error.length") : undefined),
  });
  // A save that was refused is not "and another" the next time the step is added.
  if (state.err) another.current = false;

  // A move: the device as it is, the rack it goes to, and what stays there. What other steps still
  // to do take out of that rack is not in the way.
  const moved = useQuery({
    queryKey: ["device", f.device],
    queryFn: () => call(api.GET("/devices/{id}", { params: { path: { id: f.device! } } })),
    enabled: f.kind === "move" && !!f.device,
  });
  const there = useRackDevices(f.kind === "move" || (f.kind === "install" && many) ? f.rack : null);
  const rack = racks.data?.items.find((r) => r.id === f.rack);
  const others = useMemo(() => (order.steps ?? []).filter((x) => x.id !== step?.id), [order.steps, step?.id]);
  const plan = useMemo(() => (f.rack ? plannedAt(others, f.rack) : { comes: [], goes: new Set<number>() }), [others, f.rack]);
  const stays = useMemo(() => (there.data?.items ?? []).filter((d) => d.id !== f.device && !plan.goes.has(d.id)), [there.data, f.device, plan]);
  const unit = f.unit.trim() ? Number(f.unit) : null;
  const ghost = useMemo(
    () => (moved.data && unit ? [{ id: moved.data.id, name: moved.data.name, position_u: unit, height_u: moved.data.height_u, face: f.face as Face, full_depth: moved.data.full_depth, bays: moved.data.bays, bay: moved.data.bay }] : []),
    [moved.data, unit, f.face],
  );
  // What the other steps bring there is in the way as what stands there is.
  const takes = useMemo(() => [...stays, ...plan.comes], [stays, plan]);
  // Where units are reserved no place is offered, and one that somebody else reserved is named: said at the rack alone, the
  // cables were out by then.
  const kept = useKept(f.kind === "move" ? f.rack : null);
  const { names: inWayOf, reserved } = useMemo(() => wayOf(blockers<Mount & { name: string }>([...takes, ...kept.theirs], ghost)), [takes, kept.theirs, ghost]);
  const above = !!rack && ghost.some((g) => g.height_u > 0 && g.position_u + g.height_u - 1 > rack.height_u);
  // A rack picked with no unit yet gets the first one the device fits in, once both are known.
  const [seek, setSeek] = useState(!start.unit);
  useEffect(() => {
    if (!seek || f.kind !== "move" || f.unit.trim() || !rack || !there.data || !moved.data || moved.data.height_u <= 0) return;
    const first = roomFor(rack.height_u, [...takes, ...kept.mounts], [{ ...moved.data, face: f.face as Face }], true);
    setSeek(false);
    if (first) set({ unit: String(first) });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [seek, f.kind, f.unit, f.face, rack, there.data, moved.data, takes, kept.mounts]);
  // The cables a device has in the rack it leaves, which stay plugged in there unless steps take
  // them out. Within its rack a device keeps them.
  const leaves = !!moved.data?.rack_id && !!f.rack && moved.data.rack_id !== f.rack;
  const cabled = useQuery({
    queryKey: ["cables", { device_id: f.device }],
    queryFn: () => call(api.GET("/cables", { params: { query: { device_id: f.device!, limit: 1000 } } })),
    enabled: f.kind === "move" && !!f.device && leaves,
  });
  const plugged = useMemo(() => (leaves ? (cabled.data?.items ?? []) : []), [leaves, cabled.data]);

  const kindPick = (onPick: (k: Kind) => void) => (
    <div className="mb-5">
      <div className="label">{t("work.step.field.kind")}</div>
      <Segmented<Kind> columns={78} label={t("work.step.field.kind")} value={f.kind} onChange={onPick} options={stepKinds.map((k) => ({ value: k, label: t(`work.step.short.${k}`) }))} />
    </div>
  );
  const title = step ? t("work.step.edit_title", { n: step.seq }) : t("work.step.add_title");
  const rackOptions = racksFor(who, racks.data?.items ?? []).map((r) => ({ value: r.id as number | null, label: r.name, text: `${r.name} ${r.room_name}`, hint: r.room_name }));
  // One device or several: a new step only, as a step being changed is about its one device.
  const howMany = (leave: (go: () => void) => void) =>
    !step && (
      <div className="mb-5">
        <div className="label">{t("work.step.how_many")}</div>
        <Segmented<"one" | "many">
          columns={78}
          label={t("work.step.how_many")}
          value={many ? "many" : "one"}
          onChange={(v) => (v === "many") !== many && leave(() => setMany(v === "many"))}
          options={[
            { value: "one", label: t("work.step.one") },
            { value: "many", label: t("work.step.many") },
          ]}
        />
      </div>
    );
  // The words of the step in the newer version of it that came with a conflict.
  const text = useRef(f.text);
  const manyPlan = useMemo(
    () => ({ comes: plan.comes, goes: plan.goes }),
    [plan],
  );

  if (f.kind === "install" && many)
    return (
      <ManySheet
        rack={rack ?? null}
        inRack={there.data?.items ?? []}
        spot={null}
        mode="many"
        onMode={() => {}}
        onClose={onClose}
        plan={{
          ...manyPlan,
          title,
          subtitle: order.title,
          head: (leave) => (
            <>
              {kindPick((k) => leave(() => set({ kind: k })))}
              {howMany(leave)}
              <Field label={t("work.step.field.rack")} className="mb-4">
                {(id) => <Combo id={id} value={f.rack} onChange={(v) => set({ rack: v })} placeholder={t("work.step.pick.rack")} options={rackOptions} />}
              </Field>
            </>
          ),
          save: async (items) => {
            try {
              const out = await call(api.POST("/work-orders/{id}/steps/batch", { params: { path: { id: order.id } }, body: { steps: items.map((device) => ({ kind: "install" as const, face: "front" as const, device })) } }));
              toast(t("work.step.added_many", { n: out.items.length }));
              void refresh();
            } catch (e) {
              throw renamed(e, /^steps\[(\d+)\]\.device\./, "items[$1].");
            }
          },
        }}
      />
    );

  // A new device is the device form's: what it asks, it asks here too.
  if (f.kind === "install") {
    const initial = step?.device ?? undefined;
    return (
      <DeviceForm
        initial={initial ? { ...initial } : undefined}
        head={(leave) => (
          <>
            {kindPick((k) => leave(() => set({ kind: k })))}
            {howMany(leave)}
          </>
        )}
        onClose={onClose}
        plan={{
          title,
          subtitle: order.title,
          version: step?.version,
          there: (rack) => plannedAt(others, rack),
          from: (cur) => {
            const s = cur as Step;
            text.current = s.text ?? "";
            return s.device ? inputOf(s.device as unknown as S["Device"]) : undefined;
          },
          save: async (device, version) => {
            try {
              const s = await send(version, { kind: "install", text: text.current.trim(), face: "front", device });
              toast(t(step ? "work.step.saved" : "work.step.added", { n: s.seq }));
              // Waited for: the place of the next one is looked for among the steps there are now.
              await refresh();
            } catch (e) {
              // The step names the device's fields under device; the form knows them by their own names.
              throw renamed(e, /^device\./, "");
            }
          },
        }}
      />
    );
  }

  const fe = state.fe;
  const lengthOk = !f.length.trim() || Number(f.length) > 0;
  const ready =
    f.kind === "note"
      ? !!f.text.trim()
      : f.kind === "move"
        ? !!f.device && !!f.rack
        : f.kind === "remove"
          ? !!f.device
          : f.kind === "connect"
            ? !!f.device && !!f.port.trim() && (!f.other || !!f.otherPort.trim()) && lengthOk
            : !!cable;
  const deviceError = fe("device_id") ?? fe("cable.a.device_id") ?? fe("cable.a.step_id");
  const deviceField = (
    <div ref={first} className="col-span-2">
      <Field label={t("work.step.field.device")} error={deviceError}>
        {(id) => (
          <DevicePicker
            id={id}
            value={f.device}
            name={f.deviceName}
            onChange={(d, name) => set({ device: d, deviceName: name, port: f.kind === "disconnect" ? "" : f.port })}
            placeholder={t("work.step.pick.device")}
            invalid={!!deviceError}
            extra={f.kind === "connect" ? coming : undefined}
          />
        )}
      </Field>
    </div>
  );
  const textField = (
    <Field label={t("work.step.field.text")} optional className="col-span-2" error={fe("text")}>
      {(id) => <textarea id={id} className="field" rows={2} maxLength={4000} value={f.text} onChange={(e) => set({ text: e.target.value })} />}
    </Field>
  );
  // What is in the way where the device is drawn, said before Save: the server takes the plan,
  // and the step says so again when it is done.
  const clash: ReactNode = (inWayOf.length > 0 || reserved.length > 0 || above) && (
    <p className="flex items-start gap-2.5" role="status">
      <span className="dot dot-bad mt-1.5" aria-hidden="true" />
      <span className="min-w-0 [overflow-wrap:anywhere]">{above ? t("rack.place.above") : [inWayOf.length && t("rack.place.blocked", { names: inWayOf.join(", ") }), reserved.length && t("rack.place.reserved", { names: reserved.join(", ") })].filter(Boolean).join(" ")}</span>
    </p>
  );
  // The cables it leaves plugged in, and whether the steps for them are planned with the move.
  const cables = plugged.length > 0 && (
    <div>
      <div className="label">{t("work.step.plugged", { n: plugged.length })}</div>
      <ul className="mb-2.5 flex flex-col gap-0.5">
        {plugged.slice(0, NAMED).map((c) => {
          const [near, far] = c.a.device_id === f.device ? [c.a, c.b] : [c.b!, c.a];
          return (
            <li key={c.id} className="flex min-w-0 flex-wrap gap-x-2 text-ink-2">
              <span className="mono">{near.port}</span>
              <span className="min-w-0 [overflow-wrap:anywhere]">{far ? `${far.device_name} ${far.port}` : t("cables.open_end")}</span>
            </li>
          );
        })}
        {plugged.length > NAMED && <li className="text-ink-3">{t("work.step.plugged_more", { n: plugged.length - NAMED })}</li>}
      </ul>
      {!step && <Toggle checked={withCables} onChange={setWithCables} label={t("work.step.with_cables")} />}
      {!step && withCables && <div className="hint">{t(!rack || !there.data || there.data.items.some((d) => d.kind === "pdu") ? "work.step.with_cables.hint" : "work.step.with_cables.no_pdu", { rack: rack?.name ?? "" })}</div>}
    </div>
  );
  return (
    <EditSheet
      title={title}
      subtitle={order.title}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={ready}
      saveLabel={step ? undefined : t("work.step.plan")}
      onAnother={step ? undefined : () => ((another.current = true), void state.save())}
      width={WIDTH}
    >
      {kindPick((k) => set({ kind: k }))}
      {f.kind === "move" ? (
        <Sides
          fields={
            <>
              {deviceField}
              <div className="grid grid-cols-2 gap-4">
                <Field label={t("work.step.field.rack")} error={fe("rack_id")}>
                  {(id) => <Combo id={id} value={f.rack} onChange={(v) => (set({ rack: v, unit: "" }), setSeek(true))} placeholder={t("work.step.pick.rack")} options={rackOptions} invalid={!!fe("rack_id")} />}
                </Field>
                <Field label={t("work.step.field.unit")} error={fe("position_u")}>
                  {(id) => <input id={id} className="field mono" type="number" min={1} max={rack?.height_u ?? 100} inputMode="numeric" value={f.unit} onChange={(e) => set({ unit: e.target.value })} aria-invalid={!!fe("position_u")} />}
                </Field>
              </div>
              <div>
                <div className="label">{t("work.step.field.face")}</div>
                <Segmented<Form["face"]> columns={78} label={t("work.step.field.face")} value={f.face} onChange={(v) => set({ face: v })} options={(["front", "rear"] as const).map((v) => ({ value: v, label: t(`rack.${v}`) }))} />
              </div>
              {clash}
              {cables}
              {textField}
            </>
          }
          drawing={
            rack && there.data ? (
              <PlaceDrawing rack={rack} inRack={stays} ghosts={[...plan.comes, ...ghost]} kept={kept.all} face={f.face as Face} onStart={(spot) => set({ unit: String(spot.position_u) })} />
            ) : null
          }
        />
      ) : (
        <FormSection>
          {f.kind === "note" && (
            <Field label={t("work.step.field.note")} className="col-span-2" error={fe("text")}>
              {(id) => <textarea id={id} className="field" rows={4} maxLength={4000} autoFocus value={f.text} onChange={(e) => set({ text: e.target.value })} aria-invalid={!!fe("text")} />}
            </Field>
          )}
          {(f.kind === "remove" || f.kind === "connect" || f.kind === "disconnect") && deviceField}
          {f.kind === "remove" && (
            <div className="col-span-2">
              <Toggle checked={f.del} onChange={(v) => set({ del: v })} label={t("work.step.field.delete")} />
              <div className="hint">{t("work.step.delete_hint")}</div>
            </div>
          )}
          {(f.kind === "connect" || f.kind === "disconnect") && (
            <Field label={t(f.kind === "connect" ? "work.step.field.port" : "work.step.field.cable_port")} className="col-span-2" error={fe("cable.a.port") ?? fe("cable_id") ?? (f.kind === "disconnect" && f.port.trim() && ports.data && !cable ? t("work.step.no_cable") : undefined)}>
              {(id) => <PortField id={id} device={Math.max(0, f.device ?? 0)} value={f.port} placeholder={f.kind === "connect" ? (cableKind === "power" ? "PSU1" : "eno1") : undefined} onChange={(p) => set({ port: p })} invalid={!!(fe("cable.a.port") ?? fe("cable_id"))} />}
            </Field>
          )}
          {f.kind === "connect" && (
            <>
              <Field label={t("work.step.field.other")} optional className="col-span-2" hint={t("work.step.other_hint")} error={fe("cable.b.device_id") ?? fe("cable.b.step_id")}>
                {(id) => <DevicePicker id={id} value={f.other} name={f.otherName} clearable onChange={(d, name) => set({ other: d, otherName: name, otherPort: f.other && d !== f.other ? "" : f.otherPort })} placeholder={t("work.step.pick.device")} invalid={!!(fe("cable.b.device_id") ?? fe("cable.b.step_id"))} extra={coming} />}
              </Field>
              {f.other && (
                <Field label={t("work.step.field.port")} error={fe("cable.b.port")}>
                  {(id) => <PortField id={id} device={Math.max(0, f.other!)} value={f.otherPort} onChange={(p) => set({ otherPort: p })} invalid={!!fe("cable.b.port")} />}
                </Field>
              )}
              <Field label={t("work.step.field.cable_kind")}>
                {(id) => <Combo<CableKind> id={id} value={cableKind} onChange={(v) => set({ cableKind: v })} options={cableKinds.map((k) => ({ value: k, label: <WireKind kind={k} />, text: t(`cables.kind.${k}`) }))} />}
              </Field>
              <Field label={t("cables.col.label")} optional error={fe("cable.label")}>
                {(id) => <input id={id} className="field mono" maxLength={100} spellCheck={false} value={f.label} onChange={(e) => set({ label: e.target.value })} aria-invalid={!!fe("cable.label")} />}
              </Field>
              <Field label={t("cables.col.length")} optional error={lengthOk ? fe("cable.length_m") : t("cables.error.length")}>
                {(id) => (
                  <div className="with-unit">
                    <input id={id} className="field" type="number" min={0} step="any" value={f.length} onChange={(e) => set({ length: e.target.value })} aria-invalid={!lengthOk || !!fe("cable.length_m")} />
                    <span className="unit">m</span>
                  </div>
                )}
              </Field>
            </>
          )}
          {f.kind !== "note" && textField}
        </FormSection>
      )}
    </EditSheet>
  );
}

// renamed is a refusal whose fields are named as the form that shows it names them.
function renamed(e: unknown, from: RegExp, to: string): unknown {
  if (!(e instanceof ApiError) || !e.problem.fields) return e;
  return new ApiError(e.status, { ...e.problem, fields: e.problem.fields.map((x) => ({ ...x, field: x.field.replace(from, to) })) });
}

// counted is a name or a port with its number one up, the same without a number.
const counted = (s: string) => (/\d/.test(s) ? namesFrom(s.trim(), 2)[1]! : s);

// nextOf is what the sheet starts the next step of the kind from. The cable of the next device goes
// from the same port of it to the next port of the same device: with the servers of a rack put in by
// steps, the next one is picked too.
export function nextOf(f: Form, coming: Extra[]): Form {
  const next: Form = { ...f, text: "", device: null, deviceName: "", unit: "", del: false, cable: null };
  if (f.kind !== "connect") return { ...next, port: "" };
  const after = f.device && f.device < 0 ? coming.find((x) => x.name === counted(f.deviceName)) : undefined;
  return { ...next, device: after?.id ?? null, deviceName: after?.name ?? "", otherPort: counted(f.otherPort), label: counted(f.label) };
}
