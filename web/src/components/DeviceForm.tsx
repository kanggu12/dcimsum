// The device form, in a side sheet: used to add a device and to edit one. Sections follow what
// a person fills in order: what it is, where it is, how dcimsum reaches it, and what is on the
// label.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { MapPinned } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { useNavigate } from "react-router";
import { ApiError, api, call, ifMatch, type S } from "../api/client";
import { useT } from "../i18n";
import { nextDevice, unfilled } from "../lib/another";
import { clash, mergeMine } from "../lib/merge";
import { fromFacts, whatText, type Taken } from "../lib/models";
import { freePlace, inWay, namesFrom, type Mount } from "../lib/rackfit";
import { isKept } from "../lib/reserve";
import { PickPlace } from "../pages/space/PickPlace";
import { BayField } from "./BayField";
import { CustomInputs, customWords, useCustomFields } from "./Custom";
import { ErrorNote, Status } from "./Bits";
import { FieldsNote, useFieldText } from "./EditSheet";
import { DateField } from "./Calendar";
import { Combo, Field, Segmented, TagInput, Toggle, type Option } from "./Fields";
import { useKept } from "./kept";
import { Sheet, useToast } from "./Layer";
import { Conflict } from "./Conflict";
import { RackLoad } from "./RackLoad";
import { TeamField } from "./Teams";
import { useMe } from "../api/queries";
import { everywhere, racksFor } from "../lib/where";
import { useUnsaved } from "./Unsaved";
import { MakerField, ModelField } from "./ModelField";
import { KindIcon } from "./KindIcon";
import { Write } from "./Write";
import { kinds } from "../lib/kinds";
import { hasOwnAgent } from "../lib/ways";

type In = S["DeviceInput"];

// What a saved device changes on the pages that are open: the device, its rack and what is counted
// of them.
const touched = ["devices", "device", "racks", "rack", "uplinks", "overview", "power-chain", "power-circuits", "rack-reservations", "space"];
const statuses = ["active", "planned", "staged", "offline", "decommissioning", "failed"] as const;

export const blankDevice = (): In => ({
  name: "",
  kind: "server",
  status: "active",
  role_id: null,
  team_id: null,
  tags: [],
  description: "",
  rack_id: null,
  position_u: null,
  height_u: 1,
  weight_kg: null,
  power_inlets: null,
  face: "front",
  full_depth: true,
  bays: 1,
  bay: 1,
  host_ip: null,
  ssh_port: 22,
  bmc_ssh_port: null,
  stand_side: "auto",
  access_path_id: null,
  bmc_address: null,
  bmc_protocol: "auto",
  bmc_tls: "pin",
  bmc_access_path_id: null,
  snmp_enabled: false,
  snmp_address: null,
  collect_enabled: true,
  serial_log: false,
  collect_interval_min: null,
  recorded_manufacturer: "",
  recorded_model: "",
  recorded_serial: "",
  recorded_hostname: "",
  asset_tag: "",
  pdu_volts: null,
  pdu_amps: null,
  pdu_phases: 1,
  pdu_outlets: null,
  panel_ports: null,
  bought_on: null,
  warranty_ends: null,
  support_contract: "",
  support_number: "",
  fields: {},
});

export function inputOf(d: S["Device"]): In {
  const b = blankDevice();
  const out = { ...b } as Record<string, unknown>;
  for (const k of Object.keys(b)) out[k] = (d as unknown as Record<string, unknown>)[k] ?? (b as unknown as Record<string, unknown>)[k];
  return out as In;
}

// deviceWords are the words for a field the server found not right ("invalid"): its rules, as
// the API states them. Other codes (taken, overlap, out of the rack, not there) have common words.
const deviceWords = (t: (k: string, v?: Record<string, string | number>) => string) => (field: string, code: string) => {
  if (code !== "invalid") return undefined;
  switch (field) {
    case "name":
      return t("field.name", { n: 100 });
    case "position_u":
      return t("field.range", { min: 1, max: 100 });
    case "height_u":
      return t("field.range", { min: 0, max: 100 });
    case "weight_kg":
      return t("device.error.weight");
    case "pdu_volts":
    case "pdu_amps":
      return t("field.range", { min: 1, max: 1000 });
    case "pdu_outlets":
      return t("field.range", { min: 1, max: 200 });
    case "panel_ports":
      return t("device.error.panel_ports");
    case "power_inlets":
      return t("models.error.inlets");
    case "host_ip":
      return t("field.ip");
    case "ssh_port":
    case "bmc_ssh_port":
      return t("field.range", { min: 1, max: 65535 });
    case "snmp_address":
      return t("device.error.snmp_address");
    case "collect_interval_min":
      return t("device.error.interval");
    case "bmc_address":
    case "recorded_manufacturer":
    case "recorded_model":
    case "recorded_serial":
    case "recorded_hostname":
      return t("field.chars", { n: 255 });
    case "asset_tag":
    case "support_number":
      return t("field.chars", { n: 100 });
    case "support_contract":
      return t("field.chars", { n: 200 });
    case "bought_on":
    case "warranty_ends":
      return t("life.error.day");
    case "description":
      return t("field.chars", { n: 4000 });
    case "tags":
      return t("field.tags", { n: 50 });
  }
  return undefined;
};

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="border-b border-line pb-5 last:border-b-0 last:pb-0 [&+&]:pt-4">
      <h2 className="mb-3">{title}</h2>
      <div className="grid grid-cols-2 gap-x-4 gap-y-4">{children}</div>
    </section>
  );
}

// Plan is the step of a work order that a new device goes into.
export type Plan = {
  title: string;
  subtitle?: string;
  // version is that of the step being changed; without it the step is a new one.
  version?: number;
  save: (body: In, version: number) => Promise<void>;
  // from is the device in the newer version of the step that came with a conflict: the server sends
  // the step, whose device is one part of it.
  from?: (current: unknown) => In | undefined;
  // there is what the other steps bring to a rack, and what they take out of it: the place found is
  // free of the first, and the second is not in the way.
  there?: (rack: number) => { comes: (Mount & { name: string })[]; goes: Set<number> };
};

// initial fills in some fields of a new device, like the rack and unit picked on a rack's
// elevation; it is not used when editing a device.
export function DeviceForm({
  device,
  initial,
  head,
  onClose,
  onSaved,
  plan,
  one,
  circuit: first,
  reservation,
  at,
}: {
  device?: S["Device"];
  // at is the field the form opens on, for what brought somebody here: an address that is missing.
  at?: "host_ip";
  initial?: Partial<In>;
  // head is what stands over the form: the choice of other ways to add. It is given a way to
  // leave the form that asks first when something was typed.
  head?: (leave: (go: () => void) => void) => ReactNode;
  onClose: () => void;
  onSaved?: (id: number) => void;
  // plan takes the new device into a step of a work order, under its title, instead of adding
  // it now: the step adds it when it is marked done. Its refusal names the fields as this form does.
  plan?: Plan;
  // one is a device added for one thing, such as a device a check of its rack found: onSaved
  // takes it there, so no next one is offered after it.
  one?: boolean;
  // circuit is the one a new PDU is plugged into, when it is added from there.
  circuit?: number;
  // reservation is the units that a new device comes for: they are its own, and the reservation ends with it.
  reservation?: number;
}) {
  const { t, locale } = useT();
  const toast = useToast();
  const nav = useNavigate();
  const qc = useQueryClient();
  // What the form starts from, so that a new device with fields filled in is not "changed"
  // until the person changes something.
  const who = useMe().data;
  // Whose role holds in some places alone puts it into a rack there, or gives it to a team of theirs: with one team that is
  // the one, unless a rack was named that has its own.
  const placed = !!who && !everywhere(who, "operator");
  const ours = placed ? who.where.teams.filter((x) => x.role !== "viewer") : [];
  const [start, setStart] = useState<In>(() => (device ? inputOf(device) : { ...blankDevice(), ...(ours.length === 1 && !initial?.rack_id ? { team_id: ours[0]!.id } : {}), ...initial }));
  const [f, setF] = useState<In>(start);
  const [err, setErr] = useState<ApiError | null>(null);
  const [busy, setBusy] = useState(false);
  const [force, setForce] = useState(false);
  const [conflict, setConflict] = useState(false);
  // placing is while a rack is chosen among those that have a place for it.
  const [placing, setPlacing] = useState(false);
  // The version the change is made from; "keep my changes" after a conflict moves it to the
  // newest one, so the next save replaces that.
  const [base, setBase] = useState(device?.version ?? plan?.version ?? 0);
  // What the person's changes are counted from: the start, and after "keep my changes" the
  // version they were put on. Only those changes go over a newer version (lib/merge.ts).
  const [origin, setOrigin] = useState<In>(start);
  // found is set while the place is one this form found, not one the person chose: it is looked
  // for again when the rack, the height or the depth change what fits, and is not a change of
  // theirs to be asked about on leaving.
  const [found, setFound] = useState(() => !device && !!initial?.rack_id && initial.position_u == null);
  // The circuit of a new PDU, and those there are: it is no field of the device, and is set once the
  // device is there.
  const [circuit, setCircuit] = useState<number | null>(first ?? null);
  // The one it starts with, which is no change of the person's; the next PDU of several starts with none.
  const [startCircuit, setStartCircuit] = useState<number | null>(first ?? null);
  const circuits = useQuery({ queryKey: ["power-circuits"], queryFn: () => call(api.GET("/power/circuits")), enabled: !device && !plan && f.kind === "pdu" }).data?.items ?? [];
  const dirty = JSON.stringify(found ? { ...f, position_u: start.position_u, bay: start.bay } : f) !== JSON.stringify(start) || circuit !== startCircuit;
  // Saved: the page may go to the saved device without asking.
  const ended = useRef(false);
  // Leaving with changes asks first, by a link and the back button too.
  const { hold, close, swap, question } = useUnsaved(dirty, busy, onClose, () => ended.current);

  const racks = useQuery({ queryKey: ["racks"], queryFn: () => call(api.GET("/racks")) });
  const roles = useQuery({ queryKey: ["roles"], queryFn: () => call(api.GET("/roles")) });
  // How devices are reached is of no place: who has some places alone sees the name of the way of this one, and keeps it.
  const paths = useQuery({ queryKey: ["access-paths"], queryFn: () => call(api.GET("/access-paths")), enabled: everywhere(who, "operator") });

  const set = <K extends keyof In>(k: K, v: In[K]) => setF((x) => ({ ...x, [k]: v }));
  const text = (k: keyof In) => (e: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => set(k, e.target.value as never);
  const nullable = (k: keyof In) => (e: React.ChangeEvent<HTMLInputElement>) => set(k, (e.target.value.trim() || null) as never);
  const num = (k: keyof In) => (e: React.ChangeEvent<HTMLInputElement>) => set(k, (e.target.value === "" ? null : Number(e.target.value)) as never);
  // A number field with a usual value is left out of the request when emptied, so the server
  // gives it that value: an empty SSH port was sent as 0 before, and refused or stored as 0.
  // The API's types call the two required because they have a usual value; left out, the
  // server fills it in.
  const usual = (k: "ssh_port" | "height_u") => (e: React.ChangeEvent<HTMLInputElement>) =>
    set(k, (e.target.value === "" ? undefined : Number(e.target.value)) as unknown as In[typeof k]);
  const { fields } = useCustomFields("device");
  const { fe, by, stray } = useFieldText(err, (field, code) => customWords(t, fields, field, code) ?? deviceWords(t)(field, code));
  // An address once typed keeps its fields in sight, also while it is cleared.
  const reached = useRef(false);
  if (f.host_ip || f.bmc_address || f.snmp_enabled) reached.current = true;
  // Beside the units: of no height, and so in no unit.
  const standing = f.height_u === 0;
  const nameField = useRef<HTMLInputElement>(null);
  const hostField = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (at !== "host_ip") return;
    hostField.current?.scrollIntoView({ block: "center" });
    hostField.current?.focus({ preventScroll: true });
  }, [at]);
  // The unit the next of several was looked for from: the one the last of them took.
  const [from, setFrom] = useState(1);

  // What stands in the chosen rack, to say what is in the way before the save does, and to find a
  // place in it.
  const rack = racks.data?.items.find((r) => r.id === f.rack_id);
  const there = useQuery({
    queryKey: ["devices", { rack: f.rack_id ?? null, limit: 5000 }],
    queryFn: () => call(api.GET("/devices", { params: { query: { rack: f.rack_id!, limit: 5000, sort: "name" } } })),
    enabled: !!f.rack_id,
  });
  const planned = f.rack_id ? plan?.there?.(f.rack_id) : undefined;
  const inRack = (there.data?.items ?? []).filter((d) => d.id !== device?.id && !planned?.goes.has(d.id));
  // With what the plan brings there, which is in the way as what stands there is.
  // Units that others reserved are too, and no place is offered in any that are reserved.
  const kept = useKept(f.rack_id ?? null, reservation);
  const takes: (Mount & { name: string })[] = [...inRack, ...(planned?.comes ?? []), ...kept.theirs];
  const mount: Mount = { id: 0, position_u: f.position_u, height_u: f.height_u ?? 1, face: f.face, full_depth: f.full_depth, bays: f.bays, bay: f.bay };
  const free: Mount[] = [...takes, ...kept.mounts];
  const next = rack && there.data && !standing ? (freePlace(rack.height_u, free, mount, from) ?? freePlace(rack.height_u, free, mount)) : null;
  const seek = found && !standing && !!rack && !!there.data;
  // Until the rack is known the place is still to be found: saved before that, the device was in
  // the rack and in none of its units, and nothing said so.
  const seeking = found && !standing && !!f.rack_id && (!racks.data || !there.data);
  const unread = seeking && (racks.error ?? there.error);
  // Before anything else is done with the form: run a moment after the drawing, as an effect is on a busy computer, it put
  // a unit typed in that moment back to the one it had found, and the device was saved there.
  useLayoutEffect(() => {
    if (!seek) return;
    setF((x) => (x.position_u === (next?.position_u ?? null) && (!next || x.bay === next.bay) ? x : { ...x, position_u: next?.position_u ?? null, bay: next?.bay ?? x.bay }));
    // Also when the form is made new for the next device: what fits is the same then, and the place
    // it was found before that is not in the new form.
  }, [seek, next?.position_u, next?.bay, f.position_u, f.bay]);
  // One that comes in where somebody is about to type is taken over by what they type: 20 became 120.
  const unitField = useRef<HTMLInputElement>(null);
  useLayoutEffect(() => {
    if (found && f.position_u && document.activeElement === unitField.current) unitField.current?.select();
  }, [found, f.position_u]);
  const way = rack && there.data && f.position_u ? inWay(takes, mount) : [];
  const tooHigh = !!rack && !!f.position_u && mount.height_u > 0 && f.position_u + mount.height_u - 1 > rack.height_u;
  // Where the device stands now may overlap another on purpose: nothing is said until it moves.
  const moved = !device || device.rack_id !== f.rack_id || device.position_u !== f.position_u || device.height_u !== f.height_u || device.face !== f.face || device.bay !== f.bay || device.bays !== f.bays || device.full_depth !== f.full_depth;
  // A model that is picked brings what is known of it, which is said under the field, with where it is from.
  const [filled, setFilled] = useState<{ from: Taken["from"]; what: string } | null>(null);
  const last = useRef<Partial<In>>({});
  // What the fields have without what a model brings.
  const bare = useRef(start);
  const take = (m: Taken, typed = false) => {
    // A new device gets all of it, over what a model picked before brought; typed and not picked, only what
    // the person has not set. One that is there already gets what it has none of: how it stands is not
    // changed by the name of its model.
    // What the model before this one brought goes with it, where nobody changed it since.
    const x = unfilled(f, last.current, bare.current);
    const free = (k: keyof In) => (device ? x[k] == null : !typed || JSON.stringify(x[k]) === JSON.stringify(bare.current[k]));
    const kind = !device && m.kind && free("kind") ? (m.kind as In["kind"]) : x.kind;
    const brought: Partial<In> = {
      ...(kind !== x.kind ? { kind } : {}),
      ...(!device && m.height_u != null && free("height_u") ? { height_u: m.height_u } : {}),
      ...(!device && m.full_depth != null && free("full_depth") ? { full_depth: m.full_depth } : {}),
      ...(!device && free("bays") ? { bays: m.bays, bay: m.bays === x.bays ? x.bay : 1 } : {}),
      ...(m.weight_kg != null && free("weight_kg") ? { weight_kg: m.weight_kg } : {}),
      ...(m.power_inlets != null && free("power_inlets") ? { power_inlets: m.power_inlets } : {}),
      ...(kind === "pdu" && m.pdu_outlets != null && free("pdu_outlets") ? { pdu_outlets: m.pdu_outlets } : {}),
      ...(kind === "patch_panel" && m.panel_ports != null && free("panel_ports") ? { panel_ports: m.panel_ports } : {}),
    };
    last.current = brought;
    setF({ ...x, ...(typed ? {} : { recorded_model: m.model, recorded_manufacturer: m.manufacturer || x.recorded_manufacturer }), ...brought });
    const what = whatText(t, locale, { ...(brought as Partial<Taken>), kind });
    setFilled(what ? { from: m.from, what } : null);
  };
  // A model that was typed whole is asked for once its field is left.
  const asked = useRef("");
  const lookUp = async () => {
    const maker = (f.recorded_manufacturer ?? "").trim();
    const model = (f.recorded_model ?? "").trim();
    const key = `${maker}\n${model}`;
    if (!model || filled || asked.current === key || (device && model === (device.recorded_model ?? "") && maker === (device.recorded_manufacturer ?? ""))) return;
    asked.current = key;
    const known = await call(api.GET("/device-models/facts", { params: { query: { manufacturer: maker || undefined, model } } })).catch(() => undefined);
    // Not once the person has gone on to another model. Of one that nobody knows nothing comes, and what the
    // model before it brought goes.
    if (known && asked.current === key) take(fromFacts(known) ?? { manufacturer: maker, model, bays: 1, from: "library" }, true);
  };

  // In no rack it has to be of a team of theirs.
  const loose = !placed || ours.length > 0 || device?.rack_id === null;
  const rackOptions: Option<number | null>[] = [
    ...(loose ? [{ value: null, label: t("device.no_rack") }] : []),
    ...(racks.data?.items ?? []).filter((r) => r.id === f.rack_id || racksFor(who, [r]).length > 0).map((r) => ({ value: r.id, label: `${r.name}`, text: `${r.name} ${r.room_name}`, hint: r.room_name })),
  ];
  const roleOptions: Option<number | null>[] = [{ value: null, label: t("device.no_role") }, ...(roles.data?.items ?? []).map((r) => ({ value: r.id, label: r.name }))];
  const pathOptions: Option<number | null>[] = [{ value: null, label: t("device.direct") }, ...(paths.data?.items ?? (device?.access_path_id ? [{ id: device.access_path_id, name: device.access_path_name, gateway_name: "" }] : [])).map((p) => ({ value: p.id, label: p.name, hint: p.gateway_name && p.gateway_name !== p.name ? p.gateway_name : undefined }))];

  // another keeps the form open for the next device of the kind: in the same rack, under the next
  // name, without what only one device can have.
  const save = async (from = base, v = f, another = false): Promise<boolean> => {
    setBusy(true);
    setErr(null);
    try {
      // Only a patch panel has paired ports: one changed to another kind sends none.
      const body = { ...v, name: v.name.trim(), position_u: v.rack_id && v.height_u !== 0 ? v.position_u : null, weight_kg: v.weight_kg || null, power_inlets: v.kind === "patch_panel" || v.kind === "pdu" ? null : v.power_inlets || null, panel_ports: v.kind === "patch_panel" ? v.panel_ports : null };
      let id: number;
      if (device) {
        await call(api.PUT("/devices/{id}", { params: { path: { id: device.id }, query: { force } }, body, headers: ifMatch(from) }));
        id = device.id;
        toast(t("device.saved"));
      } else if (plan) {
        await plan.save(body, from);
        id = 0;
      } else {
        const d = await call(api.POST("/devices", { params: { query: { force, reservation } }, body }));
        id = d.id;
        // One that cannot be plugged in is there all the same, and its own page picks a circuit.
        const plugged = body.kind !== "pdu" || !circuit || (await call(api.PUT("/devices/{id}/circuit", { params: { path: { id } }, body: { circuit_id: circuit } })).then(() => true, () => false));
        // A new device wants a label. Whoever goes on with the next one has the form in front of them still.
        const label = { action: { label: t("labels.make"), run: () => void nav(`/labels?tab=device&device=${id}`) } };
        toast(plugged ? t("device.created") : t("chain.plug.failed", { name: body.name }), plugged ? "ok" : "bad", plugged && !another ? label : undefined);
      }
      // The next one's place is looked for among the devices there are now, so that is waited for.
      const fresh = Promise.all(touched.map((k) => qc.invalidateQueries({ queryKey: [k] })));
      if (another) {
        await fresh;
        const blank = nextDevice(v, namesFrom(body.name, 2)[1] ?? "");
        bare.current = unfilled(blank, last.current, bare.current);
        setFrom(body.position_u ?? 1);
        setF(blank);
        setStart(blank);
        setOrigin(blank);
        setFound(!!v.rack_id);
        // The next PDU of a rack is on another circuit than this one.
        setCircuit(null);
        setStartCircuit(null);
        setForce(false);
        // The next name is a guess: with all of it selected it is kept by going on and replaced
        // by typing. Once the field has it, that is, and not from whoever has gone on to another field by then.
        nameField.current?.focus();
        requestAnimationFrame(() => document.activeElement === nameField.current && nameField.current?.select());
        return true;
      }
      ended.current = true;
      onSaved?.(id);
      onClose();
      return true;
    } catch (e) {
      if (e instanceof ApiError && e.code === "version_conflict") setConflict(true);
      setErr(e instanceof ApiError ? e : null);
      return false;
    } finally {
      setBusy(false);
    }
  };
  // What the server sent with a conflict. Of a step it is the device in it: read as a device itself, the step had none of its
  // fields, and every one of them came up empty. A step that is about something else by now has none, and is made this one again.
  const newer = err?.code === "version_conflict" ? (err.problem.current as S["Device"] | undefined) : undefined;
  const theirs = newer && (plan ? (plan.from?.(newer) ?? origin) : inputOf(newer));
  // keepMine puts what was changed here on top of the newest version; the other fields keep what was saved there, and the form
  // shows what is being saved.
  const keepMine = async () => {
    setConflict(false);
    if (!newer || !theirs) return false;
    const merged = mergeMine(origin, f, theirs);
    setF(merged);
    setOrigin(theirs);
    setBase(newer.version);
    return save(newer.version, merged);
  };

  const overlap = err?.problem.fields?.some((x) => x.code === "overlap" || x.code === "reserved");
  // A problem of no field is said at the top; so are the fields the form has no place for.
  const general = err && !err.problem.fields?.length && err.code !== "version_conflict" ? err : null;
  const others = err && err.problem.fields?.length ? stray() : [];
  // What is in the way (the devices in those units) is named at the top, as links: under the
  // field there is room for its words only, and the names were not shown at all.
  // The device that has an address already is named under the address.
  const named = !!err?.problem.fields?.length && !!err.problem.blockers?.length && err.code !== "taken";

  // The weight stands beside the face, and alone where the device is in no unit. A rack that would
  // hold more than it may is said when this changes what it holds.
  const heavier = !device || device.rack_id !== f.rack_id || (device.weight_kg ?? 0) < (f.weight_kg ?? 0);
  const weight = (
    <>
      <Field label={t("device.weight")} error={fe("weight_kg")}>
        {(id) => (
          <div className="with-unit">
            <input id={id} className="field mono" type="number" min={0} step="any" value={f.weight_kg ?? ""} onChange={num("weight_kg")} aria-invalid={!!fe("weight_kg")} />
            <span className="unit">kg</span>
          </div>
        )}
      </Field>
      {rack && there.data && heavier && <RackLoad rack={rack} devices={[...inRack, f]} className="col-span-2" />}
    </>
  );

  // A patch panel has no power, and what a PDU is fed by is its circuit.
  const powered = f.kind !== "patch_panel" && f.kind !== "pdu";
  const inlets = powered && (
    <Field label={t("device.power_inlets")} hint={t("device.power_inlets.hint")} error={fe("power_inlets")}>
      {(id) => <input id={id} className="field mono" type="number" min={1} max={32} value={f.power_inlets ?? ""} onChange={num("power_inlets")} aria-invalid={!!fe("power_inlets")} />}
    </Field>
  );

  return (
    <Sheet
      title={device ? device.name : (plan?.title ?? t("devices.add"))}
      subtitle={plan?.subtitle}
      onClose={onClose}
      hold={hold}
      problem={err}
      // As wide as the other ways of adding, when it is one of them.
      width={head ? 720 : 560}
      footer={
        <>
          {overlap && <Toggle checked={force} onChange={setForce} label={t(err?.code === "reserved" ? "rack.force.reserved" : "device.force")} />}
          <span className="flex-1" />
          <button className="btn" onClick={close} disabled={busy}>
            {t("action.cancel")}
          </button>
          {!device && !one && plan?.version === undefined && (
            <button className="btn" disabled={busy || seeking || !f.name.trim() || (!loose && !f.rack_id)} onClick={() => save(base, f, true)}>
              {t("device.save_another")}
            </button>
          )}
          <button className="btn btn-primary" disabled={busy || seeking || !f.name.trim() || (!loose && !f.rack_id) || (!!device && !dirty)} onClick={() => save()}>
            {busy ? t("action.saving") : device || plan?.version !== undefined ? t("action.save") : plan ? t("work.step.plan") : t("action.create")}
          </button>
        </>
      }
    >
      {general && (
        <div className="mb-4">
          <ErrorNote error={general} />
        </div>
      )}
      {err && (others.length > 0 || named) && <FieldsNote error={err} stray={others} />}
      {head?.(swap)}
      <Section title={t("device.section.identity")}>
        <Field label={t("device.name")} error={fe("name")} by={by("name")} className="col-span-2">
          {(id) => <input id={id} ref={nameField} className="field" autoFocus={!device} value={f.name} onChange={text("name")} aria-invalid={!!fe("name")} />}
        </Field>
        <Field label={t("device.kind")}>
          {(id) => <Combo id={id} value={f.kind} onChange={(v) => set("kind", v)} options={kinds.map((k) => ({ value: k, label: t(`kind.${k}`), icon: <KindIcon kind={k} plain className="text-ink-3" /> }))} />}
        </Field>
        <Field label={t("device.status")}>
          {(id) => <Combo id={id} value={f.status} onChange={(v) => set("status", v)} options={statuses.map((s) => ({ value: s, label: <Status status={s} />, text: t(`status.${s}`) }))} />}
        </Field>
        <Field label={t("device.role")} error={fe("role_id")}>
          {(id) => <Combo id={id} value={f.role_id ?? null} onChange={(v) => set("role_id", v)} options={roleOptions} invalid={!!fe("role_id")} />}
        </Field>
        <TeamField value={f.team_id} onChange={(v) => set("team_id", v)} rack={rack?.team} error={fe("team_id")} />
        <Field label={t("device.tags")} hint={t("device.tags.hint")} error={fe("tags")}>
          {(id) => <TagInput id={id} value={f.tags ?? []} onChange={(v) => set("tags", v)} />}
        </Field>
        {/* The model is asked for before the place, as it can fill in how high and deep it is. */}
        <Field label={t("device.manufacturer")} error={fe("recorded_manufacturer")}>
          {(id) => <MakerField id={id} value={f.recorded_manufacturer ?? ""} invalid={!!fe("recorded_manufacturer")} onChange={(v) => (set("recorded_manufacturer", v), setFilled(null))} onLeave={() => void lookUp()} />}
        </Field>
        <Field label={t("device.model")} hint={filled ? t(`model.filled.${filled.from}`, { what: filled.what }) : undefined} error={fe("recorded_model")}>
          {(id) => (
            <ModelField
              id={id}
              maker={f.recorded_manufacturer ?? ""}
              value={f.recorded_model ?? ""}
              invalid={!!fe("recorded_model")}
              onChange={(v) => {
                asked.current = "";
                set("recorded_model", v);
                setFilled(null);
              }}
              onTake={(m) => take(m)}
              onLeave={() => void lookUp()}
            />
          )}
        </Field>
      </Section>

      <Section title={t("device.section.place")}>
        <Field label={t("device.rack")} error={fe("rack_id")} className="col-span-2">
          {(id) => (
            <Combo
              id={id}
              value={f.rack_id ?? null}
              onChange={(v) => {
                // The unit was one of the last rack's: in another, the first that fits.
                if (v !== (f.rack_id ?? null)) {
                  setF((x) => ({ ...x, rack_id: v, position_u: null }));
                  setFound(v !== null);
                }
              }}
              placeholder={t("work.step.pick.rack")}
              options={rackOptions}
              invalid={!!fe("rack_id")}
            />
          )}
        </Field>
        {/* The racks that have a place for it, best first. Within a work order its steps are not known to the search. */}
        {!standing && !plan && (racks.data?.items.length ?? 0) > 1 && (
          <div className="col-span-2 -mt-1.5">
            <button type="button" className="btn btn-sm" onClick={() => setPlacing(true)}>
              <MapPinned size={14} /> {t("device.find_place")}
            </button>
          </div>
        )}
        {/* A PDU most often stands along the rack: that is a choice by name, as nobody would guess
            that a height of 0 says it. */}
        {(f.kind === "pdu" || standing) && (
          <Field label={t("device.stands")} hint={standing ? t("device.stands.hint") : undefined} className="col-span-2">
            {() => (
              <Segmented
                value={standing ? "beside" : "units"}
                onChange={(v) => {
                  set("height_u", v === "beside" ? 0 : start.height_u || 1);
                  if (v === "units" && f.rack_id && !f.position_u) setFound(true);
                }}
                columns={106}
                options={(["units", "beside"] as const).map((v) => ({ value: v, label: t(`device.stands.${v}`) }))}
              />
            )}
          </Field>
        )}
        {!standing && (
          <>
            <Field label={t("device.position")} hint={f.rack_id ? undefined : t("device.position.none")} error={fe("position_u")}>
              {(id) => (
                <input ref={unitField} id={id} className="field mono" type="number" min={1} disabled={!f.rack_id} value={f.position_u ?? ""} onChange={(e) => (setFound(false), num("position_u")(e))} aria-invalid={!!fe("position_u")} />
              )}
            </Field>
            <Field label={t("device.height")} error={fe("height_u")}>
              {(id) => (
                <div className="with-unit">
                  <input id={id} className="field mono" type="number" min={0} max={100} placeholder="1" value={f.height_u ?? ""} onChange={usual("height_u")} aria-invalid={!!fe("height_u")} />
                  <span className="unit">{t("device.height.unit")}</span>
                </div>
              )}
            </Field>
            {unread && (
              <div className="col-span-2">
                <ErrorNote error={unread} retry={() => (racks.error ? racks : there).refetch()} />
              </div>
            )}
            {/* What is in the way there, and the way to a place where nothing is. */}
            {rack && there.data && (moved ? way.length > 0 || tooHigh || (found && !next) : false) && (
              <div className="col-span-2 flex flex-wrap items-center gap-x-3 gap-y-2" role="status">
                <span className={`dot ${found && !next ? "dot-warn" : "dot-bad"}`} />
                <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">
                  {found && !next
                    ? t("place.full", { rack: rack.name })
                    : tooHigh
                      ? t("place.above")
                      : [
                          way.some((d) => !isKept(d)) && t("place.blocked", { names: way.filter((d) => !isKept(d)).map((d) => d.name).join(", ") }),
                          way.some(isKept) && t("rack.place.reserved", { names: way.filter(isKept).map((d) => d.name).join(", ") }),
                        ]
                          .filter(Boolean)
                          .join(" ")}
                </span>
                {next && (
                  <button type="button" className="btn btn-sm" onClick={() => setF((x) => ({ ...x, position_u: next.position_u, bay: next.bay }))}>
                    {t("place.blocked.use", { u: next.position_u })}
                  </button>
                )}
              </div>
            )}
            <Field label={t("device.face")}>
              {() => <Segmented value={f.face} onChange={(v) => set("face", v)} options={(["front", "rear"] as const).map((v) => ({ value: v, label: t(`device.face.${v}`) }))} />}
            </Field>
            {weight}
            <Field label={t("device.bays")} hint={t("device.bays.hint")} error={fe("bay") ?? fe("bays")} className="col-span-2">
              {(id) => <BayField id={id} bays={f.bays} bay={f.bay} onChange={(bays, bay) => {
                // A bay picked by hand is the person's own, as a unit typed is: looked for again, it
                // went back to the first free one, and the device was stored there.
                if (bays === f.bays) setFound(false);
                setF((x) => ({ ...x, bays, bay }));
              }} />}
            </Field>
            <Field label={t("device.full_depth")} hint={t("device.full_depth.hint")} className={powered ? "" : "col-span-2"}>
              {(id) => <Toggle id={id} checked={f.full_depth ?? true} onChange={(v) => set("full_depth", v)} />}
            </Field>
            {inlets}
          </>
        )}
        {standing && (
          <Field label={t("device.stand_side")} className="col-span-2">
            {() => <Segmented columns={106} value={f.stand_side ?? "auto"} onChange={(v) => set("stand_side", v)} options={(["auto", "left", "right"] as const).map((v) => ({ value: v, label: t(`device.stand_side.${v}`) }))} />}
          </Field>
        )}
        {standing && weight}
        {standing && inlets}
      </Section>

      {/* Only a PDU has these; a device changed to another kind keeps them out of sight. */}
      {f.kind === "pdu" && (
        <Section title={t("device.section.pdu")}>
          <Field label={t("device.pdu_volts")} error={fe("pdu_volts")}>
            {(id) => (
              <div className="with-unit">
                <input id={id} className="field mono" type="number" min={1} max={1000} value={f.pdu_volts ?? ""} onChange={num("pdu_volts")} aria-invalid={!!fe("pdu_volts")} />
                <span className="unit">V</span>
              </div>
            )}
          </Field>
          <Field label={t("device.pdu_amps")} error={fe("pdu_amps")}>
            {(id) => (
              <div className="with-unit">
                <input id={id} className="field mono" type="number" min={1} max={1000} value={f.pdu_amps ?? ""} onChange={num("pdu_amps")} aria-invalid={!!fe("pdu_amps")} />
                <span className="unit">A</span>
              </div>
            )}
          </Field>
          <Field label={t("device.pdu_phases")}>
            {() => (
              <Segmented
                value={String(f.pdu_phases ?? 1) as "1" | "3"}
                onChange={(v) => set("pdu_phases", Number(v) as In["pdu_phases"])}
                options={(["1", "3"] as const).map((v) => ({ value: v, label: t(`device.pdu_phases.${v}`) }))}
              />
            )}
          </Field>
          <Field label={t("device.pdu_outlets")} error={fe("pdu_outlets")}>
            {(id) => <input id={id} className="field mono" type="number" min={1} max={200} value={f.pdu_outlets ?? ""} onChange={num("pdu_outlets")} aria-invalid={!!fe("pdu_outlets")} />}
          </Field>
          {circuits.length > 0 && (
            <Field label={t("chain.form.circuit")} className="col-span-2">
              {(id) => (
                <Combo<number | null>
                  id={id}
                  value={circuit}
                  onChange={setCircuit}
                  options={[
                    { value: null, label: t("chain.form.circuit.none") },
                    // The panel and its source beside each circuit: circuits of two panels often share a name.
                    ...circuits.map((c) => ({ value: c.id, label: c.name, text: `${c.name} ${c.panel_name}`, hint: [c.panel_name, c.source_name].filter(Boolean).join(", ") })),
                  ]}
                />
              )}
            </Field>
          )}
        </Section>
      )}

      {f.kind === "patch_panel" && (
        <Section title={t("device.section.panel")}>
          <Field label={t("device.panel_ports")} hint={t("device.panel_ports.hint")} error={fe("panel_ports")}>
            {(id) => <input id={id} className="field mono" type="number" min={1} max={512} value={f.panel_ports ?? ""} onChange={num("panel_ports")} aria-invalid={!!fe("panel_ports")} />}
          </Field>
        </Section>
      )}

      {/* Nothing is collected from a patch panel, unless it was given an address. */}
      {(f.kind !== "patch_panel" || reached.current) && (
        <Section title={t("device.section.collect")}>
          <Field label={t("device.collect_enabled")} className="col-span-2">
            {(id) => <Toggle id={id} checked={f.collect_enabled ?? true} onChange={(v) => set("collect_enabled", v)} />}
          </Field>
          <Field label={t("device.host_ip")} hint={t("device.host_ip.hint")} error={fe("host_ip")} by={by("host_ip")}>
            {(id) => <input id={id} ref={hostField} className="field mono" spellCheck={false} value={f.host_ip ?? ""} onChange={nullable("host_ip")} aria-invalid={!!fe("host_ip")} />}
          </Field>
          <Field label={t("device.ssh_port")} error={fe("ssh_port")}>
            {(id) => <input id={id} className="field mono" type="number" min={1} max={65535} placeholder="22" value={f.ssh_port ?? ""} onChange={usual("ssh_port")} aria-invalid={!!fe("ssh_port")} />}
          </Field>
          <Field label={t("device.access_path")} error={fe("access_path_id")} className="col-span-2">
            {(id) => <Combo id={id} value={f.access_path_id ?? null} onChange={(v) => set("access_path_id", v)} options={pathOptions} invalid={!!fe("access_path_id")} />}
          </Field>
          <Field label={t("device.bmc_address")} error={fe("bmc_address")} by={by("bmc_address")}>
            {(id) => <input id={id} className="field mono" spellCheck={false} value={f.bmc_address ?? ""} onChange={nullable("bmc_address")} aria-invalid={!!fe("bmc_address")} />}
          </Field>
          <Field label={t("device.bmc_protocol")}>
            {(id) => (
              <Combo
                id={id}
                value={f.bmc_protocol}
                onChange={(v) => set("bmc_protocol", v)}
                options={[
                  { value: "auto", label: t("device.bmc_protocol.auto") },
                  { value: "redfish", label: "Redfish" },
                  { value: "ipmi", label: "IPMI" },
                  { value: "none", label: t("device.bmc_protocol.none") },
                ]}
              />
            )}
          </Field>
          <Field label={t("device.bmc_ssh_port")} error={fe("bmc_ssh_port")}>
            {(id) => <input id={id} className="field mono" type="number" min={1} max={65535} placeholder="22" value={f.bmc_ssh_port ?? ""} onChange={num("bmc_ssh_port")} aria-invalid={!!fe("bmc_ssh_port")} />}
          </Field>
          {/* A BMC is often on a management network of its own, reached through another host
              than the operating system's address. */}
          <Field label={t("device.bmc_access_path")} error={fe("bmc_access_path_id")} className="col-span-2">
            {(id) => <Combo id={id} value={f.bmc_access_path_id ?? null} onChange={(v) => set("bmc_access_path_id", v)} options={pathOptions} invalid={!!fe("bmc_access_path_id")} />}
          </Field>
          <Field label={t("device.bmc_tls")}>
            {(id) => <Combo id={id} value={f.bmc_tls} onChange={(v) => set("bmc_tls", v)} options={(["pin", "verify", "insecure"] as const).map((v) => ({ value: v, label: t(`device.bmc_tls.${v}`) }))} />}
          </Field>
          {f.bmc_address && f.bmc_protocol !== "none" && (
            <Field label={t("device.serial_log")} className="col-span-2">
              {(id) => <Toggle id={id} checked={f.serial_log ?? false} onChange={(v) => set("serial_log", v)} />}
            </Field>
          )}
          <Field label={t("device.interval")} error={fe("collect_interval_min")}>
            {(id) => (
              <div className="with-unit with-word">
                <input
                  id={id}
                  className="field mono"
                  type="number"
                  min={5}
                  max={10080}
                  placeholder={t("device.interval.default")}
                  value={f.collect_interval_min ?? ""}
                  onChange={num("collect_interval_min")}
                  aria-invalid={!!fe("collect_interval_min")}
                />
                <span className="unit">{t("device.interval.min")}</span>
              </div>
            )}
          </Field>
          {/* What a switch or a PDU is read by. The credential says which version and as whom, so it
              is not asked here. */}
          <Field label={t("device.snmp_enabled")} hint={f.snmp_enabled && hasOwnAgent(f.kind ?? "server") ? `${t("device.snmp_enabled.hint")} ${t("device.snmp_enabled.alone")}` : t("device.snmp_enabled.hint")} className={f.snmp_enabled ? "" : "col-span-2"}>
            {(id) => <Toggle id={id} checked={f.snmp_enabled ?? false} onChange={(v) => set("snmp_enabled", v)} />}
          </Field>
          {f.snmp_enabled && (
            <Field label={t("device.snmp_address")} hint={t("device.snmp_address.hint")} error={fe("snmp_address")}>
              {(id) => <input id={id} className="field mono" spellCheck={false} placeholder={f.host_ip ?? ""} value={f.snmp_address ?? ""} onChange={nullable("snmp_address")} aria-invalid={!!fe("snmp_address")} />}
            </Field>
          )}
        </Section>
      )}

      <Section title={t("device.section.record")}>
        <Field label={t("device.serial")} error={fe("recorded_serial")}>
          {(id) => <input id={id} className="field mono" value={f.recorded_serial ?? ""} onChange={text("recorded_serial")} aria-invalid={!!fe("recorded_serial")} />}
        </Field>
        <Field label={t("device.hostname")} error={fe("recorded_hostname")}>
          {(id) => <input id={id} className="field mono" value={f.recorded_hostname ?? ""} onChange={text("recorded_hostname")} aria-invalid={!!fe("recorded_hostname")} />}
        </Field>
        <Field label={t("device.asset_tag")} error={fe("asset_tag")}>
          {(id) => <input id={id} className="field mono" value={f.asset_tag ?? ""} onChange={text("asset_tag")} aria-invalid={!!fe("asset_tag")} />}
        </Field>
        <Field label={t("device.description")} error={fe("description")} className="col-span-2">
          {(id) => <Write id={id} value={f.description ?? ""} onChange={(v) => set("description", v)} invalid={!!fe("description")} />}
        </Field>
      </Section>

      {/* When it was bought and how long it is looked after: the days are written 2027-03-31
          whatever the browser's language, as the pages write them (DateField). */}
      <Section title={t("life.section")}>
        <Field label={t("life.bought")} error={fe("bought_on")}>
          {(id) => <DateField id={id} value={f.bought_on ?? ""} onChange={(v) => set("bought_on", v.trim() || null)} invalid={!!fe("bought_on")} />}
        </Field>
        <Field label={t("life.warranty")} error={fe("warranty_ends")}>
          {(id) => <DateField id={id} value={f.warranty_ends ?? ""} onChange={(v) => set("warranty_ends", v.trim() || null)} invalid={!!fe("warranty_ends")} />}
        </Field>
        <Field label={t("life.contract")} error={fe("support_contract")}>
          {(id) => <input id={id} className="field" value={f.support_contract ?? ""} onChange={text("support_contract")} aria-invalid={!!fe("support_contract")} />}
        </Field>
        <Field label={t("life.contract_number")} error={fe("support_number")}>
          {(id) => <input id={id} className="field mono" value={f.support_number ?? ""} onChange={text("support_number")} aria-invalid={!!fe("support_number")} />}
        </Field>
      </Section>

      {/* What the company keeps of its own, where it has said what that is. */}
      {fields.length > 0 && (
        <Section title={t("custom.section")}>
          <CustomInputs fields={fields} values={f.fields ?? {}} onChange={(v) => set("fields", v)} fe={fe} />
        </Section>
      )}

      {placing && (
        <PickPlace
          device={f}
          onPick={(p) => {
            setFound(false);
            setF((x) => ({ ...x, ...p }));
            setPlacing(false);
          }}
          onClose={() => setPlacing(false)}
        />
      )}
      {question}
      {conflict && (
        <Conflict
          asks={!theirs || clash(origin, f, theirs)}
          onKeep={keepMine}
          onTake={() => {
            qc.invalidateQueries({ queryKey: ["device", device?.id] });
            onClose();
          }}
          onClose={() => setConflict(false)}
        />
      )}
    </Sheet>
  );
}
