// The form of a report: what happened, how bad it was, when, and what it is of. Begun from issues it has all of that already,
// and offers the other issues that began at about the same time. What is written down of it after that is on its page.
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { Plus, Trash2, X } from "lucide-react";
import { useMemo, useState } from "react";
import { Link } from "react-router";
import { ask } from "../../api/ask";
import { api, call, ifMatch, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { MomentField } from "../../components/Calendar";
import { DevicePicker } from "../../components/DevicePicker";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Combo, Field, Segmented, useDebounced } from "../../components/Fields";
import { FaultText, HealthDot } from "../../components/Health";
import { useToast } from "../../components/Layer";
import { SkText } from "../../components/Skeleton";
import { formatTime, useT } from "../../i18n";
import { faultLine, ofIssue, type Fault } from "../../lib/health";
import { readTime, wallOf } from "../../lib/quiet";
import { inputOf, severities, titleOf, type In, type Rca, type Severity, type Thing } from "../../lib/rca";
import { placesFor } from "../../lib/where";
import { SeverityMark, touched } from "./bits";

// What a row says of an issue, wherever it was found.
type Shown = Fault & { id: number; device_name: string; rack_name?: string; room_name?: string; opened_at?: string; why?: string[] };

const times = ["started_at", "noticed_at", "ended_at"] as const;
type Time = (typeof times)[number];
const timeKey: Record<Time, string> = { started_at: "rca.field.started", noticed_at: "rca.field.noticed", ended_at: "rca.field.ended" };

// How many of what began at the same time are shown before all of them are asked for.
const FEW = 6;

export function RcaForm({ me, rca, issues = [], onClose, onDone, onDeleting }: { me: S["Me"]; rca?: Rca; issues?: number[]; onClose: () => void; onDone: (r: Rca) => void; onDeleting?: () => void }) {
  const ctx = useT();
  const { t, tz, locale } = ctx;
  const toast = useToast();
  const qc = useQueryClient();
  const start = useMemo<In>(() => (rca ? inputOf(rca) : { ...inputOf(), issues: issues.map((issue_id) => ({ issue_id })) }), [rca, issues]);
  const [f, setF] = useState<In>(start);
  const set = (change: Partial<In>) => setF((x) => ({ ...x, ...change }));
  const ids = (f.issues ?? []).map((i) => i.issue_id);

  // What the issues say of it. Of a new report it stands in the fields until somebody writes something else there.
  const suggestion = useQuery({ ...ask.rcaSuggestion(ids), placeholderData: keepPreviousData });
  const s = ids.length ? suggestion.data : undefined;
  const [own, setOwn] = useState<Set<string>>(new Set());
  const mine = (k: string) => setOwn((x) => new Set(x).add(k));
  const offers = !rca && !!s;
  const title = offers && !own.has("title") ? titleOf(t, locale, s.issues) : f.title;
  const severity = offers && !own.has("severity") ? s.severity : f.severity;

  // The times as the clock of the installation shows them.
  const wall = (iso: string | null | undefined) => (iso ? wallOf(new Date(iso), tz) : "");
  const [typed, setTyped] = useState<Partial<Record<Time, string>>>({});
  const shown = (k: Time): string => typed[k] ?? (offers ? wall(s[k]) : wall(f[k]));
  const read = (k: Time): string | null => {
    const text = typed[k];
    // One that nobody touched keeps its seconds.
    if (text === undefined) return (offers ? s[k] : f[k]) ?? null;
    return text.trim() ? (readTime(text, tz, new Date(Date.now() - 86_400_000))?.toISOString() ?? null) : null;
  };
  const began = read("started_at");
  const wrong = (k: Time): string | undefined => {
    if (typed[k]?.trim() && !read(k)) return t("rca.field.when.bad");
    const at = read(k);
    return k !== "started_at" && typed[k] !== undefined && at && began && at < began ? t("rca.field.when.order") : undefined;
  };
  const bad = times.some((k) => wrong(k));

  const state = useSave<Rca, In>({
    version: rca?.version,
    form: { start, value: { ...f, title, severity, ...(Object.fromEntries(times.map((k) => [k, read(k)])) as Pick<In, Time>) }, set: setF, from: inputOf as (r: never) => In },
    run: (version, v) => {
      const body = { ...v, title: v.title.trim() };
      return rca ? call(api.PUT("/rcas/{id}", { params: { path: { id: rca.id } }, body, headers: ifMatch(version) })) : call(api.POST("/rcas", { body }));
    },
    done: (r) => {
      toast(t(rca ? "rca.saved" : "rca.created"));
      qc.setQueryData(["rca", r.id], r);
      for (const k of touched) void qc.invalidateQueries({ queryKey: [k] });
      onClose();
      onDone(r);
    },
  });
  const fe = state.fe;

  // The issues that belong to it, each with what it says. Of one that is on record already the report has its words.
  const known = new Map<number, Shown>();
  for (const i of rca?.issues ?? []) if (i.issue) known.set(i.issue_id, { ...(i.issue as Fault), id: i.issue_id, device_name: i.device_name ?? "", opened_at: i.opened_at });
  for (const i of [...(s?.issues ?? []), ...(s?.near ?? [])]) known.set(i.id, i);
  const [picked, setPicked] = useState<Map<number, Shown>>(new Map());
  const issueOf = (id: number) => known.get(id) ?? picked.get(id);
  const near = (s?.near ?? []).filter((i) => !ids.includes(i.id));
  const [all, setAll] = useState(false);
  const add = (list: Shown[]) => {
    setPicked((m) => new Map([...m, ...list.map((i) => [i.id, i] as const)]));
    set({ issues: [...(f.issues ?? []), ...list.filter((i) => !ids.includes(i.id)).map((i) => ({ issue_id: i.id }))] });
  };

  // A device of one of the issues is there by that, and goes with it.
  const byIssue = new Set([...(s?.things ?? []).map((x) => x.device_id), ...(rca?.issues ?? []).filter((i) => ids.includes(i.issue_id)).map((i) => i.device_id)].filter(Boolean));
  const extra = (f.things ?? []).filter((x) => !x.device_id || !byIssue.has(x.device_id));
  const addThing = (x: Thing) => set({ things: [...(f.things ?? []).filter((y) => !(x.device_id ? y.device_id === x.device_id : !y.device_id && y.room_id === x.room_id)), x] });
  const rooms = useQuery(ask.rooms()).data?.items ?? [];
  const has = !rca && s?.has;

  return (
    <EditSheet
      title={rca ? t("rca.edit") : t("rca.add")}
      subtitle={rca?.title}
      onClose={onClose}
      width={640}
      dirty={own.size > 0 || Object.keys(typed).length > 0 || JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={title.trim() !== "" && !!began && !bad && (ids.length > 0 || (f.things?.length ?? 0) > 0 || !!rca)}
      creating={!rca}
      footerStart={
        rca && onDeleting && (
          <button className="btn btn-quiet btn-danger" onClick={onDeleting}>
            <Trash2 size={14} /> {t("action.delete")}
          </button>
        )
      }
    >
      {has && (
        <div className="mb-4 flex flex-wrap items-center gap-x-3 gap-y-1">
          <span className="text-ink-2">{t("rca.has")}</span>
          <Link to={`/rca/${has.id}`} className="font-medium hover:underline">
            {has.name}
          </Link>
        </div>
      )}
      <FormSection>
        <Field label={t("rca.field.title")} error={fe("title")} className="col-span-2">
          {(id) => <input id={id} className="field" autoComplete="off" maxLength={200} value={title} onChange={(e) => (mine("title"), set({ title: e.target.value }))} aria-invalid={!!fe("title")} autoFocus={!ids.length} />}
        </Field>
        <Field label={t("rca.severity")} className="col-span-2">
          {() => <Segmented<Severity> label={t("rca.severity")} value={severity} onChange={(v) => (mine("severity"), set({ severity: v }))} options={severities.map((v) => ({ value: v, label: <SeverityMark of={v} /> }))} />}
        </Field>
        <div className="col-span-2 grid grid-cols-1 gap-4 sm:grid-cols-3">
          {times.map((k) => (
            <Field key={k} label={t(timeKey[k])} optional={k !== "started_at"} error={wrong(k) ?? fe(k)}>
              {(id) => <MomentField id={id} value={shown(k)} onChange={(v) => setTyped((x) => ({ ...x, [k]: v }))} invalid={!!(wrong(k) ?? fe(k))} placeholder={k === "started_at" ? t("rca.field.when") : ""} after={k === "started_at" ? "" : shown("started_at")} />}
            </Field>
          ))}
        </div>
      </FormSection>
      <FormSection title={t("rca.section.issues")}>
        <div className="col-span-2 flex flex-col gap-3">
          {suggestion.error && !suggestion.data && <ErrorNote error={suggestion.error} retry={() => void suggestion.refetch()} />}
          {ids.length > 0 && (
            <ul className="flex flex-col border-y border-line-soft">
              {ids.map((id) => {
                const i = issueOf(id);
                return (
                  <IssueRow key={id} id={id} issue={i} failed={suggestion.isError} time={formatTime(ctx, i?.opened_at)}>
                    <button type="button" className="btn btn-quiet btn-sm btn-icon" aria-label={t("rca.issue.remove", { name: i ? `${i.device_name} ${faultLine(t, locale, i)}` : String(id) })} onClick={() => set({ issues: (f.issues ?? []).filter((x) => x.issue_id !== id) })}>
                      <X size={14} />
                    </button>
                  </IssueRow>
                );
              })}
            </ul>
          )}
          {near.length > 0 && (
            <div>
              <div className="mb-1.5 flex min-h-7 items-center gap-3">
                <h3 className="text-ink-2">{t("rca.near")}</h3>
                {near.length > 1 && (
                  <button type="button" className="btn btn-quiet btn-sm ml-auto" onClick={() => add(near)}>
                    <Plus size={14} /> {t("rca.near.add_all", { n: near.length })}
                  </button>
                )}
              </div>
              <ul className="flex flex-col border-y border-line-soft">
                {(all ? near : near.slice(0, FEW)).map((i) => (
                  <IssueRow key={i.id} issue={i} time={formatTime(ctx, i.opened_at)} why={i.why.map((w) => t(`rca.near.${w}`)).join(", ")}>
                    <button type="button" className="btn btn-sm btn-icon" aria-label={t("rca.near.add", { name: `${ofIssue(i)} ${faultLine(t, locale, i)}` })} onClick={() => add([i])}>
                      <Plus size={14} />
                    </button>
                  </IssueRow>
                ))}
              </ul>
              {!all && near.length > FEW && (
                <button type="button" className="btn btn-quiet btn-sm mt-1.5 -ml-2" onClick={() => setAll(true)}>
                  {t("rca.timeline.more", { n: near.length - FEW })}
                </button>
              )}
            </div>
          )}
          <IssueFinder not={ids} onPick={(i) => add([i])} />
        </div>
      </FormSection>
      <FormSection title={t("rca.section.things")}>
        {extra.length > 0 && (
          <ul className="col-span-2 flex flex-wrap gap-2">
            {extra.map((x) => (
              <li key={`${x.device_id ?? 0} ${x.room_id ?? 0} ${x.name}`}>
                <button type="button" className="tag gap-1.5" aria-label={t("rca.issue.remove", { name: x.name || x.place || "" })} onClick={() => set({ things: (f.things ?? []).filter((y) => y !== x) })}>
                  {x.name || x.place}
                  <X size={12} aria-hidden="true" />
                </button>
              </li>
            ))}
          </ul>
        )}
        <Field label={t("rca.add_device")} className="max-sm:col-span-2" error={fe("things") ?? fe("device_id")}>
          {(id) => <DevicePicker id={id} value={null} onChange={(v, name) => v && !byIssue.has(v) && addThing({ device_id: v, room_id: null, name })} />}
        </Field>
        <Field label={t("rca.add_room")} className="max-sm:col-span-2">
          {(id) => <Combo<number> id={id} value={0} placeholder={t("spares.field.room.choose")} options={placesFor(me, "operator", rooms).map((r) => ({ value: r.id, label: r.name, text: r.name, hint: r.site_name }))} onChange={(v) => addThing({ device_id: null, room_id: v, place: rooms.find((r) => r.id === v)?.name ?? "" })} />}
        </Field>
      </FormSection>
    </EditSheet>
  );
}

// IssueRow is one issue on a line: what it is of, what it says and since when, with what it has in common with the others
// under it, and a button for it at the end.
function IssueRow({ id, issue: i, failed, time, why, children }: { id?: number; issue?: Shown; failed?: boolean; time: string; why?: string; children: React.ReactNode }) {
  return (
    <li className="flex items-center gap-2.5 border-b border-line-soft py-1.5 last:border-b-0">
      {i ? (
        <>
          <HealthDot state={i.level} />
          <span className="flex min-w-0 flex-1 flex-col">
            <span className="flex min-w-0 flex-wrap items-baseline gap-x-2">
              <span className="text-ink-2">{ofIssue({ device_name: i.device_name, rack_name: i.rack_name ?? "", room_name: i.room_name ?? "" })}</span>
              <FaultText fault={i} />
            </span>
            {why && <span className="text-xs text-ink-3">{why}</span>}
          </span>
          <span className="flex-none text-xs text-ink-3 tabular-nums">{time}</span>
        </>
      ) : (
        // Of one that could not be read there is its number, and nothing is waited for.
        <span className="mono flex-1 text-ink-3">{failed ? `#${id}` : <SkText w={220} />}</span>
      )}
      {children}
    </li>
  );
}

// IssueFinder adds an issue that is or was there, by the device or by what it says.
function IssueFinder({ not, onPick }: { not: number[]; onPick: (i: Shown) => void }) {
  const ctx = useT();
  const { t, locale } = ctx;
  const [text, setText] = useState("");
  const q = useDebounced(text.trim(), 200);
  const found = useQuery({ ...ask.issues({ state: "all", q: q || undefined, limit: 30 }), placeholderData: keepPreviousData }).data?.items ?? [];
  const list = found.filter((i) => !not.includes(i.id));
  return (
    <Combo<number>
      value={0}
      label={t("rca.issue.find")}
      placeholder={t("rca.issue.find")}
      onFind={setText}
      options={list.map((i) => ({
        value: i.id,
        text: `${ofIssue(i)} ${faultLine(t, locale, i)}`,
        label: (
          <span className="inline-flex min-w-0 items-center gap-2">
            <HealthDot state={i.closed_at ? "unknown" : i.level} />
            <span className="text-ink-2">{ofIssue(i)}</span>
            <span className="truncate">{faultLine(t, locale, i)}</span>
          </span>
        ),
        hint: formatTime(ctx, i.opened_at),
      }))}
      onChange={(id) => {
        const i = found.find((x) => x.id === id);
        if (i) onPick(i);
      }}
    />
  );
}
