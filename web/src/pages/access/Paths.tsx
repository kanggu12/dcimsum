// Access paths: the hosts dcimsum goes through, in order, to reach devices it cannot reach
// straight (a jump host into the management network, and maybe another behind it). One may begin at a gateway,
// a program in another network, and then has no hosts at all or those that are reached from there.
import { useQueryClient } from "@tanstack/react-query";
import { ArrowDown, ArrowUp, Plus, Router, Server, Trash2, X } from "lucide-react";
import { useMemo, useState, type ReactNode } from "react";
import { api, call, ifMatch, type S } from "../../api/client";
import { Empty, ErrorNote, Name } from "../../components/Bits";
import { SkeletonRows, useArrive } from "../../components/Skeleton";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Combo, Field } from "../../components/Fields";
import { can } from "../../components/Header";
import { Confirm, useToast } from "../../components/Layer";
import { ListBox } from "../../components/ListBox";
import { useT } from "../../i18n";
import { kindsFor } from "../../lib/creds";
import { type ListQ } from "./Credentials";
import { Devices, InUse } from "./Gateways";
import { Logo } from "../../components/Logo";
import { Write } from "../../components/Write";

type Path = S["AccessPath"];
const MAX_HOPS = 8;

export function Paths({
  me,
  list,
  gateways,
  creds,
  adding,
  onAdd,
  onAdded,
}: {
  me: S["Me"];
  list: ListQ<Path>;
  gateways: S["Gateway"][];
  creds: S["Credential"][];
  adding: boolean;
  onAdd: () => void;
  onAdded: () => void;
}) {
  const { t } = useT();
  const [editing, setEditing] = useState<Path | null>(null);
  const admin = can(me, "admin");
  const items = list.data?.items ?? [];
  // The paths fade in where the skeleton stood, the first time they come.
  const arrive = useArrive(!!list.data);
  if (list.error && !list.data) return <ErrorNote error={list.error} retry={() => list.refetch()} />;
  return (
    <>
      <div className="panel overflow-clip">
        <ListBox>
          <table className="table">
            <thead>
              <tr>
                <th>{t("access.col.name")}</th>
                <th>{t("access.col.way")}</th>
                <th className="num">{t("access.col.devices")}</th>
              </tr>
            </thead>
            <tbody className={arrive}>
              {!list.data && <SkeletonRows rows={4} cols={["", "", "num"]} />}
              {items.map((p) => (
                <tr
                  key={p.id}
                  className={admin ? "cursor-default" : ""}
                  onClick={admin ? () => setEditing(p) : undefined}
                  tabIndex={admin ? 0 : undefined}
                  onKeyDown={admin ? (e) => e.key === "Enter" && e.target === e.currentTarget && setEditing(p) : undefined}
                >
                  <td>
                    <Name title={p.name} className="font-medium">
                      {p.name}
                    </Name>
                  </td>
                  <td className="py-1.5 !whitespace-normal">
                    <Chain gateway={p.gateway_name} hops={p.hops} />
                  </td>
                  <td className="num">
                    <Devices n={p.devices} by={`access_path=${p.id}`} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {list.data && items.length === 0 && (
            <Empty
              of="way"
              title={t("access.paths.none")}
              action={
                admin && (
                  <button className="btn btn-primary" onClick={onAdd}>
                    <Plus size={14} /> {t("access.add.paths")}
                  </button>
                )
              }
            />
          )}
        </ListBox>
      </div>
      {(adding || editing) && (
        <PathForm
          path={editing ?? undefined}
          gateways={gateways}
          creds={creds.filter((c) => kindsFor.ssh.includes(c.kind))}
          onClose={() => {
            setEditing(null);
            onAdded();
          }}
        />
      )}
    </>
  );
}

// Chain is the way from here to the device as it is gone: the gateway that it begins at, the hops in order, and the device at
// the end, each a stop on one line. Where the table is narrow it goes on under itself, from one stop to the next.
function Chain({ gateway, hops }: { gateway?: string; hops: S["Hop"][] }) {
  const { t } = useT();
  return (
    <span className="flex flex-wrap items-center gap-y-1.5 max-sm:[overflow-wrap:anywhere]">
      <span className="flex items-center" title="dcimsum">
        <Logo size={16} />
      </span>
      {gateway && (
        <Stop sign={<Router size={14} role="img" aria-label={t("access.tab.gateways")} />}>
          {gateway}
        </Stop>
      )}
      {hops.map((h, i) => (
        <Stop key={i} sign={<span className="block h-2 w-2 rounded-full border-[1.5px] border-ink-2" />}>
          <span className="mono" title={h.credential_name}>
            {h.host}
            {h.port && h.port !== 22 ? <span className="text-ink-3">:{h.port}</span> : null}
          </span>
        </Stop>
      ))}
      <Stop sign={<Server size={14} aria-hidden="true" />}>
        <span className="text-ink-3">{t("access.the_device")}</span>
      </Stop>
    </span>
  );
}

// Stop is one of the way, with the line that leads to it.
function Stop({ sign, children }: { sign: ReactNode; children: ReactNode }) {
  return (
    <span className="flex min-w-0 items-center">
      <span className="mx-2 h-[1.5px] w-5 flex-none bg-[var(--line-2)]" aria-hidden="true" />
      <span className="mr-2 flex-none text-ink-2">{sign}</span>
      <span className="min-w-0">{children}</span>
    </span>
  );
}

type In = S["AccessPathInput"];

// pathShape is what the form holds of a path, or of a new one with one empty hop.
const pathShape = (path?: Path): In => ({
  name: path?.name ?? "",
  description: path?.description ?? "",
  gateway_id: path?.gateway_id ?? null,
  hops: path?.hops.map((h) => ({ host: h.host, port: h.port || 22, credential_id: h.credential_id })) ?? [{ host: "", port: 22, credential_id: 0 }],
});

function PathForm({ path, gateways, creds, onClose }: { path?: Path; gateways: S["Gateway"][]; creds: S["Credential"][]; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const start = useMemo(() => pathShape(path), [path]);
  const [f, setF] = useState<In>(start);
  const [deleting, setDeleting] = useState(false);
  const setHop = (i: number, v: Partial<S["Hop"]>) => setF((x) => ({ ...x, hops: x.hops.map((h, j) => (j === i ? { ...h, ...v } : h)) }));
  const move = (i: number, by: number) =>
    setF((x) => {
      const hops = [...x.hops];
      const [h] = hops.splice(i, 1);
      if (!h) return x;
      hops.splice(i + by, 0, h);
      return { ...x, hops };
    });
  const state = useSave({
    version: path?.version,
    form: { start, value: f, set: setF, from: pathShape, of: [["gateway_id", "hops"]] },
    run: (version, f) => {
      const body = { ...f, name: f.name.trim(), hops: f.hops.map((h) => ({ ...h, host: h.host.trim() })) };
      return path ? call(api.PUT("/access-paths/{id}", { params: { path: { id: path.id } }, body, headers: ifMatch(version) })) : call(api.POST("/access-paths", { body }));
    },
    done: () => {
      toast(path ? t("access.path.saved") : t("access.path.created"));
      qc.invalidateQueries({ queryKey: ["access-paths"] });
      onClose();
    },
    words: (field, code) => {
      if (field === "name" && code === "taken") return t("access.error.name_taken");
      if (/credential_id$/.test(field)) return t("access.error.hop_credential");
      if (/port$/.test(field)) return t("access.error.port");
      return undefined;
    },
  });
  const fe = state.fe;
  const through = f.gateway_id != null;
  const ready = f.name.trim() !== "" && (through || f.hops.length > 0) && f.hops.every((h) => h.host.trim() !== "" && h.credential_id > 0);
  // From a gateway the devices are most often reached straight: the empty host that a new path has goes.
  const begin = (gateway_id: number | null) =>
    setF((x) => {
      const written = x.hops.filter((h) => h.host.trim() || h.credential_id);
      return { ...x, gateway_id, hops: gateway_id != null || written.length ? written : [{ host: "", port: 22, credential_id: 0 }] };
    });
  const starts = [
    { value: null as number | null, label: t("access.path.here") },
    ...gateways.map((g) => ({ value: g.id as number | null, label: g.name, text: g.name, hint: g.linked ? undefined : t(`gateways.state.${g.lost_at ? "lost" : "never"}`) })),
  ];
  const credOptions = creds.map((c) => ({ value: c.id, label: c.name, text: c.name, hint: c.username }));
  return (
    <EditSheet
      title={path ? path.name : t("access.add.paths")}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={ready}
      creating={!path}
      width={560}
      footerStart={
        path && (
          <button className="btn btn-quiet btn-danger" onClick={() => setDeleting(true)}>
            <Trash2 size={14} /> {t("action.delete")}
          </button>
        )
      }
    >
      <FormSection>
        <Field label={t("access.col.name")} error={fe("name")} className="col-span-2">
          {(id) => <input id={id} className="field" autoFocus={!path} placeholder={t("access.path.placeholder")} value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} aria-invalid={!!fe("name")} />}
        </Field>
        {(gateways.length > 0 || through) && (
          <Field label={t("access.path.from")} error={fe("gateway_id")} className="col-span-2">
            {(id) => <Combo<number | null> id={id} value={f.gateway_id ?? null} onChange={begin} options={starts} invalid={!!fe("gateway_id")} />}
          </Field>
        )}
      </FormSection>
      <section className="border-b border-line pt-4 pb-5">
        <h2>
          {t("access.col.hops")}
          {/* As beside the name of a field. */}
          {through && <span className="ml-1.5 text-[13px] font-normal tracking-normal text-ink-3">{t("optional")}</span>}
        </h2>
        <p className={f.hops.length ? "hint mb-3" : "hint"}>{t(through ? "access.hops.hint.gateway" : "access.hops.hint")}</p>
        <ol className="flex flex-col">
          {f.hops.map((h, i) => (
            <li key={i} className="border-t border-line pt-4 pb-5 first:border-t-0 first:pt-0 last:pb-0">
              <div className="mb-2 flex items-center gap-1">
                <span className="flex-1 font-medium">{t("access.hop", { n: i + 1 })}</span>
                <button type="button" className="btn btn-quiet btn-sm btn-icon" disabled={i === 0} onClick={() => move(i, -1)} aria-label={t("access.hop.up")} title={t("access.hop.up")}>
                  <ArrowUp size={14} />
                </button>
                <button
                  type="button"
                  className="btn btn-quiet btn-sm btn-icon"
                  disabled={i === f.hops.length - 1}
                  onClick={() => move(i, 1)}
                  aria-label={t("access.hop.down")}
                  title={t("access.hop.down")}
                >
                  <ArrowDown size={14} />
                </button>
                <button
                  type="button"
                  className="btn btn-quiet btn-sm btn-icon"
                  disabled={f.hops.length === 1 && !through}
                  onClick={() => setF((x) => ({ ...x, hops: x.hops.filter((_, j) => j !== i) }))}
                  aria-label={t("access.hop.remove")}
                  title={t("access.hop.remove")}
                >
                  <X size={14} />
                </button>
              </div>
              <div className="grid grid-cols-[1fr_88px] gap-4">
                <Field label={t("access.field.host")} error={fe(`hops[${i}].host`)}>
                  {(id) => <input id={id} className="field mono" spellCheck={false} placeholder="jump.example.net" value={h.host} onChange={(e) => setHop(i, { host: e.target.value })} />}
                </Field>
                <Field label={t("access.field.port")} error={fe(`hops[${i}].port`)}>
                  {(id) => <input id={id} className="field mono" type="number" min={1} max={65535} value={h.port} onChange={(e) => setHop(i, { port: Number(e.target.value) || 22 })} />}
                </Field>
                <Field label={t("access.col.credential")} hint={creds.length === 0 ? t("access.no_fit", { purpose: t("access.purpose.ssh") }) : undefined} error={fe(`hops[${i}].credential_id`)} className="col-span-2">
                  {(id) => <Combo id={id} value={h.credential_id} onChange={(v) => setHop(i, { credential_id: v })} placeholder={t("access.pick")} options={credOptions} />}
                </Field>
              </div>
            </li>
          ))}
        </ol>
        <button type="button" className="btn mt-4" disabled={f.hops.length >= MAX_HOPS} onClick={() => setF((x) => ({ ...x, hops: [...x.hops, { host: "", port: 22, credential_id: 0 }] }))}>
          <Plus size={14} /> {t("access.hop.add")}
        </button>
      </section>
      <section className="pt-4">
        <Field label={t("device.description")} optional>
          {(id) => <Write id={id} rows={2} value={f.description ?? ""} onChange={(v) => setF({ ...f, description: v })} />}
        </Field>
      </section>
      {deleting && path && path.devices > 0 && <InUse title={t("access.path.used.title", { name: path.name })} body={t("access.path.delete.body")} n={path.devices} by={`access_path=${path.id}`} onClose={() => setDeleting(false)} />}
      {deleting && path && !path.devices && (
        <Confirm
          title={t("access.path.delete.title", { name: path.name })}
          action={t("action.delete")}
          name={path.name}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await call(api.DELETE("/access-paths/{id}", { params: { path: { id: path.id } }, headers: ifMatch(path.version) }));
            toast(t("access.path.deleted", { name: path.name }));
            qc.invalidateQueries({ queryKey: ["access-paths"] });
            onClose();
          }}
        />
      )}
    </EditSheet>
  );
}
