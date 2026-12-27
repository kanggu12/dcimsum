// Rules give a credential to every device they match, so that a hundred nodes do not each need
// one picked by hand. They are listed in the order they are tried for each way of collecting:
// a device's own choice first, then the rule with the highest priority.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Plus, Trash2 } from "lucide-react";
import { useMemo, useState } from "react";
import { api, call, ifMatch, type S } from "../../api/client";
import { Empty, ErrorNote } from "../../components/Bits";
import { SkeletonRows, useArrive } from "../../components/Skeleton";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Combo, Field, Segmented } from "../../components/Fields";
import { can } from "../../components/Header";
import { Confirm, useToast } from "../../components/Layer";
import { ListBox } from "../../components/ListBox";
import { useT } from "../../i18n";
import { kindsFor, purposes, type Purpose } from "../../lib/creds";
import { type ListQ } from "./Credentials";
import { RulePreview } from "./RulePreview";
import { Sign } from "../../components/Signs";

const matches = ["all", "role", "tag", "room", "name_glob", "cidr"] as const;
type Rule = S["CredentialRule"];

// Aim is a device a new rule is for, from a link on its page: the rule starts as the pattern of
// its name alone, for the way of collecting that had no credential.
export type Aim = { device: number; purpose: Purpose };

export function Rules({
  me,
  list,
  creds,
  adding,
  aim,
  onFirst,
  onAdd,
  onAdded,
}: {
  me: S["Me"];
  list: ListQ<Rule>;
  creds: S["Credential"][];
  adding: boolean;
  aim?: Aim;
  // onFirst adds the credential that a rule needs, while there is none.
  onFirst?: () => void;
  onAdd: () => void;
  onAdded: () => void;
}) {
  const { t } = useT();
  const [editing, setEditing] = useState<Rule | null>(null);
  const admin = can(me, "admin");
  const roles = useQuery({ queryKey: ["roles"], queryFn: () => call(api.GET("/roles")) });
  const items = list.data?.items ?? [];
  const aimed = useQuery({
    queryKey: ["device", aim?.device ?? 0],
    queryFn: () => call(api.GET("/devices/{id}", { params: { path: { id: aim!.device } } })),
    enabled: adding && !!aim,
  });
  // Which rule gives the aimed device a credential now: the new rule starts one priority over
  // it, so that it wins. Started at 0, a rule made from a device's page lost to a broader rule
  // that already matched, and changed nothing.
  const aimedCreds = useQuery({
    queryKey: ["device-credentials", aim?.device ?? 0],
    queryFn: () => call(api.GET("/devices/{id}/credentials", { params: { path: { id: aim!.device } } })),
    enabled: adding && !!aim,
  });
  // The credentials, read here too (the page has them under this key) to know when they are in:
  // a form aimed at a device opened before them had no credential chosen, and kept none.
  const credsQ = useQuery({ queryKey: ["credentials"], queryFn: () => call(api.GET("/credentials")), enabled: adding && !!aim });
  const winning = aim && aimedCreds.data?.items.find((c) => c.purpose === aim.purpose && c.via === "rule");
  const beat = winning ? (items.find((r) => r.id === winning.rule_id)?.priority ?? 0) + 1 : 0;
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")) });
  const names = {
    role: new Map((roles.data?.items ?? []).map((r) => [String(r.id), r.name])),
    room: new Map((rooms.data?.items ?? []).map((r) => [String(r.id), r.name])),
  };
  // The server sends them by purpose and then the order they are tried in; the number is the
  // place within the purpose.
  const order = new Map<number, number>();
  for (const p of purposes) items.filter((r) => r.purpose === p).forEach((r, i) => order.set(r.id, i + 1));
  // The rules fade in where the skeleton stood, the first time they come.
  const arrive = useArrive(!!list.data);
  if (list.error && !list.data) return <ErrorNote error={list.error} retry={() => list.refetch()} />;
  return (
    <>
      <div className="panel overflow-clip">
        <ListBox>
          <table className="table">
            <thead>
              <tr>
                <th>{t("access.col.purpose")}</th>
                <th className="num w-[1%]">{t("access.col.order")}</th>
                <th>
                  {t("access.col.applies")}
                  <span className="sm:hidden">, {t("access.col.credential")}</span>
                </th>
                <th className="hidden sm:table-cell">{t("access.col.credential")}</th>
                <th className="num hidden sm:table-cell">{t("access.col.priority")}</th>
              </tr>
            </thead>
            <tbody className={arrive}>
              {!list.data && <SkeletonRows rows={4} cols={["", { cls: "num", w: 16 }, "", "hidden sm:table-cell", "num hidden sm:table-cell"]} />}
              {items.map((r) => (
                <tr
                  key={r.id}
                  className={admin ? "cursor-default" : ""}
                  onClick={admin ? () => setEditing(r) : undefined}
                  tabIndex={admin ? 0 : undefined}
                  onKeyDown={admin ? (e) => e.key === "Enter" && setEditing(r) : undefined}
                >
                  <td className="text-ink-2">
                    <span className="inline-flex items-center gap-2.5">
                      <Sign of="purpose" kind={r.purpose} />
                      {t(`access.purpose.${r.purpose}`)}
                    </span>
                  </td>
                  <td className="num">{order.get(r.id)}</td>
                  <td className="max-sm:py-1.5">
                    <Applies rule={r} names={names} />
                    {/* On a phone the credential is a line under what it is for: as a column of
                        its own its name was cut at the table's edge. */}
                    <div className="font-medium sm:hidden">{r.credential_name}</div>
                  </td>
                  <td className="hidden font-medium sm:table-cell">{r.credential_name}</td>
                  <td className="num hidden text-ink-2 sm:table-cell">{r.priority ?? 0}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {list.data && items.length === 0 && (
            <Empty
              of="way"
              title={
                <span className="flex flex-col items-center gap-1.5">
                  <span className="text-ink">{t("access.rules.none")}</span>
                  <span className="max-w-[560px] text-balance">{t("access.rules.none.body")}</span>
                </span>
              }
              action={
                admin && (
                  <button className="btn btn-primary" onClick={onFirst ?? onAdd}>
                    <Plus size={14} /> {t(onFirst ? "access.add.credentials" : "access.add.rules")}
                  </button>
                )
              }
            />
          )}
        </ListBox>
      </div>
      {/* A new rule for a device waits for the device's name, which rule gives it a credential
          now, the rules and the credentials, so that it opens filled in. A device that is not
          there opens a rule for a name still to be typed: opened as a rule for every device, one
          press gave the credential to all of them. */}
      {(editing || (adding && (!aim || (!aimed.isPending && !aimedCreds.isPending && !credsQ.isPending && !!list.data)))) && (
        <RuleForm
          rule={editing ?? undefined}
          aim={!editing && aim ? { purpose: aim.purpose, name: aimed.data?.name ?? "", priority: beat } : undefined}
          creds={creds}
          roles={roles.data?.items ?? []}
          rooms={rooms.data?.items ?? []}
          onClose={() => {
            setEditing(null);
            onAdded();
          }}
        />
      )}
    </>
  );
}

// Applies says which devices a rule matches, in words, with the value in mono.
function Applies({ rule, names }: { rule: Rule; names: { role: Map<string, string>; room: Map<string, string> } }) {
  const { t } = useT();
  if (rule.match === "all") return <span>{t("access.match.all")}</span>;
  const v = rule.value ?? "";
  const value = rule.match === "role" ? names.role.get(v) ?? v : rule.match === "room" ? names.room.get(v) ?? v : v;
  const mono = rule.match === "tag" || rule.match === "name_glob" || rule.match === "cidr";
  return (
    <span className="inline-flex items-baseline gap-1.5">
      <span className="text-ink-3">{t(`access.match.${rule.match}`)}</span>
      <span className={mono ? "mono" : ""}>{value}</span>
    </span>
  );
}

type In = S["CredentialRuleInput"];

// ruleShape is what the form holds of a rule, or of a new one.
const ruleShape = (rule?: Rule): In => ({ purpose: rule?.purpose ?? "ssh", match: rule?.match ?? "all", value: rule?.value ?? "", credential_id: rule?.credential_id ?? 0, priority: rule?.priority ?? 0 });

// globQuote writes a name as a pattern that matches only it: the server's patterns give * ? [
// and \ a meaning, and a backslash before each takes it away.
const globQuote = (name: string) => name.replace(/[*?[\\]/g, "\\$&");

function RuleForm({
  rule,
  aim,
  creds,
  roles,
  rooms,
  onClose,
}: {
  rule?: Rule;
  aim?: { purpose: Purpose; name: string; priority: number };
  creds: S["Credential"][];
  roles: S["DeviceRole"][];
  rooms: S["Room"][];
  onClose: () => void;
}) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const start = useMemo<In>(() => {
    if (aim) {
      // Aimed at one device: its name as the pattern, and the one credential that fits when
      // there is only one.
      const fit = creds.filter((c) => kindsFor[aim.purpose].includes(c.kind));
      return { purpose: aim.purpose, match: "name_glob", value: globQuote(aim.name), credential_id: fit.length === 1 ? fit[0]!.id : 0, priority: aim.priority };
    }
    return ruleShape(rule);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [rule]);
  const [f, setF] = useState<In>(start);
  const [deleting, setDeleting] = useState(false);
  const set = <K extends keyof In>(k: K, v: In[K]) => setF((x) => ({ ...x, [k]: v }));
  // Only credentials that can do the rule's job are offered: a BMC password for SSH would fail
  // at every collection.
  const fit = creds.filter((c) => kindsFor[f.purpose].includes(c.kind));
  const state = useSave({
    version: rule?.version,
    form: { start, value: f, set: setF, from: ruleShape, of: [["purpose", "match", "value", "credential_id"]] },
    run: (version, f) => {
      const body = { ...f, value: f.match === "all" ? "" : (f.value ?? "").trim() };
      return rule ? call(api.PUT("/credential-rules/{id}", { params: { path: { id: rule.id } }, body, headers: ifMatch(version) })) : call(api.POST("/credential-rules", { body }));
    },
    done: () => {
      toast(rule ? t("access.rule.saved") : t("access.rule.created"));
      qc.invalidateQueries({ queryKey: ["credential-rules"] });
      onClose();
    },
    words: (field) => (field === "value" ? t(`access.error.value.${f.match}`) : undefined),
  });
  const fe = state.fe;
  const valueField = () => {
    if (f.match === "all") return null;
    if (f.match === "role" || f.match === "room") {
      const opts = (f.match === "role" ? roles : rooms).map((x) => ({ value: String(x.id), label: x.name }));
      return (
        <Field label={t(`access.match.${f.match}`)} error={fe("value")} className="col-span-2">
          {(id) => <Combo id={id} value={f.value ?? ""} onChange={(v) => set("value", v)} options={opts} placeholder={t("access.pick")} invalid={!!fe("value")} />}
        </Field>
      );
    }
    const placeholder = f.match === "cidr" ? "10.0.0.0/24" : f.match === "name_glob" ? "gpu*" : "gpu";
    return (
      <Field label={t(`access.match.${f.match}`)} hint={f.match === "name_glob" ? t("access.glob.hint") : undefined} error={fe("value")} className="col-span-2">
        {(id) => <input id={id} className="field mono" spellCheck={false} placeholder={placeholder} value={f.value ?? ""} onChange={(e) => set("value", e.target.value)} aria-invalid={!!fe("value")} />}
      </Field>
    );
  };
  return (
    <EditSheet
      title={rule ? t("access.rule.title", { purpose: t(`access.purpose.${rule.purpose}`) }) : t("access.add.rules")}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={f.credential_id > 0 && fit.some((c) => c.id === f.credential_id) && (f.match === "all" || (f.value ?? "").trim() !== "")}
      creating={!rule}
      footerStart={
        rule && (
          <button className="btn btn-quiet btn-danger" onClick={() => setDeleting(true)}>
            <Trash2 size={14} /> {t("action.delete")}
          </button>
        )
      }
    >
      <FormSection>
        <Field label={t("access.col.purpose")} className="col-span-2">
          {() => <Segmented value={f.purpose} onChange={(v) => set("purpose", v)} options={purposes.map((p) => ({ value: p, label: t(`access.purpose.${p}`) }))} />}
        </Field>
        <Field label={t("access.col.applies")} className="col-span-2">
          {(id) => <Combo id={id} value={f.match} onChange={(v) => setF((x) => ({ ...x, match: v, value: "" }))} options={matches.map((m) => ({ value: m, label: t(`access.match.${m}.long`) }))} />}
        </Field>
        {valueField()}
        <Field label={t("access.col.credential")} hint={fit.length === 0 ? t("access.no_fit", { purpose: t(`access.purpose.${f.purpose}`) }) : undefined} className="col-span-2">
          {(id) => (
            <Combo
              id={id}
              value={fit.some((c) => c.id === f.credential_id) ? f.credential_id : 0}
              onChange={(v) => set("credential_id", v)}
              placeholder={t("access.pick")}
              options={fit.map((c) => ({ value: c.id, label: c.name, text: c.name, hint: c.username }))}
            />
          )}
        </Field>
        <Field label={t("access.col.priority")} hint={t("access.priority.hint")} className="col-span-2">
          {(id) => <input id={id} className="field w-[120px]" type="number" value={f.priority ?? 0} onChange={(e) => set("priority", Number(e.target.value) || 0)} />}
        </Field>
      </FormSection>
      <RulePreview id={rule?.id} rule={f} saved={JSON.stringify(f) === JSON.stringify(start)} />
      {deleting && rule && (
        <Confirm
          title={t("access.rule.delete.title")}
          body={t("access.rule.delete.body")}
          action={t("action.delete")}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await call(api.DELETE("/credential-rules/{id}", { params: { path: { id: rule.id } }, headers: ifMatch(rule.version) }));
            toast(t("access.rule.deleted"));
            qc.invalidateQueries({ queryKey: ["credential-rules"] });
            onClose();
          }}
        />
      )}
    </EditSheet>
  );
}
