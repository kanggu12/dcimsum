// The form for one cable, opened from the list of cables, from a device's ports and from the
// differences: two ports and what joins them. The other end may be left open, for a cable whose
// far end nobody has followed yet.
import { useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { Trash2 } from "lucide-react";
import { useRef, useState } from "react";
import { useNavigate } from "react-router";
import { api, call, ifMatch, type S } from "../api/client";
import { useT } from "../i18n";
import { feeds, ownKind } from "../lib/cablekind";
import { farSeen, wayOf, type CableStart } from "../lib/ports";
import { namesFrom } from "../lib/rackfit";
import { DevicePicker } from "./DevicePicker";
import { EditSheet, FormSection, useSave } from "./EditSheet";
import { Combo, Field } from "./Fields";
import { Confirm, useToast } from "./Layer";
import { PortField } from "./PortField";

export const cableKinds = ["copper", "fiber", "dac", "aoc", "infiniband", "power", "other"] as const;
export type CableKind = (typeof cableKinds)[number];

// wireOf is the colour a kind of cable has in every drawing; one of no known kind is plain ink.
export const wireOf = (kind: string) => (["copper", "fiber", "dac", "aoc", "infiniband", "power"].includes(kind) ? `var(--wire-${kind})` : "var(--ink-3)");

// WireKind is a kind of cable in words, after a piece of it in its colour.
export function WireKind({ kind }: { kind: string }) {
  const { t } = useT();
  return (
    <span className="inline-flex items-center gap-2">
      <span data-drawing aria-hidden="true" className="h-[3px] w-4 flex-none" style={{ background: wireOf(kind) }} />
      {t(`cables.kind.${kind}`)}
    </span>
  );
}

// Run is a cable between its two ends, as it lies between them in a list: a plug at each, and the cable in the colour of its
// kind. One that is only planned is dashed, one on its way out stands back, and an open end has no plug.
export function Run({ kind, status, open }: { kind: string; status: string; open?: boolean }) {
  const wire = wireOf(kind);
  return (
    <svg data-drawing aria-hidden="true" width="72" height="12" viewBox="0 0 72 12" className="block flex-none" opacity={status === "decommissioning" ? 0.5 : 1}>
      <path d="M0 3h7v6h-7ZM7 4.5h3v3h-3Z" fill="var(--ink-3)" />
      {!open && <path d="M65 3h7v6h-7ZM62 4.5h3v3h-3Z" fill="var(--ink-3)" />}
      <path d={open ? "M10 6H44" : "M10 6H62"} stroke={wire} strokeWidth="2" strokeDasharray={status === "planned" ? "4 3" : undefined} />
      {open && <circle cx="47.5" cy="6" r="2.5" fill="none" stroke="var(--ink-3)" />}
    </svg>
  );
}

const statuses = ["connected", "planned", "decommissioning"] as const;

// The light a cable's status shows, in the devices' LED words: connected is lit, planned is a
// dashed ring (not real yet), decommissioning is half lit.
const led: Record<string, string> = { connected: "led-active", planned: "led-planned", decommissioning: "led-decommissioning" };

export function CableStatus({ status }: { status: string }) {
  const { t } = useT();
  return (
    <span className="inline-flex items-center gap-2">
      <span className={`dot ${led[status] ?? ""}`} />
      {t(`cables.status.${status}`)}
    </span>
  );
}

// refetchCables has everything that shows cables ask again: the lists, a device's ports, and the
// differences and links, which the server works out again when a cable changes.
export function refetchCables(qc: QueryClient) {
  for (const key of ["cables", "device", "drift", "links", "pdu", "feeds", "power-chain"]) qc.invalidateQueries({ queryKey: [key] });
}

// cableEnd is an end in words, or nothing for one that is not on record.
const cableEnd = (e?: S["CableEnd"]) => (e ? `${e.device_name} ${e.port}` : undefined);

// Ends are what a new cable starts with: the port the person came from and what is at it, and the
// kind of cable when the port takes only one.
export type Ends = { a?: S["CableEnd"]; b?: S["CableEnd"]; kind?: CableKind };

// In is the form's cable: the other end is always there, empty when it is not on record.
type In = Omit<S["CableInput"], "b"> & { b: S["CableEnd"] };
const bare = (e?: S["CableEnd"]): S["CableEnd"] => ({ device_id: e?.device_id ?? 0, port: e?.port ?? "" });
const blank = (from?: Ends): In => ({
  kind: from?.kind ?? "copper",
  status: "connected",
  length_m: null,
  color: "",
  label: "",
  description: "",
  a: bare(from?.a),
  b: bare(from?.b),
});
const shapeOf = (c: S["Cable"]): In => ({
  kind: c.kind,
  status: c.status,
  length_m: c.length_m ?? null,
  color: c.color ?? "",
  label: c.label ?? "",
  description: c.description ?? "",
  a: bare(c.a),
  b: bare(c.b),
});

// useEndKinds is what kind of device each end of a cable is at, once it is read.
export function useEndKinds(a: number | null, b: number | null): { a?: string; b?: string } {
  const read = (id: number | null) => ({ queryKey: ["device", id], queryFn: () => call(api.GET("/devices/{id}", { params: { path: { id: id! } } })), enabled: !!id });
  const at = { a: useQuery(read(a)), b: useQuery(read(b)) };
  return { a: a ? at.a.data?.kind : undefined, b: b ? at.b.data?.kind : undefined };
}

// CableForm adds a cable or changes one. A new one starts with the ends in from, when the person came
// from a port that LLDP sees something at; sees is what it sees (lib/ports.ts), said over the ends.
// show offers the way to a cable just added, on a list where it can be on another page.
export function CableForm({ cable, from, sees: first, show, onClose }: { cable?: S["Cable"]; from?: Ends; sees?: CableStart["sees"]; show?: boolean; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const nav = useNavigate();
  const qc = useQueryClient();
  const [start, setStart] = useState<In>(() => (cable ? shapeOf(cable) : blank(from)));
  const [f, setF] = useState<In>(start);
  const [names, setNames] = useState({ a: (cable?.a ?? from?.a)?.device_name ?? "", b: (cable?.b ?? from?.b)?.device_name ?? "" });
  const [deleting, setDeleting] = useState(false);
  // Until a kind is picked by hand, a cable into an outlet is a power cable: left at copper, it fed
  // nothing, and the server was missing from the power it draws.
  const [picked, setPicked] = useState(!!cable || !!from?.kind);
  const at = useEndKinds(f.a.device_id || null, f.b.device_id || null);
  const own = picked ? undefined : ownKind([{ kind: at.a, port: f.a.port }, { kind: at.b, port: f.b.port }]);
  const kind: CableKind = own ?? f.kind ?? "copper";
  // What is seen at the port picked last, offered for the other end while that is empty.
  const [sees, setSees] = useState(first);
  // another keeps the form open for the next cable of the bundle: between the same two devices, each
  // at its next port. was is the ports of the one before: with another device picked, as from one
  // server of a rack to the next, its port is the same one again, if nobody has typed another.
  const another = useRef(false);
  const was = useRef<{ a: string; b: string } | null>(null);
  const firstEnd = useRef<HTMLDivElement>(null);
  // A form left as it opened closes without asking, also one that came filled in.
  const dirty = JSON.stringify(f) !== JSON.stringify(start);
  const set = <K extends keyof In>(k: K, v: In[K]) => setF((x) => ({ ...x, [k]: v }));
  const setEnd = (side: "a" | "b", v: Partial<S["CableEnd"]>) => setF((x) => ({ ...x, [side]: { ...x[side], ...v } }));

  const state = useSave({
    version: cable?.version,
    form: { start, value: f, set: setF, from: shapeOf },
    run: (version, f) => {
      // An empty other end is left out: the cable is recorded with one end.
      const b = f.b.device_id ? { ...f.b, port: f.b.port.trim() } : undefined;
      // Not picked, the kind is left to the server, which takes it from the ends too: a save as quick
      // as the reading of the devices would send copper.
      const body = { ...f, kind: picked || f.kind !== "copper" ? f.kind : undefined, a: { ...f.a, port: f.a.port.trim() }, b, label: f.label?.trim(), color: f.color?.trim() };
      return cable
        ? call(api.PUT("/cables/{id}", { params: { path: { id: cable.id } }, body, headers: ifMatch(version) }))
        : call(api.POST("/cables", { body }));
    },
    done: (saved) => {
      toast(cable ? t("cables.saved") : t("cables.created"), "ok", show && !cable ? { action: { label: t("cables.show"), run: () => nav(`/cables?cable=${saved.id}`) } } : undefined);
      refetchCables(qc);
      if (another.current) {
        another.current = false;
        state.ended.current = false;
        was.current = { a: f.a.port.trim(), b: f.b.port.trim() };
        const on = (e: S["CableEnd"]) => ({ ...e, port: /\d/.test(e.port) ? namesFrom(e.port.trim(), 2)[1]! : "" });
        const next = { ...f, a: on(f.a), b: on(f.b), label: "", description: "" };
        setStart(next);
        setF(next);
        setSees(undefined);
        firstEnd.current?.querySelector("button")?.focus();
        return;
      }
      onClose();
    },
    words: (field, code) => {
      if (field.endsWith(".port") && code === "taken") return t("cables.error.port_taken");
      if (field === "b.port" && code === "invalid") return t("cables.error.same_port");
      if (field.endsWith(".device_id")) return t("cables.error.device");
      if (field === "length_m") return t("cables.error.length");
      return undefined;
    },
  });
  const fe = state.fe;
  // A save that was refused is not "and another" the next time Save is pressed.
  if (state.err) another.current = false;
  // The A end whole, and the B end whole or not there at all.
  const ready = f.a.device_id > 0 && f.a.port.trim() !== "" && f.b.device_id > 0 === (f.b.port.trim() !== "");

  // What LLDP sees can be taken over while the form says something else.
  const told = sees?.end;
  const same = !!told && f[sees.side].device_id === told.device_id && f[sees.side].port.trim().toLowerCase() === told.port.toLowerCase();

  const end = (side: "a" | "b") => (
    <>
      <Field label={t(`cables.end.${side}`)} error={fe(`${side}.device_id`)} optional={side === "b" && (!!f.b.device_id || !f.b.port.trim())}>
        {(id) => (
          <DevicePicker
            id={id}
            value={f[side].device_id || null}
            name={names[side]}
            onChange={(v, name) => {
              const untyped = was.current && v !== f[side].device_id && f[side].port === start[side].port;
              // With the device taken away its port goes too: a port of no device kept the form
              // from being saved.
              setEnd(side, v ? { device_id: v, ...(untyped && was.current ? { port: was.current[side] } : {}) } : { device_id: 0, port: "" });
              setNames((n) => ({ ...n, [side]: name }));
            }}
            placeholder={t(side === "a" ? "cables.pick_device" : "cables.open_end")}
            invalid={!!fe(`${side}.device_id`)}
            clearable={side === "b"}
          />
        )}
      </Field>
      {/* With a device at the other end, which of its ports is asked too. */}
      <Field label={t("cables.port")} error={fe(`${side}.port`)} optional={side === "b" && !f.b.device_id}>
        {(id) => (
          <PortField
            id={id}
            device={f[side].device_id}
            cable={cable?.id}
            placeholder={kind === "power" ? (feeds(at[side]) ? "1" : "PSU1") : side === "a" ? "eno1" : "Ethernet1/1"}
            value={f[side].port}
            onChange={(port) => setEnd(side, { port })}
            onPick={(p) => {
              const other = side === "a" ? "b" : "a";
              const far = farSeen(p);
              if (!far || f[other].device_id) return;
              setSees({ text: [far.device_name || far.system_name || far.chassis_id, far.port].filter(Boolean).join(" "), side: other, end: far.device_id ? { device_id: far.device_id, device_name: far.device_name, port: far.port } : undefined, ...wayOf(far) });
              // A cable over InfiniBand is one, unless a kind was picked by hand.
              if (far.medium === "infiniband" && !picked) set("kind", "infiniband");
            }}
            invalid={!!fe(`${side}.port`)}
          />
        )}
      </Field>
    </>
  );

  return (
    <EditSheet
      title={cable ? `${cable.a.device_name} ${cable.a.port}` : t("cables.add")}
      subtitle={cable ? cableEnd(cable.b) : undefined}
      onClose={onClose}
      dirty={dirty}
      state={state}
      canSave={ready}
      creating={!cable}
      onAnother={cable ? undefined : () => ((another.current = true), void state.save())}
      footerStart={
        cable && (
          <button className="btn btn-quiet btn-danger" onClick={() => setDeleting(true)}>
            <Trash2 size={14} /> {t("action.delete")}
          </button>
        )
      }
    >
      {sees && (
        <div className="mb-5 flex items-center gap-3 border border-line bg-panel-2 px-3 py-2">
          <span className="min-w-0 flex-1 text-ink-2">
            {t(sees.way ? `cables.sees.${sees.way}` : "cables.sees")} <span className="mono break-words text-ink">{sees.text}</span>
            {/* A neighbor that is no device on record has nothing to fill in. */}
            {!told && <span className="block text-ink-3">{t("cables.sees.unknown")}</span>}
          </span>
          {told && !same && (
            <button
              type="button"
              // As far from the edges as the words are, whose lines have room of their own.
              className="btn btn-sm my-1 flex-none"
              onClick={() => {
                setEnd(sees.side, { device_id: told.device_id, port: told.port });
                setNames((n) => ({ ...n, [sees.side]: told.device_name ?? "" }));
              }}
            >
              {t("cables.sees.use")}
            </button>
          )}
        </div>
      )}
      <FormSection title={t("cables.section.ends")}>
        <div ref={firstEnd} className="contents">
          {end("a")}
        </div>
        {end("b")}
      </FormSection>
      <FormSection title={t("cables.section.cable")}>
        <Field label={t("cables.col.kind")}>
          {(id) => <Combo id={id} value={kind} onChange={(v) => (setPicked(true), set("kind", v))} options={cableKinds.map((k) => ({ value: k, label: <WireKind kind={k} />, text: t(`cables.kind.${k}`) }))} />}
        </Field>
        <Field label={t("cables.col.status")}>
          {(id) => (
            <Combo id={id} value={f.status} onChange={(v) => set("status", v)} options={statuses.map((s) => ({ value: s, label: <CableStatus status={s} />, text: t(`cables.status.${s}`) }))} />
          )}
        </Field>
        <Field label={t("cables.col.length")} error={fe("length_m")} optional>
          {(id) => (
            <div className="with-unit">
              <input
                id={id}
                className="field"
                type="number"
                min={0}
                step="0.1"
                value={f.length_m ?? ""}
                onChange={(e) => set("length_m", e.target.value === "" ? null : Number(e.target.value))}
                aria-invalid={!!fe("length_m")}
              />
              <span className="unit">m</span>
            </div>
          )}
        </Field>
        <Field label={t("cables.col.color")} optional>
          {(id) => <input id={id} className="field" value={f.color ?? ""} placeholder={t("cables.color.placeholder")} onChange={(e) => set("color", e.target.value)} />}
        </Field>
        <Field label={t("cables.col.label")} hint={t("cables.label.hint")} optional className="col-span-2">
          {(id) => <input id={id} className="field mono" spellCheck={false} value={f.label ?? ""} onChange={(e) => set("label", e.target.value)} />}
        </Field>
        <Field label={t("device.description")} optional className="col-span-2">
          {(id) => <textarea id={id} className="field" rows={3} value={f.description ?? ""} onChange={(e) => set("description", e.target.value)} />}
        </Field>
      </FormSection>
      {deleting && cable && (
        <Confirm
          title={t("cables.delete.title")}
          body={cable.b ? t("cables.delete.body", { a: cableEnd(cable.a)!, b: cableEnd(cable.b)! }) : t("cables.delete.body_open", { a: cableEnd(cable.a)! })}
          action={t("action.delete")}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await call(api.DELETE("/cables/{id}", { params: { path: { id: cable.id } }, headers: ifMatch(cable.version) }));
            toast(t("cables.deleted"));
            refetchCables(qc);
            onClose();
          }}
        />
      )}
    </EditSheet>
  );
}
