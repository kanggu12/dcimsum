// A channel's sheet: where it sends, and what it tells of. The address and the secret never come
// back from the server: the form shows the hint of them it keeps, and sends new ones only when
// they are typed.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Trash2 } from "lucide-react";
import { useMemo, useState, type ReactNode } from "react";
import { api, call, ifMatch, type S } from "../../api/client";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Combo, Field, Segmented, TagInput, Toggle } from "../../components/Fields";
import { Confirm, useToast } from "../../components/Layer";
import { useT, type Locale } from "../../i18n";
import { codes, faultName } from "../../lib/health";
import { useTest } from "./Channels";
import { afterText } from "./words";

const kinds = ["webhook", "slack", "teams", "email"] as const;
type Kind = (typeof kinds)[number];
type Security = "starttls" | "tls" | "none";

// What the form holds. Only these rooms or kinds and none picked yet is a state of its own: an
// empty list alone would say every room.
type Form = {
  name: string; kind: Kind; enabled: boolean; address: string; secret: string; unsigned: boolean;
  mail_host: string; mail_port: string; mail_security: Security; mail_user: string; mail_from: string; mail_to: string[];
  level: "warning" | "critical"; some_codes: boolean; codes: string[]; some_rooms: boolean; room_ids: number[]; after_minutes: number; tell_ended: boolean; language: Locale;
};

const shape = (c: S["AlertChannel"] | undefined, locale: Locale): Form => ({
  name: c?.name ?? "", kind: (c?.kind as Kind) ?? "webhook", enabled: c?.enabled ?? true, address: "", secret: "", unsigned: false,
  mail_host: c?.mail_host ?? "", mail_port: String(c?.mail_port || 587), mail_security: (c?.mail_security as Security) || "starttls", mail_user: c?.mail_user ?? "", mail_from: c?.mail_from ?? "", mail_to: c?.mail_to ?? [],
  level: (c?.level as Form["level"]) ?? "warning", some_codes: !!c?.codes?.length, codes: c?.codes ?? [], some_rooms: !!c?.room_ids?.length, room_ids: c?.room_ids ?? [],
  after_minutes: c?.after_minutes ?? 0, tell_ended: c?.tell_ended ?? true, language: (c?.language as Locale) ?? locale,
});

function bodyOf(f: Form, made: boolean): S["AlertChannelInput"] {
  const mail = f.kind === "email";
  return {
    name: f.name.trim(), kind: f.kind, enabled: f.enabled, language: f.language, level: f.level, after_minutes: f.after_minutes, tell_ended: f.tell_ended,
    codes: f.some_codes ? f.codes : [], room_ids: f.some_rooms ? f.room_ids : [], mail_security: f.mail_security,
    // What is not typed is not sent, and stays as it is.
    ...(mail
      ? { mail_host: f.mail_host.trim(), mail_port: Number(f.mail_port), mail_user: f.mail_user.trim(), mail_from: f.mail_from.trim(), mail_to: f.mail_to }
      : f.address.trim() || !made
        ? { address: f.address.trim() }
        : {}),
    ...(f.secret ? { secret: f.secret } : f.unsigned ? { secret: "" } : {}),
  };
}

// How long an issue lasts before it is told, for those that come and go.
const waits = [0, 5, 10, 15, 30, 60, 120, 240];

export function ChannelForm({ channel, onClose }: { channel?: S["AlertChannel"]; onClose: () => void }) {
  const { t, locale } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const test = useTest();
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")) });
  const start = useMemo(() => shape(channel, locale), [channel, locale]);
  const [f, setF] = useState<Form>(start);
  const [deleting, setDeleting] = useState(false);
  const set = (v: Partial<Form>) => setF((x) => ({ ...x, ...v }));
  const mail = f.kind === "email";
  const state = useSave({
    version: channel?.version,
    form: { start, value: f, set: setF, from: (c: S["AlertChannel"]) => shape(c, locale) },
    run: (version, f) => {
      const body = bodyOf(f, !!channel);
      return channel ? call(api.PUT("/alert-channels/{id}", { params: { path: { id: channel.id } }, body, headers: ifMatch(version) })) : call(api.POST("/alert-channels", { body }));
    },
    done: (c) => {
      // A new channel says whether it gets through at one press.
      if (channel) toast(t("alerts.saved"));
      else toast(t("alerts.created", { name: c.name }), "ok", { action: { label: t("alerts.test"), run: () => test.mutate(c) } });
      qc.invalidateQueries({ queryKey: ["alert-channels"] });
      onClose();
    },
    words: (field, code) => {
      if (field === "name" && code === "taken") return t("alerts.error.name");
      if (field === "address") return /^https?:\/\/[^/]/i.test(f.address.trim()) ? t("alerts.error.this_host") : t("alerts.error.url");
      if (field === "secret") return t("alerts.error.password");
      if (field === "mail_security") return t("alerts.error.no_tls");
      return undefined;
    },
  });
  const fe = state.fe;
  // The stored password goes with its server and user: with another, it is asked for again.
  const samePassword = !!channel?.has_secret && channel.mail_host === f.mail_host.trim() && String(channel.mail_port) === f.mail_port.trim() && channel.mail_user === f.mail_user.trim();
  const port = Number(f.mail_port);
  const ready =
    f.name.trim() !== "" &&
    (mail ? !!f.mail_host.trim() && Number.isInteger(port) && port > 0 && port < 65536 && !!f.mail_from.trim() && f.mail_to.length > 0 && (!f.mail_user.trim() || !!f.secret || samePassword) : !!channel || !!f.address.trim()) &&
    (!f.some_codes || f.codes.length > 0) &&
    (!f.some_rooms || f.room_ids.length > 0);

  return (
    <EditSheet
      title={channel ? channel.name : t("alerts.add")}
      subtitle={channel ? t(`alerts.kind.${channel.kind}`) : undefined}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={ready}
      creating={!channel}
      footerStart={
        channel && (
          <button className="btn btn-quiet btn-danger" onClick={() => setDeleting(true)}>
            <Trash2 size={14} /> {t("action.delete")}
          </button>
        )
      }
    >
      <FormSection title={t("alerts.section.where")}>
        <Field label={t("alerts.col.name")} error={fe("name")} className="col-span-2">
          {(id) => <input id={id} className="field" autoFocus={!channel} autoComplete="off" maxLength={100} value={f.name} onChange={(e) => set({ name: e.target.value })} aria-invalid={!!fe("name")} />}
        </Field>
        {/* A channel keeps its kind: its address is one of that kind. */}
        {!channel && (
          <Field label={t("alerts.col.kind")} className="col-span-2">
            {(id) => <Combo<Kind> id={id} value={f.kind} onChange={(v) => set({ kind: v, secret: "" })} options={kinds.map((k) => ({ value: k, label: t(`alerts.kind.${k}`) }))} />}
          </Field>
        )}
        {!mail && (
          <Field
            label={t(f.kind === "webhook" ? "alerts.field.address" : "alerts.field.webhook_address")}
            hint={channel ? t("alerts.keep", { hint: channel.address_hint }) : f.kind === "webhook" ? undefined : t(`alerts.hint.${f.kind}`)}
            error={fe("address")}
            className="col-span-2"
          >
            {(id) => (
              <input id={id} className="field mono" type="url" autoComplete="off" spellCheck={false} placeholder={channel ? t("alerts.unchanged") : "https://"} value={f.address} onChange={(e) => set({ address: e.target.value })} aria-invalid={!!fe("address")} />
            )}
          </Field>
        )}
        {f.kind === "webhook" && (
          <Field label={t("alerts.field.secret")} hint={t("alerts.hint.secret")} error={fe("secret")} optional className="col-span-2">
            {(id) => (
              <>
                <input id={id} className="field mono" type="password" autoComplete="new-password" disabled={f.unsigned} placeholder={channel?.has_secret ? t("alerts.unchanged") : ""} value={f.secret} onChange={(e) => set({ secret: e.target.value })} aria-invalid={!!fe("secret")} />
                {channel?.has_secret && (
                  <div className="mt-2">
                    <Toggle checked={f.unsigned} onChange={(v) => set({ unsigned: v, secret: "" })} label={t("alerts.secret.drop")} />
                  </div>
                )}
              </>
            )}
          </Field>
        )}
        {mail && (
          <>
            <Field label={t("alerts.field.mail_host")} error={fe("mail_host")} className="col-span-2">
              {(id) => <input id={id} className="field mono" autoComplete="off" spellCheck={false} placeholder="mail.example.com" value={f.mail_host} onChange={(e) => set({ mail_host: e.target.value })} aria-invalid={!!fe("mail_host")} />}
            </Field>
            <Field label={t("alerts.field.mail_security")} error={fe("mail_security")}>
              {(id) => (
                // The port follows the encryption while it is the other one's usual port.
                <Combo<Security>
                  id={id}
                  value={f.mail_security}
                  onChange={(v) => set({ mail_security: v, mail_port: ["587", "465", "25"].includes(f.mail_port) ? { starttls: "587", tls: "465", none: "25" }[v] : f.mail_port })}
                  options={(["starttls", "tls", "none"] as const).map((v) => ({ value: v, label: t(`alerts.mail.${v}`) }))}
                />
              )}
            </Field>
            <Field label={t("alerts.field.mail_port")} error={fe("mail_port")}>
              {(id) => <input id={id} className="field mono" inputMode="numeric" value={f.mail_port} onChange={(e) => set({ mail_port: e.target.value })} aria-invalid={!!fe("mail_port")} />}
            </Field>
            <Field label={t("alerts.field.mail_user")} error={fe("mail_user")} optional>
              {(id) => <input id={id} className="field mono" autoComplete="off" spellCheck={false} value={f.mail_user} onChange={(e) => set({ mail_user: e.target.value })} />}
            </Field>
            <Field label={t("alerts.field.mail_password")} error={fe("secret")}>
              {(id) => (
                <input id={id} className="field mono" type="password" autoComplete="new-password" disabled={!f.mail_user.trim()} placeholder={f.mail_user.trim() && samePassword ? t("alerts.unchanged") : ""} value={f.secret} onChange={(e) => set({ secret: e.target.value })} aria-invalid={!!fe("secret")} />
              )}
            </Field>
            <Field label={t("alerts.field.mail_from")} error={fe("mail_from")} className="col-span-2">
              {(id) => <input id={id} className="field mono" autoComplete="off" spellCheck={false} placeholder="dcimsum@example.com" value={f.mail_from} onChange={(e) => set({ mail_from: e.target.value })} aria-invalid={!!fe("mail_from")} />}
            </Field>
            <Field label={t("alerts.field.mail_to")} error={fe("mail_to")} className="col-span-2">
              {(id) => <TagInput id={id} value={f.mail_to} onChange={(v) => set({ mail_to: v })} placeholder="oncall@example.com" />}
            </Field>
          </>
        )}
        <div className="col-span-2">
          <Toggle checked={f.enabled} onChange={(v) => set({ enabled: v })} label={t("alerts.field.on")} />
        </div>
      </FormSection>

      <FormSection title={t("alerts.section.what")}>
        <Row label={t("alerts.field.level")}>
          <Segmented label={t("alerts.field.level")} value={f.level} onChange={(v) => set({ level: v })} options={(["warning", "critical"] as const).map((v) => ({ value: v, label: t(`alerts.level.${v}`) }))} />
        </Row>
        <Row label={t("alerts.field.kinds")}>
          <Some label={t("alerts.field.kinds")} words="kinds" some={f.some_codes} onSome={(v) => set({ some_codes: v })} value={f.codes} onChange={(v) => set({ codes: v })} options={codes.map((c) => ({ value: c as string, label: faultName(t, c) }))} />
        </Row>
        {((rooms.data?.items.length ?? 0) > 1 || f.some_rooms) && (
          <Row label={t("alerts.field.rooms")}>
            <Some label={t("alerts.field.rooms")} words="rooms" some={f.some_rooms} onSome={(v) => set({ some_rooms: v })} value={f.room_ids} onChange={(v) => set({ room_ids: v })} options={(rooms.data?.items ?? []).map((r) => ({ value: r.id, label: r.name }))} />
          </Row>
        )}
        <Field label={t("alerts.field.after")}>
          {(id) => (
            <Combo
              id={id}
              value={f.after_minutes}
              onChange={(v) => set({ after_minutes: v })}
              // One set through the API that is not in the list is shown as it is.
              options={[...new Set([...waits, f.after_minutes])].sort((a, b) => a - b).map((n) => ({ value: n, label: n ? afterText(t, n) : t("alerts.after.now") }))}
            />
          )}
        </Field>
        <Field label={t("alerts.field.language")}>
          {(id) => <Combo<Locale> id={id} value={f.language} onChange={(v) => set({ language: v })} options={[{ value: "en", label: "English" }, { value: "ko", label: "한국어" }]} />}
        </Field>
        <div className="col-span-2">
          <Toggle checked={f.tell_ended} onChange={(v) => set({ tell_ended: v })} label={t("alerts.field.ended")} />
        </div>
      </FormSection>
      {deleting && channel && (
        <Confirm
          title={t("alerts.delete.title", { name: channel.name })}
          body={t("alerts.delete.body")}
          action={t("action.delete")}
          name={channel.name}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await call(api.DELETE("/alert-channels/{id}", { params: { path: { id: channel.id } }, headers: ifMatch(channel.version) }));
            toast(t("alerts.deleted", { name: channel.name }));
            qc.invalidateQueries({ queryKey: ["alert-channels"] });
            onClose();
          }}
        />
      )}
    </EditSheet>
  );
}

// Row is a label over a control that is not one field.
function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="col-span-2">
      <div className="label">{label}</div>
      {children}
    </div>
  );
}

// Some is everything, or only what is ticked in the list that then opens under it.
function Some<V extends string | number>({ label, words, some, onSome, value, onChange, options }: { label: string; words: "kinds" | "rooms"; some: boolean; onSome: (v: boolean) => void; value: V[]; onChange: (v: V[]) => void; options: { value: V; label: string }[] }) {
  const { t } = useT();
  return (
    <>
      <Segmented label={label} value={some ? "some" : "all"} onChange={(v) => onSome(v === "some")} options={(["all", "some"] as const).map((v) => ({ value: v, label: t(`alerts.${words}.${v}`) }))} />
      {some && (
        <div className="mt-2 grid max-h-[280px] grid-cols-2 gap-x-4 overflow-y-auto" role="group" aria-label={label}>
          {options.map((o) => (
            <label key={o.value} className="flex min-h-7 cursor-pointer items-center gap-2 py-0.5">
              <input type="checkbox" className="check shrink-0" checked={value.includes(o.value)} onChange={() => onChange(value.includes(o.value) ? value.filter((x) => x !== o.value) : [...value, o.value])} />
              <span className="min-w-0 break-words">{o.label}</span>
            </label>
          ))}
        </div>
      )}
    </>
  );
}
