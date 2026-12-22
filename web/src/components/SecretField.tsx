// SecretField takes a token or a password, or where in a secret store it is. The second is offered only where
// there are stores. A place is sent in the place of the secret, as store://Vault/secret/dc/k8s#token.
import { useQuery } from "@tanstack/react-query";
import { useState, type InputHTMLAttributes } from "react";
import { api, call, type S } from "../api/client";
import { useT } from "../i18n";
import { Combo, PasswordField } from "./Fields";

type Entity = S["SecretRef"]["entity"];
type Place = { store: string; path: string; field: string };

// written is a place as it is sent, and empty while nothing of it is there. One that lacks a part is sent
// too: the server says what is missing, and left out it would have stayed as it was without a word.
const written = (p: Place) => (p.path || p.field ? `store://${p.store}/${p.path}#${p.field}` : "");

export function SecretField({
  id,
  value,
  onChange,
  of,
  plain,
  ...rest
}: {
  value: string;
  onChange: (secret: string) => void;
  // of is the thing whose secret it is, once it is stored: its place is shown when it has one.
  of?: { entity: Entity; id?: number; part?: S["SecretRef"]["part"] };
  // plain is for what may be seen while it is typed, as the address of a webhook.
  plain?: boolean;
} & Omit<InputHTMLAttributes<HTMLInputElement>, "className" | "value" | "onChange">) {
  const { t } = useT();
  const stores = useQuery({ queryKey: ["secret-stores"], queryFn: () => call(api.GET("/secret-stores")) }).data?.items ?? [];
  const held = stores.flatMap((s) => s.refs.map((r) => ({ ...r, store: s.name }))).find((r) => of?.id && r.entity === of.entity && r.id === of.id && (r.part || undefined) === of.part);
  // Until somebody chooses, it is as it is kept.
  const [chosen, setChosen] = useState<boolean | null>(null);
  const [typed, setTyped] = useState<Place | null>(null);
  const placed = chosen ?? !!held;
  const typing = plain ? (
    <input id={id} className="field mono" value={value} onChange={(e) => onChange(e.target.value)} {...rest} />
  ) : (
    <PasswordField id={id} value={value} onChange={(e) => onChange(e.target.value)} {...rest} />
  );
  if (stores.length === 0) return typing;
  const p: Place = typed ?? { store: held?.store ?? stores[0]!.name, path: held?.path ?? "", field: held?.field ?? "" };
  const place = (v: Partial<Place>) => {
    const next = { ...p, ...v };
    setTyped(next);
    onChange(written({ ...next, path: next.path.trim(), field: next.field.trim() }));
  };
  const turn = () => {
    setChosen(!placed);
    // What was typed for the one is nothing for the other.
    setTyped(null);
    onChange("");
  };
  return (
    <>
      {placed ? (
        <div className="grid grid-cols-[minmax(0,3fr)_minmax(0,2fr)] gap-2.5">
          <Combo<string> className="col-span-2" id={id} label={t("stores.field.store")} value={p.store} onChange={(store) => place({ store })} disabled={rest.disabled} options={stores.map((s) => ({ value: s.name, label: s.name }))} />
          <input className="field mono" autoComplete="off" spellCheck={false} placeholder="secret/dc/token" aria-label={t("access.place.path")} aria-invalid={rest["aria-invalid"]} disabled={rest.disabled} value={p.path} onChange={(e) => place({ path: e.target.value })} />
          <input className="field mono" autoComplete="off" spellCheck={false} placeholder="token" aria-label={t("stores.field.field")} aria-invalid={rest["aria-invalid"]} disabled={rest.disabled} value={p.field} onChange={(e) => place({ field: e.target.value })} />
        </div>
      ) : (
        typing
      )}
      <button type="button" className="mt-1.5 block text-xs text-ink-2 underline decoration-line-2 underline-offset-2 hover:text-ink" onClick={turn} disabled={rest.disabled}>
        {t(placed ? "stores.field.type" : "stores.field.place")}
      </button>
    </>
  );
}
