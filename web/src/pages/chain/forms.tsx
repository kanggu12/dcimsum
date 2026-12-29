// The sheets that record the chain of power: a source, a panel, a circuit; and the two short
// dialogs that plug a PDU into a circuit, from the circuit or from the PDU. A part is read again
// when its sheet opens, so that its version is the one saved against.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Plus, Trash2 } from "lucide-react";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Link } from "react-router";
import { ApiError, api, call, ifMatch, type S } from "../../api/client";
import { ErrorNote, ProblemLine } from "../../components/Bits";
import { DevicePicker } from "../../components/DevicePicker";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Combo, Field } from "../../components/Fields";
import { Confirm, Dialog, Sheet, useToast } from "../../components/Layer";
import { SkField, SkText } from "../../components/Skeleton";
import { useT } from "../../i18n";
import { breakersFrom, nextCircuit } from "../../lib/circuits";
import { namesFrom } from "../../lib/rackfit";
import { typedNumber } from "../../lib/typed";

// What a change of the chain brings again at once; the server's events bring it to other windows.
const chainKeys = ["power-chain", "power-build", "power-failure", "power-sources", "power-panels", "power-circuits", "feeds", "pdu"];
export function useAgain() {
  const qc = useQueryClient();
  return () => chainKeys.forEach((k) => void qc.invalidateQueries({ queryKey: [k] }));
}

// The numbers of the forms as they are typed, in what the server takes: a rating in kW, volts and amps.
const rating = (v: string) => typedNumber(v, 0.001, 100000, true);
const volts = (v: string) => typedNumber(v, 1, 1000);
const amps = (v: string, max = 1000) => typedNumber(v, 1, max);
// The main breaker of a panel is larger than that of any circuit.
const mainAmps = (v: string) => amps(v, 10000);

// NumberField is one of them, with why what is typed is no such number under it: sent as nothing, it
// took away the rating that was there, and the page said it was saved.
export function NumberField({ label, value, onChange, max, parts, optional, disabled, placeholder, error }: { label: string; value: string; onChange: (v: string) => void; max: number; parts?: boolean; optional?: boolean; disabled?: boolean; placeholder?: string; error?: string }) {
  const { t } = useT();
  const min = parts ? 0.001 : 1;
  const said = typedNumber(value, min, max, parts).wrong ? t(parts ? "field.range" : "field.range.whole", { min, max }) : error;
  return (
    <Field label={label} error={said} optional={optional}>
      {(id) => <input id={id} className="field tabular-nums" inputMode={parts ? "decimal" : "numeric"} autoComplete="off" disabled={disabled} placeholder={placeholder} value={value} onChange={(e) => onChange(e.target.value)} aria-invalid={!!said} />}
    </Field>
  );
}
const toWatts = (kw: string) => {
  const n = rating(kw).value;
  return n == null ? null : Math.round(n * 1000);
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
      const body: S["PowerSourceInput"] = { name: f.name.trim(), kind: f.kind, side: f.side.trim(), rated_w: toWatts(f.rated), device_id: f.kind === "ups" ? f.device_id : null, description: f.description.trim() };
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
      canSave={!!f.name.trim() && !rating(f.rated).wrong}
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
        <NumberField label={t("chain.form.rated")} value={f.rated} onChange={(rated) => set({ rated })} max={100000} parts optional error={state.fe("rated_w")} />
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
    <button className="btn btn-quiet btn-danger" onClick={onClick} aria-label={t("action.delete")}>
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
  // So is the one source there is, for a new panel, until another or none is picked: left empty
  // without a look, the panel and its circuits were fed by nothing.
  // Settled once, as the sources come: one that is added while the form is open does not empty it.
  const [lone, setLone] = useState<number | null>();
  const start = useMemo(() => panelShape(panel, source ?? lone ?? undefined, room || only), [panel, source, lone, room, only]);
  const [f, setF] = useState(start);
  const known = sources.data?.items;
  useEffect(() => {
    if (panel || source !== undefined || lone !== undefined || !known) return;
    const one = known.length === 1 ? known[0]!.id : null;
    setLone(one);
    if (one) setF((x) => ({ ...x, source_id: x.source_id ?? one }));
  }, [panel, source, lone, known]);
  const [deleting, setDeleting] = useState(false);
  const set = (v: Partial<PanelForm>) => setF((x) => ({ ...x, ...v }));
  const roomId = f.room_id ?? only ?? null;
  const state = useSave({
    version: panel?.version,
    form: { start, value: f, set: setF, from: (p: S["PowerPanel"]) => panelShape(p) },
    run: (version, f) => {
      const body: S["PowerPanelInput"] = { room_id: f.room_id ?? only ?? 0, source_id: f.source_id, name: f.name.trim(), volts: volts(f.volts).value, amps: mainAmps(f.amps).value, phases: f.phases as 1 | 3, description: f.description.trim() };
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
      // The one room and the one source are filled in when they come, and are no change of the person's.
      dirty={JSON.stringify({ ...f, room_id: roomId }) !== JSON.stringify(start)}
      state={state}
      canSave={!!f.name.trim() && roomId != null && !volts(f.volts).wrong && !mainAmps(f.amps).wrong}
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
        <NumberField label={t("chain.form.volts")} value={f.volts} onChange={(volts) => set({ volts })} max={1000} optional placeholder="400" error={state.fe("volts")} />
        <NumberField label={t("chain.form.amps")} value={f.amps} onChange={(amps) => set({ amps })} max={10000} optional placeholder="160" error={state.fe("amps")} />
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
const circuitShape = (c: S["PowerCircuit"]): CircuitForm => ({
  panel_id: c.panel_id,
  name: c.name,
  breaker: c.breaker ?? "",
  volts: String(c.volts),
  amps: String(c.amps),
  phases: c.phases ?? 1,
  description: c.description ?? "",
});

// CircuitForm records a circuit of a panel with its breaker and rating, or several new ones. onPlug
// opens what plugs a PDU into the one just added, and onAdded says which panel has new ones.
export function CircuitForm({ id, panel, onAdded, onPlug, onClose }: { id?: number; panel?: number; onAdded: (panel: number) => void; onPlug: (c: { id: number; name: string }) => void; onClose: () => void }) {
  const { t } = useT();
  return (
    <Loaded id={id} title={t("chain.add.circuit")} read={(id) => call(api.GET("/power/circuits/{id}", { params: { path: { id } } }))} onClose={onClose}>
      {(c, still) => (c ? <CircuitSheet circuit={c} still={still} onClose={onClose} /> : <NewCircuits panel={panel} onAdded={onAdded} onPlug={onPlug} onClose={onClose} />)}
    </Loaded>
  );
}

// usePanelOptions are the panels to pick from. Panels of several rooms may share a name: the room
// tells them apart.
function usePanels() {
  const panels = useQuery({ queryKey: ["power-panels"], queryFn: () => call(api.GET("/power/panels")) });
  return { panels: panels.data?.items, options: (panels.data?.items ?? []).map((p) => ({ value: p.id as number | null, label: p.name, text: `${p.name} ${p.room_name}`, hint: p.room_name })) };
}

// NewForm is what is typed of new circuits: null is a field left as it was filled in.
type NewForm = { panel_id: number | null; name: string | null; count: string; breaker: string | null; volts: string | null; amps: string | null; phases: number | null; description: string };
const newForm = (panel: number | null): NewForm => ({ panel_id: panel, name: null, count: "1", breaker: null, volts: null, amps: null, phases: null, description: "" });

// The most the server adds in one go.
const MOST = 100;

// NewCircuits adds a circuit to a panel, or a row of them whose names and breakers count on. What the
// panel's last circuit says is filled in, as they are most often alike.
function NewCircuits({ panel, onAdded, onPlug, onClose }: { panel?: number; onAdded: (panel: number) => void; onPlug: (c: { id: number; name: string }) => void; onClose: () => void }) {
  const { t, locale } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const again = useAgain();
  const { panels, options } = usePanels();
  const circuits = useQuery({ queryKey: ["power-circuits"], queryFn: () => call(api.GET("/power/circuits")) }).data?.items;
  const [start, setStart] = useState(() => newForm(panel ?? null));
  const [f, setF] = useState(start);
  const set = (v: Partial<NewForm>) => setF((x) => ({ ...x, ...v }));
  const nameField = useRef<HTMLInputElement>(null);
  // another keeps the form open for the next circuit of the panel.
  const another = useRef(false);
  // With one panel it is the one, and the field says so without being asked.
  const panelId = f.panel_id ?? (panels?.length === 1 ? panels[0]!.id : null);
  const next = nextCircuit(circuits ?? [], panels?.find((p) => p.id === panelId), locale === "ko" ? 220 : 230, f.phases);
  const v = { name: (f.name ?? next.name).trim(), breaker: (f.breaker ?? next.breaker).trim(), volts: f.volts ?? next.volts, amps: f.amps ?? next.amps, phases: f.phases ?? next.phases };
  const count = typedNumber(f.count, 1, MOST);
  const n = count.value ?? 0;
  const names = v.name ? namesFrom(v.name, n) : [];
  // The names the panel has already are said before they are sent.
  const there = new Set((circuits ?? []).filter((c) => c.panel_id === panelId).map((c) => c.name.toLowerCase()));
  const taken = names.filter((x) => there.has(x.toLowerCase()));
  const state = useSave<S["PowerCircuit"][]>({
    run: async () => {
      const body = { volts: volts(v.volts).value ?? 0, amps: amps(v.amps).value ?? 0, phases: v.phases as 1 | 3, description: f.description.trim() };
      if (n === 1) return [await call(api.POST("/power/circuits", { body: { ...body, panel_id: panelId ?? 0, name: v.name, breaker: v.breaker } }))];
      const many = await call(api.POST("/power/panels/{id}/circuits", { params: { path: { id: panelId ?? 0 } }, body: { ...body, names, breakers: v.breaker ? breakersFrom(v.breaker, n) : undefined } }));
      return many.items;
    },
    done: (made) => {
      const one = made.length === 1 ? made[0]! : undefined;
      const on = another.current;
      // The next step of one circuit is the PDU on it.
      toast(one ? t("chain.created.circuit", { name: one.name }) : t("chain.created.circuits", { n: made.length }), "ok", one && !on ? { action: { label: t("chain.plug"), run: () => onPlug({ id: one.id, name: one.name }) } } : undefined);
      if (panelId) onAdded(panelId);
      if (!on) {
        again();
        return onClose();
      }
      another.current = false;
      state.ended.current = false;
      // The next name is counted on from the circuits there are now. The new one is put among them here: with the form
      // emptied only once the list had come again, what somebody had typed for the next circuit by then was gone.
      qc.setQueryData<{ items: S["PowerCircuit"][] }>(["power-circuits"], (was) => was && { ...was, items: [...was.items.filter((c) => !made.some((m) => m.id === c.id)), ...made] });
      again();
      const blank = newForm(panelId);
      setStart(blank);
      setF(blank);
      nameField.current?.focus();
      requestAnimationFrame(() => nameField.current?.select());
    },
    words: (field, code) => (field === "name" && code === "taken" ? t("chain.error.name") : undefined),
  });
  // A save that was refused is not "and another" the next time it is pressed.
  if (state.err) another.current = false;
  // The names the server found taken, by their places in the list.
  const refused = (state.err?.problem.fields ?? []).flatMap((p) => {
    const at = /^names\[(\d+)\]$/.exec(p.field);
    return at && state.fe(p.field) ? [names[Number(at[1])] ?? ""] : [];
  });
  const clash = [...new Set([...taken, ...refused])].filter(Boolean);
  return (
    <EditSheet
      title={t("chain.add.circuit")}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={!!v.name && !taken.length && panelId != null && n > 0 && volts(v.volts).value != null && amps(v.amps).value != null && !!circuits && !!panels}
      creating
      saveLabel={n > 1 ? t("chain.add.circuits_go", { n }) : undefined}
      onAnother={() => ((another.current = true), void state.save())}
    >
      <FormSection>
        <Field label={t("chain.form.panel")} error={state.fe("panel_id")} className="col-span-2">
          {(id) => <Combo id={id} value={panelId} onChange={(panel_id) => setF((x) => ({ ...newForm(panel_id), count: x.count, description: x.description }))} options={options} invalid={!!state.fe("panel_id")} />}
        </Field>
        <Field label={t("chain.form.name")} hint={n > 1 && v.name ? t("rack.many.names", { first: names[0]!, last: names[n - 1]! }) : undefined} error={state.fe("name") ?? (clash.length ? (n > 1 ? t("chain.error.names", { names: clash.join(", ") }) : t("chain.error.name")) : undefined)}>
          {(id) => <input id={id} ref={nameField} className="field" autoFocus autoComplete="off" maxLength={100} placeholder="A1-01" value={f.name ?? next.name} onChange={(e) => set({ name: e.target.value })} aria-invalid={!!state.fe("name") || clash.length > 0} />}
        </Field>
        <NumberField label={t("chain.form.count")} value={f.count} onChange={(count) => set({ count })} max={MOST} />
        <Field label={t("chain.form.breaker")} hint={n > 1 && v.breaker ? t("chain.form.breaker.many", { list: breakersFrom(v.breaker, n).filter(Boolean).slice(0, 3).join(" / ") }) : t("chain.form.breaker.hint")} error={state.fe("breaker")} optional className="col-span-2">
          {(id) => <input id={id} className="field mono" autoComplete="off" maxLength={30} value={f.breaker ?? next.breaker} onChange={(e) => set({ breaker: e.target.value })} aria-invalid={!!state.fe("breaker")} />}
        </Field>
        <NumberField label={t("chain.form.volts")} value={v.volts} onChange={(volts) => set({ volts })} max={1000} error={state.fe("volts")} />
        <NumberField label={t("chain.form.amps")} value={v.amps} onChange={(amps) => set({ amps })} max={1000} placeholder="32" error={state.fe("amps")} />
        <Field label={t("chain.form.phases")}>
          {(id) => <Combo<number> id={id} value={v.phases} onChange={(phases) => set({ phases })} options={phases(t)} />}
        </Field>
        <Field label={t("chain.form.description")} optional className="col-span-2">
          {(id) => <textarea id={id} className="field" rows={2} maxLength={2000} value={f.description} onChange={(e) => set({ description: e.target.value })} />}
        </Field>
      </FormSection>
    </EditSheet>
  );
}

function CircuitSheet({ circuit, still, onClose }: { circuit: S["PowerCircuit"]; still?: boolean; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const again = useAgain();
  const words = useWords();
  const { options } = usePanels();
  const start = useMemo(() => circuitShape(circuit), [circuit]);
  const [f, setF] = useState(start);
  const [deleting, setDeleting] = useState(false);
  const set = (v: Partial<CircuitForm>) => setF((x) => ({ ...x, ...v }));
  const state = useSave({
    version: circuit.version,
    form: { start, value: f, set: setF, from: (c: S["PowerCircuit"]) => circuitShape(c) },
    run: (version, f) => {
      const body: S["PowerCircuitInput"] = { panel_id: f.panel_id ?? 0, name: f.name.trim(), breaker: f.breaker.trim(), volts: volts(f.volts).value ?? 0, amps: amps(f.amps).value ?? 0, phases: f.phases as 1 | 3, description: f.description.trim() };
      return call(api.PUT("/power/circuits/{id}", { params: { path: { id: circuit.id } }, body, headers: ifMatch(version) }));
    },
    done: (c) => {
      toast(t("chain.saved.circuit", { name: c.name }));
      again();
      onClose();
    },
    words,
  });
  return (
    <EditSheet
      title={circuit.name}
      subtitle={circuit.panel_name}
      creating={false}
      onClose={onClose}
      still={still}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={!!f.name.trim() && f.panel_id != null && volts(f.volts).value != null && amps(f.amps).value != null}
      footerStart={<DeleteButton onClick={() => setDeleting(true)} />}
    >
      <FormSection>
        <Field label={t("chain.form.name")} error={state.fe("name")}>
          {(id) => <input id={id} className="field" autoComplete="off" maxLength={100} placeholder="A1-01" value={f.name} onChange={(e) => set({ name: e.target.value })} aria-invalid={!!state.fe("name")} />}
        </Field>
        <Field label={t("chain.form.panel")} error={state.fe("panel_id")}>
          {(id) => <Combo id={id} value={f.panel_id} onChange={(panel_id) => set({ panel_id })} options={options} invalid={!!state.fe("panel_id")} />}
        </Field>
        <Field label={t("chain.form.breaker")} hint={t("chain.form.breaker.hint")} error={state.fe("breaker")} optional className="col-span-2">
          {(id) => <input id={id} className="field mono" autoComplete="off" maxLength={30} value={f.breaker} onChange={(e) => set({ breaker: e.target.value })} aria-invalid={!!state.fe("breaker")} />}
        </Field>
        <NumberField label={t("chain.form.volts")} value={f.volts} onChange={(volts) => set({ volts })} max={1000} error={state.fe("volts")} />
        <NumberField label={t("chain.form.amps")} value={f.amps} onChange={(amps) => set({ amps })} max={1000} placeholder="32" error={state.fe("amps")} />
        <Field label={t("chain.form.phases")}>
          {(id) => <Combo<number> id={id} value={f.phases} onChange={(phases) => set({ phases })} options={phases(t)} />}
        </Field>
        <Field label={t("chain.form.description")} optional className="col-span-2">
          {(id) => <textarea id={id} className="field" rows={2} maxLength={2000} value={f.description} onChange={(e) => set({ description: e.target.value })} />}
        </Field>
      </FormSection>
      {deleting && (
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

// PlugDialog plugs a PDU into the circuit it was opened from: one on record, or a new one, which
// onAdd opens the form for. A room that has none yet is told so, where its empty list led nowhere.
export function PlugDialog({ circuit, onAdd, onClose }: { circuit: { id: number; name: string }; onAdd: () => void; onClose: () => void }) {
  const { t } = useT();
  const [pdu, setPDU] = useState<{ id: number | null; name: string }>({ id: null, name: "" });
  const plug = usePlug(onClose);
  const refused = plug.error instanceof ApiError && plug.error.field("circuit_id");
  const any = useQuery({ queryKey: ["devices", "pdus", "any"], queryFn: () => call(api.GET("/devices", { params: { query: { kind: pduKinds, limit: 1 } } })) });
  const none = any.data?.total === 0;
  return (
    <Dialog
      title={t("chain.plug_of", { name: circuit.name })}
      onClose={onClose}
      hold={() => plug.isPending}
      actions={
        <>
          {/* Beside the choice of one on record, and in its place while there is none. */}
          <button className={none ? "btn btn-primary order-last" : "btn btn-quiet mr-auto -ml-2.5"} onClick={onAdd} disabled={plug.isPending}>
            <Plus size={14} /> {t("chain.add.pdu")}
          </button>
          <button className="btn" onClick={onClose}>
            {t("action.cancel")}
          </button>
          {!none && (
            <button className="btn btn-primary" disabled={!pdu.id || plug.isPending} onClick={() => plug.mutate({ device: pdu.id!, name: pdu.name, circuit: circuit.id, circuitName: circuit.name })}>
              {t("chain.plug")}
            </button>
          )}
        </>
      }
    >
      {none ? (
        <p>{t("chain.plug.none")}</p>
      ) : (
        <Field label={t("chain.form.pdu")} error={refused ? t("chain.error.device") : undefined}>
          {(id) => (any.data ? <DevicePicker id={id} value={pdu.id} name={pdu.name} kinds={pduKinds} onChange={(id, name) => (plug.reset(), setPDU({ id, name }))} invalid={!!refused} /> : <SkField w="100%" />)}
        </Field>
      )}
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
      ) : circuits.data && items.length === 0 ? (
        // Opened from a PDU's own page before any circuit is on record.
        <p>
          {t("chain.move.none")}{" "}
          <Link to="/power" className="text-ink underline underline-offset-2">
            {t("chain.move.open")}
          </Link>
        </p>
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
