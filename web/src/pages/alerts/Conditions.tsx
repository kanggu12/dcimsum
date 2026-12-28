// The conditions of a channel: each is a line that says itself in words, and opens to what it is made of. What is not
// used takes no room but its line.
import { ChevronDown, Plus, X } from "lucide-react";
import { useId, useState, type ReactNode } from "react";
import { ClockField } from "../../components/Calendar";
import { Combo, Segmented, TagInput, type Option } from "../../components/Fields";
import { Days, Several } from "../../components/Several";
import { useT } from "../../i18n";
import { faultName, groups as allGroups } from "../../lib/health";
import { kinds } from "../../lib/kinds";
import { fields, isById, isClock, isSet, tells, type Cond, type Form, type Hours, type Tells } from "./form";
import { hoursText, whatText, whereText, type Names } from "./words";

// Line is a name at the left and what is chosen beside it, so that the lines read as a sentence.
// The name is as high as the first line of the field. under is what opens below, which on a phone has the whole width.
export function Line({ label, children, hint, under }: { label: string; children: ReactNode; hint?: ReactNode; under?: ReactNode }) {
  return (
    <div className="grid grid-cols-[76px_minmax(0,1fr)] gap-x-3 sm:grid-cols-[108px_minmax(0,1fr)]">
      <div className="pt-[5px] leading-5 text-ink-2 pointer-coarse:pt-2.5">{label}</div>
      <div className="min-w-0">
        {children}
        {hint && <div className="hint">{hint}</div>}
      </div>
      {under && <div className="col-span-2 min-w-0 sm:col-span-1 sm:col-start-2">{under}</div>}
    </div>
  );
}

// Fold is a line whose words open to its parts.
export function Fold({ label, words, error, children, start = false }: { label: string; words: string; error?: string; children: ReactNode; start?: boolean }) {
  const [open, setOpen] = useState(start);
  const id = useId();
  return (
    <Line
      label={label}
      under={
        open && (
          <div id={id} className="flex flex-col gap-3 pt-3 pb-1">
            {children}
          </div>
        )
      }
    >
      <button type="button" className="field flex h-auto min-h-[30px] items-center gap-2 py-1 text-left pointer-coarse:min-h-10" aria-expanded={open} aria-controls={id} aria-label={`${label}: ${words}`} aria-invalid={error ? true : undefined} onClick={() => setOpen(!open)}>
        <span className="min-w-0 flex-1 leading-5 [overflow-wrap:anywhere]">{words}</span>
        <ChevronDown size={14} className="drop-sign" />
      </button>
      {error && <div className="error-text">{error}</div>}
    </Line>
  );
}

// Tick is a box with its word.
function Tick({ checked, half, onChange, label, strong }: { checked: boolean; half?: boolean; onChange: () => void; label: string; strong?: boolean }) {
  return (
    <label className="flex min-h-7 cursor-pointer items-center gap-2 py-0.5">
      <input type="checkbox" className="check shrink-0" checked={checked} ref={(e) => void (e && (e.indeterminate = !!half && !checked))} onChange={onChange} />
      <span className={`min-w-0 break-words ${strong ? "font-medium" : ""}`}>{label}</span>
    </label>
  );
}

// Kinds are the kinds of issue, by group: a whole group at one press, or some of it once it is opened. A group that is
// picked takes in what joins it later; picked to its last kind one by one it is the same group.
export function Kinds({ label, groups, codes, onChange }: { label: string; groups: string[]; codes: string[]; onChange: (groups: string[], codes: string[]) => void }) {
  const { t } = useT();
  const [open, setOpen] = useState<string[]>(() => allGroups.filter((g) => g.codes.some((c) => codes.includes(c))).map((g) => g.name));
  return (
    <div role="group" aria-label={label} className="flex flex-col">
      {allGroups.map((g) => {
        const whole = groups.includes(g.name);
        const some = g.codes.filter((c) => codes.includes(c));
        const shown = open.includes(g.name);
        const rest = codes.filter((c) => !g.codes.includes(c));
        const others = groups.filter((x) => x !== g.name);
        return (
          <div key={g.name} className="border-b border-line-soft last:border-b-0">
            <div className="flex items-center gap-3">
              <span className="min-w-0 flex-1">
                <Tick strong checked={whole} half={some.length > 0} onChange={() => onChange(whole ? others : [...others, g.name], rest)} label={t(`issue.group.${g.name}`)} />
              </span>
              <button type="button" className="btn btn-quiet btn-sm" aria-expanded={shown} aria-label={`${t(`issue.group.${g.name}`)}, ${t("alerts.kinds.each")}`} onClick={() => setOpen(shown ? open.filter((x) => x !== g.name) : [...open, g.name])}>
                {whole ? t("alerts.kinds.n", { n: g.codes.length }) : some.length ? t("alerts.kinds.of", { n: some.length, all: g.codes.length }) : t("alerts.kinds.n", { n: g.codes.length })}
                <ChevronDown size={14} className={`transition-transform duration-150 ${shown ? "rotate-180" : ""}`} />
              </button>
            </div>
            {shown && (
              <div className="grid gap-x-4 pb-2 pl-6 sm:grid-cols-2">
                {g.codes.map((c) => {
                  const on = whole || codes.includes(c);
                  return (
                    <Tick
                      key={c}
                      checked={on}
                      onChange={() => {
                        const now = whole ? g.codes.filter((x) => x !== c) : on ? some.filter((x) => x !== c) : [...some, c];
                        if (now.length === g.codes.length) onChange([...others, g.name], rest);
                        else onChange(others, [...rest, ...now]);
                      }}
                      label={faultName(t, c)}
                    />
                  );
                })}
              </div>
            )}
          </div>
        );
      })}
    </div>
  );
}

// What is what the channel tells of.
export function What({ f, set, start }: { f: Form; set: (v: Partial<Form>) => void; start?: boolean }) {
  const { t } = useT();
  return (
    <Fold label={t("alerts.line.what")} words={whatText(t, f)} start={start}>
      <div className="flex flex-col gap-3 sm:grid sm:grid-cols-[repeat(4,auto)] sm:justify-start sm:gap-x-4">
        <Segmented<Tells>
          columns
          label={t("alerts.line.what")}
          value={f.tells}
          // The kinds of the way before are not kept out of sight, where they would still count.
          onChange={(v) => set({ tells: v, ...(v === "some" ? { butGroups: [], butCodes: [] } : v === "but" ? { groups: [], codes: [] } : { groups: [], codes: [], butGroups: [], butCodes: [] }) })}
          options={tells.map((v) => ({ value: v, label: t(`alerts.tells.${v}`) }))}
        />
        {f.tells !== "passed" && <Segmented columns label={t("alerts.field.level")} value={f.level} onChange={(v) => set({ level: v })} options={(["warning", "critical"] as const).map((v) => ({ value: v, label: t(`alerts.level.${v}`) }))} />}
      </div>
      {f.tells === "some" && <Kinds label={t("alerts.tells.some")} groups={f.groups} codes={f.codes} onChange={(groups, codes) => set({ groups, codes })} />}
      {f.tells === "but" && <Kinds label={t("alerts.tells.but")} groups={f.butGroups} codes={f.butCodes} onChange={(butGroups, butCodes) => set({ butGroups, butCodes })} />}
    </Fold>
  );
}


// Where is by what an issue is of: a line for each condition, all of which have to hold.
export function Where({ where, onChange, names, places }: { where: Cond[]; onChange: (w: Cond[]) => void; names: Names; places: Record<"rooms" | "teams" | "racks" | "roles", Option<number>[]> }) {
  const { t } = useT();
  // What there is to pick by: the fields of its own that an installation has come after those that all have. One is told
  // from another by its name, a custom one by its key.
  const custom = [...(names.custom?.values() ?? [])];
  type Of = Pick<Cond, "field" | "key">;
  const all: Of[] = [...fields.map((field) => ({ field })), ...custom.map((f) => ({ field: "custom" as const, key: f.key }))];
  const idOf = (c: Of) => (c.field === "custom" ? `custom:${c.key}` : c.field);
  const nameOf = (c: Of) => (c.field === "custom" ? (names.custom?.get(c.key ?? "")?.name ?? c.key ?? "") : t(`alerts.where.${c.field}`));
  // The first that is not used yet, each both ways.
  const free = (["", "not"] as const).flatMap((n) => all.map((x) => ({ ...x, not: n === "not" }))).find((x) => !where.some((c) => idOf(c) === idOf(x) && c.not === x.not));
  const put = (at: number, c: Cond) => onChange(where.map((x, i) => (i === at ? c : x)));
  return (
    <Fold label={t("alerts.line.where")} words={whereText(t, where, names)}>
      {where.map((c, at) => {
        const taken = (of: Of, not: boolean) => where.some((x, i) => i !== at && idOf(x) === idOf(of) && x.not === not);
        const offered = all.some((x) => idOf(x) === idOf(c)) ? all : [...all, { field: c.field, key: c.key }];
        const f = c.field === "custom" ? names.custom?.get(c.key ?? "") : undefined;
        const none = { value: "", label: t("alerts.where.custom.empty") };
        return (
          <div key={at} className="flex flex-col gap-2.5 border-b border-line-soft pb-3">
            <div className="flex items-center gap-3">
              <div className="w-[112px] flex-none sm:w-[128px]">
                <Combo<string>
                  label={t("alerts.line.where")}
                  value={idOf(c)}
                  onChange={(v) => {
                    const to = offered.find((x) => idOf(x) === v)!;
                    put(at, { ...to, not: taken(to, c.not) ? !c.not : c.not, ids: [], words: [] });
                  }}
                  options={offered.filter((x) => idOf(x) === idOf(c) || !taken(x, false) || !taken(x, true)).map((x, i, list) => ({ value: idOf(x), label: nameOf(x), rule: x.field === "custom" && list[i - 1]?.field !== "custom" }))}
                />
              </div>
              <span className="min-w-0 flex-1">
                <Segmented label={nameOf(c)} value={c.not ? "not" : "is"} onChange={(v) => !taken(c, v === "not") && put(at, { ...c, not: v === "not" })} options={(["is", "not"] as const).map((v) => ({ value: v, label: t(`alerts.where.pick.${v}`) }))} />
              </span>
              <button type="button" className="btn btn-quiet btn-icon btn-sm" aria-label={t("alerts.where.remove")} title={t("alerts.where.remove")} onClick={() => onChange(where.filter((_, i) => i !== at))}>
                <X size={14} />
              </button>
            </div>
            {isById(c.field) ? (
              <Several label={t(`alerts.where.${c.field}`)} options={places[c.field as "rooms"]} value={c.ids} onChange={(ids) => put(at, { ...c, ids })} />
            ) : c.field === "kinds" ? (
              <Several label={t("alerts.where.kinds")} options={kinds.map((k) => ({ value: k as string, label: t(`kind.${k}`) }))} value={c.words} onChange={(words) => put(at, { ...c, words })} />
            ) : f?.kind === "choice" || f?.kind === "boolean" ? (
              <Several label={f.name} options={[...(f.kind === "boolean" ? [{ value: "true", label: t("yes") }, { value: "false", label: t("no") }] : (f.choices ?? []).map((x) => ({ value: x, label: x }))), none]} value={c.words} onChange={(words) => put(at, { ...c, words })} />
            ) : c.field === "custom" ? (
              // Whole values, which may have commas; one without any is told by its word.
              <TagInput whole value={c.words.map((w) => w || none.label)} onChange={(words) => put(at, { ...c, words: words.map((w) => (w === none.label ? "" : w)) })} />
            ) : (
              <TagInput value={c.words} onChange={(words) => put(at, { ...c, words })} placeholder={c.field === "names" ? "gpu*" : undefined} />
            )}
          </div>
        );
      })}
      {free && (
        <button type="button" className="btn btn-sm self-start" disabled={!where.every(isSet)} onClick={() => onChange([...where, { ...free, ids: [], words: [] }])}>
          <Plus size={14} /> {t("alerts.where.add")}
        </button>
      )}
    </Fold>
  );
}

// When are the hours in which it tells.
export function When({ hours: h, onChange, zone }: { hours: Hours; onChange: (h: Hours) => void; zone: string }) {
  const { t } = useT();
  const set = (v: Partial<Hours>) => onChange({ ...h, ...v });
  const [left, setLeft] = useState(false);
  const wrong = left && (!isClock(h.from) || !isClock(h.to));
  return (
    <Fold label={t("alerts.line.when")} words={hoursText(t, h)} error={wrong ? t("alerts.error.hours") : undefined}>
      {/* Two of the days under them. */}
      <Segmented columns={94} label={t("alerts.line.when")} value={h.always ? "always" : "set"} onChange={(v) => set({ always: v === "always" })} options={(["always", "set"] as const).map((v) => ({ value: v, label: t(`alerts.when.${v}`) }))} />
      {!h.always && (
        <>
          <Days label={t("alerts.when.days")} value={h.days} onChange={(days) => set({ days })} />
          <div className="flex items-center gap-2">
            <ClockField label={t("alerts.when.from")} invalid={left && !isClock(h.from)} placeholder="09:00" value={h.from} onChange={(from) => set({ from })} onLeave={() => setLeft(true)} />
            <span className="text-ink-3">~</span>
            <ClockField label={t("alerts.when.to")} invalid={left && !isClock(h.to)} placeholder="18:00" value={h.to} onChange={(to) => set({ to })} onLeave={() => setLeft(true)} />
            <span className="min-w-0 truncate text-ink-3">{zone}</span>
          </div>
          <div>
            <div className="label">{t("alerts.when.outside")}</div>
            <Segmented columns={94} label={t("alerts.when.outside")} value={h.outside} onChange={(v) => set({ outside: v })} options={(["critical", "none"] as const).map((v) => ({ value: v, label: t(`alerts.outside.pick.${v}`) }))} />
          </div>
        </>
      )}
    </Fold>
  );
}
