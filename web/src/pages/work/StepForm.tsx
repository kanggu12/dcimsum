// A step of a work order in a side sheet, planned with the app's own pickers: the device, the rack
// and its unit, the ports. A move draws the rack beside the fields, as moving a device from the
// rack page does: where it would stand, and what is in the way, before anything is saved. A new
// device to put in is filled in on the device form itself, which takes it into the step instead of
// adding it; the sheet keeps its width and title then. Nothing changes in the records until the
// step is marked done.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useState, type ReactNode } from "react";
import { ApiError, api, call, ifMatch, type S } from "../../api/client";
import { DeviceForm } from "../../components/DeviceForm";
import { DevicePicker } from "../../components/DevicePicker";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Combo, Field, Segmented, Toggle } from "../../components/Fields";
import { useToast } from "../../components/Layer";
import { PortField } from "../../components/PortField";
import { useT } from "../../i18n";
import { blockers, roomFor, type Face } from "../../lib/rackfit";
import { plannedAt, stepKinds, type Order, type Step } from "../../lib/work";
import { PlaceDrawing, Sides, useRackDevices } from "../rack/Place";

type Kind = (typeof stepKinds)[number];
const cableKinds = ["copper", "fiber", "dac", "aoc", "infiniband", "power", "other"] as const;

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
  cableKind: string;
  cable: number | null;
};

function formOf(s: Step | undefined, kind: Kind): Form {
  const c = s?.cable;
  return {
    kind: (s?.kind as Kind) ?? kind,
    text: s?.text ?? "",
    device: s?.device_id ?? c?.a.device_id ?? null,
    deviceName: s?.kind === "move" || s?.kind === "remove" ? s.subject : "",
    rack: s?.rack_id ?? null,
    unit: s?.position_u != null ? String(s.position_u) : "",
    face: (s?.face as Form["face"]) || "front",
    del: !!s?.delete_record,
    port: c?.a.port ?? "",
    other: c?.b?.device_id ?? null,
    otherName: "",
    otherPort: c?.b?.port ?? "",
    cableKind: c?.kind ?? "copper",
    cable: s?.cable_id ?? null,
  };
}

// What a planned step changes on the pages: the work order, and the list's racks and counts.
const touched = ["work-order", "work-orders", "calendar"];

// The sheet's width whatever the kind: a put-in is the device form, as wide, and a move has the
// rack beside its fields.
const WIDTH = 720;

export function StepForm({ order, step, onClose }: { order: Order; step?: Step; onClose: () => void }) {
  const { t } = useT();
  const qc = useQueryClient();
  const toast = useToast();
  const [start] = useState<Form>(() => formOf(step, "move"));
  const [f, setF] = useState(start);
  const set = (v: Partial<Form>) => setF((x) => ({ ...x, ...v }));
  const racks = useQuery({ queryKey: ["racks"], queryFn: () => call(api.GET("/racks")) });
  // A cable to disconnect being changed: its first end is where the form starts from.
  const was = useQuery({
    queryKey: ["cables", step?.cable_id],
    queryFn: () => call(api.GET("/cables/{id}", { params: { path: { id: step!.cable_id! } } })),
    enabled: step?.kind === "disconnect" && !!step.cable_id,
  });
  const [filled, setFilled] = useState(false);
  if (was.data && !filled) {
    setFilled(true);
    setF((x) => ({ ...x, device: was.data.a.device_id, port: was.data.a.port }));
  }
  // The ports of the device of a disconnect, the same list the port field shows: a port typed in
  // full names its cable as one picked from the list does.
  const ports = useQuery({
    queryKey: ["device", f.device, "ports", { free: true }],
    queryFn: () => call(api.GET("/devices/{id}/ports", { params: { path: { id: f.device! }, query: { free: true } } })),
    enabled: f.kind === "disconnect" && !!f.device,
  });
  const cableAt = ports.data?.items.find((p) => p.port.toLowerCase() === f.port.trim().toLowerCase())?.cable?.id ?? null;
  const cable = f.kind === "disconnect" ? (cableAt ?? (f.port === start.port && f.device === start.device ? start.cable : null)) : null;

  const done = (s: Step) => {
    toast(t(step ? "work.step.saved" : "work.step.added", { n: s.seq }));
    for (const k of touched) qc.invalidateQueries({ queryKey: [k] });
    onClose();
  };
  const send = (version: number, body: S["WorkStepInput"]) =>
    step
      ? call(api.PUT("/work-orders/{id}/steps/{step}", { params: { path: { id: order.id, step: step.id } }, body, headers: ifMatch(version) }))
      : call(api.POST("/work-orders/{id}/steps", { params: { path: { id: order.id } }, body }));

  const state = useSave<Step>({
    version: step?.version ?? 0,
    run: (version) => {
      const body: S["WorkStepInput"] = { kind: f.kind, text: f.text.trim(), face: f.face };
      if (f.kind === "move" || f.kind === "remove") body.device_id = f.device;
      if (f.kind === "move") Object.assign(body, { rack_id: f.rack, position_u: f.unit.trim() ? Number(f.unit) : null });
      if (f.kind === "remove") body.delete_record = f.del;
      if (f.kind === "connect")
        body.cable = {
          kind: f.cableKind as S["CableInput"]["kind"],
          a: { device_id: f.device ?? 0, port: f.port.trim() },
          ...(f.other ? { b: { device_id: f.other, port: f.otherPort.trim() } } : {}),
        } as S["CableInput"];
      if (f.kind === "disconnect") body.cable_id = cable;
      return send(version, body);
    },
    done,
  });

  // A move: the device as it is, the rack it goes to, and what stays there. What other steps still
  // to do take out of that rack is not in the way.
  const moved = useQuery({
    queryKey: ["device", f.device],
    queryFn: () => call(api.GET("/devices/{id}", { params: { path: { id: f.device! } } })),
    enabled: f.kind === "move" && !!f.device,
  });
  const there = useRackDevices(f.kind === "move" ? f.rack : null);
  const rack = racks.data?.items.find((r) => r.id === f.rack);
  const leaving = useMemo(() => (f.rack ? plannedAt((order.steps ?? []).filter((x) => x.id !== step?.id), f.rack).goes : new Set<number>()), [order.steps, step?.id, f.rack]);
  const stays = useMemo(() => (there.data?.items ?? []).filter((d) => d.id !== f.device && !leaving.has(d.id)), [there.data, f.device, leaving]);
  const unit = f.unit.trim() ? Number(f.unit) : null;
  const ghost = useMemo(
    () => (moved.data && unit ? [{ id: moved.data.id, name: moved.data.name, position_u: unit, height_u: moved.data.height_u, face: f.face as Face, full_depth: moved.data.full_depth, bays: moved.data.bays, bay: moved.data.bay }] : []),
    [moved.data, unit, f.face],
  );
  const inWayOf = useMemo(() => blockers(stays, ghost).map((d) => d.name), [stays, ghost]);
  const above = !!rack && ghost.some((g) => g.height_u > 0 && g.position_u + g.height_u - 1 > rack.height_u);
  // A rack picked with no unit yet gets the first one the device fits in, once both are known.
  const [seek, setSeek] = useState(!start.unit);
  useEffect(() => {
    if (!seek || f.kind !== "move" || f.unit.trim() || !rack || !there.data || !moved.data || moved.data.height_u <= 0) return;
    const first = roomFor(rack.height_u, stays, [{ ...moved.data, face: f.face as Face }], true);
    setSeek(false);
    if (first) set({ unit: String(first) });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [seek, f.kind, f.unit, f.face, rack, there.data, moved.data, stays]);

  const kindPick = (onPick: (k: Kind) => void) => (
    <div className="mb-5">
      <div className="label">{t("work.step.field.kind")}</div>
      <Segmented<Kind> many label={t("work.step.field.kind")} value={f.kind} onChange={onPick} options={stepKinds.map((k) => ({ value: k, label: t(`work.step.short.${k}`) }))} />
    </div>
  );

  // A new device is the device form's: what it asks, it asks here too.
  if (f.kind === "install") {
    const initial = step?.device ?? undefined;
    return (
      <DeviceForm
        initial={initial ? { ...initial } : { status: "planned" }}
        head={(leave) => kindPick((k) => leave(() => set({ kind: k })))}
        onClose={onClose}
        plan={{
          title: step ? t("work.step.edit_title", { n: step.seq }) : t("work.step.add_title"),
          subtitle: order.title,
          save: async (device) => {
            try {
              done(await send(step?.version ?? 0, { kind: "install", text: f.text.trim(), face: "front", device }));
            } catch (e) {
              // The step names the device's fields under device; the form knows them by their own names.
              if (e instanceof ApiError && e.problem.fields)
                throw new ApiError(e.status, { ...e.problem, fields: e.problem.fields.map((x) => ({ ...x, field: x.field.replace(/^device\./, "") })) });
              throw e;
            }
          },
        }}
      />
    );
  }

  const rackOptions = (racks.data?.items ?? []).map((r) => ({ value: r.id as number | null, label: r.name, text: `${r.name} ${r.room_name}`, hint: r.room_name }));
  const fe = state.fe;
  const ready =
    f.kind === "note"
      ? !!f.text.trim()
      : f.kind === "move"
        ? !!f.device && !!f.rack
        : f.kind === "remove"
          ? !!f.device
          : f.kind === "connect"
            ? !!f.device && !!f.port.trim() && (!f.other || !!f.otherPort.trim())
            : !!cable;
  const deviceField = (
    <Field label={t("work.step.field.device")} className="col-span-2" error={fe("device_id") ?? fe("cable.a.device_id")}>
      {(id) => (
        <DevicePicker
          id={id}
          value={f.device}
          name={f.deviceName}
          onChange={(d, name) => set({ device: d, deviceName: name, port: f.kind === "disconnect" ? "" : f.port })}
          placeholder={t("work.step.pick.device")}
          invalid={!!(fe("device_id") ?? fe("cable.a.device_id"))}
        />
      )}
    </Field>
  );
  const textField = (
    <Field label={t("work.step.field.text")} optional className="col-span-2" error={fe("text")}>
      {(id) => <textarea id={id} className="field" rows={2} maxLength={4000} value={f.text} onChange={(e) => set({ text: e.target.value })} />}
    </Field>
  );
  // What is in the way where the device is drawn, said before Save: the server takes the plan,
  // and the step says so again when it is done.
  const clash: ReactNode = (inWayOf.length > 0 || above) && (
    <p className="flex items-start gap-2.5" role="status">
      <span className="dot dot-bad mt-1.5" aria-hidden="true" />
      <span className="min-w-0 [overflow-wrap:anywhere]">{above ? t("rack.place.above") : t("rack.place.blocked", { names: inWayOf.join(", ") })}</span>
    </p>
  );
  return (
    <EditSheet
      title={step ? t("work.step.edit_title", { n: step.seq }) : t("work.step.add_title")}
      subtitle={order.title}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={ready}
      saveLabel={step ? undefined : t("work.step.plan")}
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
                <Segmented<Form["face"]> label={t("work.step.field.face")} value={f.face} onChange={(v) => set({ face: v })} options={(["front", "rear"] as const).map((v) => ({ value: v, label: t(`rack.${v}`) }))} />
              </div>
              {clash}
              {textField}
            </>
          }
          drawing={
            rack && there.data ? (
              <PlaceDrawing rack={rack} inRack={stays} ghosts={ghost} face={f.face as Face} onStart={(spot) => set({ unit: String(spot.position_u) })} />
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
              {(id) => <PortField id={id} device={f.device ?? 0} value={f.port} onChange={(p) => set({ port: p })} invalid={!!(fe("cable.a.port") ?? fe("cable_id"))} />}
            </Field>
          )}
          {f.kind === "connect" && (
            <>
              <Field label={t("work.step.field.other")} optional className="col-span-2" hint={t("work.step.other_hint")} error={fe("cable.b.device_id")}>
                {(id) => <DevicePicker id={id} value={f.other} name={f.otherName} clearable onChange={(d, name) => set({ other: d, otherName: name })} placeholder={t("work.step.pick.device")} invalid={!!fe("cable.b.device_id")} />}
              </Field>
              {f.other && (
                <Field label={t("work.step.field.port")} error={fe("cable.b.port")}>
                  {(id) => <PortField id={id} device={f.other!} value={f.otherPort} onChange={(p) => set({ otherPort: p })} invalid={!!fe("cable.b.port")} />}
                </Field>
              )}
              <Field label={t("work.step.field.cable_kind")}>
                {(id) => <Combo id={id} value={f.cableKind} onChange={(v) => set({ cableKind: v })} options={cableKinds.map((k) => ({ value: k as string, label: t(`cables.kind.${k}`) }))} />}
              </Field>
            </>
          )}
          {f.kind !== "note" && textField}
        </FormSection>
      )}
    </EditSheet>
  );
}
