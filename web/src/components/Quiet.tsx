// Quiet times: while one runs, no alert is sent of what it covers (a device, a rack, a room or
// everything), and its issues say so in the lists. The mark in a page's head, the tag beside an
// issue, and the sheet in which they are added and ended.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { BellOff } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../api/client";
import { useT } from "../i18n";
import { covers, nextTurn, quietNow, readTime, shortTime, spanOf, wallOf, type Place } from "../lib/quiet";
import { ErrorNote, useProblemText } from "./Bits";
import { DevicePicker } from "./DevicePicker";
import { EditSheet, FormSection, useSave } from "./EditSheet";
import { Combo, Field, Segmented } from "./Fields";
import { Sheet, useToast } from "./Layer";
import { QuietCalendar } from "./QuietCalendar";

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

type Form = { scope: Scope; room: number; rack: number; device: number | null; deviceName: string; later: boolean; start: string; length: string; end: string; reason: string };

export function QuietSheet({ about, operator, onClose }: { about?: QuietFor; operator: boolean; onClose: () => void }) {
  const { t } = useT();
  const list = useQuiet();
  const items = (list.data?.items ?? []).filter((q) => !about || covers(q, about.place));
  const rows = list.error && !list.data ? <ErrorNote error={list.error} retry={() => list.refetch()} /> : <QuietList items={items} about={about} operator={operator} waiting={!list.data} />;
  if (!operator)
    return (
      <Sheet title={t("quiet.title")} subtitle={about?.name} onClose={onClose}>
        {about ? rows : <section className="border-b border-line pb-5">{rows}</section>}
        {!about && (
          <section className="pt-5">
            <h2 className="mb-3">{t("calendar.title")}</h2>
            <QuietCalendar />
          </section>
        )}
      </Sheet>
    );
  return <QuietForm about={about} rows={rows} any={items.length > 0} onClose={onClose} />;
}

// QuietList is what runs and what is to come, each with a button that ends it.
function QuietList({ items, about, operator, waiting }: { items: S["QuietTime"][]; about?: QuietFor; operator: boolean; waiting: boolean }) {
  const ctx = useT();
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
        const wider = about && about.scope !== q.scope;
        const href = q.device_id ? `/devices/${q.device_id}` : q.rack_id ? `/racks/${q.rack_id}` : q.room_id ? `/plan/${q.room_id}` : undefined;
        return (
          <li key={q.id} className="flex items-start gap-4">
            <div className="min-w-0 flex-1">
              <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                {about ? (
                  wider && <span className="font-medium">{t(`quiet.via.${q.scope}`)}</span>
                ) : href ? (
                  <Link to={href} className="min-w-0 truncate font-medium hover:underline">
                    {q.name}
                  </Link>
                ) : (
                  <span className="font-medium">{t("quiet.scope.all")}</span>
                )}
                {!about && q.place && <span className="text-ink-3">{q.place}</span>}
                <span className={about && !wider ? "font-medium" : ""}>{t("quiet.span", spanOf(q.starts_at!, q.ends_at, tz))}</span>
                {q.state === "coming" && <span className="tag">{t("quiet.coming")}</span>}
              </div>
              <div className="text-ink-2">{[q.reason, q.created_by].filter(Boolean).join(", ")}</div>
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
              <button className="btn btn-sm shrink-0" disabled={end.isPending} onClick={() => end.mutate(q)}>
                {t(q.state === "coming" ? "quiet.drop" : "quiet.end")}
              </button>
            )}
          </li>
        );
      })}
    </ul>
  );
}

const lengths = ["30", "60", "120", "240", "1440"] as const;

function QuietForm({ about, rows, any, onClose }: { about?: QuietFor; rows: React.ReactNode; any: boolean; onClose: () => void }) {
  const { t, tz } = useT();
  const qc = useQueryClient();
  const toast = useToast();
  const [start] = useState<Form>(() => ({
    scope: about?.scope ?? "all", room: 0, rack: 0, device: null, deviceName: "", later: false, start: "", length: "120", end: "", reason: "",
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
  const target = about?.id ?? (f.scope === "room" ? f.room : f.scope === "rack" ? f.rack : f.scope === "device" ? (f.device ?? 0) : 0);
  const name = about?.name ?? (f.scope === "room" ? rooms.data?.items.find((r) => r.id === f.room)?.name : f.scope === "rack" ? racks.data?.items.find((r) => r.id === f.rack)?.name : f.scope === "device" ? f.deviceName : undefined) ?? t("quiet.scope.all");
  const state = useSave({
    run: () =>
      call(
        api.POST("/quiet-times", {
          body: {
            ...(f.scope === "all" ? {} : { [`${f.scope}_id`]: target }),
            // Left out, it starts by the server's clock and not by this machine's.
            ...(f.later ? { starts_at: from!.toISOString() } : {}),
            ends_at: till!.toISOString(),
            reason: f.reason.trim(),
          },
        }),
      ),
    done: (q) => {
      toast(t("quiet.added", { name, at: shortTime(q.ends_at, tz) }));
      for (const k of ["quiet-times", "issues"]) qc.invalidateQueries({ queryKey: [k] });
      onClose();
    },
    words: (field) => (field === "ends_at" ? t("quiet.error.order") : undefined),
  });
  // A time is found wrong once it is left, not while it is typed.
  const [left, setLeft] = useState({ start: false, end: false });
  const wrong = (text: string, at: Date | null, done: boolean) => (done && text.trim() && !at ? t("quiet.error.time", { example }) : undefined);
  const endError = wrong(f.end, from ? till : now, left.end) ?? (f.length === "set" && order && left.end ? t("quiet.error.order") : undefined) ?? state.fe("ends_at");
  const zone = t("quiet.zone", { zone: tz, example });
  return (
    <EditSheet
      title={t("quiet.title")}
      subtitle={about?.name}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={!!till && !order && (f.scope === "all" || target > 0)}
      saveLabel={t("action.add")}
    >
      <section className="mb-5 border-b border-line pb-5">{rows}</section>
      <FormSection title={any ? t("quiet.add") : undefined}>
        <p className="col-span-2 text-ink-2">{t("quiet.body")}</p>
        {!about && (
          <div className="col-span-2">
            <div className="label">{t("quiet.field.scope")}</div>
            <Segmented<Scope> label={t("quiet.field.scope")} value={f.scope} onChange={(v) => set({ scope: v })} options={(["all", "room", "rack", "device"] as const).map((v) => ({ value: v, label: t(`quiet.scope.${v}`) }))} />
            <div className={f.scope === "all" ? "hidden" : "mt-2"}>
              {f.scope === "room" && (
                <Combo label={t("quiet.scope.room")} value={f.room} onChange={(v) => set({ room: v })} placeholder={t("quiet.pick.room")} options={(rooms.data?.items ?? []).map((r) => ({ value: r.id, label: r.name, text: r.name, hint: r.site_name }))} />
              )}
              {f.scope === "rack" && (
                <Combo label={t("quiet.scope.rack")} value={f.rack} onChange={(v) => set({ rack: v })} placeholder={t("quiet.pick.rack")} options={(racks.data?.items ?? []).map((r) => ({ value: r.id, label: r.name, text: r.name, hint: r.room_name }))} />
              )}
              {f.scope === "device" && <DevicePicker value={f.device} name={f.deviceName} onChange={(id, n) => set({ device: id, deviceName: n })} placeholder={t("quiet.pick.device")} />}
            </div>
          </div>
        )}
        <div className="col-span-2">
          <div className="label">{t("quiet.field.start")}</div>
          <Segmented label={t("quiet.field.start")} value={f.later ? "set" : "now"} onChange={(v) => set({ later: v === "set" })} options={[{ value: "now", label: t("quiet.start.now") }, { value: "set", label: t("quiet.set") }]} />
          {f.later && (
            <Field label={<span className="sr-only">{t("quiet.field.start")}</span>} hint={zone} error={wrong(f.start, from, left.start) ?? state.fe("starts_at")}>
              {(id) => <input id={id} className="field mono" autoFocus autoComplete="off" placeholder={example} value={f.start} onChange={(e) => set({ start: e.target.value })} onBlur={() => setLeft((x) => ({ ...x, start: true }))} />}
            </Field>
          )}
        </div>
        <div className="col-span-2">
          <div className="label">{t("quiet.field.end")}</div>
          <Segmented<string> label={t("quiet.field.end")} value={f.length} onChange={(v) => set({ length: v })} options={[...lengths, "set"].map((v) => ({ value: v, label: t(v === "set" ? "quiet.set" : `quiet.${v}`) }))} />
          {f.length === "set" ? (
            <Field label={<span className="sr-only">{t("quiet.field.end")}</span>} hint={till && !order ? t("quiet.ends", { at: wallOf(till, tz) }) : zone} error={endError}>
              {(id) => <input id={id} className="field mono" autoFocus autoComplete="off" placeholder={example} value={f.end} onChange={(e) => set({ end: e.target.value })} onBlur={() => setLeft((x) => ({ ...x, end: true }))} />}
            </Field>
          ) : (
            <div className="hint">{till ? t("quiet.ends", { at: wallOf(till, tz) }) : ""}</div>
          )}
        </div>
        <Field label={t("quiet.field.reason")} optional className="col-span-2">
          {(id) => <input id={id} className="field" maxLength={500} value={f.reason} onChange={(e) => set({ reason: e.target.value })} />}
        </Field>
      </FormSection>
      {!about && (
        <FormSection title={t("calendar.title")}>
          <div className="col-span-2">
            <QuietCalendar />
          </div>
        </FormSection>
      )}
    </EditSheet>
  );
}
