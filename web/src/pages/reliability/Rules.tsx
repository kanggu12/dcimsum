// What the devices are to be there for, and what counts: the settings of the reliability report in the words of what they do,
// and the targets that places have of their own. An admin changes all of it; an operator the targets of their places.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { X } from "lucide-react";
import { useRef, useState } from "react";
import { ask } from "../../api/ask";
import { ApiError, api, call, ifMatch, type S } from "../../api/client";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Combo, Field, Segmented, Toggle } from "../../components/Fields";
import { can } from "../../components/Header";
import { useToast } from "../../components/Layer";
import { Days } from "../../components/Several";
import { SkText } from "../../components/Skeleton";
import { useT } from "../../i18n";
import { mayAt } from "../../lib/where";
import { allowed, daysFor, daysOf, isTarget, isTime, spanText } from "./words";

type Form = Record<string, unknown>;
type Of = { kind: "site" | "room" | "team"; id: number; name: string; hint?: string; may: boolean };

// The targets that are most often agreed on.
const USUAL = ["99", "99.5", "99.9", "99.95", "99.99"];
const own = (kind: string, id: number) => `own:${kind}:${id}`;
const ownOf = (targets: S["ReliabilityTarget"][]): Form => Object.fromEntries(targets.map((x) => [x.site_id ? own("site", x.site_id) : x.room_id ? own("room", x.room_id) : own("team", x.team_id!), String(x.target)]));

export function RulesSheet({ me, onClose }: { me: S["Me"]; onClose: () => void }) {
  const { t } = useT();
  const settings = useQuery(ask.settings()).data;
  const targets = useQuery(ask.reliabilityTargets()).data?.items;
  const sites = useQuery(ask.sites()).data?.items;
  const rooms = useQuery(ask.rooms()).data?.items;
  const teams = useQuery(ask.teams()).data?.items;
  if (!settings || !targets || !sites || !rooms || !teams)
    return (
      <EditSheet title={t("reliability.rules")} onClose={onClose} dirty={false} reads state={waiting} canSave={false}>
        <SkText w={260} />
      </EditSheet>
    );
  const places: Of[] = [
    ...sites.map((x): Of => ({ kind: "site", id: x.id, name: x.name, hint: t("reliability.kind.site"), may: mayAt(me, "operator", { site_id: x.id }) })),
    ...rooms.map((x): Of => ({ kind: "room", id: x.id, name: x.name, hint: x.site_name, may: mayAt(me, "operator", { room_id: x.id, site_id: x.site_id }) })),
    ...teams.map((x): Of => ({ kind: "team", id: x.id, name: x.name, hint: t("reliability.kind.team"), may: mayAt(me, "operator", { team: x }) })),
  ];
  return <Rules me={me} settings={settings} targets={targets} places={places} onClose={onClose} />;
}
const waiting = { busy: false, err: null, conflict: false, save: async () => {}, keepMine: async () => {}, dropConflict: () => {}, fe: () => undefined, stray: () => [], ended: { current: false } };

function Rules({ me, settings, targets, places, onClose }: { me: S["Me"]; settings: S["SettingsView"]; targets: S["ReliabilityTarget"][]; places: Of[]; onClose: () => void }) {
  const { t, locale } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const admin = can(me, "admin");
  const valuesOf = (s: S["SettingsView"]): Form => Object.fromEntries(s.items.filter((x) => x.key.startsWith("reliability.")).map((x) => [x.key, x.value]));
  const [start, setStart] = useState<Form>(() => ({
    ...valuesOf(settings),
    ...ownOf(targets),
  }));
  const [f, setF] = useState(start);
  const set = (changes: Form) => setF((was) => ({ ...was, ...changes }));
  const text = (key: string) => String(f[key] ?? "");
  // A place that is taken out has no target, which is the same as one that never had any.
  const same = (k: string) => JSON.stringify(f[k] ?? "") === JSON.stringify(start[k] ?? "");
  const changed = [...new Set([...Object.keys(f), ...Object.keys(start)])].filter((k) => !same(k));
  // What went through already, where a later one of several was refused: pressed again, the rest goes.
  const sent = useRef(new Set<string>());
  // The targets of places as they were read last: each is one of its own, with no version, so it is looked at before one is
  // changed whether somebody else changed the same.
  const stored = useRef(ownOf(targets));
  const state = useSave({
    version: settings.version,
    form: {
      start,
      value: f,
      set: setF,
      from: (now: S["SettingsView"]) => {
        const places = Object.fromEntries(Object.keys(start).filter((k) => k.startsWith("own:")).map((k) => [k, ""]));
        const theirs = { ...start, ...places, ...valuesOf(now), ...stored.current };
        setStart(theirs);
        return theirs;
      },
    },
    run: async (version, held) => {
      const settled = changed.filter((k) => !k.startsWith("own:"));
      const places = changed.filter((k) => k.startsWith("own:"));
      if (places.length) {
        const was = stored.current;
        const now = ownOf((await call(api.GET("/reliability/targets"))).items);
        stored.current = now;
        if (places.some((k) => (now[k] ?? "") !== (was[k] ?? "") && Number(now[k] || 0) !== Number(held[k] || 0))) {
          // As the server says it of what has a version.
          const current = await call(api.GET("/settings"));
          throw new ApiError(409, { status: 409, title: "", code: "version_conflict", detail: "", current });
        }
      }
      if (settled.length && !sent.current.has("settings")) {
        await call(api.PUT("/settings", { body: { values: Object.fromEntries(settled.map((k) => [k, held[k]])) }, headers: ifMatch(version) }));
        sent.current.add("settings");
      }
      for (const k of places) {
        const mark = `${k}=${held[k] ?? ""}`;
        if (sent.current.has(mark)) continue;
        const [, kind, id] = k.split(":");
        await call(api.PUT("/reliability/targets", { body: { [`${kind}_id`]: Number(id), target: Number(held[k] || 0) } }));
        sent.current.add(mark);
      }
    },
    done: () => {
      toast(t("reliability.rules.saved"));
      for (const key of ["settings", "reliability", "reliability-targets"]) void qc.invalidateQueries({ queryKey: [key] });
      onClose();
    },
    words: (field) => (field.startsWith("reliability.") ? t("reliability.rules.wrong") : undefined),
  });
  const rules = { hours: text("reliability.hours") as "always" | "work", work_days: text("reliability.work_days"), work_from: text("reliability.work_from"), work_to: text("reliability.work_to") };
  const work = rules.hours === "work";
  const target = text("reliability.target");
  const clear = isTime(rules.work_from) && isTime(rules.work_to) && daysOf(rules.work_days).length > 0;
  const lets = (v: string) => (isTarget(v) && (!work || clear) ? t("reliability.rules.lets", { month: spanText(locale, allowed(Number(v), 30, rules)), year: spanText(locale, allowed(Number(v), 365, rules)) }) : "");
  const brief = f["reliability.brief_min"];
  const given = places.filter((p) => text(own(p.kind, p.id)) !== "");
  const free = places.filter((p) => p.may && text(own(p.kind, p.id)) === "");
  const right = isTarget(target) && (!work || clear) && typeof brief === "number" && Number.isInteger(brief) && brief >= 0 && brief <= 1440 && given.every((p) => isTarget(text(own(p.kind, p.id))));
  return (
    <EditSheet title={t("reliability.rules")} onClose={onClose} dirty={changed.length > 0} state={state} creating={false} canSave={right} width={560} reads={!admin && places.every((p) => !p.may)}>
      {admin && (
        <div className="mb-4 flex flex-col gap-5 border-b border-line pb-5">
          <Field label={t("settings.key.reliability.target")} hint={lets(target)} error={state.fe("reliability.target") ?? (target !== "" && !isTarget(target) ? t("reliability.rules.target") : undefined)}>
            {(id) => (
              <div className="flex flex-wrap-reverse items-center gap-x-5 gap-y-2">
                <Percent id={id} value={target} onChange={(v) => set({ "reliability.target": v })} bad={!isTarget(target)} />
                <Segmented label={t("reliability.rules.usual")} value={target} onChange={(v) => set({ "reliability.target": v })} options={USUAL.map((v) => ({ value: v, label: `${v}%` }))} />
              </div>
            )}
          </Field>
          <Field label={t("settings.key.reliability.measure")} hint={t(`reliability.rules.measure.${text("reliability.measure")}`)} error={state.fe("reliability.measure")}>
            {() => <Segmented columns={116} label={t("settings.key.reliability.measure")} value={text("reliability.measure")} onChange={(v) => set({ "reliability.measure": v })} options={["answers", "critical"].map((v) => ({ value: v, label: t(`settings.option.reliability.measure.${v}`) }))} />}
          </Field>
          <Field label={t("settings.key.reliability.hours")} error={state.fe("reliability.hours")}>
            {() => <Segmented columns={116} label={t("settings.key.reliability.hours")} value={rules.hours} onChange={(v) => set({ "reliability.hours": v })} options={["always", "work"].map((v) => ({ value: v as "always" | "work", label: t(`settings.option.reliability.hours.${v}`) }))} />}
          </Field>
          {work && (
            <div className="flex flex-wrap items-start gap-x-5 gap-y-3">
              <div className="basis-[300px] sm:flex-1">
                <span className="label">{t("settings.key.reliability.work_days")}</span>
                {/* As high as the fields beside them. */}
                <div className="[&_.btn]:h-[30px]">
                  <Days label={t("settings.key.reliability.work_days")} value={daysOf(rules.work_days)} onChange={(v) => set({ "reliability.work_days": daysFor(v) })} />
                </div>
              </div>
              <Clock label={t("settings.key.reliability.work_from")} value={rules.work_from} onChange={(v) => set({ "reliability.work_from": v })} />
              <Clock label={t("settings.key.reliability.work_to")} value={rules.work_to} onChange={(v) => set({ "reliability.work_to": v })} />
            </div>
          )}
          <Field label={t("settings.key.reliability.brief_min")} hint={t("settings.hint.reliability.brief_min")} error={state.fe("reliability.brief_min")}>
            {(id) => (
              <div className="with-unit with-word w-[130px]">
                <input id={id} className="field mono" type="number" min={0} max={1440} value={typeof brief === "number" && Number.isFinite(brief) ? brief : ""} onChange={(e) => set({ "reliability.brief_min": e.target.value === "" ? NaN : Number(e.target.value) })} aria-invalid={!!state.fe("reliability.brief_min")} />
                <span className="unit">{t("settings.unit.min")}</span>
              </div>
            )}
          </Field>
          <Field label={t("settings.key.reliability.planned")} hint={t("settings.hint.reliability.planned")}>
            {(id) => <Toggle id={id} checked={!!f["reliability.planned"]} onChange={(v) => set({ "reliability.planned": v })} />}
          </Field>
        </div>
      )}
      <FormSection title={t("reliability.rules.places")}>
        <div className="sm:col-span-2">
          {given.length > 0 ? (
            <ul className="mb-3 border-t border-line-soft">
              {given.map((p) => {
                const key = own(p.kind, p.id);
                const v = text(key);
                return (
                  <li key={key} className="flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-line-soft py-2">
                    <span className="min-w-0 flex-1 basis-[150px] truncate">
                      <span className="font-medium">{p.name}</span> <span className="text-ink-3">{p.hint}</span>
                    </span>
                    <span className="text-xs text-ink-3 max-sm:order-last max-sm:basis-full">{isTarget(v) && (!work || clear) ? t("reliability.rules.lets.month", { month: spanText(locale, allowed(Number(v), 30, rules)) }) : ""}</span>
                    <Percent value={v} label={`${t("reliability.goal")}, ${p.name}`} onChange={(x) => set({ [key]: x })} bad={!isTarget(v)} reads={!p.may} />
                    <button type="button" className="btn btn-quiet btn-icon btn-sm" disabled={!p.may} onClick={() => set({ [key]: "" })} aria-label={`${t("action.clear")}, ${p.name}`} title={t("action.clear")}>
                      <X size={14} />
                    </button>
                  </li>
                );
              })}
            </ul>
          ) : (
            <p className="mb-3 text-ink-2">{t("reliability.rules.places.none")}</p>
          )}
          {free.length > 0 && (
            <div className="sm:max-w-[280px]">
              <Combo<string>
                label={t("reliability.rules.places.add")}
                value=""
                placeholder={t("reliability.rules.places.add")}
                onChange={(v) => v && set({ [`own:${v}`]: isTarget(target) ? target : "99.9" })}
                options={free.map((p, i) => ({ value: `${p.kind}:${p.id}`, label: p.name, text: p.name, hint: p.hint, rule: i > 0 && free[i - 1]!.kind !== p.kind }))}
              />
            </div>
          )}
        </div>
      </FormSection>
    </EditSheet>
  );
}

function Percent({ id, value, onChange, bad, label, reads }: { id?: string; value: string; onChange: (v: string) => void; bad: boolean; label?: string; reads?: boolean }) {
  return (
    <div className="with-unit w-[104px]">
      <input id={id} className="field mono" inputMode="decimal" value={value} readOnly={reads} onChange={(e) => onChange(e.target.value.replace(",", "."))} aria-label={label} aria-invalid={bad} />
      <span className="unit">%</span>
    </div>
  );
}

function Clock({ label, value, onChange }: { label: string; value: string; onChange: (v: string) => void }) {
  return (
    <Field label={label}>
      {(id) => <input id={id} className="field mono !w-[84px]" value={value} placeholder="09:00" onChange={(e) => onChange(e.target.value)} aria-invalid={!isTime(value)} />}
    </Field>
  );
}
