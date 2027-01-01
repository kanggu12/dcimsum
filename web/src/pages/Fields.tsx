// The custom fields: what an installation keeps of its devices and racks beside what there is a field for. An admin says
// here what they are, in which order they stand and what there is to pick; they are filled in with the devices and racks.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ChevronDown, ChevronUp, Plus, Trash2, X } from "lucide-react";
import { useRef, useState } from "react";
import { Link } from "react-router";
import { ask } from "../api/ask";
import { api, call, ifMatch, type S } from "../api/client";
import { Empty, ErrorNote, PageHead, useProblemText } from "../components/Bits";
import { EditSheet, FormSection, useSave } from "../components/EditSheet";
import { Fact } from "../components/Emphasis";
import { Combo, Field } from "../components/Fields";
import { Confirm, useToast } from "../components/Layer";
import { ListBox } from "../components/ListBox";
import { SkText, SkeletonRows, useArrive } from "../components/Skeleton";
import { useT } from "../i18n";
import { mergePicks, type Pick } from "../lib/choices";
import { fieldKinds, isKey, keyOf, type CustomField, type FieldKind, type Target } from "../lib/custom";
import { mergeMine } from "../lib/merge";
import { Sign } from "../components/Signs";

const targets = ["device", "rack"] as const;
type T = (k: string, v?: Record<string, string | number>) => string;

// spread is how many devices and racks there are, in words; empty for none.
function spread(t: T, devices: number, racks: number): string {
  const d = devices > 0 ? t("fields.filled.devices", { n: devices }) : "";
  const r = racks > 0 ? t("fields.filled.racks", { n: racks }) : "";
  return d && r ? t("fields.and", { a: d, b: r }) : d || r;
}

export default function Fields() {
  const { t } = useT();
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  // How many are filled in moves with every device that is saved, so it is asked for with each visit.
  const list = useQuery({ ...ask.fieldsCounted(), staleTime: 2_000 });
  const items = list.data?.items ?? [];
  const arrive = useArrive(!!list.data);
  const [open, setOpen] = useState<CustomField | "new" | null>(null);
  const order = useMutation({
    mutationFn: (ids: number[]) => call(api.POST("/fields/order", { body: { ids } })),
    // Shown in the new order at once; what the server has comes after.
    onMutate: (ids) => qc.setQueryData<typeof list.data>(["fields", "counted"], (d) => d && { ...d, items: ids.map((id) => d.items.find((f) => f.id === id)!).filter(Boolean) }),
    onError: (e) => toast(problem(e), "bad"),
    onSettled: () => qc.invalidateQueries({ queryKey: ["fields"] }),
  });
  const move = (at: number, by: number) => {
    const ids = items.map((f) => f.id);
    [ids[at], ids[at + by]] = [ids[at + by]!, ids[at]!];
    order.mutate(ids);
  };

  return (
    <>
      <PageHead
        title={t("fields.title")}
        facts={list.data ? <Fact of="fields.count" with={{ n: items.length }} /> : !list.error && <SkText w={60} />}
        actions={
          // One primary button on a screen: with no field yet, the empty list's own is the one.
          list.data &&
          items.length > 0 && (
            <button className="btn btn-primary" onClick={() => setOpen("new")}>
              <Plus size={14} /> {t("fields.add")}
            </button>
          )
        }
      />
      {list.error && !list.data ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : (
        <div className="panel overflow-clip">
          <ListBox>
            {(!list.data || items.length > 0) && (
              <table className="table">
                <thead>
                  <tr>
                    <th>{t("fields.col.name")}</th>
                    <th className="hidden lg:table-cell">{t("fields.col.key")}</th>
                    <th>{t("fields.col.kind")}</th>
                    <th className="hidden md:table-cell">{t("fields.col.of")}</th>
                    <th className="hidden sm:table-cell">{t("fields.col.filled")}</th>
                    <th className="w-[92px]">{t("fields.col.order")}</th>
                  </tr>
                </thead>
                <tbody className={arrive}>
                  {!list.data && <SkeletonRows rows={5} cols={["", "hidden lg:table-cell", "", "hidden md:table-cell", "hidden sm:table-cell", ""]} />}
                  {items.map((f, i) => (
                    <tr key={f.id} onClick={() => setOpen(f)} className="cursor-default">
                      <td className="max-w-[38vw] py-1.5 sm:max-w-[190px] lg:max-w-[320px]">
                        <button type="button" className="block max-w-full truncate text-left font-medium hover:underline" aria-label={t("fields.edit", { name: f.name })} onClick={(e) => (e.stopPropagation(), setOpen(f))}>
                          {f.name}
                        </button>
                        {f.description && <span className="block truncate text-xs text-ink-3">{f.description}</span>}
                      </td>
                      <td className="mono hidden lg:table-cell">{f.key}</td>
                      <td className="py-1.5">
                        <span className="inline-flex items-center gap-2.5">
                          <Sign of="field" kind={f.kind} />
                          <span>
                            {t(`custom.kind.${f.kind}`)}
                            {f.unit && <span className="text-ink-3"> {f.unit}</span>}
                          </span>
                        </span>
                        {f.kind === "choice" && <span className="hidden max-w-[224px] truncate pl-6 text-xs text-ink-3 md:block xl:max-w-[344px]">{(f.choices ?? []).slice(0, 4).join(", ")}{(f.choices?.length ?? 0) > 4 ? ` ${t("fields.choices.more", { n: f.choices!.length - 4 })}` : ""}</span>}
                      </td>
                      <td className="hidden text-ink-2 md:table-cell">{f.targets.map((x) => t(`custom.of.${x}`)).join(", ")}</td>
                      {/* Each number is the way to the list of those. */}
                      <td className="hidden sm:table-cell" onClick={(e) => e.stopPropagation()}>
                        <span className="flex gap-x-4">
                          {(f.devices ?? 0) > 0 && (
                            <Link className="hover:underline" to={`/devices?${new URLSearchParams({ field: `${f.key}!=`, cols: f.key })}`}>
                              {t("fields.filled.devices", { n: f.devices! })}
                            </Link>
                          )}
                          {(f.racks ?? 0) > 0 && (
                            <Link className="hover:underline" to={`/racks?${new URLSearchParams({ field: `${f.key}!=`, cols: f.key })}`}>
                              {t("fields.filled.racks", { n: f.racks! })}
                            </Link>
                          )}
                          {!f.devices && !f.racks && <span className="text-ink-3">-</span>}
                        </span>
                      </td>
                      <td className="!py-0" onClick={(e) => e.stopPropagation()}>
                        {/* For a finger they are wider than they look, and stand side by side. */}
                        <span className="flex gap-1.5 max-sm:pointer-coarse:-mx-2 max-sm:pointer-coarse:gap-0">
                          <button type="button" className="btn btn-quiet btn-icon btn-sm" disabled={i === 0 || order.isPending} onClick={() => move(i, -1)} aria-label={t("fields.up", { name: f.name })} title={t("fields.up", { name: f.name })}>
                            <ChevronUp size={14} />
                          </button>
                          <button type="button" className="btn btn-quiet btn-icon btn-sm" disabled={i === items.length - 1 || order.isPending} onClick={() => move(i, 1)} aria-label={t("fields.down", { name: f.name })} title={t("fields.down", { name: f.name })}>
                            <ChevronDown size={14} />
                          </button>
                        </span>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
            {list.data && items.length === 0 && (
              <Empty
                of="labels"
                title={t("fields.none")}
                action={
                  <button className="btn btn-primary" onClick={() => setOpen("new")}>
                    <Plus size={14} /> {t("fields.add")}
                  </button>
                }
              />
            )}
          </ListBox>
        </div>
      )}
      {open && <FieldSheet key={open === "new" ? "new" : open.id} field={open === "new" ? undefined : open} onClose={() => setOpen(null)} />}
    </>
  );
}

// A choice in the form: what it is called there and here, so that one with another name is not taken for a new one.
type Form = { name: string; key: string; typed: boolean; kind: FieldKind; unit: string; description: string; targets: Target[]; picks: Pick[] };

let made = 0;
const pick = (name = "", was = ""): Pick => ({ id: ++made, was, name });

function formOf(f?: S["CustomField"]): Form {
  return {
    name: f?.name ?? "",
    key: f?.key ?? "",
    typed: !!f,
    kind: f?.kind ?? "text",
    unit: f?.unit ?? "",
    description: f?.description ?? "",
    targets: f?.targets ?? ["device"],
    picks: (f?.choices ?? []).map((c) => pick(c, c)),
  };
}

// plain is a form as it is told from another: the ids of its choices are its own.
const plain = (f: Form) => JSON.stringify({ ...f, picks: f.picks.map((p) => [p.was, p.name]) });

function FieldSheet({ field, onClose }: { field?: CustomField; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const [start] = useState(() => formOf(field));
  const [f, setF] = useState(start);
  const [deleting, setDeleting] = useState(false);
  const [losing, setLosing] = useState(false);
  // How often each choice is picked, and whether anything has a value: as it is now, not as the list had it.
  const asked = useQuery({ queryKey: ["fields", "one", field?.id], queryFn: () => call(api.GET("/fields/{id}", { params: { path: { id: field!.id } } })), enabled: !!field, refetchOnMount: "always" });
  // What a visit before this one was told is not it: a choice may have another name since.
  const now = asked.isFetchedAfterMount ? asked.data : undefined;
  const devices = now?.devices ?? field?.devices ?? 0;
  const racks = now?.racks ?? field?.racks ?? 0;
  const used = spread(t, devices, racks);
  const set = (v: Partial<Form>) => setF((x) => ({ ...x, ...v }));
  const choices = f.picks.map((p) => p.name.trim());
  const twice = (at: number) => !!choices[at] && choices.some((c, i) => i !== at && c.toLowerCase() === choices[at]!.toLowerCase());

  // lost are the values that a form takes away from what has them, of those that it began with: one that somebody else
  // added or renamed since is not its to take.
  const uses = now?.uses ?? [];
  const lost = (v: Form) => {
    const kept = new Set(v.picks.filter((p) => p.name.trim()).map((p) => p.was));
    return uses.filter((u) => start.picks.some((p) => p.was === u.value) && !kept.has(u.value));
  };

  const state = useSave<S["CustomField"], Form>({
    version: field?.version,
    form: { start, value: f, set: setF, from: formOf as (c: never) => Form, merge: (was, mine, theirs) => ({ ...mergeMine(was, mine, theirs), picks: mergePicks(was.picks, mine.picks, theirs.picks) }) },
    run: (version, v) => {
      const names = v.picks.map((p) => p.name.trim()).filter(Boolean);
      const body: S["CustomFieldWrite"] = {
        key: v.key,
        name: v.name.trim(),
        kind: v.kind,
        unit: v.kind === "number" ? v.unit.trim() : "",
        description: v.description.trim(),
        targets: v.targets,
        choices: v.kind === "choice" ? names : [],
        renamed: Object.fromEntries(v.picks.filter((p) => p.was && p.name.trim() && p.was !== p.name.trim()).map((p) => [p.was, p.name.trim()])),
      };
      if (!field) return call(api.POST("/fields", { body: { ...body, renamed: undefined } }));
      return call(api.PUT("/fields/{id}", { params: { path: { id: field.id }, query: lost(v).length ? { with_values: true } : {} }, body, headers: ifMatch(version) }));
    },
    done: (r) => {
      // In the list at once: opened again before its new answer came, the form was of the version before, and said that
      // somebody else had changed it.
      for (const key of [["fields"], ["fields", "counted"]]) qc.setQueryData<S["PageCustomField"]>(key, (d) => d && { ...d, items: d.items.map((f) => (f.id === r.id ? { ...f, ...r } : f)) });
      qc.invalidateQueries({ queryKey: ["fields"] });
      if (field) for (const k of ["devices", "device", "racks", "rack", "alert-channels"]) qc.invalidateQueries({ queryKey: [k] });
      toast(field ? t("toast.saved") : t("fields.added", { name: r.name }));
      onClose();
    },
    words: (name, code) => {
      if (name === "key") return t(code === "taken" ? "fields.error.key_taken" : code === "too_many" ? "fields.error.too_many" : "fields.error.key");
      if (name === "name" && code === "taken") return t("fields.error.name_taken");
      if (name.startsWith("choices[")) return t("fields.error.choice");
      if (name === "choices") return t("fields.error.choices");
      if (name === "targets") return t("fields.error.targets");
      return undefined;
    },
  });
  const fe = state.fe;

  // What a save would take away: the values of a choice that is not in the form any more, and of what has the field no
  // more.
  const losses = field
    ? [
        ...targets.filter((x) => start.targets.includes(x) && !f.targets.includes(x)).map((x) => ({ key: x as string, text: t(`fields.loss.target.${x}`, { what: spread(t, x === "device" ? devices : 0, x === "rack" ? racks : 0) }), n: x === "device" ? devices : racks })),
        ...lost(f).map((u) => ({ key: u.value, text: t("fields.loss.choice", { choice: u.value, what: spread(t, u.devices, u.racks) }), n: u.devices + u.racks })),
      ].filter((x) => x.n > 0)
    : [];
  const whole = !!f.name.trim() && isKey(f.key) && f.targets.length > 0 && (f.kind !== "choice" || (choices.some(Boolean) && !choices.some((_, i) => twice(i))));
  const keyWrong = fe("key") ?? (f.key && !isKey(f.key) ? t("fields.error.key") : undefined);
  const save = { ...state, save: async () => (losses.length ? setLosing(true) : state.save()) };

  return (
    <EditSheet
      title={field ? field.name : t("fields.add")}
      onClose={onClose}
      dirty={plain(f) !== plain(start)}
      state={save}
      // Not before it is known what a save would take away.
      canSave={whole && (!field || !!now || asked.isError)}
      creating={!field}
      footerStart={
        field && (
          <button type="button" className="btn btn-quiet btn-danger" onClick={() => setDeleting(true)}>
            <Trash2 size={14} /> {t("action.delete")}
          </button>
        )
      }
    >
      <FormSection>
        <Field label={t("fields.name")} hint={field ? undefined : t("fields.name.hint")} error={fe("name")} className="col-span-2 sm:col-span-1">
          {(id) => <input id={id} className="field" maxLength={100} value={f.name} autoFocus={!field} onChange={(e) => set({ name: e.target.value, ...(f.typed ? {} : { key: keyOf(e.target.value) }) })} aria-invalid={!!fe("name")} />}
        </Field>
        {field ? (
          <Field label={t("fields.key")} className="col-span-2 sm:col-span-1">
            {(id) => (
              <div id={id} className="mono flex min-h-[30px] items-center">
                {field.key}
              </div>
            )}
          </Field>
        ) : (
          <Field label={t("fields.key")} hint={t("fields.key.hint", { key: f.key || "KEY" })} error={keyWrong} className="col-span-2 sm:col-span-1">
            {(id) => <input id={id} className="field mono" maxLength={40} placeholder="cost_center" spellCheck={false} autoComplete="off" value={f.key} onChange={(e) => set({ key: e.target.value, typed: e.target.value !== "" })} aria-invalid={!!keyWrong} />}
          </Field>
        )}
        <Field label={t("fields.kind")} hint={used ? t("fields.kind.fixed", { what: used }) : undefined} error={fe("kind")} className={f.kind === "number" ? "" : "col-span-2 sm:col-span-1"}>
          {(id) => <Combo<FieldKind> id={id} value={f.kind} disabled={!!used} onChange={(kind) => set({ kind, picks: kind === "choice" && !f.picks.length ? [pick(), pick()] : f.picks })} options={fieldKinds.map((k) => ({ value: k, label: t(`custom.kind.${k}`), icon: <Sign of="field" kind={k} /> }))} />}
        </Field>
        {f.kind === "number" && (
          <Field label={t("fields.unit")} optional error={fe("unit")}>
            {(id) => <input id={id} className="field" maxLength={20} placeholder="kW" value={f.unit} onChange={(e) => set({ unit: e.target.value })} />}
          </Field>
        )}
        <div className="col-span-2">
          <div className="label">{t("fields.targets")}</div>
          <div role="group" aria-label={t("fields.targets")} className="flex gap-6">
            {targets.map((x) => (
              <label key={x} className="flex min-h-7 cursor-pointer items-center gap-2">
                <input type="checkbox" className="check" checked={f.targets.includes(x)} onChange={() => set({ targets: targets.filter((y) => (y === x ? !f.targets.includes(y) : f.targets.includes(y))) })} />
                {t(`custom.of.${x}`)}
              </label>
            ))}
          </div>
          {(fe("targets") || f.targets.length === 0) && <div className="error-text">{fe("targets") ?? t("fields.error.targets")}</div>}
        </div>
        <Field label={t("fields.description")} hint={t("fields.description.hint")} optional error={fe("description")} className="col-span-2">
          {(id) => <input id={id} className="field" maxLength={500} value={f.description} onChange={(e) => set({ description: e.target.value })} />}
        </Field>
      </FormSection>
      {f.kind === "choice" && (
        <FormSection title={t("fields.choices")}>
          <Picks picks={f.picks} uses={uses} twice={twice} onChange={(picks) => set({ picks })} error={fe("choices") ?? f.picks.map((_, i) => fe(`choices[${i}]`)).find(Boolean)} />
        </FormSection>
      )}
      {losing && (
        <Confirm
          title={t("fields.loss.title")}
          action={t("fields.loss.yes")}
          onClose={() => setLosing(false)}
          onConfirm={() => state.save()}
          body={
            <>
              <p>{t("fields.loss.body")}</p>
              <ul className="mt-2 text-ink-2">
                {losses.map((x) => (
                  <li key={x.key}>{x.text}</li>
                ))}
              </ul>
            </>
          }
        />
      )}
      {deleting && field && (
        <Confirm
          title={t("fields.delete.title", { name: field.name })}
          body={used ? t("fields.delete.used", { what: used }) : t("fields.delete.unused")}
          action={t("fields.delete")}
          // With values in it the name is typed: they are gone with it.
          name={used ? field.name : undefined}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await call(api.DELETE("/fields/{id}", { params: { path: { id: field.id }, query: { with_values: true } }, headers: ifMatch(now?.version ?? field.version) }));
            qc.invalidateQueries({ queryKey: ["fields"] });
            for (const k of ["devices", "device", "racks", "rack"]) qc.invalidateQueries({ queryKey: [k] });
            toast(t("fields.delete.done", { name: field.name }));
            state.ended.current = true;
            onClose();
          }}
        />
      )}
    </EditSheet>
  );
}

// Picks are the choices of a field, one a line, in their order. A list that is pasted into one goes on into lines of its
// own.
function Picks({ picks, uses, twice, onChange, error }: { picks: Pick[]; uses: S["FieldUse"][]; twice: (at: number) => boolean; onChange: (p: Pick[]) => void; error?: string }) {
  const { t } = useT();
  const box = useRef<HTMLDivElement>(null);
  const focus = (at: number) => requestAnimationFrame(() => box.current?.querySelectorAll<HTMLInputElement>("input")[at]?.focus());
  const counted = picks.some((p) => uses.some((u) => u.value === p.was && u.devices + u.racks > 0));
  const swap = (at: number, by: number) => {
    const next = [...picks];
    [next[at], next[at + by]] = [next[at + by]!, next[at]!];
    onChange(next);
  };
  return (
    <div className="col-span-2">
      {/* The counts are a column of their own, so that the choices are all as wide as each other; on a phone each is under
          its choice. */}
      <div ref={box} className={`flex flex-col gap-x-1.5 gap-y-2.5 sm:grid sm:items-center ${counted ? "sm:grid-cols-[minmax(0,1fr)_auto_auto]" : "sm:grid-cols-[minmax(0,1fr)_auto]"}`}>
        {picks.map((p, i) => {
          const u = uses.find((x) => x.value === p.was);
          const what = u ? spread(t, u.devices, u.racks) : "";
          const name = p.name.trim() || t("fields.choices.n", { n: i + 1 });
          return (
            <div key={p.id} className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-1.5 sm:contents">
              <input
                className="field min-w-0"
                maxLength={100}
                aria-label={t("fields.choices.n", { n: i + 1 })}
                aria-invalid={twice(i) || undefined}
                value={p.name}
                onChange={(e) => onChange(picks.map((x, n) => (n === i ? { ...x, name: e.target.value } : x)))}
                onPaste={(e) => {
                  const lines = e.clipboardData.getData("text").split(/\r?\n/).map((l) => l.trim()).filter(Boolean);
                  if (lines.length < 2) return;
                  e.preventDefault();
                  onChange([...picks.slice(0, i), { ...p, name: lines[0]!.slice(0, 100) }, ...lines.slice(1).map((l) => pick(l.slice(0, 100))), ...picks.slice(i + 1).filter((x) => x.name.trim() || x.was)].slice(0, 200));
                }}
                onKeyDown={(e) => {
                  if (e.key !== "Enter" || e.nativeEvent.isComposing) return;
                  e.preventDefault();
                  if (picks.length < 200) onChange([...picks.slice(0, i + 1), pick(), ...picks.slice(i + 1)]);
                  focus(i + 1);
                }}
              />
              {/* How many it is picked on: what a new name goes to, and what its leaving would take away. */}
              {counted && <span className={`truncate text-xs text-ink-3 max-sm:order-1 max-sm:col-span-2 max-sm:mt-1 sm:max-w-[170px] sm:px-1.5 ${what ? "" : "max-sm:hidden"}`}>{what && t("fields.choices.used", { what })}</span>}
              <span className="flex gap-1.5">
              <button type="button" className="btn btn-quiet btn-icon btn-sm" disabled={i === 0} onClick={() => swap(i, -1)} aria-label={t("fields.choices.up", { name })} title={t("fields.choices.up", { name })}>
                <ChevronUp size={14} />
              </button>
              <button type="button" className="btn btn-quiet btn-icon btn-sm" disabled={i === picks.length - 1} onClick={() => swap(i, 1)} aria-label={t("fields.choices.down", { name })} title={t("fields.choices.down", { name })}>
                <ChevronDown size={14} />
              </button>
              <button type="button" className="btn btn-quiet btn-icon btn-sm" onClick={() => onChange(picks.filter((_, n) => n !== i))} aria-label={t("fields.choices.remove", { name })} title={t("fields.choices.remove", { name })}>
                <X size={14} />
              </button>
              </span>
            </div>
          );
        })}
      </div>
      {error || picks.some((_, i) => twice(i)) ? <div className="error-text">{error ?? t("fields.error.choice")}</div> : <div className="hint">{t("fields.choices.hint")}</div>}
      {picks.length < 200 && (
        <button
          type="button"
          className="btn btn-sm mt-3"
          onClick={() => {
            onChange([...picks, pick()]);
            focus(picks.length);
          }}
        >
          <Plus size={14} /> {t("fields.choices.add")}
        </button>
      )}
    </div>
  );
}
