// Quiet times: while one runs, no alert is sent of what it covers (a device, a rack, a room or
// everything), and its issues say so in the lists. The mark in a page's head, the tag beside an
// issue, and the sheet in which they are added and ended.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { BellOff } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router";
import { useBy } from "./By";
import { api, call, ifMatch, type S } from "../api/client";
import { useMe } from "../api/queries";
import { useT } from "../i18n";
import { daysText } from "../lib/days";
import { covers, dayOf, firstOf, nextTurn, quietNow, readTime, shortTime, spanOf, wallOf, type Place } from "../lib/quiet";
import { everywhere, placesFor, racksFor, roomed } from "../lib/where";
import { ErrorNote, useProblemText } from "./Bits";
import { DevicePicker } from "./DevicePicker";
import { EditSheet, FormSection, useSave } from "./EditSheet";
import { MomentField } from "./Calendar";
import { Field, Segmented } from "./Fields";
import { Sheet, useToast } from "./Layer";
import { QuietCalendar } from "./QuietCalendar";
import { Days, Picked, Several } from "./Several";

// useQuiet is the quiet times that run and that are to come: one list for every page, which is
// asked for again when one of them starts or ends.
export function useQuiet() {
  return useQuery({
    queryKey: ["quiet-times"],
    queryFn: () => call(api.GET("/quiet-times", { params: { query: { limit: 1000 } } })),
    refetchInterval: (q) => nextTurn(q.state.data?.items ?? []),
  });
}

// QuietMark says in a page's head that the thing is quiet now, and until when; nothing otherwise.
export function QuietMark({ place, onOpen }: { place: Place; onOpen: () => void }) {
  const { t, tz } = useT();
  const q = quietNow(useQuiet().data?.items ?? [], place);
  if (!q) return null;
  return (
    <button type="button" className="inline-flex items-center gap-1.5 text-ink hover:underline" onClick={onOpen} title={q.reason || undefined}>
      <BellOff size={14} /> {t("quiet.until", { at: shortTime(q.ends_at, tz) })}
    </button>
  );
}

// QuietTag is that beside an issue.
export function QuietTag({ until }: { until: string | null | undefined }) {
  const { t, tz } = useT();
  if (!until || Date.parse(until) <= Date.now()) return null;
  return <span className="tag max-sm:h-auto max-sm:py-0.5 max-sm:whitespace-normal">{t("quiet.until", { at: shortTime(until, tz) })}</span>;
}

type Scope = "all" | "room" | "rack" | "device";
// What the sheet is opened for: one thing, or nothing in particular.
export type QuietFor = { scope: "room" | "rack" | "device"; id: number; name: string; place: Place };

type Form = { scope: Scope | ""; rooms: number[]; racks: number[]; devices: { id: number; name: string }[]; later: boolean; start: string; length: string; end: string; weekly: boolean; days: number[]; reason: string };

export function QuietSheet({ about, operator, onClose }: { about?: QuietFor; operator: boolean; onClose: () => void }) {
  const { t } = useT();
  const list = useQuiet();
  const [changing, setChanging] = useState<S["QuietTime"] | null>(null);
  const items = (list.data?.items ?? []).filter((q) => !about || covers(q, about.place));
  const rows = list.error && !list.data ? <ErrorNote error={list.error} retry={() => list.refetch()} /> : <QuietList items={items} about={about} operator={operator} waiting={!list.data} onChange={setChanging} />;
  if (!operator)
    return (
      <Sheet title={t("quiet.title")} subtitle={about?.name} onClose={onClose}>
        {about ? rows : <section className="border-b border-line pb-5">{rows}</section>}
        {!about && (
          <section className="pt-4">
            <h2 className="mb-3">{t("calendar.title")}</h2>
            <QuietCalendar />
          </section>
        )}
      </Sheet>
    );
  // One that is changed has the sheet to itself, with all it is for, and gives it back to the list.
  if (changing) return <QuietForm key={changing.id} was={changing} rows={null} any={false} onClose={() => setChanging(null)} />;
  return <QuietForm key="new" about={about} rows={rows} any={items.length > 0} onClose={onClose} />;
}

// QuietList is what runs and what is to come, each with a button that ends it.
function QuietList({ items, about, operator, waiting, onChange }: { items: S["QuietTime"][]; about?: QuietFor; operator: boolean; waiting: boolean; onChange: (q: S["QuietTime"]) => void }) {
  const ctx = useT();
  const by = useBy();
  const { t, tz } = ctx;
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  const end = useMutation({
    mutationFn: (q: S["QuietTime"]) => call(api.POST("/quiet-times/{id}/end", { params: { path: { id: q.id } } })),
    // The work orders planned in one that does not begin stay planned at its time, which is said.
    onSuccess: (_, q) => toast(q.state !== "coming" ? t("quiet.ended") : q.work_orders.length ? t("quiet.dropped.work", { n: q.work_orders.length }) : t("quiet.dropped")),
    onError: (e) => toast(problem(e), "bad"),
    onSettled: () => {
      for (const k of ["quiet-times", "issues"]) qc.invalidateQueries({ queryKey: [k] });
    },
  });
  // The box stands where the list will, so the form under it does not move when it comes.
  if (waiting) return <p className="text-ink-3">{t("loading")}</p>;
  if (!items.length) return <p className="text-ink-2">{t("quiet.none")}</p>;
  return (
    <ul className="flex flex-col gap-4">
      {items.map((q) => {
        // On a thing's own page one that is wider says so; its own needs no name there.
        const wider = about && about.scope !== q.scope && q.scope !== "many";
        const href = q.device_id ? `/devices/${q.device_id}` : q.rack_id ? `/racks/${q.rack_id}` : q.room_id ? `/plan/${q.room_id}` : undefined;
        return (
          <li key={q.id} className="flex items-start gap-4">
            <div className="min-w-0 flex-1">
              {/* Every line of it is as high as the button beside it, so that their words are at one height. */}
              <div className="flex flex-wrap items-center gap-x-2 leading-[26px] [&_.tag]:my-0.5">
                {q.scope === "many" ? (
                  <span className="min-w-0 truncate font-medium" title={q.targets?.map((x) => x.name).join(", ")}>
                    {(q.targets?.length ?? 0) > 3 ? t("alerts.more", { list: q.targets!.slice(0, 3).map((x) => x.name).join(", "), n: q.targets!.length - 3 }) : q.name}
                  </span>
                ) : about ? (
                  wider && <span className="font-medium">{t(`quiet.via.${q.scope}`)}</span>
                ) : href ? (
                  <Link to={href} className="min-w-0 truncate font-medium hover:underline">
                    {q.name}
                  </Link>
                ) : (
                  <span className="font-medium">{t("quiet.scope.all")}</span>
                )}
                {!about && q.place && <span className="text-ink-3">{q.place}</span>}
                <span className={`py-[3px] leading-5 ${about && !wider && q.scope !== "many" ? "font-medium" : ""}`}>{t("quiet.span", spanOf(q.starts_at!, q.ends_at, tz))}</span>
                {(!!q.weekdays?.length || q.state === "coming") && (
                  <span className="inline-flex gap-2">
                    {!!q.weekdays?.length && <span className="tag">{t("quiet.every", { days: daysText(t, q.weekdays) })}</span>}
                    {q.state === "coming" && <span className="tag">{t("quiet.coming")}</span>}
                  </span>
                )}
              </div>
              <div className="text-ink-2" title={q.created_by || undefined}>{[q.reason, by(q.created_by)].filter(Boolean).join(", ")}</div>
              {/* The work orders to be done in it, by name, before it is ended. */}
              {q.work_orders.length > 0 && (
                <div className="flex flex-wrap gap-x-2 text-ink-2">
                  <span className="text-ink-3">{t("nav.work")}</span>
                  {q.work_orders.map((w) => (
                    <Link key={w.id} to={`/work/${w.id}`} className="min-w-0 [overflow-wrap:anywhere] hover:underline">
                      {w.title}
                    </Link>
                  ))}
                </div>
              )}
            </div>
            {operator && (
              <span className="flex shrink-0 gap-2.5">
                {scopeOf(q) && (
                  <button className="btn btn-sm" disabled={end.isPending} onClick={() => onChange(q)}>
                    {t("action.edit")}
                  </button>
                )}
                <button className="btn btn-sm" disabled={end.isPending} onClick={() => end.mutate(q)}>
                  {t(q.state === "coming" ? "quiet.drop" : "quiet.end")}
                </button>
              </span>
            )}
          </li>
        );
      })}
    </ul>
  );
}

// scopeOf is what a window is for, as the form has it; none where it is for things of several kinds, which only a program
// makes.
function scopeOf(q: S["QuietTime"]): Scope | null {
  if (q.scope !== "many") return q.scope as Scope;
  const kinds = [q.room_ids?.length && "room", q.rack_ids?.length && "rack", q.device_ids?.length && "device"].filter(Boolean);
  return kinds.length === 1 ? (kinds[0] as Scope) : null;
}

const lengths = ["30", "60", "120", "240", "1440"] as const;

function QuietForm({ about, was, rows, any, onClose }: { about?: QuietFor; was?: S["QuietTime"]; rows: React.ReactNode; any: boolean; onClose: () => void }) {
  const { t, tz } = useT();
  const qc = useQueryClient();
  const toast = useToast();
  const me = useMe().data;
  // All of it is for those whose role holds everywhere. Who has some rooms begins with rooms, and a team with its racks.
  const scopes = (["all", "room", "rack", "device"] as const).filter((v) => (v === "all" ? everywhere(me, "operator") : v !== "room" || roomed(me, "operator")));
  // What it is for is asked and not taken for granted: by one press all alerts were off for two hours.
  const [start] = useState<Form>(() => was ? {
    scope: scopeOf(was) ?? "", rooms: was.room_ids?.length ? was.room_ids : was.room_id ? [was.room_id] : [], racks: was.rack_ids?.length ? was.rack_ids : was.rack_id ? [was.rack_id] : [],
    devices: was.device_ids?.length ? was.device_ids.map((id) => ({ id, name: was.targets?.find((x) => x.scope === "device" && x.id === id)?.name ?? `#${id}` })) : was.device_id ? [{ id: was.device_id, name: was.name }] : [],
    later: true, start: wallOf(new Date(was.starts_at!), tz), length: "set", end: wallOf(new Date(was.ends_at), tz), weekly: !!was.weekdays?.length, days: was.weekdays ?? [], reason: was.reason ?? "",
  } : ({
    scope: about?.scope ?? "", rooms: [], racks: [], devices: [], later: false, start: "", length: "120", end: "", weekly: false, days: [], reason: "",
  }));
  const [f, setF] = useState(start);
  const set = (v: Partial<Form>) => setF((x) => ({ ...x, ...v }));
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")), enabled: !about });
  const racks = useQuery({ queryKey: ["racks"], queryFn: () => call(api.GET("/racks")), enabled: !about && f.scope === "rack" });
  // Tomorrow at 18:00, as what a time may look like.
  const example = `${wallOf(new Date(Date.now() + 86_400_000), tz).slice(0, 10)} 18:00`;
  const now = new Date();
  const from = f.later ? readTime(f.start, tz, now) : now;
  const till = !from ? null : f.length === "set" ? readTime(f.end, tz, from) : new Date(from.getTime() + Number(f.length) * 60_000);
  const order = !!from && !!till && till <= from;
  const picked = about ? [about.id] : f.scope === "room" ? f.rooms : f.scope === "rack" ? f.racks : f.scope === "device" ? f.devices.map((d) => d.id) : [];
  // Every week it is a day long at most: the next one would begin before it is over.
  const long = f.weekly && !!from && !!till && till.getTime() - from.getTime() > 86_400_000;
  const state = useSave({
    version: was?.version ?? 0,
    run: (version) => {
      const body: S["QuietTimeInput"] = {
        ...(f.scope === "all" ? {} : { [`${f.scope}_ids`]: picked }),
        ...(f.weekly ? { weekdays: f.days } : {}),
        // Left out, it starts by the server's clock and not by this machine's.
        ...(f.later ? { starts_at: from!.toISOString() } : {}),
        ends_at: till!.toISOString(),
        reason: f.reason.trim(),
      };
      return was ? call(api.PUT("/quiet-times/{id}", { params: { path: { id: was.id } }, body, headers: ifMatch(version) })) : call(api.POST("/quiet-times", { body }));
    },
    done: (q) => {
      toast(was ? t("quiet.saved") : f.weekly ? t("quiet.added.weekly", { name: q.name || t("quiet.scope.all"), days: daysText(t, q.weekdays ?? []) }) : t("quiet.added", { name: q.name || t("quiet.scope.all"), at: shortTime(q.ends_at, tz) }));
      for (const k of ["quiet-times", "issues"]) qc.invalidateQueries({ queryKey: [k] });
      onClose();
    },
    words: (field) => (field === "ends_at" ? t("quiet.error.order") : undefined),
  });
  // A time is found wrong once it is left, not while it is typed.
  const [left, setLeft] = useState({ start: false, end: false });
  const wrong = (text: string, at: Date | null, done: boolean) => (done && text.trim() && !at ? t("quiet.error.time", { example }) : undefined);
  const endError = wrong(f.end, from ? till : now, left.end) ?? (f.length === "set" && order && left.end ? t("quiet.error.order") : long ? t("quiet.error.long") : undefined) ?? state.fe("ends_at");
  const zone = t("quiet.zone", { zone: tz, example });
  // When it is over; of one for every week, when the first of it is.
  const ends = !from || !till ? "" : !f.weekly || !f.days.length ? t("quiet.ends", { at: wallOf(till, tz) }) : t("quiet.first", spanOf(...(firstOf(from, till, f.days, tz).map((d) => d.toISOString()) as [string, string]), tz));
  return (
    <EditSheet
      title={t(was ? "quiet.change" : "quiet.title")}
      subtitle={was ? was.name || undefined : about?.name}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={!!f.scope && !!till && !order && !long && (f.scope === "all" || picked.length > 0) && (!f.weekly || f.days.length > 0)}
      creating={!was}
      saveLabel={was ? undefined : t("action.add")}
    >
      {!was && <section className="mb-4 border-b border-line pb-5">{rows}</section>}
      <FormSection title={any ? t("quiet.add") : undefined}>
        <p className="col-span-2 text-ink-2">{t("quiet.body")}</p>
        {!about && (
          <div className="col-span-2">
            <div className="label">{t("quiet.field.scope")}</div>
            <Segmented<Scope | ""> columns={78} label={t("quiet.field.scope")} value={f.scope} onChange={(v) => set({ scope: v })} options={scopes.map((v) => ({ value: v, label: t(`quiet.scope.${v}`) }))} />
            <div className={f.scope === "all" || !f.scope ? "hidden" : "mt-2.5"}>
              {f.scope === "room" && <Several label={t("quiet.scope.room")} value={f.rooms} onChange={(v) => set({ rooms: v })} options={(me ? placesFor(me, "operator", rooms.data?.items ?? []) : []).map((r) => ({ value: r.id, label: r.name, text: r.name, hint: r.site_name }))} />}
              {f.scope === "rack" && <Several label={t("quiet.scope.rack")} value={f.racks} onChange={(v) => set({ racks: v })} options={racksFor(me, racks.data?.items ?? []).map((r) => ({ value: r.id, label: r.name, text: r.name, hint: r.room_name }))} />}
              {f.scope === "device" && (
                <div className="flex flex-col gap-2.5">
                  {/* The field is for the next one, and what was picked stands under it. */}
                  <DevicePicker value={null} name="" onChange={(id, n) => id && !f.devices.some((d) => d.id === id) && set({ devices: [...f.devices, { id, name: n }] })} placeholder={t("quiet.pick.device")} />
                  <Picked list={f.devices.map((d) => ({ value: d.id, label: d.name }))} onRemove={(id) => set({ devices: f.devices.filter((d) => d.id !== id) })} />
                </div>
              )}
            </div>
          </div>
        )}
        <div className="col-span-2">
          <div className="label">{t("quiet.field.start")}</div>
          <Segmented columns={78} label={t("quiet.field.start")} value={f.later ? "set" : "now"} onChange={(v) => set({ later: v === "set" })} options={[{ value: "now", label: t("quiet.start.now") }, { value: "set", label: t("quiet.set") }]} />
          {f.later && (
            <Field className="mt-2.5" label={<span className="sr-only">{t("quiet.field.start")}</span>} hint={zone} error={wrong(f.start, from, left.start) ?? state.fe("starts_at")}>
              {(id) => <MomentField id={id} autoFocus placeholder={example} value={f.start} invalid={!!wrong(f.start, from, left.start)} onChange={(v) => set({ start: v })} onLeave={() => setLeft((x) => ({ ...x, start: true }))} />}
            </Field>
          )}
        </div>
        <div className="col-span-2">
          <div className="label">{t("quiet.field.end")}</div>
          <Segmented<string> columns={78} label={t("quiet.field.end")} value={f.length} onChange={(v) => set({ length: v })} options={[...lengths, "set"].map((v) => ({ value: v, label: t(v === "set" ? "quiet.set" : `quiet.${v}`) }))} />
          {f.length === "set" ? (
            <Field className="mt-2.5" label={<span className="sr-only">{t("quiet.field.end")}</span>} hint={till && !order ? ends : zone} error={endError}>
              {(id) => <MomentField id={id} autoFocus after={f.later ? f.start : wallOf(now, tz)} placeholder={example} value={f.end} invalid={!!endError} onChange={(v) => set({ end: v })} onLeave={() => setLeft((x) => ({ ...x, end: true }))} />}
            </Field>
          ) : (
            <div className="hint">{ends}</div>
          )}
        </div>
        <div className="col-span-2">
          <div className="label">{t("quiet.field.weekly")}</div>
          <Segmented columns={78} label={t("quiet.field.weekly")} value={f.weekly ? "weekly" : "once"} onChange={(v) => set({ weekly: v === "weekly", days: f.days.length || !from ? f.days : [dayOf(from, tz)] })} options={(["once", "weekly"] as const).map((v) => ({ value: v, label: t(`quiet.${v}`) }))} />
          {f.weekly && (
            <div className="mt-2.5">
              <Days label={t("alerts.when.days")} value={f.days} onChange={(days) => set({ days })} />
            </div>
          )}
        </div>
        <Field label={t("quiet.field.reason")} optional className="col-span-2">
          {(id) => <input id={id} className="field" maxLength={500} value={f.reason} onChange={(e) => set({ reason: e.target.value })} />}
        </Field>
      </FormSection>
      {!about && !was && (
        <FormSection title={t("calendar.title")}>
          <div className="col-span-2">
            <QuietCalendar />
          </div>
        </FormSection>
      )}
    </EditSheet>
  );
}
