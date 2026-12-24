// The limits of one room or one device in place of the usual ones: a server whose work fills its memory has a limit of its
// own, and the others keep theirs. What is left empty is as the room, or the settings, have it.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api, call, ifMatch, type S } from "../api/client";
import { useT } from "../i18n";
import { ErrorNote } from "./Bits";
import { EditSheet, useSave } from "./EditSheet";
import { HealthDot } from "./Health";
import { Sheet, useToast } from "./Layer";

export type LimitsOf = { scope: "rooms" | "devices"; id: number; name: string; kind?: string };

// The limits, a warning beside its critical one, and the kinds of device that have such a reading.
const rows: { name: string; keys: string[]; unit: "percent" | "celsius"; kinds: string[] }[] = [
  { name: "disk", keys: ["disk_warning_percent", "disk_critical_percent"], unit: "percent", kinds: ["server", "storage", "other"] },
  { name: "memory", keys: ["memory_warning_percent"], unit: "percent", kinds: ["server", "storage", "other"] },
  { name: "inlet", keys: ["inlet_warning_c", "inlet_critical_c"], unit: "celsius", kinds: ["server", "storage", "switch", "other"] },
  { name: "gpu", keys: ["gpu_warning_c", "gpu_critical_c"], unit: "celsius", kinds: ["server", "other"] },
  { name: "ups", keys: ["ups_warning_percent", "ups_critical_percent"], unit: "percent", kinds: ["ups"] },
  { name: "bank", keys: ["bank_warning_percent", "bank_critical_percent"], unit: "percent", kinds: ["pdu"] },
];
const rowsFor = (kind?: string) => rows.filter((r) => !kind || r.kinds.includes(kind));
// hasLimits is whether a kind of device has any reading that is held against one.
export const hasLimits = (kind: string) => rowsFor(kind).length > 0;

export const useLimits = (device?: number) => useQuery({ queryKey: ["limits", device ?? 0], queryFn: () => call(api.GET("/limits", { params: { query: { device } } })) });

// useLimit gives the limits that hold for a device, by the settings' names without "health.": its own over those of
// its room and of the settings. One of 0, or one not known yet, is none.
export function useLimit(device: number): (key: string) => number | undefined {
  // From the settings' on, as the list has them.
  const held = Object.assign({}, ...(useLimits(device).data?.items ?? []).map((l) => l.limits)) as Record<string, number>;
  return (key) => held[key] || undefined;
}

export function LimitsSheet({ of, onClose }: { of: LimitsOf; onClose: () => void }) {
  const { t } = useT();
  const list = useLimits(of.scope === "devices" ? of.id : undefined);
  if (!list.data)
    return (
      <Sheet title={t("limits.title")} subtitle={of.name} onClose={onClose}>
        {list.error ? <ErrorNote error={list.error} retry={() => list.refetch()} /> : <p className="text-ink-3">{t("loading")}</p>}
      </Sheet>
    );
  return <Form of={of} list={list.data.items} onClose={onClose} />;
}

function Form({ of, list, onClose }: { of: LimitsOf; list: S["PlaceLimits"][]; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const scope = of.scope === "rooms" ? "room" : "device";
  const mine = list.find((l) => l.scope === scope && l.id === of.id);
  const own = mine?.limits ?? {};
  // What holds where this one says nothing: the settings', and for a device its room's over them.
  const usual = Object.assign({}, ...list.filter((l) => l.scope === "all" || (scope === "device" && l.scope === "room")).map((l) => l.limits)) as Record<string, number>;
  // Every field there is, so that one left empty here and filled by somebody else meanwhile keeps theirs.
  const asForm = (l: Record<string, number>) => Object.fromEntries(rows.flatMap((r) => r.keys).map((k) => [k, k in l ? String(l[k]) : ""]));
  const [start, setStart] = useState<Record<string, string>>(() => asForm(own));
  const [f, setF] = useState(start);
  const typedIn = (v: Record<string, string>) => Object.entries(v).filter(([, x]) => x.trim() !== "");
  const typed = typedIn(f);
  const state = useSave({
    // One with none of its own is at 1.
    version: mine?.version ?? 1,
    form: {
      start,
      value: f,
      set: setF,
      from: (now: S["PlaceLimits"]) => {
        const theirs = asForm(now.limits);
        setStart(theirs);
        return theirs;
      },
    },
    run: (v, held) => call(api.PUT("/limits/{scope}/{id}", { params: { path: { scope: of.scope, id: of.id } }, body: { limits: Object.fromEntries(typedIn(held).map(([k, x]) => [k, Number(x)])) }, headers: ifMatch(v) })),
    done: () => {
      toast(t("limits.saved", { name: of.name }));
      for (const k of ["limits", "issues", "device", "devices"]) qc.invalidateQueries({ queryKey: [k] });
      onClose();
    },
    words: (field) => (field.startsWith("limits.") ? t("limits.error") : undefined),
  });
  const trim = (v: Record<string, string>) => JSON.stringify(typedIn(v).sort());
  return (
    <EditSheet title={t("limits.title")} subtitle={of.name} onClose={onClose} dirty={trim(f) !== trim(start)} state={state} canSave={trim(f) !== trim(start) && typed.every(([, v]) => Number.isFinite(Number(v)) && Number(v) >= 0)}>
      <p className="mb-5 text-ink-2">{t("limits.hint")}</p>
      {/* A table: each reading by its name, with its two fields in the columns they share. */}
      <div className="grid grid-cols-[minmax(0,1fr)_84px_84px] gap-x-3 gap-y-3 sm:grid-cols-[minmax(0,1fr)_128px_128px] sm:gap-x-4">
        <span />
        {(["warning", "critical"] as const).map((l) => (
          <span key={l} className="label !mb-0 flex items-center gap-2">
            <HealthDot state={l} /> {t(`health.${l}`)}
          </span>
        ))}
        {rowsFor(of.kind).map((r) => {
          const wrong = r.keys.map((k) => state.fe(`limits.${k}`)).find(Boolean);
          return (
            <div key={r.name} className="col-span-full grid grid-cols-subgrid items-center">
              <span className="min-w-0 text-ink">{t(`limits.${r.name}`)}</span>
              {r.keys.map((k) => (
                <div key={k} className="with-unit">
                  <input className="field mono" inputMode="numeric" autoComplete="off" aria-label={`${t(`limits.${r.name}`)}, ${t(k.includes("critical") ? "health.critical" : "health.warning")}`} placeholder={usual[k] ? String(usual[k]) : t("limits.none")} value={f[k] ?? ""} onChange={(e) => setF({ ...f, [k]: e.target.value })} aria-invalid={!!state.fe(`limits.${k}`)} />
                  <span className="unit">{t(`settings.unit.${r.unit}`)}</span>
                </div>
              ))}
              {wrong && <div className="error-text col-span-full">{wrong}</div>}
            </div>
          );
        })}
      </div>
    </EditSheet>
  );
}
