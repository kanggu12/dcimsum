// The fields of the services that are signed in to: Telegram, ntfy, PagerDuty, Jira and ServiceNow, and what the
// tickets of the last two are like. What there is to choose is asked of the service itself, once where it is and who
// asks were typed: when the keyboard leaves them, as a password half typed would be a wrong one each time.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { useRef, useState, type ReactNode } from "react";
import { api, call, type S } from "../../api/client";
import { ApiError } from "../../api/client";
import { ServerWords, useProblemText } from "../../components/Bits";
import { FormSection } from "../../components/EditSheet";
import { Combo, Field, Segmented, TagInput, useDebounced, type Option } from "../../components/Fields";
import { SecretField } from "../../components/SecretField";
import { useT } from "../../i18n";
import { fieldsOf, isCloud, opensTickets, signsIn, withScheme, type Form, type Ticket } from "./form";
import { whyText } from "./words";

type Set = (v: Partial<Form>) => void;
type Choices = S["ChoicesOutputBody"];
type Choice = S["TicketChoice"];
type Fe = (field: string) => string | undefined;

// useChoices asks the service with what is in the form when it was last left. stored is whether the secret that is
// kept goes with the server and the account in it.
export function useChoices(f: Form, id: number | undefined, stored: boolean) {
  const asks = opensTickets(f.kind) || f.kind === "telegram";
  // n counts how often it was left with something else in it: the secret itself is in no key of what was asked.
  const [left, setLeft] = useState<{ f: Form; n: number }>({ f, n: 0 });
  const [find, setFind] = useState("");
  const settled = useDebounced(find, 400);
  // With nothing looked for any more it is all there is again, which is here already.
  const typed = find.trim() && settled.trim();
  const at = left.f;
  const ready = asks && at.kind === f.kind && (left.n > 0 || stored) && signsIn(at, stored);
  // The project and the type are picked from lists: what they lead to is asked at once.
  const { edition, project, type } = f.ticket;
  // One that was refused is not asked again with the same: a few wrong passwords lock an account.
  const refused = useRef(-1);
  const where = { kind: f.kind, server: at.server.trim(), account: at.account.trim(), ...(opensTickets(f.kind) ? { ticket: { ...(f.kind === "jira" ? { edition, project: project.trim() } : {}), type: type.trim() } } : {}), ...(id ? { id } : {}) };
  const q = useQuery({
    queryKey: ["alert-choices", where, left.n, typed],
    queryFn: async () => {
      const r = await call(api.POST("/alert-channels/choices", { params: { query: { find: typed || undefined } }, body: { name: "-", enabled: true, tell_ended: true, ...where, ...(at.secret.trim() ? { secret: at.secret.trim() } : {}) } as S["AlertTryInput"] }));
      if (r.error) refused.current = left.n;
      return r;
    },
    enabled: ready && refused.current !== left.n,
    placeholderData: keepPreviousData,
    staleTime: 5 * 60_000,
    refetchOnWindowFocus: false,
    retry: false,
  });
  const data = ready ? q.data : undefined;
  const same = (g: Form) => (["kind", "server", "account", "secret"] as const).every((k) => at[k] === g[k]) && at.ticket.edition === g.ticket.edition;
  return {
    data: data?.error ? undefined : data,
    failed: data?.error ? data : undefined,
    // Refused before the service was asked: something in a field, or that this server asks nobody.
    error: ready && same(f) && q.error instanceof ApiError ? q.error : undefined,
    asking: ready && q.isFetching && !typed,
    leave: (g: Form) => !same(g) && setLeft((x) => ({ f: g, n: x.n + 1 })),
    find: setFind,
    // finding is whether what is here is only what the words found: with none of it there is still a list to choose from.
    finding: typed !== "",
  };
}
export type Asked = ReturnType<typeof useChoices>;

// Choose is one of what the service has, or a field to type it in where it did not say. Until it was asked it is locked:
// what may stand in it is not known yet.
function Choose({ id, value, onChange, choices, none, label, placeholder, invalid, locked, onFind, finding }: { id: string; value: string; onChange: (value: string, label: string) => void; choices?: Choice[]; none?: string; label?: string; placeholder?: string; invalid?: boolean; locked?: boolean; finding?: boolean; onFind?: (text: string) => void }) {
  if (locked) return <input id={id} className="field" disabled value={label || value} readOnly />;
  if (!choices?.length && !finding) return <input id={id} className="field" autoComplete="off" spellCheck={false} placeholder={placeholder ?? none} value={value} onChange={(e) => onChange(e.target.value, "")} aria-invalid={invalid} />;
  const offered = choices ?? [];
  const options: Option<string>[] = offered.map((c) => ({ value: c.value, label: c.label, text: c.label }));
  // What is stored is shown also when it is not among the first of them.
  if (value && !offered.some((c) => c.value === value)) options.unshift({ value, label: label || value, text: label || value });
  if (none !== undefined) options.unshift({ value: "", label: none, text: none });
  return <Combo id={id} value={value} onChange={(v) => onChange(v, offered.find((c) => c.value === v)?.label ?? "")} options={options} invalid={invalid} placeholder={placeholder} onFind={onFind} />;
}

// Signed says who the secret signs in as, or why it does not.
function Signed({ asked }: { asked: Asked }) {
  const { t } = useT();
  const problem = useProblemText();
  // What is wrong with one field is said under it.
  if (asked.error && !asked.error.problem.fields?.some((f) => ["server", "account", "secret"].includes(f.field)))
    return (
      <p className="col-span-2 flex items-center gap-2" role="status">
        <span className="dot dot-bad" />
        {problem(asked.error)}
      </p>
    );
  if (asked.failed)
    return (
      <div className="col-span-2" role="status">
        <p className="flex items-center gap-2">
          <span className="dot dot-bad" />
          {whyText(t, { error: asked.failed.error, status: asked.failed.status || undefined })}
        </p>
        {asked.failed.detail && <ServerWords text={asked.failed.detail} />}
      </div>
    );
  if (!asked.data && !asked.asking) return null;
  return (
    <p className="col-span-2 flex items-center gap-2 text-ink-2" role="status">
      <span className={`dot ${asked.data ? "dot-ok" : ""}`} />
      {asked.data ? (asked.data.account ? t("alerts.signed", { name: asked.data.account }) : t("alerts.signed.plain")) : t("alerts.signing")}
    </p>
  );
}

const regions = { us: "", eu: "https://events.eu.pagerduty.com" };

export function ServiceFields({ f, set, id, fe, stored, asked }: { f: Form; set: Set; id?: number; fe: Fe; stored: boolean; asked: Asked }) {
  const { t } = useT();
  const ticket = (v: Partial<Ticket>) => set({ ticket: { ...f.ticket, ...v } });
  // When the keyboard leaves them, the service is asked with what is in them.
  const leave = () => asked.leave({ ...f, server: withScheme(f.server) });
  const kept = stored ? t("alerts.unchanged") : "";
  const secret = (label: string, hint: ReactNode, optional = false) => (
    <Field label={label} hint={hint} error={fe("secret")} optional={optional} className="col-span-2">
      {(fid) => <SecretField id={fid} of={{ entity: "alert_channel", id, part: "secret" }} autoComplete="new-password" spellCheck={false} placeholder={kept} value={f.secret} onChange={(v) => set({ secret: v })} aria-invalid={!!fe("secret")} />}
    </Field>
  );
  const server = (label: string, placeholder: string, hint?: ReactNode, optional = false) => (
    <Field label={label} hint={hint} error={fe("server")} optional={optional} className="col-span-2">
      {(fid) => (
        <input
          id={fid}
          className="field mono"
          type="url"
          autoComplete="off"
          spellCheck={false}
          placeholder={placeholder}
          value={f.server}
          // Which Jira it is follows from the address of one in the cloud.
          onChange={(e) => set({ server: e.target.value, ...(f.kind === "jira" && isCloud(e.target.value) ? { ticket: { ...f.ticket, edition: "cloud" } } : {}) })}
          onBlur={() => withScheme(f.server) !== f.server && set({ server: withScheme(f.server) })}
          aria-invalid={!!fe("server")}
        />
      )}
    </Field>
  );
  const account = (label: string, placeholder: string, hint?: ReactNode, optional = false) => (
    <Field label={label} hint={hint} error={fe("account")} optional={optional} className="col-span-2">
      {(fid) => <input id={fid} className="field mono" autoComplete="off" spellCheck={false} placeholder={placeholder} value={f.account} onChange={(e) => set({ account: e.target.value })} aria-invalid={!!fe("account")} />}
    </Field>
  );
  switch (f.kind) {
    case "telegram": {
      const chats = asked.data?.targets;
      return (
        <div className="col-span-2 grid grid-cols-2 gap-4" onBlur={leave}>
          {secret(t("alerts.field.bot_token"), t("alerts.hint.bot_token"))}
          <Signed asked={asked} />
          <Field label={t("alerts.field.chat")} hint={t(asked.data && !chats?.length ? "alerts.hint.chat_none" : "alerts.hint.chat")} error={fe("target")} className="col-span-2">
            {(fid) => <Choose id={fid} value={f.target} label={f.target_name} onChange={(target, target_name) => set({ target, target_name })} choices={chats} placeholder={chats?.length ? t("alerts.where.choose") : "-1001234567890"} invalid={!!fe("target")} />}
          </Field>
        </div>
      );
    }
    case "ntfy":
      return (
        <>
          {server(t("alerts.field.server"), "https://ntfy.sh", t("alerts.hint.ntfy"), true)}
          <Field label={t("alerts.field.topic")} hint={t("alerts.hint.topic")} error={fe("target")} className="col-span-2">
            {(fid) => <input id={fid} className="field mono" autoComplete="off" spellCheck={false} maxLength={64} value={f.target} onChange={(e) => set({ target: e.target.value })} aria-invalid={!!fe("target")} />}
          </Field>
          {secret(t("alerts.field.token"), t("alerts.hint.ntfy_token"), true)}
        </>
      );
    case "pagerduty": {
      const own = f.server && f.server !== regions.eu;
      // The example's is at an address that nobody has.
      const made = /\.example(\.com|\.net|\.org)?$/i.test(f.server);
      return (
        <>
          {secret(t("alerts.field.routing_key"), t("alerts.hint.routing_key"))}
          <Field label={t("alerts.field.region")} error={fe("server")} className="col-span-2">
            {(fid) => <Combo id={fid} value={f.server} onChange={(v) => set({ server: v })} options={[{ value: regions.us, label: t("alerts.region.us") }, { value: regions.eu, label: t("alerts.region.eu") }, ...(own ? [{ value: f.server, label: made ? t("alerts.region.example") : f.server.replace(/^https?:\/\//, "") }] : [])]} />}
          </Field>
        </>
      );
    }
    case "jira": {
      const cloud = f.ticket.edition === "cloud";
      return (
        <div className="col-span-2 grid grid-cols-2 gap-4" onBlur={leave}>
          <div className="col-span-2">
            <Segmented<Ticket["edition"]> label={t("alerts.field.edition")} value={f.ticket.edition} onChange={(edition) => ticket({ edition })} options={(["cloud", "data_center"] as const).map((v) => ({ value: v, label: t(`alerts.edition.${v}`) }))} />
          </div>
          {server(t("alerts.field.server"), cloud ? "https://example.atlassian.net" : "https://jira.example.com")}
          {/* A Data Center takes a token alone; a user that was set some other way stays in sight. */}
          {(cloud || f.account) && account(t(cloud ? "alerts.field.email" : "alerts.field.mail_user"), cloud ? "dcimsum@example.com" : "", undefined)}
          {secret(t(cloud ? "alerts.field.api_token" : "alerts.field.pat"), t(cloud ? "alerts.hint.api_token" : "alerts.hint.pat"))}
          <Signed asked={asked} />
        </div>
      );
    }
    case "servicenow":
      return (
        <div className="col-span-2 grid grid-cols-2 gap-4" onBlur={leave}>
          {server(t("alerts.field.server"), "https://example.service-now.com")}
          {account(t("alerts.field.mail_user"), "", t("alerts.hint.snow_user"), true)}
          {secret(t(f.account.trim() ? "alerts.field.mail_password" : "alerts.field.api_key"), t(f.account.trim() ? "alerts.hint.snow_password" : "alerts.hint.api_key"))}
          <Signed asked={asked} />
        </div>
      );
  }
  return null;
}

const sames = [1, 4, 8, 24, 72, 168];
const weights = ["1", "2", "3"];

// TicketFields are what the tickets of a channel are like.
export function TicketFields({ f, set, fe, asked }: { f: Form; set: Set; fe: Fe; asked: Asked }) {
  const { t } = useT();
  const k = f.ticket;
  const ticket = (v: Partial<Ticket>) => set({ ticket: { ...k, ...v } });
  const c: Choices | undefined = asked.data;
  const jira = f.kind === "jira";
  // Whatever came of asking, the fields are there to be filled in by then.
  const locked = !asked.data && !asked.failed && !asked.error;
  // A ServiceNow works its priority out of the impact and the urgency.
  const weighed: Choice[] = weights.flatMap((i) => weights.map((u) => ({ value: `${i}-${u}`, label: t("alerts.weight", { impact: t(`alerts.weight.${i}`), urgency: t(`alerts.weight.${u}`) }) })));
  const priority = (field: "priority_critical" | "priority_warning") => (
    <Field label={t(`alerts.field.${field}`)} error={fe(`ticket.${field}`)}>
      {(id) => <Choose id={id} locked={locked} value={k[field]} onChange={(v) => ticket({ [field]: v })} choices={jira ? c?.priorities : weighed} none={t("alerts.priority.usual")} invalid={!!fe(`ticket.${field}`)} />}
    </Field>
  );
  // Fields that a project asks for are seldom any: they are opened by a press, and stay open once there are some.
  const more = fieldsOf(k.fields);
  const [opened, setOpened] = useState(!!k.fields || (!jira && k.type !== "" && k.type !== "incident"));
  return (
    <FormSection title={t("alerts.section.ticket")}>
      {locked && !asked.asking && <p className="col-span-2 text-ink-2">{t("alerts.ticket.locked")}</p>}
      {jira ? (
        <>
          <Field label={t("alerts.field.project")} error={fe("ticket.project")}>
            {(id) => <Choose id={id} locked={locked} value={k.project} onChange={(project) => ticket({ project, type: project === k.project ? k.type : "", over_state: project === k.project ? k.over_state : "" })} choices={c?.projects} placeholder={c?.projects.length ? t("alerts.where.choose") : "OPS"} invalid={!!fe("ticket.project")} />}
          </Field>
          <Field label={t("alerts.field.type")} error={fe("ticket.type")}>
            {(id) => <Choose id={id} locked={locked} value={k.type} onChange={(type) => ticket({ type })} choices={c?.types} placeholder={c?.types.length ? t("alerts.where.choose") : "Task"} invalid={!!fe("ticket.type")} />}
          </Field>
        </>
      ) : (
        <Field label={t("alerts.field.group")} optional className="col-span-2" error={fe("ticket.group")}>
          {(id) => <Choose id={id} locked={locked} value={k.group} label={k.group_name} onChange={(group, group_name) => ticket({ group, group_name })} choices={c?.groups} none={t("alerts.group.none")} onFind={asked.find} finding={asked.finding} />}
        </Field>
      )}
      {priority("priority_critical")}
      {priority("priority_warning")}
      <Field label={t("alerts.field.assignee")} optional className="col-span-2" error={fe("ticket.assignee")}>
        {(id) => <Choose id={id} locked={locked} value={k.assignee} label={k.assignee_name} onChange={(assignee, assignee_name) => ticket({ assignee, assignee_name })} choices={c?.assignees} none={t("alerts.assignee.none")} onFind={asked.find} finding={asked.finding} />}
      </Field>
      {jira && (
        <Field label={t("alerts.field.labels")} optional className="col-span-2" error={fe("ticket.labels")}>
          {(id) => <TagInput id={id} value={k.labels} onChange={(labels) => ticket({ labels })} />}
        </Field>
      )}
      {/* Beside each other where both names fit on a line. */}
      <Field label={t("alerts.field.over_state")} error={fe("ticket.over_state")} className={k.over_state ? "max-sm:col-span-2" : "col-span-2"}>
        {(id) => <Choose id={id} locked={locked} value={k.over_state} onChange={(over_state) => ticket({ over_state, resolution: over_state ? k.resolution : "" })} choices={c?.states ?? (jira ? undefined : [{ value: "6", label: "Resolved" }])} none={t("alerts.over.comment")} />}
      </Field>
      {k.over_state && (
        <Field label={t(jira ? "alerts.field.resolution" : "alerts.field.close_code")} optional={jira} error={fe("ticket.resolution")} className="max-sm:col-span-2">
          {(id) => <Choose id={id} locked={locked} value={k.resolution} onChange={(resolution) => ticket({ resolution })} choices={c?.resolutions} none={jira ? t("alerts.resolution.usual") : undefined} placeholder={t("alerts.where.choose")} />}
        </Field>
      )}
      <Field label={t("alerts.field.same")} hint={t("alerts.hint.same")} className="col-span-2">
        {(id) => <Combo id={id} value={k.same_hours} onChange={(same_hours) => ticket({ same_hours })} options={[...new Set([...sames, k.same_hours])].sort((a, b) => a - b).map((n) => ({ value: n, label: n >= 24 && n % 24 === 0 ? t("alerts.within.days", { n: n / 24 }) : t("alerts.within.hours", { n }) }))} />}
      </Field>
      {opened ? (
        <>
          <Field label={t("alerts.field.fields")} optional hint={t("alerts.hint.fields")} error={fe("ticket.fields") ?? (more === null ? t("alerts.error.fields") : undefined)} className="col-span-2">
            {(id) => <textarea id={id} className="field mono" rows={4} maxLength={8000} spellCheck={false} placeholder={jira ? '{"components": [{"name": "DC"}]}' : '{"category": "hardware"}'} value={k.fields} onChange={(e) => ticket({ fields: e.target.value })} aria-invalid={more === null} />}
          </Field>
          {!jira && (
            <Field label={t("alerts.field.table")} error={fe("ticket.type")} className="col-span-2">
              {(id) => <input id={id} className="field mono" autoComplete="off" spellCheck={false} placeholder="incident" value={k.type} onChange={(e) => ticket({ type: e.target.value })} aria-invalid={!!fe("ticket.type")} />}
            </Field>
          )}
        </>
      ) : (
        <div className="col-span-2">
          <button type="button" className="btn btn-quiet btn-sm btn-flush" onClick={() => setOpened(true)}>
            <Plus size={14} /> {t("alerts.line.fields")}
          </button>
        </div>
      )}
    </FormSection>
  );
}
