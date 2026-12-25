// Gateways: programs that run in another network and connect outwards to this server, which then reaches the devices
// there from where they stand. An access path begins at one. Adding one ends with the command that starts it, and with
// the word that it is connected.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { KeyRound, Plus, Radar, Trash2 } from "lucide-react";
import { useMemo, useState } from "react";
import { Link } from "react-router";
import { ApiError, api, call, ifMatch, type S } from "../../api/client";
import { useInfo } from "../../api/queries";
import { Empty, ErrorNote } from "../../components/Bits";
import { CodeBlock, withCode } from "../../components/Code";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Field, Segmented, Toggle } from "../../components/Fields";
import { can } from "../../components/Header";
import { Confirm, Sheet, useToast } from "../../components/Layer";
import { SkeletonRows, useArrive } from "../../components/Skeleton";
import { ago, formatTime, useT } from "../../i18n";
import { base } from "../../lib/base";
import { hows, startGateway, type How } from "../../lib/gateway";
import type { ListQ } from "./Credentials";

type Gateway = S["Gateway"];

// Whether one is there: that one is away matters where devices are reached through it.
export const gatewayState = (g: Pick<Gateway, "linked" | "lost_at">) => (g.linked ? "linked" : g.lost_at ? "lost" : "never");
const dotOf = (g: Gateway) => (g.linked ? "dot-ok" : g.devices > 0 ? "dot-bad" : "");

function State({ g }: { g: Gateway }) {
  const ctx = useT();
  const { t } = ctx;
  const at = g.linked ? g.linked_at : g.lost_at;
  const why = !g.linked && g.lost_why ? t(`issue.gateway.offline.${g.lost_why}`) : "";
  return (
    <span className="flex items-baseline gap-2">
      <span className={`dot ${dotOf(g)} relative -top-px`} />
      {/* On a phone why and since when go under it: beside it they pushed the devices out of the list. */}
      <span className="flex min-w-0 flex-wrap gap-x-2 max-sm:flex-col">
        <span className={`whitespace-nowrap ${!g.linked && g.devices > 0 ? "text-bad" : ""}`}>{t(`gateways.state.${gatewayState(g)}`)}</span>
        {(at || why) && <span className="text-ink-3">{[why, at && ago(ctx, at)].filter(Boolean).join(", ")}</span>}
      </span>
    </span>
  );
}

export function Gateways({ me, list, adding, onAdd, onAdded }: { me: S["Me"]; list: ListQ<Gateway>; adding: boolean; onAdd: () => void; onAdded: () => void }) {
  const { t } = useT();
  const [open, setOpen] = useState<number | null>(null);
  const admin = can(me, "admin");
  const items = list.data?.items ?? [];
  const arrive = useArrive(!!list.data);
  const editing = items.find((g) => g.id === open);
  if (list.error && !list.data) return <ErrorNote error={list.error} retry={() => list.refetch()} />;
  return (
    <>
      <div className="panel overflow-hidden">
        <div className="overflow-x-auto">
          <table className="table">
            <thead>
              <tr>
                <th>{t("access.col.name")}</th>
                <th>{t("access.col.state")}</th>
                <th className="hidden md:table-cell">{t("gateways.col.from")}</th>
                <th className="hidden lg:table-cell">{t("gateways.col.networks")}</th>
                <th className="num">{t("access.col.devices")}</th>
                <th className="num hidden sm:table-cell">{t("gateways.col.connections")}</th>
              </tr>
            </thead>
            <tbody className={arrive}>
              {!list.data && <SkeletonRows rows={2} cols={["", "", "hidden md:table-cell", "hidden lg:table-cell", "num", "num hidden sm:table-cell"]} />}
              {items.map((g) => (
                <tr key={g.id} onClick={admin ? () => setOpen(g.id) : undefined} tabIndex={admin ? 0 : undefined} onKeyDown={admin ? (e) => e.key === "Enter" && e.target === e.currentTarget && setOpen(g.id) : undefined}>
                  <td className="font-medium" title={g.description || undefined}>
                    {g.name}
                  </td>
                  <td className="max-sm:py-2.5">
                    <State g={g} />
                  </td>
                  <td className="hidden md:table-cell">
                    {g.host && <span className="mr-2">{g.host}</span>}
                    <span className="mono text-ink-3">{g.address}</span>
                  </td>
                  <td className="mono hidden lg:table-cell" title={g.networks.length > 2 ? g.networks.join("\n") : undefined}>
                    {g.networks.slice(0, 2).join(", ")}
                    {g.networks.length > 2 && <span className="text-ink-3"> +{g.networks.length - 2}</span>}
                  </td>
                  <td className="num mono">{g.devices || <span className="text-ink-3">0</span>}</td>
                  <td className="num mono hidden sm:table-cell">{g.connections || <span className="text-ink-3">0</span>}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {list.data && items.length === 0 && (
            <Empty
              title={
                <span className="flex flex-col items-center gap-1.5">
                  <span className="text-ink">{t("gateways.none")}</span>
                  <span className="max-w-[560px] text-balance">{t("gateways.none.body")}</span>
                </span>
              }
              action={
                admin && (
                  <button className="btn btn-primary" onClick={onAdd}>
                    <Plus size={14} /> {t("access.add.gateways")}
                  </button>
                )
              }
            />
          )}
        </div>
      </div>
      {adding && <AddGateway names={items.map((g) => g.name)} onClose={onAdded} />}
      {editing && !adding && <GatewayForm key={editing.id} gateway={editing} onClose={() => setOpen(null)} />}
    </>
  );
}

type Form = { name: string; description: string; keep_reading: boolean };
const shape = (g?: Gateway): Form => ({ name: g?.name ?? "", description: g?.description ?? "", keep_reading: g?.keep_reading ?? false });

// Fields are those of a gateway, of a new one and of one that is there.
function GatewayFields({ f, set, fe, fresh }: { f: Form; set: (v: Partial<Form>) => void; fe: (field: string) => string | undefined; fresh?: boolean }) {
  const { t } = useT();
  return (
    <>
      <Field label={t("access.col.name")} error={fe("name")} className="col-span-2">
        {(id) => <input id={id} className="field" autoFocus={fresh} autoComplete="off" maxLength={100} placeholder={t("gateways.placeholder")} value={f.name} onChange={(e) => set({ name: e.target.value })} aria-invalid={!!fe("name")} />}
      </Field>
      <Field label={t("device.description")} optional className="col-span-2">
        {(id) => <textarea id={id} className="field" rows={2} maxLength={2000} value={f.description} onChange={(e) => set({ description: e.target.value })} />}
      </Field>
      <Field label={t("gateways.keep")} hint={t("gateways.keep.hint")} className="col-span-2">
        {(id) => <Toggle id={id} checked={f.keep_reading} onChange={(keep_reading) => set({ keep_reading })} />}
      </Field>
    </>
  );
}

type Made = { gateway: Gateway; token: string; path?: S["AccessPath"] };

// AddGateway makes the gateway, its token and the path that begins at it, and goes on with how it is started.
function AddGateway({ names, onClose }: { names: string[]; onClose: () => void }) {
  const { t } = useT();
  const qc = useQueryClient();
  const toast = useToast();
  const start = useMemo(() => shape(), []);
  const [f, setF] = useState(start);
  const [withPath, setWithPath] = useState(true);
  const [made, setMade] = useState<Made | null>(null);
  const taken = names.some((n) => n.toLowerCase() === f.name.trim().toLowerCase());
  const state = useSave<Made>({
    run: async () => {
      const body = { ...f, name: f.name.trim(), description: f.description.trim() };
      const gateway = await call(api.POST("/gateways", { body }));
      const { token } = await call(api.POST("/gateways/{id}/token", { params: { path: { id: gateway.id } } }));
      let path: Made["path"];
      // The gateway is there by now, and its token is shown this once: a path that cannot be made does not take that away.
      if (withPath) path = await pathThrough(gateway).catch(() => (toast(t("gateways.path.failed"), "bad"), undefined));
      return { gateway, token, path };
    },
    done: (v) => {
      for (const k of ["gateways", "access-paths"]) void qc.invalidateQueries({ queryKey: [k] });
      setMade(v);
    },
    words: (field, code) => (field === "name" && code === "taken" ? t("access.error.name_taken") : undefined),
  });
  if (made) return <StartSheet made={made} onClose={onClose} />;
  return (
    <EditSheet
      title={t("access.add.gateways")}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start) || !withPath}
      state={state}
      canSave={f.name.trim() !== "" && !taken}
      creating
      width={560}
    >
      <FormSection>
        <GatewayFields fresh f={f} set={(v) => setF((x) => ({ ...x, ...v }))} fe={(k) => (k === "name" && taken ? t("access.error.name_taken") : state.fe(k))} />
        <Field label={t("gateways.path.also")} hint={t("gateways.path.also.hint")} className="col-span-2">
          {(id) => <Toggle id={id} checked={withPath} onChange={setWithPath} />}
        </Field>
      </FormSection>
    </EditSheet>
  );
}

// pathThrough is an access path that begins at a gateway and has no hosts after it, by the gateway's name or, where a
// path has that, by one beside it.
async function pathThrough(g: Gateway): Promise<S["AccessPath"]> {
  const make = (name: string) => call(api.POST("/access-paths", { body: { name, gateway_id: g.id, hops: [] } }));
  return make(g.name).catch((e) => {
    if (e instanceof ApiError && e.problem.fields?.some((x) => x.field === "name")) return make(`${g.name} (gateway)`);
    throw e;
  });
}

// StartSheet has the command that starts a gateway, with its token, and waits for it with whoever runs that.
function StartSheet({ made: { gateway, token, path }, onClose }: { made: Made; onClose: () => void }) {
  const { t } = useT();
  const info = useInfo().data;
  const [how, setHow] = useState<How>("docker");
  const now = useQuery({ queryKey: ["gateways"], queryFn: () => call(api.GET("/gateways")), refetchInterval: 5000 }).data?.items.find((g) => g.id === gateway.id);
  const text = startGateway(how, { server: window.location.origin + base, token, version: info?.version ?? "" });
  return (
    <Sheet
      still
      title={t("gateways.start", { name: gateway.name })}
      onClose={onClose}
      width={680}
      footer={
        <>
          <span className="flex-1" />
          <button className="btn btn-primary" onClick={onClose}>
            {t("action.done")}
          </button>
        </>
      }
    >
      <FormSection>
        <div className="col-span-2 flex flex-col gap-3">
          <p className="text-ink-2">{t("gateways.start.body")}</p>
          <Segmented label={t("gateways.start.how")} value={how} onChange={setHow} options={hows.map((v) => ({ value: v, label: t(`gateways.start.${v}`) }))} />
          <CodeBlock key={how} lines text={text} />
          <p className="hint">{withCode(t("gateways.start.allow"))}</p>
        </div>
      </FormSection>
      <FormSection>
        <div className="col-span-2 flex min-h-[52px] flex-col justify-center gap-1" role="status">
          <span className="flex items-baseline gap-2">
            <span className={`dot ${now?.linked ? "dot-ok" : "dot-wait"} relative -top-px`} />
            <span className="font-medium">{t(now?.linked ? "gateways.state.linked" : "gateways.start.waiting")}</span>
            {now?.linked && <span className="min-w-0 truncate text-ink-3">{[now.host, now.address].filter(Boolean).join(", ")}</span>}
          </span>
          {now?.linked && path && <span className="text-ink-2">{t("gateways.start.path", { path: path.name })}</span>}
        </div>
        {now?.linked && path && (
          <Link className="btn col-span-2 justify-self-start" to={`/devices/find?path=${path.id}`} onClick={onClose}>
            <Radar size={14} /> {t("gateways.start.find")}
          </Link>
        )}
      </FormSection>
    </Sheet>
  );
}

function Programs({ g }: { g: Gateway }) {
  const to = g.networks.join(", ");
  return (
    <ul className="grid gap-1">
      {g.programs.map((p, i) => (
        <li key={i}>
          {[p.host, p.address, p.program !== g.program && p.program].filter(Boolean).join(", ")}
          {p.networks.join(", ") !== to && <div className="mono text-ink-3">{p.networks.join(", ")}</div>}
        </li>
      ))}
    </ul>
  );
}

function GatewayForm({ gateway: g, onClose }: { gateway: Gateway; onClose: () => void }) {
  const ctx = useT();
  const { t } = ctx;
  const qc = useQueryClient();
  const toast = useToast();
  const info = useInfo().data;
  // What it began with: the list is read again while the sheet is open, as its state goes on.
  const [first] = useState(g);
  const start = useMemo(() => shape(first), [first]);
  const [f, setF] = useState(start);
  const [asking, setAsking] = useState<"delete" | "token" | null>(null);
  const [made, setMade] = useState<Made | null>(null);
  const again = () => void qc.invalidateQueries({ queryKey: ["gateways"] });
  const state = useSave({
    version: first.version,
    form: { start, value: f, set: setF, from: (v: Gateway) => shape(v) },
    run: (version, f) => call(api.PUT("/gateways/{id}", { params: { path: { id: g.id } }, body: { ...f, name: f.name.trim(), description: f.description.trim() }, headers: ifMatch(version) })),
    done: () => {
      toast(t("gateways.saved"));
      for (const k of ["gateways", "access-paths"]) void qc.invalidateQueries({ queryKey: [k] });
      onClose();
    },
    words: (field, code) => (field === "name" && code === "taken" ? t("access.error.name_taken") : undefined),
  });
  if (made) return <StartSheet made={made} onClose={onClose} />;
  const facts: [string, React.ReactNode][] = [
    [t("access.col.state"), <State key="s" g={g} />],
    // With more than one: where each is, and where it goes when that is another place than the first one does.
    [t("gateways.col.from"), g.programs.length > 1 ? <Programs key="p" g={g} /> : g.address && [g.host, g.address].filter(Boolean).join(", ")],
    [
      t("gateways.addresses"),
      g.addresses.length > 1 && (
        <ul key="a">
          {g.addresses.map((a) => (
            <li key={a.address}>{t("gateways.addresses.first", { address: a.address, at: ago(ctx, a.first_at) })}</li>
          ))}
        </ul>
      ),
    ],
    [t("gateways.version"), g.program],
    [t("gateways.col.networks"), g.networks.length > 0 && <span className="mono">{g.networks.join(", ")}</span>],
    [t("gateways.reads"), g.linked && (g.reads_there ? t("gateways.reads.there") : g.reads_not === "other_version" ? t("gateways.reads.other", { gateway: g.program, server: info?.version ?? "" }) : t("gateways.reads.here"))],
    [t("gateways.col.connections"), g.linked && String(g.connections)],
    [t("gateways.late"), g.waiting > 0 ? t("gateways.late.waiting", { n: g.waiting, at: formatTime(ctx, g.waiting_from) }) : g.handed_over > 0 && t("gateways.late.done", { n: g.handed_over, at: ago(ctx, g.handed_at) })],
  ];
  return (
    <EditSheet
      title={first.name}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={f.name.trim() !== ""}
      width={560}
      footerStart={
        <button className="btn btn-quiet btn-danger" onClick={() => setAsking("delete")}>
          <Trash2 size={14} /> {t("action.delete")}
        </button>
      }
    >
      <FormSection>
        <dl className="col-span-2 grid grid-cols-[132px_minmax(0,1fr)] gap-x-4 gap-y-2.5">
          {facts
            .filter(([, v]) => v)
            .map(([k, v]) => (
              <div key={k} className="contents">
                <dt className="text-ink-3">{k}</dt>
                <dd className="min-w-0 [overflow-wrap:anywhere]">{v}</dd>
              </div>
            ))}
        </dl>
        <button type="button" className="btn col-span-2 justify-self-start" onClick={() => (g.has_token ? setAsking("token") : void renew())}>
          <KeyRound size={14} /> {t(g.has_token ? "gateways.token.again" : "gateways.token.make")}
        </button>
      </FormSection>
      <FormSection>
        <GatewayFields f={f} set={(v) => setF((x) => ({ ...x, ...v }))} fe={state.fe} />
      </FormSection>
      {asking === "token" && (
        <Confirm title={t("gateways.token.title", { name: first.name })} body={t(g.linked ? "gateways.token.body.linked" : "gateways.token.body")} action={t("gateways.token.again")} onClose={() => setAsking(null)} onConfirm={renew} />
      )}
      {asking === "delete" && (
        <Confirm
          title={t("gateways.delete.title", { name: first.name })}
          body={t(g.paths > 0 ? "gateways.delete.used" : "gateways.delete.body")}
          action={t("action.delete")}
          name={first.name}
          onClose={() => setAsking(null)}
          onConfirm={async () => {
            await call(api.DELETE("/gateways/{id}", { params: { path: { id: g.id } }, headers: ifMatch(g.version) }));
            toast(t("gateways.deleted", { name: first.name }));
            again();
            onClose();
          }}
        />
      )}
    </EditSheet>
  );
  async function renew() {
    const { token } = await call(api.POST("/gateways/{id}/token", { params: { path: { id: g.id } } }));
    again();
    setAsking(null);
    setMade({ gateway: g, token });
  }
}
