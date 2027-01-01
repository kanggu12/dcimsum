// Settings: the installation's settings as a few tiles, each a summary of its values, and a
// sheet at the window's edge to change one tile's worth at a time. A wall of every field at once
// is what this replaces. The tiles come from the server's list of settings, so a setting added
// there shows up here in its group.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useState, type ReactNode } from "react";
import { Link, Route, Routes, useNavigate, useParams } from "react-router";
import { ask } from "../api/ask";
import { api, call, ifMatch, type S } from "../api/client";
import { useMe } from "../api/queries";
import { Backups, BackupState } from "../components/Backups";
import { Fact } from "../components/Emphasis";
import { SecondState } from "../components/Second";
import { Storage, StorageState } from "../components/Storage";
import { ErrorNote, PageHead } from "../components/Bits";
import { SkText, SkeletonTiles, TileColumns, useArrive } from "../components/Skeleton";
import { EditSheet, useSave } from "../components/EditSheet";
import { Combo, Field, Toggle } from "../components/Fields";
import { LimitsSheet, useLimits, type LimitsOf } from "../components/Limits";
import { useToast } from "../components/Layer";
import { formatTime, useT, type Vars } from "../i18n";
import { Sign } from "../components/Signs";
import { daysText } from "../lib/days";
import { RulesSheet } from "./reliability/Rules";
import { daysOf } from "./reliability/words";

type Item = S["SettingValue"];
// The groups in the order a person thinks of them; a group the server adds later comes after.
const order = ["install", "collect", "power", "energy", "console", "health", "reliability", "retention", "backup", "auth"];
const groupOf = (key: string) => key.split(".")[0] ?? key;

export default function Settings({ me }: { me: S["Me"] }) {
  return (
    <Routes>
      <Route index element={<Tiles me={me} />} />
      <Route path=":group" element={<Tiles me={me} />} />
    </Routes>
  );
}

// word is a page word with the server's own text as the fallback, for a setting this page has
// no words for yet.
function useWord() {
  const { t } = useT();
  return (key: string, fallback: string, vars?: Vars) => {
    const w = t(key, vars);
    return w === key ? fallback : w;
  };
}

// unit is what a whole-number setting counts, read from its key.
const unitOf = (key: string) =>
  key.endsWith("_min") ? "min"
  : key.endsWith("_sec") ? "sec"
  : key.endsWith("_days") ? "days"
  : key.endsWith("_hours") ? "hours"
  : key.endsWith("_concurrency") ? "at_once"
  : key.endsWith("_percent") ? "percent"
  : key.endsWith("_c") ? "celsius"
  : key.endsWith(".keep") ? "kept"
  : "";

// show writes a value for people: minutes as hours or days when they divide evenly.
function useShow() {
  const { t } = useT();
  return (s: Item, v: unknown = s.value): string => {
    if (s.type === "bool") return v ? t("settings.on") : t("settings.off");
    if (s.options?.length) return t(`settings.option.${s.key}.${v}`);
    if (s.key === "reliability.target") return `${v}%`;
    if (s.key === "reliability.work_days") return daysText(t, daysOf(String(v)));
    // One that may be left empty, and is.
    if (s.type === "string") return String(v ?? "") || "-";
    const n = Number(v);
    const unit = unitOf(s.key);
    if (unit === "min") {
      // Every 0 minutes is not at all.
      if (n === 0) return t("settings.off");
      if (n % 1440 === 0) return t("settings.n_days", { n: n / 1440 });
      if (n % 60 === 0) return t("settings.n_hours", { n: n / 60 });
      return t("settings.n_min", { n });
    }
    if (unit === "sec") return n > 0 && n % 60 === 0 ? t("settings.n_min", { n: n / 60 }) : t("settings.n_sec", { n });
    if (unit === "hours") return n % 24 === 0 ? t("settings.n_days", { n: n / 24 }) : t("settings.n_hours", { n });
    // 0 days is only offered where it turns the setting off.
    if (unit === "days") return n === 0 ? t("settings.off") : t("settings.n_days", { n });
    if (unit === "at_once") return t("settings.n_at_once", { n });
    if (unit === "percent") return `${n}%`;
    if (unit === "celsius") return `${n} °C`;
    if (unit === "kept") return t("settings.n_kept", { n });
    return String(n);
  };
}

function Tiles({ me }: { me: S["Me"] }) {
  const ctx = useT();
  const { t } = ctx;
  const word = useWord();
  const show = useShow();
  const nav = useNavigate();
  const { group } = useParams();
  // The limits of one place, in the stead of the sheet it was chosen in.
  const [limits, setLimits] = useState<LimitsOf | null>(null);
  const settings = useQuery(ask.settings());
  // The servers on one database, looked at again now and then as one that is gone tells nobody.
  const servers = useQuery({ ...ask.servers(), refetchInterval: 10_000 }).data?.items ?? [];
  const several = servers.length > 1;
  const groups = useMemo(() => {
    const m = new Map<string, Item[]>();
    for (const s of settings.data?.items ?? []) m.set(groupOf(s.key), [...(m.get(groupOf(s.key)) ?? []), s]);
    // In the order of the sheet, where a warning stands beside its critical one.
    // The hours of work are nothing to read while all hours count.
    const counts = (s: Item) => !s.key.startsWith("reliability.work_") || m.get("reliability")?.find((x) => x.key === "reliability.hours")?.value === "work";
    return [...m.entries()].map(([g, items]): [string, Item[]] => [g, inPairs(items).filter(counts)]).sort(([a], [b]) => (order.indexOf(a) + 1 || 99) - (order.indexOf(b) + 1 || 99));
  }, [settings.data]);
  // The tiles fade in where their skeleton stood, when the page had to wait for them.
  const arrive = useArrive(!!settings.data);
  if (settings.error && !settings.data)
    return (
      <>
        <PageHead title={t("settings.title")} />
        <ErrorNote error={settings.error} retry={() => settings.refetch()} />
      </>
    );
  const d = settings.data;
  // Waiting: the title, a block for the line of facts, and a tile for each group and the
  // import, so the page stands as it will.
  if (!d) {
    return (
      <>
        <PageHead title={t("settings.title")} facts={<SkText w={260} />} />
        <SkeletonTiles />
      </>
    );
  }
  const changed = d.items.filter((s) => !s.is_default);
  const last = changed.reduce<string | undefined>((a, s) => (s.updated_at && (!a || s.updated_at > a) ? s.updated_at : a), undefined);
  const open = groups.find(([g]) => g === group);
  // The tiles with how many lines each has, which its height follows from.
  const tiles: { key: string; lines: number; tile: ReactNode }[] = groups.map(([g, items]) => ({
    key: g,
    lines: items.length + (g === "backup" || g === "retention" || g === "auth" ? 1 : 0),
    tile: (
      <Link to={`/settings/${g}`} className="panel group flex flex-1 flex-col px-4 pt-5 pb-[15px] sm:px-5 transition-colors duration-150 hover:border-[var(--line-2)]">
        <div className="mb-3 flex items-center gap-2.5">
          <Sign of="settings" kind={g} size={16} className="transition-colors duration-150 group-hover:text-ink" />
          <h2 className="flex-1">{word(`settings.group.${g}`, g)}</h2>
          <span className="btn btn-sm">{t("action.edit")}</span>
        </div>
        <dl className="grid grid-cols-[1fr_auto] gap-x-4 gap-y-2.5">
          {items.map((s) => (
            <div key={s.key} className="contents">
              {/* A phone has nothing to show a cut name whole with: it takes a second line there. */}
              <dt className="min-w-0 text-ink-2 sm:truncate">{word(`settings.key.${s.key}`, s.key)}</dt>
              <dd className={`text-right whitespace-nowrap ${s.is_default ? "text-ink-2" : "font-semibold text-accent"}`}>{show(s)}</dd>
            </div>
          ))}
          {g === "backup" && <BackupState />}
          {g === "retention" && <StorageState />}
          {g === "auth" && <SecondState />}
        </dl>
      </Link>
    ),
  }));
  if (several) tiles.push({ key: "servers", lines: servers.length, tile: <Servers list={servers} /> });

  return (
    <>
      <PageHead
        title={t("settings.title")}
        facts={
          <>
            <Fact of="settings.changed" with={{ n: changed.length, total: d.items.length }} />
            {last && <span>{t("settings.last_changed", { when: formatTime(ctx, last) })}</span>}
          </>
        }
      />
      {/* Tiles have 20 px all round: the Edit button at the top, the last line's baseline at the foot. */}
      <div className={arrive}>
        <TileColumns tiles={tiles} />
        <Link to="/import" className="panel group mt-4 flex flex-col px-4 pt-5 pb-[15px] sm:px-5 transition-colors duration-150 hover:border-[var(--line-2)]">
          <div className="mb-3 flex items-center gap-2.5">
            <Sign of="settings" kind="import" size={16} className="transition-colors duration-150 group-hover:text-ink" />
            <h2 className="flex-1">{t("settings.group.import")}</h2>
            <span className="btn btn-sm">{t("settings.import.open")}</span>
          </div>
          <p className="text-ink-2">{t("settings.import.body")}</p>
        </Link>
      </div>
      {open && group === "reliability" && <RulesSheet me={me} onClose={() => nav("/settings")} />}
      {open && group !== "reliability" && !limits && <GroupSheet key={open[0]} group={open[0]} items={open[1]} version={d.version} onClose={() => nav("/settings")} onLimits={setLimits} />}
      {limits && <LimitsSheet of={limits} onClose={() => setLimits(null)} />}
    </>
  );
}

// Servers are those at work on the installation's database: which one leads, and which are gone.
function Servers({ list }: { list: S["Server"][] }) {
  const ctx = useT();
  const { t } = ctx;
  // Another version is worth a word, as in the middle of an upgrade; the same one is not.
  const mixed = new Set(list.map((s) => s.version)).size > 1;
  return (
    <section className="panel flex flex-1 flex-col px-4 pt-5 pb-[15px] sm:px-5">
      {/* As tall as the heads of the other tiles, which have a button, so that the headings of a row
          stand on one line. */}
      <div className="mb-3 flex h-[26px] items-center gap-3">
        <h2 className="flex-1">{t("settings.servers")}</h2>
        <span className="text-ink-2">{t("settings.servers.count", { alive: list.filter((s) => s.alive).length, n: list.length })}</span>
      </div>
      <ul className="flex flex-col gap-2.5">
        {list.map((s) => (
          <li key={s.id} className="grid grid-cols-[1fr_auto] items-baseline gap-x-4" title={`${s.address}, ${t("settings.servers.version", { v: s.version })}`}>
            <span className="flex min-w-0 items-baseline gap-2.5">
              <span className={`dot ${!s.alive ? "dot-bad" : s.unreachable ? "dot-warn" : "dot-ok"} shrink-0`} aria-hidden="true" />
              <span className="mono truncate">{s.name}</span>
              {mixed && <span className="shrink-0 text-ink-3">{s.version}</span>}
            </span>
            <span className={`text-right whitespace-nowrap ${s.leads ? "font-medium" : "text-ink-2"}`}>
              {!s.alive ? t("settings.servers.gone", { when: formatTime(ctx, s.seen_at) }) : t(`settings.servers.${s.leads ? "leads" : "works"}${s.unreachable ? ".away" : ""}`)}
            </span>
            {/* What there is to do about it stands under it: the address is the thing to put right. */}
            {s.alive && s.unreachable && <span className="col-span-2 pl-[18px] text-ink-2 [overflow-wrap:anywhere]">{t("settings.servers.unreachable", { address: s.address })}</span>}
          </li>
        ))}
      </ul>
    </section>
  );
}

const zones = () => {
  const list = (Intl as unknown as { supportedValuesOf?: (k: string) => string[] }).supportedValuesOf?.("timeZone") ?? [];
  return ["UTC", ...list.filter((z) => z !== "UTC")].map((z) => ({ value: z, label: z, text: z }));
};

// inPairs puts each warning beside its critical one, those with none after them.
function inPairs(items: Item[]): Item[] {
  const of = (s: Item) => items.find((x) => x !== s && x.key === s.key.replace("_warning_", "_critical_"));
  const pairs = items.flatMap((s) => (s.key.includes("_warning_") && of(s) ? [s, of(s)!] : []));
  return [...pairs, ...items.filter((s) => !pairs.includes(s))];
}

function GroupSheet({ group, items, version, onClose, onLimits }: { group: string; items: Item[]; version: number; onClose: () => void; onLimits: (of: LimitsOf) => void }) {
  const { t } = useT();
  const word = useWord();
  const show = useShow();
  const toast = useToast();
  const qc = useQueryClient();
  const me = useMe().data;
  // What the form was opened with. The settings are read again as soon as somebody else saves some: counted
  // from those, what they had changed was a change of this form, back to what it was.
  const [start, setStart] = useState<Record<string, unknown>>(() => Object.fromEntries(items.map((s) => [s.key, s.value])));
  const [f, setF] = useState(start);
  const zoneOptions = useMemo(zones, []);
  const changes = Object.fromEntries(Object.entries(f).filter(([k, v]) => JSON.stringify(v) !== JSON.stringify(start[k])));
  const byKey = new Map(items.map((s) => [s.key, s]));
  // Limits in minutes read better as hours and days; the others are plain numbers, the unit
  // being beside the field.
  const bound = (s: Item, v: unknown) => (unitOf(s.key) === "min" ? show(s, v) : String(v));
  const state = useSave({
    version,
    form: {
      start,
      value: f,
      set: setF,
      from: (now: S["SettingsView"]) => {
        const theirs = Object.fromEntries(now.items.filter((s) => s.key in start).map((s) => [s.key, s.value]));
        setStart(theirs);
        return theirs;
      },
    },
    run: (v, held) => call(api.PUT("/settings", { body: { values: Object.fromEntries(Object.keys(changes).map((k) => [k, held[k]])) }, headers: ifMatch(v) })),
    done: () => {
      // Asked for a second step from now on, whoever saved it has the page for that at once, which says so itself.
      const asked = changes["auth.second_step"];
      const mine = me?.second_step;
      if (!(asked && asked !== "optional" && mine?.can && !mine.on)) toast(t("settings.saved"));
      qc.invalidateQueries({ queryKey: ["settings"] });
      qc.invalidateQueries({ queryKey: ["info"] });
      onClose();
    },
    // The server names the setting; the limits are in the list it sent, so the words can say them.
    words: (key, code) => {
      const s = byKey.get(key);
      if (!s) return undefined;
      if (code === "limits_crossed") return t("error.limits_crossed");
      if (key === "install.timezone") return t("settings.error.timezone");
      if (key === "install.name") return t("settings.error.name");
      if (key === "backup.time") return t("settings.error.backup_time");
      if (key.startsWith("energy.")) return t(`settings.error.${key}`);
      if (s.type === "integer") return t("settings.error.range", { min: bound(s, s.min ?? 0), max: bound(s, s.max) });
      return undefined;
    },
  });
  const many = items.length > 6 && items.every((s) => s.type === "integer");
  // A number field left empty is not a number; it is held back until it is one.
  const ready = Object.keys(changes).length > 0 && Object.entries(changes).every(([k, v]) => byKey.get(k)?.type !== "integer" || (typeof v === "number" && Number.isFinite(v)));

  const field = (s: Item): ReactNode => {
    const label = word(`settings.key.${s.key}`, s.key);
    const err = state.fe(s.key);
    if (s.type === "bool") {
      return (
        <Field key={s.key} label={label} hint={word(`settings.hint.${s.key}`, s.doc)}>
          {(id) => <Toggle id={id} checked={!!f[s.key]} onChange={(v) => setF({ ...f, [s.key]: v })} />}
        </Field>
      );
    }
    if (s.key === "install.timezone") {
      return (
        <Field key={s.key} label={label} hint={word(`settings.hint.${s.key}`, s.doc)} error={err}>
          {(id) => <Combo id={id} value={String(f[s.key] ?? "")} options={zoneOptions} onChange={(v) => setF({ ...f, [s.key]: v })} invalid={!!err} />}
        </Field>
      );
    }
    if (s.options?.length) {
      const options = s.options.map((v) => ({ value: v, label: show(s, v) }));
      return (
        <Field key={s.key} label={label} hint={word(`settings.hint.${s.key}`, s.doc)} error={err}>
          {(id) => <Combo id={id} value={String(f[s.key] ?? "")} options={options} onChange={(v) => setF({ ...f, [s.key]: v })} invalid={!!err} />}
        </Field>
      );
    }
    if (s.type === "string") {
      return (
        <Field key={s.key} label={label} hint={word(`settings.hint.${s.key}`, s.doc)} error={err}>
          {/* A time of day is as wide as the numbers beside it, the name as wide as the form. */}
          {(id) => <input id={id} className={s.key === "backup.time" || s.key.startsWith("energy.") ? "field mono w-[160px]" : "field"} value={String(f[s.key] ?? "")} onChange={(e) => setF({ ...f, [s.key]: e.target.value })} aria-invalid={!!err} />}
        </Field>
      );
    }
    const unit = unitOf(s.key);
    const v = f[s.key];
    return (
      <Field
        key={s.key}
        label={label}
        hint={t("settings.range", { min: bound(s, s.min ?? 0), max: bound(s, s.max), def: bound(s, s.default) })}
        error={err}
      >
        {(id) => (
          <div className="flex items-center gap-2">
            <div className="with-unit with-word w-[160px]">
              <input
                id={id}
                className="field mono"
                type="number"
                min={s.min ?? 0}
                max={s.max}
                value={typeof v === "number" && Number.isFinite(v) ? v : ""}
                onChange={(e) => setF({ ...f, [s.key]: e.target.value === "" ? NaN : Number(e.target.value) })}
                aria-invalid={!!err}
              />
              {unit && <span className="unit">{t(`settings.unit.${unit}`)}</span>}
            </div>
            {typeof v === "number" && unit === "min" && v >= 60 && <span className="text-ink-3">({show(s, v)})</span>}
          </div>
        )}
      </Field>
    );
  };

  return (
    <EditSheet
      title={word(`settings.group.${group}`, group)}
      onClose={onClose}
      dirty={Object.keys(changes).length > 0}
      state={state}
      canSave={ready}
      width={many ? 640 : undefined}
    >
      <div className={many ? "grid items-start gap-4 sm:grid-cols-2" : "flex flex-col gap-4"}>{items.map(field)}</div>
      {group === "backup" && <Backups />}
      {group === "retention" && <Storage />}
      {group === "health" && <OwnLimits held={Object.keys(changes).length > 0} onOpen={onLimits} />}
    </EditSheet>
  );
}

// OwnLimits are the rooms and devices whose limits are not these, and the way to give a room its own; a device's are on
// its page. held is while something in the form is not saved: another sheet would take it away.
function OwnLimits({ held, onOpen }: { held: boolean; onOpen: (of: LimitsOf) => void }) {
  const { t } = useT();
  const own = (useLimits().data?.items ?? []).filter((l) => l.scope !== "all");
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")) }).data?.items ?? [];
  const rest = rooms.filter((r) => !own.some((l) => l.scope === "room" && l.id === r.id));
  return (
    <section className="mt-5 border-t border-line pt-4">
      <h2 className="mb-1">{t("limits.places")}</h2>
      <p className="mb-3 text-ink-2">{t("limits.places.hint")}</p>
      {own.length > 0 && (
        <ul className="mb-3 border-t border-line-soft">
          {own.map((l) => (
            <li key={`${l.scope}/${l.id}`} className="flex min-h-9 items-center gap-3 border-b border-line-soft py-1">
              <span className="min-w-0 flex-1 truncate">
                <span className="font-medium">{l.name}</span> <span className="text-ink-3">{l.place}</span>
              </span>
              <span className="text-ink-3">{t("limits.n", { n: Object.keys(l.limits).length })}</span>
              <button type="button" className="btn btn-sm" disabled={held} onClick={() => onOpen({ scope: l.scope === "room" ? "rooms" : "devices", id: l.id, name: l.name })}>
                {t("action.edit")}
              </button>
            </li>
          ))}
        </ul>
      )}
      {rest.length > 0 && (
        <div className="sm:max-w-[280px]">
          <Combo<number | null> label={t("limits.add_room")} value={null} placeholder={t("limits.add_room")} disabled={held} onChange={(v) => v && onOpen({ scope: "rooms", id: v, name: rest.find((r) => r.id === v)?.name ?? "" })} options={rest.map((r) => ({ value: r.id, label: r.name, text: r.name, hint: r.site_name }))} />
        </div>
      )}
    </section>
  );
}
