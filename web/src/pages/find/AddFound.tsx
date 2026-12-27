// Recording the machines ticked as devices, many at once: how they are named, what they all are,
// and under it each with the name, the address and the credential it would get. The list is the
// server's own answer to a dry run, so it says what is in the way before anything is saved. Those
// that could not be added stay in the sheet with the reason; the others are made.
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { ApiError, api, call, type S } from "../../api/client";
import { Status, useProblemText } from "../../components/Bits";
import { useFieldText } from "../../components/EditSheet";
import { Combo, Field, Segmented, TagInput, Toggle, useDebounced } from "../../components/Fields";
import { Sheet, useToast } from "../../components/Layer";
import { composing } from "../../components/listKeys";
import { SkeletonRows } from "../../components/Skeleton";
import { useUnsaved } from "../../components/Unsaved";
import { useWatchJob } from "../../components/Watch";
import { useT } from "../../i18n";
import { idOfMachine, itemOf, type Machine } from "../../lib/found";
import { kinds } from "../../lib/kinds";
import { nameOf } from "../../lib/models";
import { kgText } from "../../lib/weight";
import { KindIcon } from "../../components/KindIcon";

const statuses = ["active", "planned", "staged", "offline", "decommissioning", "failed"] as const;

export function AddFound({ machines, scan, admin, onClose }: { machines: Machine[]; scan: S["Scan"]; admin: boolean; onClose: () => void }) {
  const { t, locale } = useT();
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  const watch = useWatchJob();
  // The machines the sheet was opened with, less those added since.
  const [left, setLeft] = useState(machines);
  // Names typed over the ones worked out, by machine.
  const [typed, setTyped] = useState<Record<number, string>>({});
  const [from, setFrom] = useState<"hostname" | "number">("hostname");
  const [prefix, setPrefix] = useState("node");
  const [start, setStart] = useState("");
  const [digits, setDigits] = useState(2);
  const [kind, setKind] = useState<(typeof kinds)[number]>("server");
  const [status, setStatus] = useState<(typeof statuses)[number]>("active");
  const [role, setRole] = useState<number | null>(null);
  const [tags, setTags] = useState<string[]>([]);
  const [own, setOwn] = useState(true);
  const [collect, setCollect] = useState(true);
  const roles = useQuery({ queryKey: ["roles"], queryFn: () => call(api.GET("/roles")) });

  const wanted: S["AddRequest"] = {
    items: left.map((m) => ({ ...itemOf(m), name: typed[idOfMachine(m)]?.trim() ?? "" })),
    naming: { from, prefix, start: start === "" ? null : Number(start), digits },
    kind,
    status,
    role_id: role,
    tags,
    rules_only: !own,
    collect: admin && collect,
  };
  // Asked again once the typing settles; the rows there are stay meanwhile.
  const asked = useDebounced(JSON.stringify(wanted), 250);
  const preview = useQuery({
    queryKey: ["scan", "add", asked],
    queryFn: () => call(api.POST("/scan/add", { body: { ...(JSON.parse(asked) as S["AddRequest"]), dry_run: true } })),
    enabled: left.length > 0,
    placeholderData: keepPreviousData,
    retry: false,
  });
  // The answer is of the machines in the order they were asked about: after some were added, the
  // old answer has rows of those too, and is not shown beside the fewer.
  const rows = preview.data && preview.data.items.length === left.length ? preview.data.items : undefined;
  const settled = !!rows && !preview.isPlaceholderData && asked === JSON.stringify(wanted);
  const blocked = rows?.filter((r) => r.problems.length > 0).length ?? 0;
  const ready = left.length - blocked;

  const add = useMutation({
    // With the names as they are shown: numbered again by the server, they would move on if
    // someone took one of them meanwhile.
    mutationFn: (names: string[]) => call(api.POST("/scan/add", { body: { ...wanted, items: left.map((m, i) => ({ ...itemOf(m), name: names[i] })) } })),
    onSuccess: (r) => {
      for (const k of ["scan", "devices", "overview", "prefixes", "addresses", "jobs"]) void qc.invalidateQueries({ queryKey: [k] });
      if (r.added > 0) toast(`${t("find.add.done", { n: r.added })}${r.unconfirmed > 0 ? ` ${t("find.wait")}` : ""}`, r.unconfirmed > 0 ? "warn" : "ok");
      if (r.job_id) watch({ job: r.job_id, to: `/jobs/${r.job_id}`, n: r.added });
      const still = left.filter((_, i) => !r.items[i]?.device_id);
      if (still.length === 0) return onClose();
      setLeft(still);
    },
  });
  // The names that were put right by hand are the most of what a slip would take.
  const form = JSON.stringify([typed, from, prefix, start, digits, kind, status, role, tags, own, collect]);
  const [blank] = useState(form);
  const { hold, close, question } = useUnsaved(form !== blank, add.isPending, onClose);
  // What is wrong with all of them (a role that is gone) is an error of the whole answer.
  const refused = [add.error, preview.error].find((e) => e instanceof ApiError) as ApiError | undefined;
  const { fe, stray } = useFieldText(refused ?? null);
  const others = stray();

  const why = (p: S["AddProblem"]) => (p.code === "failed" ? p.message : t(`find.problem.${p.code}`, { name: p.device?.name ?? "" }));
  return (
    <Sheet
      title={t("find.add", { n: left.length })}
      onClose={onClose}
      hold={hold}
      width={760}
      footer={
        <>
          {blocked > 0 && <span className="mr-auto text-warn">{t("find.add.left", { n: blocked })}</span>}
          <button className="btn" onClick={close} disabled={add.isPending}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" disabled={!settled || ready === 0 || add.isPending} onClick={() => rows && add.mutate(rows.map((r) => r.name ?? ""))}>
            {t("find.add", { n: ready })}
          </button>
        </>
      }
    >
      <div className="grid grid-cols-2 gap-x-4 gap-y-4 sm:grid-cols-6">
        <Field label={t("find.add.names")} className="col-span-2 sm:col-span-6">
          {() => (
            <Segmented
              label={t("find.add.names")}
              value={from}
              onChange={(v) => {
                setFrom(v);
                // Names typed over the other way's go with it: they were put right for that one.
                setTyped({});
              }}
              options={(["hostname", "number"] as const).map((v) => ({ value: v, label: t(`find.add.names.${v}`) }))}
            />
          )}
        </Field>
        {from === "number" && (
          <>
            <Field label={t("find.add.prefix")} className="col-span-2">
              {(id) => <input id={id} className="field mono" spellCheck={false} maxLength={90} value={prefix} onChange={(e) => setPrefix(e.target.value)} />}
            </Field>
            <Field label={t("find.add.start")} className="sm:col-span-2">
              {(id) => <input id={id} className="field" type="number" min={0} max={1000000} placeholder={t("find.add.start.next")} value={start} onChange={(e) => setStart(e.target.value)} />}
            </Field>
            <Field label={t("find.add.digits")} className="sm:col-span-2">
              {(id) => <Combo id={id} value={digits} onChange={setDigits} options={[1, 2, 3, 4].map((d) => ({ value: d, label: String(1).padStart(d, "0"), text: String(1).padStart(d, "0") }))} />}
            </Field>
          </>
        )}
        <Field label={t("device.kind")} className="sm:col-span-2" error={fe("kind")}>
          {(id) => <Combo id={id} value={kind} onChange={setKind} options={kinds.map((k) => ({ value: k, label: t(`kind.${k}`), icon: <KindIcon kind={k} plain className="text-ink-3" /> }))} />}
        </Field>
        <Field label={t("device.status")} className="sm:col-span-2" error={fe("status")}>
          {(id) => <Combo id={id} value={status} onChange={setStatus} options={statuses.map((s) => ({ value: s, label: <Status status={s} />, text: t(`status.${s}`) }))} />}
        </Field>
        <Field label={t("device.role")} className="col-span-2" error={fe("role_id")}>
          {(id) => (
            <Combo<number | null>
              id={id}
              value={role}
              onChange={setRole}
              options={[{ value: null, label: t("device.no_role") }, ...(roles.data?.items ?? []).map((r) => ({ value: r.id, label: r.name }))]}
              invalid={!!fe("role_id")}
            />
          )}
        </Field>
        <Field label={t("device.tags")} className="col-span-2 sm:col-span-6" error={fe("tags")} optional>
          {(id) => <TagInput id={id} value={tags} onChange={setTags} placeholder={t("device.tags.hint")} />}
        </Field>
        {/* Which credential a device signs in with is an admin's choice, and nothing is collected
            from an operator's until an admin confirms it. */}
        {admin ? (
          <div className="col-span-2 flex flex-wrap items-center gap-x-8 gap-y-3 sm:col-span-6">
            <Toggle checked={collect} onChange={setCollect} label={t("find.add.collect")} />
            {(scan.ssh_credential_id || scan.bmc_credential_id) && (
              <div className="flex" title={t("find.add.own.hint")}>
                <Toggle checked={own} onChange={setOwn} label={t("find.add.own")} />
              </div>
            )}
          </div>
        ) : (
          <p className="col-span-2 text-ink-2 sm:col-span-6">{t("find.wait")}</p>
        )}
      </div>
      {refused && (others.length > 0 || !refused.problem.fields?.length) && (
        <p className="error-text mt-4" role="alert">
          {others.length > 0 ? others.map((x) => x.text).join(" ") : problem(refused)}
        </p>
      )}
      <div className="-mx-5 mt-5 overflow-x-auto border-t border-line px-2.5">
        <table className="table">
          <thead>
            <tr>
              <th className="sm:w-[46%]">{t("find.add.col.name")}</th>
              <th>{t("find.add.col.address")}</th>
              <th className="hidden sm:table-cell">{t("find.add.col.credential")}</th>
            </tr>
          </thead>
          <tbody>
            {!rows && <SkeletonRows rows={Math.min(8, left.length)} cols={["", "", "hidden sm:table-cell"]} />}
            {rows &&
              left.map((m, i) => {
                const r = rows[i]!;
                const id = idOfMachine(m);
                const bad = r.problems.length > 0;
                return (
                  <tr key={id}>
                    <td className="py-1.5 align-top whitespace-normal pointer-coarse:py-2.5">
                      <input
                        className="field mono"
                        spellCheck={false}
                        maxLength={100}
                        aria-label={t("find.add.col.name")}
                        aria-invalid={r.problems.some((p) => p.field === "name") || undefined}
                        // Emptied, it gets the name worked out for it again.
                        placeholder={r.name}
                        value={typed[id] ?? r.name ?? ""}
                        onChange={(e) => setTyped((x) => ({ ...x, [id]: e.target.value }))}
                        // Enter goes on to the next name. In a sheet it presses the main button,
                        // which added all of them after the first name was typed.
                        data-find=""
                        onKeyDown={(e) => {
                          if (e.key !== "Enter" || composing(e)) return;
                          const next = e.currentTarget.closest("tr")?.nextElementSibling?.querySelector("input");
                          next?.focus();
                          next?.select();
                        }}
                      />
                      {bad && <div className="error-text">{r.problems.map(why).join(" ")}</div>}
                      {/* The model it said it is, with the height and the weight that are known of that. */}
                      {!bad && r.model && (
                        <div className="hint">
                          {[nameOf({ manufacturer: r.manufacturer, model: r.model }), r.height_u != null && `${r.height_u}U`, r.weight_kg != null && `${kgText(locale, r.weight_kg, 2)} kg`].filter(Boolean).join(", ")}
                        </div>
                      )}
                    </td>
                    {/* The lines of the cells stand with the words in the field beside them. */}
                    <td className="mono py-[11px] align-top">
                      {[m.ssh?.address, m.bmc?.address].filter(Boolean).map((a) => (
                        <div key={a}>{a}</div>
                      ))}
                    </td>
                    <td className="hidden py-[11px] align-top sm:table-cell">
                      {m.ssh && <Given c={r.ssh_credential} />}
                      {m.bmc && <Given c={r.bmc_credential} />}
                    </td>
                  </tr>
                );
              })}
          </tbody>
        </table>
      </div>
      {question}
    </Sheet>
  );
}

// Given is the credential one side of a device gets, on the line of that side's address.
function Given({ c }: { c: S["AddCredential"] | null | undefined }) {
  const { t } = useT();
  if (!c) return <div className="text-warn">{t("find.add.no_credential")}</div>;
  return (
    <div>
      {c.name} {c.from === "rule" && <span className="text-ink-3">{t("find.add.by_rule")}</span>}
    </div>
  );
}
