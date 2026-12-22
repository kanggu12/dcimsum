// The sheets that record the chain of power: a source, a panel, a circuit; and the two short
// dialogs that plug a PDU into a circuit, from the circuit or from the PDU. A part is read again
// when its sheet opens, so that its version is the one saved against.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Trash2 } from "lucide-react";
import { useMemo, useState, type ReactNode } from "react";
import { ApiError, api, call, ifMatch, type S } from "../../api/client";
import { ErrorNote, ProblemLine } from "../../components/Bits";
import { DevicePicker } from "../../components/DevicePicker";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Combo, Field } from "../../components/Fields";
import { Confirm, Dialog, Sheet, useToast } from "../../components/Layer";
import { SkField, SkText } from "../../components/Skeleton";
import { useT } from "../../i18n";

// What a change of the chain brings again at once; the server's events bring it to other windows.
const chainKeys = ["power-chain", "power-failure", "power-sources", "power-panels", "power-circuits", "feeds", "pdu"];
function useAgain() {
  const qc = useQueryClient();
  return () => chainKeys.forEach((k) => void qc.invalidateQueries({ queryKey: [k] }));
}

// watts is a number of kW typed in a field as watts, or null when nothing is typed.
const watts = (kw: string): number | null => {
  const n = Number(kw.trim().replace(",", "."));
  return kw.trim() && Number.isFinite(n) && n > 0 ? Math.round(n * 1000) : null;
};
// whole is a whole number typed in a field, or null.
const whole = (v: string): number | null => {
  const n = Number(v.trim());
  return v.trim() && Number.isInteger(n) ? n : null;
};
const typed = (n: number | null | undefined) => (n == null ? "" : String(n));

// The words for a field a save was refused for, where the common ones say less.
function useWords() {
  const { t } = useT();
  return (field: string, code: string) => (field === "name" && code === "taken" ? t("chain.error.name") : undefined);
}

// Loaded waits for a part before its sheet opens; one that cannot be read says so in a dialog.
// Meanwhile the sheet stands with the places of its fields, so that the press is seen to have done
// something, and the part's own sheet then takes its place without gliding in again (still).
function Loaded<T>({ id, title, read, onClose, children }: { id?: number; title: ReactNode; read: (id: number) => Promise<T>; onClose: () => void; children: (v: T | undefined, still?: boolean) => ReactNode }) {
  const { t } = useT();
  const q = useQuery({ queryKey: ["power-part", title, id], queryFn: () => read(id!), enabled: !!id, gcTime: 0 });
  if (!id) return <>{children(undefined)}</>;
  if (q.error)
    return (
      <Dialog title={title} onClose={onClose} actions={<button className="btn" onClick={onClose}>{t("action.close")}</button>}>
        <ErrorNote error={q.error} />
      </Dialog>
    );
  if (q.data) return <>{children(q.data, true)}</>;
  return (
    // The part's name is not known yet: its title waits too.
    <Sheet title={<SkText w={140} h={12} />} onClose={onClose}>
      <div className="grid grid-cols-2 gap-x-4 gap-y-4" aria-hidden="true">
        {[0, 1, 2, 3].map((i) => (
          <div key={i} className="flex flex-col gap-1.5">
            <SkText w={90} />
            <SkField w="100%" />
          </div>
        ))}
      </div>
    </Sheet>
  );
}

// The devices the pickers list: the UPS of a source is a UPS, and what a circuit feeds is a PDU or a
// UPS with outlets of its own, as the server takes it (store.pduKinds).
const upsKinds: S["Device"]["kind"][] = ["ups"];
const pduKinds: S["Device"]["kind"][] = ["pdu", "ups"];

const phases = (t: (k: string) => string) => [1, 3].map((p) => ({ value: p, label: t(`device.pdu_phases.${p}`) }));

type SourceForm = { name: string; kind: "ups" | "utility"; side: string; rated: string; device_id: number | null; device_name: string; description: string };
const sourceShape = (s?: S["PowerSource"]): SourceForm => ({
  name: s?.name ?? "",
  kind: s?.kind === "utility" ? "utility" : "ups",
  side: s?.side ?? "",
  rated: s?.rated_w ? String(s.rated_w / 1000) : "",
  device_id: s?.device_id ?? null,
  device_name: s?.device_name ?? "",
  description: s?.description ?? "",
});

// SourceForm records a UPS or a feed from the utility.
export function SourceForm({ id, onClose }: { id?: number; onClose: () => void }) {
  const { t } = useT();
  return (
    <Loaded id={id} title={t("chain.add.source")} read={(id) => call(api.GET("/power/sources/{id}", { params: { path: { id } } }))} onClose={onClose}>
      {(s, still) => <SourceSheet source={s} still={still} onClose={onClose} />}
    </Loaded>
  );
}

function SourceSheet({ source, still, onClose }: { source?: S["PowerSource"]; still?: boolean; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const again = useAgain();
  const words = useWords();
  const start = useMemo(() => sourceShape(source), [source]);
  const [f, setF] = useState(start);
  const [deleting, setDeleting] = useState(false);
  const set = (v: Partial<SourceForm>) => setF((x) => ({ ...x, ...v }));
  const state = useSave({
    version: source?.version,
    form: { start, value: f, set: setF, from: (s: S["PowerSource"]) => sourceShape(s) },
    run: (version, f) => {
      // A utility feed is no device that is read: what was picked for a UPS goes with the kind.
      const body: S["PowerSourceInput"] = { name: f.name.trim(), kind: f.kind, side: f.side.trim(), rated_w: watts(f.rated), device_id: f.kind === "ups" ? f.device_id : null, description: f.description.trim() };
      return source ? call(api.PUT("/power/sources/{id}", { params: { path: { id: source.id } }, body, headers: ifMatch(version) })) : call(api.POST("/power/sources", { body }));
    },
    done: (s) => {
      toast(t(source ? "chain.saved.source" : "chain.created.source", { name: s.name }));
      again();
      onClose();
    },
    words,
  });
  return (
    <EditSheet
      title={source ? source.name : t("chain.add.source")}
      subtitle={source ? t(`chain.kind.${source.kind ?? "ups"}`) : undefined}
      onClose={onClose}
      still={still}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={!!f.name.trim()}
      creating={!source}
      footerStart={source && <DeleteButton onClick={() => setDeleting(true)} />}
    >
      <FormSection>
        <Field label={t("chain.form.name")} error={state.fe("name")}>
          {(id) => <input id={id} className="field" autoFocus={!source} autoComplete="off" maxLength={100} placeholder="UPS-A" value={f.name} onChange={(e) => set({ name: e.target.value })} aria-invalid={!!state.fe("name")} />}
        </Field>
        <Field label={t("chain.form.kind")}>
          {(id) => <Combo<SourceForm["kind"]> id={id} value={f.kind} onChange={(kind) => set({ kind })} options={(["ups", "utility"] as const).map((k) => ({ value: k, label: t(`chain.kind.${k}`) }))} />}
        </Field>
        <Field label={t("chain.form.side")} hint={t("chain.form.side.hint")} error={state.fe("side")} optional>
          {(id) => <input id={id} className="field" autoComplete="off" maxLength={8} placeholder="A" value={f.side} onChange={(e) => set({ side: e.target.value })} aria-invalid={!!state.fe("side")} />}
        </Field>
        <Field label={t("chain.form.rated")} error={state.fe("rated_w")} optional>
          {(id) => <input id={id} className="field tabular-nums" type="number" min={0} step="any" inputMode="decimal" value={f.rated} onChange={(e) => set({ rated: e.target.value })} aria-invalid={!!state.fe("rated_w")} />}
        </Field>
        {f.kind === "ups" && (
          <Field label={t("chain.form.device")} hint={t("chain.form.device.hint")} error={state.fe("device_id")} optional className="col-span-2">
            {(id) => <DevicePicker id={id} value={f.device_id} name={f.device_name} clearable kinds={upsKinds} onChange={(device_id, device_name) => set({ device_id, device_name })} invalid={!!state.fe("device_id")} />}
          </Field>
        )}
        <Field label={t("chain.form.description")} optional className="col-span-2">
          {(id) => <textarea id={id} className="field" rows={2} maxLength={2000} value={f.description} onChange={(e) => set({ description: e.target.value })} />}
        </Field>
      </FormSection>
      {deleting && source && (
        <Confirm
          title={t("chain.delete.source", { name: source.name })}
          body={source.panels > 0 ? t("chain.delete.source.body") : undefined}
          action={t("action.delete")}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await call(api.DELETE("/power/sources/{id}", { params: { path: { id: source.id } }, headers: ifMatch(source.version) }));
            toast(t("chain.deleted.source", { name: source.name }));
            again();
            onClose();
          }}
        />
      )}
    </EditSheet>
  );
}

function DeleteButton({ onClick }: { onClick: () => void }) {
  const { t } = useT();
  return (
    <button className="btn btn-quiet btn-danger max-sm:px-2" onClick={onClick} aria-label={t("action.delete")}>
      <Trash2 size={14} /> <span className="max-sm:hidden">{t("action.delete")}</span>
    </button>
  );
}

type PanelForm = { room_id: number | null; source_id: number | null; name: string; volts: string; amps: string; phases: number; description: string };
const panelShape = (p?: S["PowerPanel"], source?: number, room?: number): PanelForm => ({
  room_id: p?.room_id ?? room ?? null,
  source_id: p ? (p.source_id ?? null) : (source ?? null),
  name: p?.name ?? "",
  volts: typed(p?.volts),
  amps: typed(p?.amps),
  phases: p?.phases ?? 3,
  description: p?.description ?? "",
});

// PanelForm records a distribution panel, the room it hangs in and what feeds it. source and room
// are what a new one starts with, from the row it was added under and the room the page shows.
export function PanelForm({ id, source, room, onClose }: { id?: number; source?: number; room?: number; onClose: () => void }) {
  const { t } = useT();
  return (
    <Loaded id={id} title={t("chain.add.panel")} read={(id) => call(api.GET("/power/panels/{id}", { params: { path: { id } } }))} onClose={onClose}>
      {(p, still) => <PanelSheet panel={p} source={source} room={room} still={still} onClose={onClose} />}
    </Loaded>
  );
}

function PanelSheet({ panel, source, room, still, onClose }: { panel?: S["PowerPanel"]; source?: number; room?: number; still?: boolean; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const again = useAgain();
  const words = useWords();
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")) });
  const sources = useQuery({ queryKey: ["power-sources"], queryFn: () => call(api.GET("/power/sources")) });
  // With one room it is the one, and the field says so without being asked.
  const only = rooms.data?.items.length === 1 ? rooms.data.items[0]!.id : undefined;
  const start = useMemo(() => panelShape(panel, source, room || only), [panel, source, room, only]);
  const [f, setF] = useState(start);
  const [deleting, setDeleting] = useState(false);
  const set = (v: Partial<PanelForm>) => setF((x) => ({ ...x, ...v }));
  const roomId = f.room_id ?? only ?? null;
  const state = useSave({
    version: panel?.version,
    form: { start, value: f, set: setF, from: (p: S["PowerPanel"]) => panelShape(p) },
    run: (version, f) => {
      const body: S["PowerPanelInput"] = { room_id: f.room_id ?? only ?? 0, source_id: f.source_id, name: f.name.trim(), volts: whole(f.volts), amps: whole(f.amps), phases: f.phases as 1 | 3, description: f.description.trim() };
      return panel ? call(api.PUT("/power/panels/{id}", { params: { path: { id: panel.id } }, body, headers: ifMatch(version) })) : call(api.POST("/power/panels", { body }));
    },
    done: (p) => {
      toast(t(panel ? "chain.saved.panel" : "chain.created.panel", { name: p.name }));
      again();
      onClose();
    },
    words,
  });
  // A room or a source that is gone still names itself in the field.
  const roomOptions = (rooms.data?.items ?? []).map((r) => ({ value: r.id as number | null, label: r.name, text: r.name, hint: r.site_name }));
  const sourceOptions = [{ value: null as number | null, label: t("chain.form.source.none") }, ...(sources.data?.items ?? []).map((s) => ({ value: s.id as number | null, label: s.side ? `${s.name} (${s.side})` : s.name, text: s.name }))];
  return (
    <EditSheet
      title={panel ? panel.name : t("chain.add.panel")}
      subtitle={panel ? panel.room_name : undefined}
      onClose={onClose}
      still={still}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={!!f.name.trim() && roomId != null}
      creating={!panel}
      footerStart={panel && <DeleteButton onClick={() => setDeleting(true)} />}
    >
      <FormSection>
        <Field label={t("chain.form.name")} error={state.fe("name")} className="col-span-2">
          {(id) => <input id={id} className="field" autoFocus={!panel} autoComplete="off" maxLength={100} placeholder="PP-A1" value={f.name} onChange={(e) => set({ name: e.target.value })} aria-invalid={!!state.fe("name")} />}
        </Field>
        <Field label={t("chain.form.room")} error={state.fe("room_id")}>
          {(id) => <Combo id={id} value={roomId} onChange={(room_id) => set({ room_id })} options={roomOptions} invalid={!!state.fe("room_id")} />}
        </Field>
        <Field label={t("chain.form.source")} error={state.fe("source_id")}>
          {(id) => <Combo id={id} value={f.source_id} onChange={(source_id) => set({ source_id })} options={sourceOptions} invalid={!!state.fe("source_id")} />}
        </Field>
        <Field label={t("chain.form.volts")} error={state.fe("volts")} optional>
          {(id) => <input id={id} className="field tabular-nums" type="number" min={1} max={1000} inputMode="numeric" placeholder="400" value={f.volts} onChange={(e) => set({ volts: e.target.value })} aria-invalid={!!state.fe("volts")} />}
        </Field>
        <Field label={t("chain.form.amps")} error={state.fe("amps")} optional>
          {(id) => <input id={id} className="field tabular-nums" type="number" min={1} max={10000} inputMode="numeric" placeholder="160" value={f.amps} onChange={(e) => set({ amps: e.target.value })} aria-invalid={!!state.fe("amps")} />}
        </Field>
        <Field label={t("chain.form.phases")}>
          {(id) => <Combo<number> id={id} value={f.phases} onChange={(phases) => set({ phases })} options={phases(t)} />}
        </Field>
        <Field label={t("chain.form.description")} optional className="col-span-2">
          {(id) => <textarea id={id} className="field" rows={2} maxLength={2000} value={f.description} onChange={(e) => set({ description: e.target.value })} />}
        </Field>
      </FormSection>
      {deleting && panel && (
        <Confirm
          title={t("chain.delete.panel", { name: panel.name })}
          body={panel.circuits > 0 ? t("chain.delete.panel.body", { n: panel.circuits }) : undefined}
          action={t("action.delete")}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await call(api.DELETE("/power/panels/{id}", { params: { path: { id: panel.id } }, headers: ifMatch(panel.version) }));
            toast(t("chain.deleted.panel", { name: panel.name }));
            again();
            onClose();
          }}
        />
      )}
    </EditSheet>
  );
}

type CircuitForm = { panel_id: number | null; name: string; breaker: string; volts: string; amps: string; phases: number; description: string };
const circuitShape = (c?: S["PowerCircuit"], panel?: number): CircuitForm => ({
  panel_id: c?.panel_id ?? panel ?? null,
  name: c?.name ?? "",
  breaker: c?.breaker ?? "",
  volts: c ? String(c.volts) : "230",
  amps: c ? String(c.amps) : "",
  phases: c?.phases ?? 1,
  description: c?.description ?? "",
});

// CircuitForm records a circuit of a panel with its breaker and rating.
export function CircuitForm({ id, panel, onClose }: { id?: number; panel?: number; onClose: () => void }) {
  const { t } = useT();
  return (
    <Loaded id={id} title={t("chain.add.circuit")} read={(id) => call(api.GET("/power/circuits/{id}", { params: { path: { id } } }))} onClose={onClose}>
      {(c, still) => <CircuitSheet circuit={c} panel={panel} still={still} onClose={onClose} />}
    </Loaded>
  );
}

function CircuitSheet({ circuit, panel, still, onClose }: { circuit?: S["PowerCircuit"]; panel?: number; still?: boolean; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const again = useAgain();
  const words = useWords();
  const panels = useQuery({ queryKey: ["power-panels"], queryFn: () => call(api.GET("/power/panels")) });
  const start = useMemo(() => circuitShape(circuit, panel), [circuit, panel]);
  const [f, setF] = useState(start);
  const [deleting, setDeleting] = useState(false);
  const set = (v: Partial<CircuitForm>) => setF((x) => ({ ...x, ...v }));
  const state = useSave({
    version: circuit?.version,
    form: { start, value: f, set: setF, from: (c: S["PowerCircuit"]) => circuitShape(c) },
    run: (version, f) => {
      const body: S["PowerCircuitInput"] = { panel_id: f.panel_id ?? 0, name: f.name.trim(), breaker: f.breaker.trim(), volts: whole(f.volts) ?? 0, amps: whole(f.amps) ?? 0, phases: f.phases as 1 | 3, description: f.description.trim() };
      return circuit ? call(api.PUT("/power/circuits/{id}", { params: { path: { id: circuit.id } }, body, headers: ifMatch(version) })) : call(api.POST("/power/circuits", { body }));
    },
    done: (c) => {
      toast(t(circuit ? "chain.saved.circuit" : "chain.created.circuit", { name: c.name }));
      again();
      onClose();
    },
    words,
  });
  // Panels of several rooms may share a name: the room tells them apart.
  const panelOptions = (panels.data?.items ?? []).map((p) => ({ value: p.id as number | null, label: p.name, text: `${p.name} ${p.room_name}`, hint: p.room_name }));
  return (
    <EditSheet
      title={circuit ? circuit.name : t("chain.add.circuit")}
      subtitle={circuit ? circuit.panel_name : undefined}
      onClose={onClose}
      still={still}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={!!f.name.trim() && f.panel_id != null && whole(f.volts) != null && whole(f.amps) != null}
      creating={!circuit}
      footerStart={circuit && <DeleteButton onClick={() => setDeleting(true)} />}
    >
      <FormSection>
        <Field label={t("chain.form.name")} error={state.fe("name")}>
          {(id) => <input id={id} className="field" autoFocus={!circuit} autoComplete="off" maxLength={100} placeholder="A1-01" value={f.name} onChange={(e) => set({ name: e.target.value })} aria-invalid={!!state.fe("name")} />}
        </Field>
        <Field label={t("chain.form.panel")} error={state.fe("panel_id")}>
          {(id) => <Combo id={id} value={f.panel_id} onChange={(panel_id) => set({ panel_id })} options={panelOptions} invalid={!!state.fe("panel_id")} />}
        </Field>
        <Field label={t("chain.form.breaker")} hint={t("chain.form.breaker.hint")} error={state.fe("breaker")} optional className="col-span-2">
          {(id) => <input id={id} className="field mono" autoComplete="off" maxLength={30} value={f.breaker} onChange={(e) => set({ breaker: e.target.value })} aria-invalid={!!state.fe("breaker")} />}
        </Field>
        <Field label={t("chain.form.volts")} error={state.fe("volts")}>
          {(id) => <input id={id} className="field tabular-nums" type="number" min={1} max={1000} inputMode="numeric" value={f.volts} onChange={(e) => set({ volts: e.target.value })} aria-invalid={!!state.fe("volts")} />}
        </Field>
        <Field label={t("chain.form.amps")} error={state.fe("amps")}>
          {(id) => <input id={id} className="field tabular-nums" type="number" min={1} max={1000} inputMode="numeric" placeholder="32" value={f.amps} onChange={(e) => set({ amps: e.target.value })} aria-invalid={!!state.fe("amps")} />}
        </Field>
        <Field label={t("chain.form.phases")}>
          {(id) => <Combo<number> id={id} value={f.phases} onChange={(phases) => set({ phases })} options={phases(t)} />}
        </Field>
        <Field label={t("chain.form.description")} optional className="col-span-2">
          {(id) => <textarea id={id} className="field" rows={2} maxLength={2000} value={f.description} onChange={(e) => set({ description: e.target.value })} />}
        </Field>
      </FormSection>
      {deleting && circuit && (
        <Confirm
          title={t("chain.delete.circuit", { name: circuit.name })}
          body={circuit.pdus.length > 0 ? t("chain.delete.circuit.body") : undefined}
          action={t("action.delete")}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await call(api.DELETE("/power/circuits/{id}", { params: { path: { id: circuit.id } }, headers: ifMatch(circuit.version) }));
            toast(t("chain.deleted.circuit", { name: circuit.name }));
            again();
            onClose();
          }}
        />
      )}
    </EditSheet>
  );
}

// usePlug plugs a device into a circuit, or into none, and says so.
function usePlug(onDone: () => void) {
  const { t } = useT();
  const toast = useToast();
  const again = useAgain();
  return useMutation({
    mutationFn: ({ device, circuit }: { device: number; name: string; circuit: number | null; circuitName: string }) =>
      call(api.PUT("/devices/{id}/circuit", { params: { path: { id: device } }, body: { circuit_id: circuit } })),
    onSuccess: (_, v) => {
      toast(v.circuit ? t("chain.plugged", { name: v.name, circuit: v.circuitName }) : t("chain.unplugged.done", { name: v.name }));
      again();
      onDone();
    },
  });
}

// PlugDialog plugs a PDU into the circuit it was opened from.
export function PlugDialog({ circuit, onClose }: { circuit: { id: number; name: string }; onClose: () => void }) {
  const { t } = useT();
  const [pdu, setPDU] = useState<{ id: number | null; name: string }>({ id: null, name: "" });
  const plug = usePlug(onClose);
  const refused = plug.error instanceof ApiError && plug.error.field("circuit_id");
  return (
    <Dialog
      title={t("chain.plug_of", { name: circuit.name })}
      onClose={onClose}
      hold={() => plug.isPending}
      actions={
        <>
          <button className="btn" onClick={onClose}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" disabled={!pdu.id || plug.isPending} onClick={() => plug.mutate({ device: pdu.id!, name: pdu.name, circuit: circuit.id, circuitName: circuit.name })}>
            {t("chain.plug")}
          </button>
        </>
      }
    >
      <Field label={t("chain.form.pdu")} error={refused ? t("chain.error.device") : undefined}>
        {(id) => <DevicePicker id={id} value={pdu.id} name={pdu.name} openNow kinds={pduKinds} onChange={(id, name) => (plug.reset(), setPDU({ id, name }))} invalid={!!refused} />}
      </Field>
      {plug.error && !refused && (
        <div className="mt-3">
          <ProblemLine error={plug.error} />
        </div>
      )}
    </Dialog>
  );
}

// MoveDialog picks the circuit of a PDU, or none.
export function MoveDialog({ pdu, onClose }: { pdu: { id: number; name: string; circuit: number | null }; onClose: () => void }) {
  const { t } = useT();
  const circuits = useQuery({ queryKey: ["power-circuits"], queryFn: () => call(api.GET("/power/circuits")) });
  const [circuit, setCircuit] = useState<number | null>(pdu.circuit);
  const plug = usePlug(onClose);
  const items = circuits.data?.items ?? [];
  const name = (id: number | null) => items.find((c) => c.id === id)?.name ?? "";
  const options = [
    { value: null as number | null, label: t("chain.form.circuit.none") },
    // The panel and its source beside each circuit: circuits of two panels often share a name.
    ...items.map((c) => ({ value: c.id as number | null, label: c.name, text: `${c.name} ${c.panel_name}`, hint: [c.panel_name, c.source_name].filter(Boolean).join(", ") })),
  ];
  return (
    <Dialog
      title={t("chain.move_of", { name: pdu.name })}
      onClose={onClose}
      hold={() => plug.isPending}
      actions={
        <>
          <button className="btn" onClick={onClose}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" disabled={circuit === pdu.circuit || plug.isPending} onClick={() => plug.mutate({ device: pdu.id, name: pdu.name, circuit, circuitName: name(circuit) })}>
            {t("action.save")}
          </button>
        </>
      }
    >
      {circuits.error && !circuits.data ? (
        <ErrorNote error={circuits.error} retry={() => circuits.refetch()} />
      ) : (
        <Field label={t("chain.form.circuit")}>{(id) => <Combo id={id} value={circuit} onChange={(v) => (plug.reset(), setCircuit(v))} options={options} disabled={!circuits.data} />}</Field>
      )}
      {plug.error && (
        <div className="mt-3">
          <ProblemLine error={plug.error} />
        </div>
      )}
    </Dialog>
  );
}
