// Host keys and BMC certificates: the first one an address showed is trusted, and a different
// one stops collection from that address until an admin looks. The changed ones come first, in
// red, with what is offered now beside what was trusted.
import { useQueryClient } from "@tanstack/react-query";
import { Trash2 } from "lucide-react";
import { useState, type ReactNode } from "react";
import { api, call, type S } from "../../api/client";
import { Ago } from "../../components/Ago";
import { Empty, ErrorNote, Name } from "../../components/Bits";
import { SkeletonRows, useArrive } from "../../components/Skeleton";
import { can } from "../../components/Header";
import { Confirm, useToast } from "../../components/Layer";
import { ListBox } from "../../components/ListBox";
import { ago, formatTime, useT } from "../../i18n";
import type { ListQ } from "./Credentials";
import { wayOf } from "../../lib/gateway";
import { inOrder } from "../../lib/text";
import { shadesOf } from "../../lib/fingerprint";
import { dateText } from "../../lib/writers";
import { useSearchParams } from "react-router";
import { Segmented } from "../../components/Fields";

type Key = S["HostKey"] | S["TLSPin"];
type Kind = "host_key" | "tls_pin";
type Act = { kind: Kind; key: Key; what: "accept" | "forget" };

// changedFirst puts the keys that need someone at the top, then the rest by address.
const changedFirst = <T extends Key>(items: T[]) =>
  [...items].sort((a, b) =>
    a.state === b.state
      ? inOrder(a.address, b.address) || a.port - b.port || a.via.localeCompare(b.via)
      : a.state === "changed"
        ? -1
        : 1,
  );

export function Keys({ me, hostKeys, pins }: { me: S["Me"]; hostKeys: ListQ<S["HostKey"]>; pins: ListQ<S["TLSPin"]> }) {
  const ctx = useT();
  const { t } = ctx;
  const toast = useToast();
  const qc = useQueryClient();
  const [act, setAct] = useState<Act | null>(null);
  const admin = can(me, "admin");
  const path = (k: Kind) => (k === "host_key" ? "/host-keys" : "/tls-pins");
  // The same address behind two jump hosts is two machines, so the jump hosts are part of where.
  const where = (k: Key) => (k.via ? t("access.keys.where_via", { where: `${k.address}:${k.port}`, via: wayOf(k) }) : `${k.address}:${k.port}`);

  // One of the two at a time: the certificates stood under a list as long as there are machines. With nothing wrong but among the
  // certificates, those come first.
  const [params, setParams] = useSearchParams();
  const off = (l: ListQ<Key>) => (l.data?.items ?? []).filter((k) => k.state === "changed").length;
  const of = params.get("of") ?? (off(hostKeys) === 0 && off(pins) > 0 ? "tls" : "ssh");
  const pick = (title: string, l: ListQ<Key>) => (
    <span className="flex items-center gap-1.5">
      {title}
      {off(l) > 0 ? <span className="tag tag-bad">{off(l)}</span> : l.data && <span className="text-xs text-ink-3">{l.data.items.length}</span>}
    </span>
  );
  return (
    <>
      <div className="mb-3">
        <Segmented
          label={t("access.tab.keys")}
          value={of}
          onChange={(v) => setParams({ of: v }, { replace: true })}
          options={[
            { value: "ssh", label: pick(t("access.keys.ssh"), hostKeys) },
            { value: "tls", label: pick(t("access.keys.tls"), pins) },
          ]}
        />
      </div>
      {of === "ssh" ? (
      <KeyTable
        title={t("access.keys.ssh")}
        list={hostKeys}
        empty={t("access.keys.ssh.none")}
        what={(k) => <span className="mono text-ink-2">{(k as S["HostKey"]).key_type}</span>}
        whatLabel={t("access.col.key_type")}
        admin={admin}
        onAct={(key, what) => setAct({ kind: "host_key", key, what })}
      />
      ) : (
      <KeyTable
        title={t("access.keys.tls")}
        list={pins}
        empty={t("access.keys.tls.none")}
        what={(k) => <span className="block max-w-[260px] truncate text-ink-2" title={(k as S["TLSPin"]).subject}>{(k as S["TLSPin"]).subject}</span>}
        whatLabel={t("access.col.subject")}
        admin={admin}
        onAct={(key, what) => setAct({ kind: "tls_pin", key, what })}
      />
      )}
      {act && (
        <Confirm
          title={t(`access.keys.${act.what}.title`, { where: where(act.key) })}
          body={
            act.what === "accept" && act.key.offered_fingerprint ? (
              // The two fingerprints in full, where the choice is made: cut to the width in the
              // table, they could not be compared with what the device's console shows.
              <>
                <p>{t(`access.keys.accept.body.${act.kind}`)}</p>
                <FingerprintPair trusted={act.key.fingerprint} offered={act.key.offered_fingerprint} when={ago(ctx, act.key.offered_at)} className="mt-4" />
              </>
            ) : (
              t(`access.keys.${act.what}.body.${act.kind}`)
            )
          }
          action={t(`access.keys.${act.what}`)}
          danger={act.what === "forget"}
          onClose={() => setAct(null)}
          onConfirm={async () => {
            const id = act.key.id;
            if (act.what === "accept") {
              // The offer shown here: when the address offers another by now, the server refuses.
              const body = { fingerprint: act.key.offered_fingerprint ?? "" };
              if (act.kind === "host_key") await call(api.POST("/host-keys/{id}/accept", { params: { path: { id } }, body }));
              else await call(api.POST("/tls-pins/{id}/accept", { params: { path: { id } }, body }));
              toast(t("access.keys.accepted", { where: where(act.key) }));
            } else {
              if (act.kind === "host_key") await call(api.DELETE("/host-keys/{id}", { params: { path: { id } } }));
              else await call(api.DELETE("/tls-pins/{id}", { params: { path: { id } } }));
              toast(t("access.keys.forgotten", { where: where(act.key) }));
            }
            qc.invalidateQueries({ queryKey: [path(act.kind).slice(1)] });
          }}
        />
      )}
    </>
  );
}

function KeyTable({
  title,
  list,
  empty,
  what,
  whatLabel,
  admin,
  onAct,
}: {
  title: string;
  list: ListQ<Key>;
  empty: string;
  what: (k: Key) => ReactNode;
  whatLabel: string;
  admin: boolean;
  onAct: (k: Key, what: "accept" | "forget") => void;
}) {
  const ctx = useT();
  const { t } = ctx;
  const items = changedFirst(list.data?.items ?? []);
  // The keys fade in where the skeleton stood, the first time they come.
  const arrive = useArrive(!!list.data);
  return (
    <section aria-label={title}>
      {list.error && !list.data ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : (
        <div className="panel overflow-clip">
          <ListBox>
            <table className="table">
              <thead>
                <tr>
                  <th>{t("access.col.address")}</th>
                  <th>{t("access.col.state")}</th>
                  <th className="hidden xl:table-cell">{whatLabel}</th>
                  <th className="hidden lg:table-cell">{t("access.col.fingerprint")}</th>
                  <th className="hidden xl:table-cell">{t("access.col.first_seen")}</th>
                  <th className="hidden sm:table-cell">{t("access.col.last_seen")}</th>
                  {admin && <th className="w-[1%]" />}
                </tr>
              </thead>
              <tbody className={arrive}>
                {!list.data && <SkeletonRows rows={3} cols={["", "", "hidden xl:table-cell", "hidden lg:table-cell", "hidden xl:table-cell", "hidden sm:table-cell", ...(admin ? [{ w: 0 }] : [])]} />}
                {items.map((k) => {
                  const changed = k.state === "changed";
                  return (
                    <tr key={k.id} data-call={changed ? "bad" : undefined}>
                      <td className={`mono max-lg:py-2 ${k.via ? "py-1.5" : ""} ${changed ? "text-bad" : ""}`}>
                        <Name title={`${k.address}:${k.port}`}>
                          {k.address}
                          <span className="text-ink-3">:{k.port}</span>
                        </Name>
                        {k.via && <div className="text-xs text-ink-3">{t("access.keys.via", { via: wayOf(k) })}</div>}
                        {/* A phone or a tablet has no room for a column of it, and trusting a new key shows
                            both whole before it asks. */}
                        {!changed && (
                          <div className="text-ink-3 lg:hidden">
                            <Halves value={k.fingerprint} />
                          </div>
                        )}
                        {changed && admin && (
                          <div className="mt-1.5 font-sans lg:hidden">
                            <button className="btn btn-sm" onClick={() => onAct(k, "accept")}>
                              {t("access.keys.accept")}
                            </button>
                          </div>
                        )}
                      </td>
                      <td>
                        {changed ? (
                          <span className="inline-flex items-center gap-2 text-bad">
                            <span className="dot dot-bad" />
                            {t("access.state.changed")}
                          </span>
                        ) : (
                          <span className="inline-flex items-center gap-2 text-ink-2">
                            <span className="dot dot-ok" />
                            {t("access.state.trusted")}
                          </span>
                        )}
                      </td>
                      <td className="hidden xl:table-cell">{what(k)}</td>
                      <td className="hidden lg:table-cell">
                        {/* A changed key shows the trusted one and, under it, the one offered now; the
                            labels share one column so the two fingerprints start together. */}
                        {changed && k.offered_fingerprint ? (
                          <FingerprintPair trusted={k.fingerprint} offered={k.offered_fingerprint} when={ago(ctx, k.offered_at)} className="py-1.5" />
                        ) : (
                          <Fingerprint value={k.fingerprint} />
                        )}
                      </td>
                      {/* The day is enough in the line, and the time is told over it. */}
                      <td className="hidden text-ink-2 xl:table-cell" title={formatTime(ctx, k.first_seen_at, "long")}>
                        {dateText(ctx.locale, new Date(k.first_seen_at), ctx.tz)}
                      </td>
                      <td className="hidden text-ink-2 sm:table-cell"><Ago at={k.last_seen_at} /></td>
                      {admin && (
                        <td>
                          <span className="flex items-center justify-end gap-1">
                            {changed && (
                              <button className="btn btn-sm max-lg:hidden" onClick={() => onAct(k, "accept")}>
                                {t("access.keys.accept")}
                              </button>
                            )}
                            <button
                              className="btn btn-quiet btn-sm btn-icon"
                              onClick={() => onAct(k, "forget")}
                              aria-label={t("access.keys.forget")}
                              title={t("access.keys.forget")}
                            >
                              <Trash2 size={14} />
                            </button>
                          </span>
                        </td>
                      )}
                    </tr>
                  );
                })}
              </tbody>
            </table>
            {list.data && items.length === 0 && <Empty of="keys" title={empty} />}
          </ListBox>
        </div>
      )}
    </section>
  );
}

// FingerprintPair is a changed key's trusted fingerprint over the one offered now, each whole
// (12 px) in two even halves, to be compared before the new one is trusted: broken where the
// column ended, the last two or three characters went to a line of their own. The labels share
// one column so the two fingerprints start together, of one width so that those of the row under
// them do too.
function FingerprintPair({ trusted, offered, when, className = "" }: { trusted: string; offered: string; when: string; className?: string }) {
  const { t } = useT();
  return (
    <div className={`grid items-baseline gap-x-3 gap-y-1 sm:grid-cols-[116px_minmax(0,400px)] ${className}`}>
      <span className="text-xs text-ink-3">{t("access.fp.trusted")}</span>
      <span className="flex items-center gap-3">
        <Weave value={trusted} />
        <Halves value={trusted} />
      </span>
      <span className="text-xs text-ink-3">{t("access.fp.offered", { when })}</span>
      <span className="flex items-center gap-3">
        <Weave value={offered} ink="var(--warn-dot)" />
        <Halves value={offered} className="text-warn" />
      </span>
    </div>
  );
}

// Weave is a fingerprint as a small cloth of 8 by 4: that a key is another one is seen before its letters are read.
function Weave({ value, ink = "var(--ink-2)" }: { value: string; ink?: string }) {
  const shades = shadesOf(value);
  if (!shades.length) return null;
  return (
    <svg data-drawing aria-hidden="true" width="39" height="19" viewBox="0 0 39 19" className="flex-none max-sm:hidden">
      {shades.map((s, i) => (
        <rect key={i} x={(i % 8) * 5} y={Math.floor(i / 8) * 5} width="4" height="4" style={{ fill: s ? ink : "var(--track)" }} opacity={s ? [0, 0.35, 0.65, 1][s] : 1} />
      ))}
    </svg>
  );
}

// Halves sets a fingerprint as two lines of the same length, each kept whole.
function Halves({ value, className = "" }: { value: string; className?: string }) {
  const cut = Math.ceil(value.length / 2);
  return (
    <span className={`mono text-xs ${className}`}>
      <span className="block whitespace-nowrap">{value.slice(0, cut)}</span>
      <span className="block whitespace-nowrap">{value.slice(cut)}</span>
    </span>
  );
}

// Fingerprint is a key's fingerprint in mono: whole where there is room for its 50 characters, so
// it can be compared with the one a server tells, and whole on hover where there is not.
function Fingerprint({ value }: { value: string }) {
  return (
    <span className="flex items-center gap-3">
      <Weave value={value} />
      <span className="mono block w-[34vw] max-w-[51ch] truncate text-xs" title={value}>
        {value}
      </span>
    </span>
  );
}
