// SNMP definitions: how to read a PDU, a UPS, a cooling unit or a sensor that dcimsum has no list of its maker for. A
// definition says which devices it is for and what each value of them is. The values are found by looking at what
// one of the devices answers, and what came back for each stands beside it before anything is saved.
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ChevronDown, Download, Plus, Trash2, Upload, X } from "lucide-react";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { ApiError, api, call, ifMatch, type S } from "../../api/client";
import { Empty, ErrorNote } from "../../components/Bits";
import { DevicePicker } from "../../components/DevicePicker";
import { EditSheet, FormSection, useFieldText, useSave } from "../../components/EditSheet";
import { Combo, Field, SearchField } from "../../components/Fields";
import { can } from "../../components/Header";
import { Confirm, Sheet, useToast } from "../../components/Layer";
import { Picked } from "../../components/Several";
import { SkeletonRows, SkText, useArrive } from "../../components/Skeleton";
import { useT, type Locale } from "../../i18n";
import { duration, factLabel, numberText, valueText, type Translate } from "../../lib/facts";
import { save } from "../../lib/file";
import { entryForm, entryOf, fileOf, isOID, isRoom, MOST, MOST_SHORT, placeOf, readFile, takesOne, unitsFor, type EntryForm, type Form, type Input, type SnmpFact } from "../../lib/snmpdefs";
import { useErrorText } from "../device/parts";
import type { ListQ } from "./Credentials";

export type Definition = S["SNMPDefinition"];
type Tried = S["SNMPTried"];

// readKinds are the kinds of device that a definition can be of.
const readKinds: S["Device"]["kind"][] = ["pdu", "ups", "cooling", "sensor", "other"];

// labelOf is what a value is, with the kind of device it is of where its name alone would not say.
export function labelOf(t: Translate, fact: string): string {
  const own = t(`defs.fact.${fact}`);
  if (own !== `defs.fact.${fact}`) return own;
  const kind = fact.slice(0, fact.indexOf("."));
  const label = factLabel(t, fact);
  return kind === "pdu" || kind === "ups" || kind === "cooling" ? `${t(`kind.${kind}`)}: ${label}` : label;
}

// wordOf is a state in the page's language, as it is where the state is shown.
const wordOf = (t: Translate, locale: Locale, fact: string, word: string) =>
  word === "yes" || word === "no" ? t(word) : valueText(word, "string", undefined, locale, t, isRoom(fact) ? "state" : fact.startsWith("outlet") ? undefined : fact);

const useSnmpFacts = () => useQuery({ queryKey: ["snmp-facts"], queryFn: () => call(api.GET("/snmp/facts")), staleTime: Infinity });

// useAskText is why a device was not asked, or did not answer, in a sentence.
function useAskText() {
  const { t } = useT();
  const short = useErrorText();
  return (e: unknown) => {
    if (!(e instanceof ApiError)) return t("error.internal");
    if (e.code === "snmp_busy") return t("error.snmp_busy");
    if (e.code === "no_address") return t("defs.error.address");
    if (e.code === "reach_unconfirmed") return t("defs.error.unconfirmed");
    if (e.code === "stopping" || e.code === "not_running") return t("defs.error.off");
    if (e.code === "snmp_failed") return short(e.problem.class ?? "") || t("defs.try.no_answer");
    return t("error.internal");
  };
}

// For says which devices a definition is for, in numbers.
function For({ d }: { d: Definition }) {
  const { t } = useT();
  const said = [d.fits > 0 && t("defs.fits", { n: d.fits }), d.devices.length > 0 && t("defs.picked", { n: d.devices.length })].filter(Boolean);
  return said.length ? <>{said.join(", ")}</> : <span className="text-ink-3">{t("defs.for_none")}</span>;
}

export function Definitions({ me, list, adding, given, device, onAdd, onAdded, onImport }: { me: S["Me"]; list: ListQ<Definition>; adding: boolean; given: Input | null; device: number; onAdd: () => void; onAdded: () => void; onImport: ReactNode }) {
  const { t } = useT();
  const [open, setOpen] = useState<Definition | null>(null);
  const admin = can(me, "admin");
  const items = list.data?.items ?? [];
  const arrive = useArrive(!!list.data);
  if (list.error && !list.data) return <ErrorNote error={list.error} retry={() => list.refetch()} />;
  return (
    <>
      <div className="panel overflow-hidden">
        <div className="overflow-x-auto">
          <table className="table">
            <thead>
              <tr>
                <th>{t("access.col.name")}</th>
                <th className="hidden md:table-cell">sysObjectID</th>
                <th>{t("defs.col.for")}</th>
                <th className="num hidden sm:table-cell">{t("defs.col.entries")}</th>
              </tr>
            </thead>
            <tbody className={arrive}>
              {!list.data && <SkeletonRows rows={2} cols={["", "hidden md:table-cell", "", "num hidden sm:table-cell"]} />}
              {items.map((d) => (
                <tr key={d.id} tabIndex={0} onClick={() => setOpen(d)} onKeyDown={(e) => e.key === "Enter" && e.target === e.currentTarget && setOpen(d)}>
                  <td className="font-medium" title={d.description || undefined}>{d.name}</td>
                  <td className="mono hidden md:table-cell">{d.object_id || <span className="text-ink-3">-</span>}</td>
                  <td className="max-sm:whitespace-normal"><For d={d} /></td>
                  <td className="num hidden sm:table-cell">{d.entries.length}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {list.data && items.length === 0 && (
            <Empty
              title={
                <span className="flex flex-col items-center gap-1.5">
                  <span className="text-ink">{t("defs.none")}</span>
                  <span className="max-w-[560px] text-balance">{t("defs.none.body")}</span>
                </span>
              }
              action={
                admin && (
                  <span className="flex flex-wrap justify-center gap-3">
                    {onImport}
                    <button className="btn btn-primary" onClick={onAdd}>
                      <Plus size={14} /> {t("access.add.snmp")}
                    </button>
                  </span>
                )
              }
            />
          )}
        </div>
      </div>
      {admin && (adding || given || open) && (
        <DefinitionForm
          key={open ? open.id : given ? "given" : "new"}
          of={open ?? undefined}
          given={open ? null : given}
          device={open ? 0 : device}
          onClose={() => {
            setOpen(null);
            onAdded();
          }}
        />
      )}
      {!admin && open && <View d={open} onClose={() => setOpen(null)} />}
    </>
  );
}

// ImportButton takes a definition out of a file, for the form of a new one.
export function ImportButton({ onRead }: { onRead: (d: Input) => void }) {
  const { t } = useT();
  const toast = useToast();
  const file = useRef<HTMLInputElement>(null);
  const read = async (f?: File) => {
    // A definition is a few kilobytes: what is much larger is another file.
    const d = f && f.size < 1 << 20 ? readFile(await f.text()) : null;
    if (!d) return toast(t("defs.import.bad"), "bad");
    toast(t("defs.import.done", { name: d.name }), "info");
    onRead(d);
  };
  return (
    <>
      <input ref={file} type="file" accept=".json,application/json" className="hidden" aria-label={t("defs.import")} onChange={(e) => (void read(e.target.files?.[0]), (e.target.value = ""))} />
      <button className="btn" onClick={() => file.current?.click()}>
        <Upload size={14} /> {t("defs.import")}
      </button>
    </>
  );
}

function ExportButton({ d }: { d: Input }) {
  const { t } = useT();
  return (
    <button className="btn btn-icon-phone" onClick={() => save(new Blob([JSON.stringify(fileOf(d), null, 2) + "\n"], { type: "application/json" }), `${d.name.trim().replace(/[^\p{L}\p{N}._-]+/gu, "-") || "snmp"}.json`)} aria-label={t("defs.export")} title={t("defs.export")}>
      <Download size={14} /> <span className="max-sm:hidden">{t("defs.export")}</span>
    </button>
  );
}

// View is a definition for those who may read it and not change it.
function View({ d, onClose }: { d: Definition; onClose: () => void }) {
  const { t } = useT();
  return (
    <Sheet title={d.name} subtitle={d.description} onClose={onClose} width={640} footer={<ExportButton d={d} />}>
      <dl className="grid grid-cols-[130px_minmax(0,1fr)] gap-x-4 gap-y-2.5">
        <dt className="text-ink-3">sysObjectID</dt>
        <dd className="mono break-all">{d.object_id || "-"}</dd>
        <dt className="text-ink-3">{t("defs.col.for")}</dt>
        <dd><For d={d} /></dd>
        {d.devices.length > 0 && (
          <>
            <dt className="text-ink-3">{t("defs.devices")}</dt>
            <dd>{d.devices.map((x) => x.name).join(", ")}</dd>
          </>
        )}
      </dl>
      <h2 className="mt-5 mb-3 border-t border-line pt-4">{t("defs.entries")}</h2>
      <ul className="grid gap-y-3">
        {d.entries.map((e, i) => (
          <li key={i}>
            <div>{[labelOf(t, e.fact), e.name].filter(Boolean).join(", ")}</div>
            <div className="mono text-xs break-all text-ink-3">{e.oid}</div>
          </li>
        ))}
      </ul>
    </Sheet>
  );
}

const shape = (d?: Definition, given?: Input | null): Form => {
  const from: Input | undefined = d ?? given ?? undefined;
  return { name: from?.name ?? "", description: from?.description ?? "", object_id: from?.object_id ?? "", devices: d?.devices ?? [], entries: (from?.entries ?? []).map((e) => entryForm(e)) };
};

// plain is a form without the keys of its rows, to tell whether something was changed.
const plain = (f: Form) => JSON.stringify({ ...f, entries: f.entries.map(({ key: _key, ...e }) => e) });

// device is the one a new definition is tried on to begin with, from a link on its page.
function DefinitionForm({ of: d, given, device, onClose }: { of?: Definition; given: Input | null; device: number; onClose: () => void }) {
  const { t, locale } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const why = useAskText();
  const factsQ = useSnmpFacts();
  const facts = useMemo(() => new Map((factsQ.data?.items ?? []).map((f) => [f.fact, f as SnmpFact])), [factsQ.data]);
  const start = useMemo(() => shape(d, given), [d, given]);
  const [f, setF] = useState<Form>(start);
  const [deleting, setDeleting] = useState(false);
  const [browsing, setBrowsing] = useState(false);
  // The row whose fields are open: one at a time, as its result stands on every row's own line.
  const [open, setOpen] = useState<number | null>(null);
  const [on, setOn] = useState<{ id: number; name?: string } | null>(d?.devices[0] ?? (device ? { id: device } : null));
  const set = (v: Partial<Form>) => setF((x) => ({ ...x, ...v }));
  const setEntry = (key: number, v: Partial<EntryForm>) => setF((x) => ({ ...x, entries: x.entries.map((e) => (e.key === key ? { ...e, ...v } : e)) }));
  const body = (f: Form): Input => ({
    name: f.name.trim(), description: f.description.trim(), object_id: f.object_id.trim().replace(/^\./, ""), device_ids: f.devices.map((x) => x.id), entries: f.entries.map((e) => entryOf(e, facts.get(e.fact))),
  });
  // What the device chosen for trying says it is, as it last did.
  const known = useQuery({ queryKey: ["device", on?.id ?? 0], queryFn: () => call(api.GET("/devices/{id}", { params: { path: { id: on!.id } } })), enabled: !!on && !on.name });
  const said = useQuery({ queryKey: ["device", on?.id ?? 0, "facts"], queryFn: () => call(api.GET("/devices/{id}/facts", { params: { path: { id: on!.id } } })), enabled: !!on });
  const onName = on?.name ?? known.data?.name ?? "";
  const objectID = said.data?.facts.find((x) => x.key === "snmp.object_id")?.value;

  // Each answer is of the row as it was then: a row changed since has none.
  const [tried, setTried] = useState<Map<number, { of: string; got: Tried }>>(new Map());
  const same = (e: EntryForm) => JSON.stringify(entryOf(e, facts.get(e.fact)));
  const test = useMutation({
    mutationFn: async () => {
      const rows = f.entries.filter((e) => e.fact && isOID(e.oid));
      const r = await call(api.POST("/snmp/try", { body: { device_id: on!.id, entries: rows.map((e) => entryOf(e, facts.get(e.fact))) } }));
      setTried(new Map(rows.map((e, i) => [e.key, { of: same(e), got: r.entries[i]! }])));
      return r;
    },
  });
  const words = (field: string, code: string) => {
    if (field === "name" && code === "taken") return t("access.error.name_taken");
    if (field === "object_id" || /\.(oid|name_oid)$/.test(field)) return code === "invalid" ? t("defs.error.oid") : undefined;
    if (/\.unit$/.test(field)) return t("defs.error.unit");
    if (/\.states/.test(field)) return t("defs.error.states");
    if (field === "entries") return t("defs.error.entries");
    return undefined;
  };
  const state = useSave({
    version: d?.version,
    form: { start, value: f, set: setF, from: (x: Definition) => shape(x) },
    run: (version, f) => (d ? call(api.PUT("/snmp/definitions/{id}", { params: { path: { id: d.id } }, body: body(f), headers: ifMatch(version) })) : call(api.POST("/snmp/definitions", { body: body(f) }))),
    done: (x) => {
      toast(d ? t("defs.saved") : t("defs.created", { name: x.name }));
      qc.invalidateQueries({ queryKey: ["snmp-definitions"] });
      onClose();
    },
    words,
  });
  const refusedTry = useFieldText(test.error instanceof ApiError ? test.error : null, words);
  const fe = (field: string) => state.fe(field) ?? refusedTry.fe(field);
  // A save that was refused for a row opens it.
  const refusedRow = /^entries\[(\d+)\]/.exec(state.err?.problem.fields?.[0]?.field ?? "")?.[1];
  useEffect(() => {
    if (refusedRow !== undefined) setOpen(f.entries[Number(refusedRow)]?.key ?? null);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [state.err]);
  const whole = f.entries.length > 0 && f.entries.every((e) => e.fact && isOID(e.oid));
  const some = f.entries.some((e) => e.fact && isOID(e.oid));
  const add = (e: Partial<EntryForm>) => {
    const row = { ...entryForm(), ...e };
    setF((x) => (x.entries.length >= MOST ? x : { ...x, entries: [...x.entries, row] }));
    return row.key;
  };
  const full = f.entries.length >= MOST;
  const answer = test.data;
  return (
    <EditSheet
      title={d ? d.name : t("access.add.snmp")}
      onClose={onClose}
      dirty={plain(f) !== plain(start) || !!given}
      state={state}
      canSave={!!f.name.trim() && whole && (!d || plain(f) !== plain(start))}
      creating={!d}
      width={760}
      footerStart={
        <>
          {d && (
            <button className="btn btn-quiet btn-danger" onClick={() => setDeleting(true)} aria-label={t("action.delete")}>
              <Trash2 size={14} /> <span className="max-sm:hidden">{t("action.delete")}</span>
            </button>
          )}
          {f.entries.length > 0 && <ExportButton d={body(f)} />}
        </>
      }
    >
      <FormSection>
        <Field label={t("access.col.name")} error={fe("name")} className="col-span-2 sm:col-span-1">
          {(id) => <input id={id} className="field" autoFocus={!d} autoComplete="off" maxLength={100} placeholder={t("defs.name.example")} value={f.name} onChange={(e) => set({ name: e.target.value })} aria-invalid={!!fe("name")} />}
        </Field>
        <Field label={t("device.description")} optional className="col-span-2 sm:col-span-1">
          {(id) => <input id={id} className="field" autoComplete="off" maxLength={2000} value={f.description} onChange={(e) => set({ description: e.target.value })} />}
        </Field>
      </FormSection>

      <FormSection title={t("defs.entries")}>
        <div className="col-span-2 flex flex-wrap items-end gap-3">
          <Field label={t("defs.try.on")} className="min-w-0 flex-1 basis-56">
            {(id) => <DevicePicker id={id} value={on?.id ?? null} name={on?.name} kinds={readKinds} placeholder={t("defs.try.pick")} onChange={(v, name) => setOn(v ? { id: v, name } : null)} />}
          </Field>
          <button className="btn" disabled={!on} onClick={() => setBrowsing(true)}>{t("defs.browse")}</button>
          <button className="btn" disabled={!on || !some || test.isPending} onClick={() => test.mutate()}>{t(test.isPending ? "defs.try.run" : "defs.try")}</button>
        </div>
        <div role="status" className={test.error || answer ? "col-span-2" : "hidden"}>
          {test.error ? (
            <p className="flex items-start gap-2.5 text-bad"><span className="dot dot-bad mt-1.5" />{why(test.error)}</p>
          ) : (
            answer && (
              <p className="text-ink-2">
                {t("defs.try.took", { questions: answer.questions, time: answer.took_ms < 1000 ? `${Math.round(answer.took_ms)} ms` : duration(locale, answer.took_ms / 1000), short: Math.min(answer.short_values, MOST_SHORT) })}
                {answer.short_values > MOST_SHORT && <> {t("defs.try.over", { n: MOST_SHORT })}</>}
              </p>
            )
          )}
        </div>
        {f.entries.length === 0 ? (
          <p className="col-span-2 text-ink-3">{t("defs.entries.none")}</p>
        ) : (
          <ul className="col-span-2 border-y border-line">
            {f.entries.map((e, i) => {
              const got = tried.get(e.key);
              return (
                <EntryRow
                  key={e.key}
                  e={e}
                  fact={facts.get(e.fact)}
                  facts={factsQ.data?.items ?? []}
                  open={open === e.key}
                  onOpen={() => setOpen(open === e.key ? null : e.key)}
                  onChange={(v) => setEntry(e.key, v)}
                  onRemove={() => set({ entries: f.entries.filter((x) => x.key !== e.key) })}
                  tried={got && got.of === same(e) ? got.got : undefined}
                  fe={(field) => fe(`entries[${i}].${field}`)}
                />
              );
            })}
          </ul>
        )}
        <div className="col-span-2 flex items-center gap-3">
          <button className="btn btn-sm" disabled={full} onClick={() => setOpen(add({}))}>
            <Plus size={14} /> {t("defs.entry.add")}
          </button>
          {full && <span className="text-ink-3">{t("defs.entries.full", { n: MOST })}</span>}
        </div>
      </FormSection>

      <FormSection title={t("defs.which")}>
        <Field label={t("defs.object_id")} optional hint={t("defs.object_id.hint", { found: on && typeof objectID === "string" ? t("defs.object_id.found", { name: onName, id: objectID }) : "" }).trim()} error={fe("object_id")} className="col-span-2">
          {(id) => (
            <span className="flex gap-3">
              <input id={id} className="field mono" autoComplete="off" spellCheck={false} maxLength={255} placeholder="1.3.6.1.4.1.32473.9" value={f.object_id} onChange={(e) => set({ object_id: e.target.value })} aria-invalid={!!fe("object_id")} />
              {typeof objectID === "string" && objectID !== f.object_id.trim() && (
                <button className="btn flex-none" onClick={() => set({ object_id: objectID })}>{t("defs.object_id.use")}</button>
              )}
            </span>
          )}
        </Field>
        <Field label={t("defs.devices")} optional error={fe("device_ids")} className="col-span-2">
          {(id) => (
            <div className="grid gap-2">
              <DevicePicker id={id} value={null} kinds={readKinds} placeholder={t("defs.devices.pick")} onChange={(v, name) => v && !f.devices.some((x) => x.id === v) && set({ devices: [...f.devices, { id: v, name }] })} />
              <Picked list={f.devices.map((x) => ({ value: x.id, label: x.name }))} onRemove={(id) => set({ devices: f.devices.filter((x) => x.id !== id) })} />
            </div>
          )}
        </Field>
      </FormSection>

      {browsing && on && <Browse on={{ id: on.id, name: onName }} taken={new Set(f.entries.map((e) => e.oid.trim()))} onTake={(oid) => setOpen(add({ oid }))} full={full} onClose={() => setBrowsing(false)} />}
      {deleting && d && (
        <Confirm
          title={t("defs.delete.title", { name: d.name })}
          body={d.fits + d.devices.length ? t("defs.delete.body", { n: d.fits + d.devices.length }) : t("defs.delete.unused")}
          action={t("action.delete")}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await call(api.DELETE("/snmp/definitions/{id}", { params: { path: { id: d.id } }, headers: ifMatch(d.version) }));
            toast(t("defs.deleted", { name: d.name }));
            qc.invalidateQueries({ queryKey: ["snmp-definitions"] });
            onClose();
          }}
        />
      )}
    </EditSheet>
  );
}

// numbered writes a value as the numbers of all pages are: the server sends it as it is, with its unit.
const numbered = (locale: Locale, v: string) => v.replace(/^-?\d+(\.\d+)?/, (n) => numberText(locale, Number(n)));

// EntryRow is one value of a definition: what it is, where it is, and what came back when it was tried. Its
// fields are under it while it is open.
function EntryRow({ e, fact, facts, open, onOpen, onChange, onRemove, tried, fe }: { e: EntryForm; fact?: SnmpFact; facts: SnmpFact[]; open: boolean; onOpen: () => void; onChange: (v: Partial<EntryForm>) => void; onRemove: () => void; tried?: Tried; fe: (field: string) => string | undefined }) {
  const { t, locale } = useT();
  const label = e.fact ? [labelOf(t, e.fact), e.name].filter(Boolean).join(", ") : t("defs.entry.new");
  const states = fact?.states ?? [];
  const units = fact?.unit ? (unitsFor[fact.unit] ?? []) : [];
  const wrong = tried && tried.problem && tried.problem !== "too_many";
  // The words of a state come as the server has them.
  const read = tried?.read.map((r) => (states.length ? wordOf(t, locale, e.fact, r) : numbered(locale, r))) ?? [];
  // Why the definition cannot be saved yet.
  const lacks = !e.fact ? "defs.entry.needs.fact" : !isOID(e.oid) ? "defs.entry.needs.oid" : null;
  return (
    <li className="border-b border-line-soft last:border-b-0">
      <div className="flex items-start gap-2 py-2">
        <button type="button" className="group flex min-w-0 flex-1 items-start gap-2 text-left" aria-expanded={open} onClick={onOpen} aria-label={t("defs.entry.edit", { name: label })}>
          <ChevronDown size={14} className={`mt-1 flex-none text-ink-3 transition-transform duration-150 ${open ? "" : "-rotate-90"}`} />
          <span className="grid min-w-0 flex-1 gap-x-4 sm:grid-cols-2">
            <span className="min-w-0">
              <span className={`block truncate ${e.fact ? "" : "text-ink-3"}`}>{label}</span>
              <span className="mono block truncate text-xs text-ink-3">{e.oid || "-"}</span>
            </span>
            {lacks && <span className="flex items-start gap-2 text-ink-2"><span className="dot dot-off mt-1.5" />{t(lacks)}</span>}
            {!lacks && tried && (
              <span className="min-w-0">
                {wrong ? (
                  <span className="flex items-start gap-2 text-warn"><span className="dot dot-warn mt-1.5" />{t(`defs.try.${tried.problem}`, { n: 64 })}</span>
                ) : (
                  <span className="block truncate tabular-nums">{read.join(", ")}{tried.rows > read.length && ", ..."}</span>
                )}
                <span className="mono block truncate text-xs text-ink-3">
                  {tried.answers.map((a) => a.value).join(", ")}
                  {tried.rows > 1 && <span className="font-sans">{tried.answers.length ? " " : ""}({t("defs.try.rows", { n: tried.rows })})</span>}
                </span>
                {tried.problem === "too_many" && <span className="block text-xs text-warn">{t("defs.try.too_many", { n: 64 })}</span>}
              </span>
            )}
          </span>
        </button>
        <button type="button" className="btn btn-quiet btn-icon btn-sm" onClick={onRemove} aria-label={t("defs.entry.remove", { name: label })} title={t("defs.entry.remove", { name: label })}>
          <X size={14} />
        </button>
      </div>
      {open && (
        <div className="grid grid-cols-2 gap-x-4 gap-y-4 pt-1 pb-4 pl-[22px]">
          <Field label={t("defs.entry.fact")} error={fe("fact")} className="col-span-2 sm:col-span-1">
            {(id) => <Combo id={id} value={e.fact} options={facts.map((x) => ({ value: x.fact, label: labelOf(t, x.fact) }))} placeholder={t("defs.entry.fact.pick")} onChange={(v) => onChange({ fact: v, states: {}, unit: "", many: "" })} />}
          </Field>
          <Field label={t("defs.entry.oid")} error={fe("oid") ?? (/[^\d.\s]/.test(e.oid) ? t("defs.error.oid") : undefined)} className="col-span-2 sm:col-span-1">
            {(id) => <input id={id} className="field mono" autoComplete="off" spellCheck={false} maxLength={255} placeholder="1.3.6.1.4.1.32473.9.2.1.0" value={e.oid} onChange={(x) => onChange({ oid: x.target.value })} aria-invalid={!!fe("oid")} />}
          </Field>
          {isRoom(e.fact) && (
            <>
              <Field label={t("defs.entry.name")} optional className="col-span-2 sm:col-span-1">
                {(id) => <input id={id} className="field" autoComplete="off" maxLength={100} placeholder={t("defs.entry.name.example")} value={e.name} onChange={(x) => onChange({ name: x.target.value })} />}
              </Field>
              <Field label={t("defs.entry.name_oid")} optional error={fe("name_oid")} className="col-span-2 sm:col-span-1">
                {(id) => <input id={id} className="field mono" autoComplete="off" spellCheck={false} maxLength={255} value={e.name_oid} onChange={(x) => onChange({ name_oid: x.target.value })} aria-invalid={!!fe("name_oid")} />}
              </Field>
            </>
          )}
          {fact?.unit && (
            <>
              <Field label={t("defs.entry.scale")} className="max-sm:col-span-2">
                {(id) => <input id={id} className="field tabular-nums" inputMode="decimal" autoComplete="off" placeholder="1" value={e.scale} onChange={(x) => onChange({ scale: x.target.value })} />}
              </Field>
              {units.length > 1 && (
                <Field label={t("defs.entry.unit")} error={fe("unit")} className="max-sm:col-span-2">
                  {(id) => <Combo id={id} value={e.unit || units[0]!} options={units.map((u) => ({ value: u, label: t(`defs.unit.${u}`) }))} onChange={(v) => onChange({ unit: v === units[0] ? "" : v })} />}
                </Field>
              )}
              {takesOne(e.fact, fact) && (
                <Field label={t("defs.entry.many")} className="max-sm:col-span-2">
                  {(id) => <Combo id={id} value={e.many || "first"} options={["first", "sum", "highest", "lowest"].map((v) => ({ value: v, label: t(`defs.entry.many.${v}`) }))} onChange={(v) => onChange({ many: v === "first" ? "" : v })} />}
                </Field>
              )}
            </>
          )}
          {states.length > 0 && (
            <fieldset className="col-span-2">
              <legend className="label">{t("defs.entry.states")}</legend>
              <div className="grid gap-x-4 gap-y-2.5 sm:grid-cols-2">
                {states.map((w) => (
                  <label key={w} className="flex items-center gap-3">
                    <span className="min-w-0 flex-1 truncate text-ink-2">{wordOf(t, locale, e.fact, w)}</span>
                    <input className="field mono !w-28 flex-none" autoComplete="off" value={e.states[w] ?? ""} onChange={(x) => onChange({ states: { ...e.states, [w]: x.target.value } })} aria-label={t("defs.entry.states.value", { word: wordOf(t, locale, e.fact, w) })} />
                  </label>
                ))}
              </div>
              {fe("states") && <div className="error-text">{fe("states")}</div>}
            </fieldset>
          )}
        </div>
      )}
    </li>
  );
}

// The places one looks at first: what the maker has of its own, and who the device is.
const places = [{ oid: "1.3.6.1.4.1", label: "defs.browse.own" }, { oid: "1.3.6.1.2.1.1", label: "defs.browse.system" }];

// Browse is what a device answers below a place in its tree, a part at a time. Nothing of it is stored.
function Browse({ on, taken, onTake, full, onClose }: { on: { id: number; name: string }; taken: Set<string>; onTake: (oid: string) => void; full: boolean; onClose: () => void }) {
  const { t } = useT();
  const why = useAskText();
  const qc = useQueryClient();
  const [typed, setTyped] = useState(places[0]!.oid);
  const [below, setBelow] = useState(places[0]!.oid);
  const [text, setText] = useState("");
  const q = useInfiniteQuery({
    queryKey: ["snmp-walk", on.id, below],
    queryFn: ({ pageParam }) => call(api.POST("/snmp/walk", { body: { device_id: on.id, oid: below, after: pageParam } })),
    initialPageParam: "",
    getNextPageParam: (last) => last.next || undefined,
    // It is asked when a person says so, and not again by itself; closed, it is forgotten.
    staleTime: Infinity, gcTime: 0, retry: false, refetchOnWindowFocus: false, refetchOnReconnect: false,
  });
  const all = q.data?.pages.flatMap((p) => p.values) ?? [];
  const find = text.trim().toLowerCase();
  const shown = find ? all.filter((v) => v.oid.includes(find) || v.value.toLowerCase().includes(find)) : all;
  const go = (oid: string) => {
    setTyped(oid);
    // Read again from the start, and not as many parts as were read before.
    if (oid.trim().replace(/^\./, "") === below) void qc.resetQueries({ queryKey: ["snmp-walk", on.id, below] });
    else setBelow(oid.trim().replace(/^\./, ""));
  };
  const reading = q.isFetching;
  const [took, setTook] = useState(0);
  return (
    <Sheet
      title={t("defs.browse.title", { name: on.name })}
      onClose={onClose}
      width={760}
      // What was taken is in the definition under this sheet, and closing this one keeps it.
      footer={
        <>
          <span className="mr-auto text-ink-2" role="status">{took > 0 && t("defs.browse.took", { n: took })}</span>
          <button className="btn btn-primary" onClick={onClose}>{t("defs.browse.done")}</button>
        </>
      }
    >
      <div className="flex flex-wrap items-end gap-3">
        <Field label={t("defs.browse.below")} className="min-w-0 flex-1 basis-60" error={/[^\d.\s]/.test(typed) ? t("defs.error.oid") : undefined}>
          {(id) => <input id={id} className="field mono" autoComplete="off" spellCheck={false} data-find="" value={typed} onChange={(e) => setTyped(e.target.value)} onKeyDown={(e) => e.key === "Enter" && isOID(typed) && !reading && go(typed)} />}
        </Field>
        <button className="btn" disabled={reading || !isOID(typed)} onClick={() => go(typed)}>{t(reading ? "defs.browse.run" : "defs.browse.go")}</button>
      </div>
      <div className="mt-3 flex flex-wrap items-center gap-3">
        {places.map((p) => (
          <button key={p.oid} className="btn btn-sm" aria-pressed={below === p.oid} disabled={reading} onClick={() => go(p.oid)}>{t(p.label)}</button>
        ))}
        <SearchField label={t("defs.browse.filter")} text={text} setText={setText} className="min-w-40 flex-1" />
      </div>
      <div className="mt-4 border-t border-line pt-3" role="status">
        {q.error ? (
          <p className="flex items-start gap-2.5 text-bad"><span className="dot dot-bad mt-1.5" />{why(q.error)}</p>
        ) : q.isPending ? (
          <div className="grid gap-3 pt-1">{[300, 260, 320, 240, 280].map((w) => <SkText key={w} w={w} />)}</div>
        ) : all.length === 0 ? (
          <p className="text-ink-3">{t("defs.browse.none")}</p>
        ) : (
          <p className="text-ink-3">{t("defs.browse.values", { n: shown.length })}</p>
        )}
      </div>
      {shown.length > 0 && (
        <ul className="mt-2">
          {shown.map((v) => {
            const oid = placeOf(v.oid);
            const has = taken.has(oid) || taken.has(v.oid);
            return (
              <li key={v.oid} className="flex items-center gap-3 border-t border-line-soft py-1.5">
                <span className="grid min-w-0 flex-1 gap-x-4 sm:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
                  <span className="mono min-w-0 text-xs leading-5 break-all text-ink-2">{v.oid}</span>
                  <span className="min-w-0 truncate" title={`${v.type}: ${v.value}`}>{v.value || <span className="text-ink-3">-</span>}</span>
                </span>
                <button className="btn btn-sm min-w-[88px] flex-none justify-center" disabled={has || full} onClick={() => (onTake(oid), setTook((n) => n + 1))} title={t("defs.browse.use", { oid })} aria-label={t("defs.browse.use", { oid })}>
                  {t(has ? "defs.browse.taken" : oid === v.oid ? "defs.browse.one" : "defs.browse.column")}
                </button>
              </li>
            );
          })}
        </ul>
      )}
      {q.hasNextPage && (
        <button className="btn mt-4" disabled={reading} onClick={() => void q.fetchNextPage()}>{t(reading ? "defs.browse.run" : "defs.browse.more")}</button>
      )}
    </Sheet>
  );
}
