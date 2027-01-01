// Gateways: programs that run in another network and connect outwards to this server, which then reaches the devices
// there from where they stand. An access path begins at one. Adding one ends with the command that starts it, and with
// the word that it is connected.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { KeyRound, Plus, Radar, Trash2 } from "lucide-react";
import { useMemo, useRef, useState } from "react";
import { Link } from "react-router";
import { ApiError, api, call, ifMatch, type S } from "../../api/client";
import { useInfo } from "../../api/queries";
import { Ago } from "../../components/Ago";
import { Empty, ErrorNote, Name, useProblemText } from "../../components/Bits";
import { CodeBlock, withCode } from "../../components/Code";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Field, Segmented, Toggle } from "../../components/Fields";
import { can } from "../../components/Header";
import { Confirm, Dialog, Sheet, useToast } from "../../components/Layer";
import { SkeletonRows, useArrive } from "../../components/Skeleton";
import { ListBox } from "../../components/ListBox";
import { Write } from "../../components/Write";
import { Prose } from "../../components/Prose";
import { ago, formatTime, useT } from "../../i18n";
import { base } from "../../lib/base";
import { gatewayLog, hows, namedOf, networksOf, onlyHere, serverOf, startGateway, type How } from "../../lib/gateway";
import { plain } from "../../lib/markdown";
import type { ListQ } from "./Credentials";

type Gateway = S["Gateway"];

// Whether one is there: that one is away matters where devices are reached through it.
export const gatewayState = (g: Pick<Gateway, "linked" | "lost_at">) => (g.linked ? "linked" : g.lost_at ? "lost" : "never");
// Those that are away come first, as they are what one looks for among many; then by name, as the server has them.
const rank = (g: Gateway) => (g.linked ? 2 : g.devices > 0 ? 0 : 1);
const dotOf = (g: Gateway) => (g.linked ? "dot-ok" : g.devices > 0 ? "dot-bad" : "");

// row is for a list: on one line, so that the rows are of one height, but for a phone.
function State({ g, row }: { g: Gateway; row?: boolean }) {
  const ctx = useT();
  const { t } = ctx;
  const at = g.linked ? g.linked_at : g.lost_at;
  // That the connection was lost is what the state says already.
  const why = !g.linked && g.lost_why && g.lost_why !== "broken" ? t(`issue.gateway.offline.${g.lost_why}`) : "";
  return (
    <span className="flex items-baseline gap-2">
      <span className={`dot ${dotOf(g)} relative -top-px`} />
      {/* On a phone why and since when go under it: beside it they pushed the devices out of the list. */}
      <span className={`flex min-w-0 gap-x-2 max-sm:flex-col ${row ? "whitespace-nowrap" : "flex-wrap"}`}>
        <span className={`whitespace-nowrap ${!g.linked && g.devices > 0 ? "text-bad" : ""}`}>{t(`gateways.state.${gatewayState(g)}`)}</span>
        {(at || why) && (
          <span className="text-ink-3">
            {/* On a phone a row of the list has no room for why, which its sheet has. */}
            {why && <span className={row && at ? "max-sm:hidden" : ""}>{at ? `${why}, ` : why}</span>}
            {at && <Ago at={at} />}
          </span>
        )}
      </span>
    </span>
  );
}

// The devices are the last column where there is no room for the connections, and end where the pane's other words do.
const last = "num max-[1399px]:!pr-[var(--edge)]";

export function Gateways({ me, list, adding, onAdd, onAdded }: { me: S["Me"]; list: ListQ<Gateway>; adding: boolean; onAdd: () => void; onAdded: () => void }) {
  const { t } = useT();
  const [open, setOpen] = useState<number | null>(null);
  const admin = can(me, "admin");
  const items = useMemo(() => [...(list.data?.items ?? [])].sort((a, b) => rank(a) - rank(b)), [list.data]);
  const release = useInfo().data?.version;
  const arrive = useArrive(!!list.data);
  const editing = items.find((g) => g.id === open);
  // An operator reads what an admin changes: which release one runs, and where it goes.
  const opens = (g: Gateway) => ({ onClick: () => setOpen(g.id), tabIndex: 0, onKeyDown: (e: React.KeyboardEvent) => e.key === "Enter" && e.target === e.currentTarget && setOpen(g.id) });
  if (list.error && !list.data) return <ErrorNote error={list.error} retry={() => list.refetch()} />;
  return (
    <>
      <div className="panel overflow-clip">
        <ListBox>
          <table className="table">
            <thead>
              <tr>
                <th>{t("access.col.name")}</th>
                <th>{t("access.col.state")}</th>
                <th className="hidden md:table-cell">{t("gateways.col.from")}</th>
                <th className="hidden xl:table-cell">{t("gateways.col.networks")}</th>
                <th className={last}>{t("access.col.devices")}</th>
                <th className="num hidden min-[1400px]:table-cell">{t("gateways.col.connections")}</th>
              </tr>
            </thead>
            <tbody className={arrive}>
              {!list.data && <SkeletonRows rows={2} cols={["", "", "hidden md:table-cell", "hidden xl:table-cell", last, "num hidden min-[1400px]:table-cell"]} />}
              {items.map((g) => (
                <tr key={g.id} {...opens(g)}>
                  <td>
                    <Name title={[g.name, plain(g.description ?? "")].filter(Boolean).join("\n")} className="font-medium">
                      {g.name}
                    </Name>
                  </td>
                  <td className="max-sm:py-2.5">
                    <span className="flex items-baseline gap-2.5">
                      <State g={g} row />
                      {/* Every one of another release is to be updated, and here is where they all are. */}
                      {g.linked && g.reads_not === "other_version" && (
                        <span className="tag tag-warn mono max-sm:hidden" title={t("gateways.reads.other", { gateway: g.program, server: release ?? "" })}>
                          {g.program}
                        </span>
                      )}
                    </span>
                  </td>
                  <td className="hidden md:table-cell">
                    <span className="flex max-w-[260px] items-baseline gap-2 2xl:max-w-[360px]">
                      {g.host && (
                        <span className="hidden min-w-0 truncate lg:inline" title={g.host.length > 20 ? g.host : undefined}>
                          {g.host}
                        </span>
                      )}
                      <span className="mono text-ink-3">{g.address}</span>
                      {g.programs.length > 1 && <span className="text-ink-3">+{g.programs.length - 1}</span>}
                    </span>
                  </td>
                  <td className="mono hidden xl:table-cell" title={g.networks.length > 2 ? g.networks.join("\n") : undefined}>
                    {g.networks.slice(0, 2).join(", ")}
                    {g.networks.length > 2 && <span className="text-ink-3"> +{g.networks.length - 2}</span>}
                  </td>
                  <td className={`mono ${last}`}>
                    <Devices n={g.devices} by={`gateway=${g.id}`} />
                  </td>
                  <td className="num hidden min-[1400px]:table-cell">{g.connections || <span className="text-ink-3">0</span>}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {list.data && items.length === 0 && (
            <Empty
              of="way"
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
        </ListBox>
      </div>
      {adding && <AddGateway names={items.map((g) => g.name)} onClose={onAdded} />}
      {editing && !adding && (admin ? <GatewayForm key={editing.id} gateway={editing} onClose={() => setOpen(null)} /> : <GatewaySheet key={editing.id} gateway={editing} onClose={() => setOpen(null)} />)}
    </>
  );
}

// Devices is how many go by a gateway or a path, which leads to them. For a finger it takes the height of its row, as the
// row opens something else.
export function Devices({ n, by }: { n: number; by: string }) {
  if (!n) return <span className="text-ink-3">0</span>;
  return (
    <Link to={`/devices?${by}`} className="hover:underline pointer-coarse:-my-3 pointer-coarse:-mr-3 pointer-coarse:inline-flex pointer-coarse:min-h-11 pointer-coarse:min-w-11 pointer-coarse:items-center pointer-coarse:justify-end pointer-coarse:pr-3" onClick={(e) => e.stopPropagation()} onKeyDown={(e) => e.stopPropagation()}>
      {n}
    </Link>
  );
}

// InUse is said in the place of the question whether to delete a gateway or a path that devices go by: it would be
// refused, and asked for its name first. It leads to them.
export function InUse({ title, body, n, by, onClose }: { title: string; body: string; n: number; by: string; onClose: () => void }) {
  const { t } = useT();
  return (
    <Dialog
      title={title}
      onClose={onClose}
      actions={
        <>
          <Link className="btn" to={`/devices?${by}`}>
            {t("access.used.show", { n })}
          </Link>
          <button type="button" className="btn btn-primary" autoFocus onClick={onClose}>
            {t("action.close")}
          </button>
        </>
      }
    >
      {body}
    </Dialog>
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
        {(id) => <Write id={id} rows={2} value={f.description} onChange={(v) => set({ description: v })} />}
      </Field>
      <Field label={t("gateways.keep")} hint={t("gateways.keep.hint")} className="col-span-2">
        {(id) => <Toggle id={id} checked={f.keep_reading} onChange={(keep_reading) => set({ keep_reading })} />}
      </Field>
    </>
  );
}

// again is of a token made anew, for a gateway that is there already.
type Made = { gateway: Gateway; token: string; path?: S["AccessPath"]; again?: boolean };

// AddGateway makes the gateway, its token and the path that begins at it, and goes on with how it is started.
function AddGateway({ names, onClose }: { names: string[]; onClose: () => void }) {
  const { t } = useT();
  const qc = useQueryClient();
  const toast = useToast();
  const start = useMemo(() => shape(), []);
  const [f, setF] = useState(start);
  const [withPath, setWithPath] = useState(true);
  const [made, setMade] = useState<Made | null>(null);
  // The one that was made when what comes after it failed: pressed again, it goes on from there.
  const begun = useRef<{ gateway: Gateway; sent: string } | null>(null);
  const taken = names.some((n) => n.toLowerCase() === f.name.trim().toLowerCase() && n !== begun.current?.gateway.name);
  const state = useSave<Made>({
    run: async () => {
      const body = { ...f, name: f.name.trim(), description: f.description.trim() };
      const was = begun.current;
      // As it was sent before it is saved already, whatever became of the answer about its token.
      const gateway = !was ? await call(api.POST("/gateways", { body })) : JSON.stringify(body) === was.sent ? was.gateway : await call(api.PUT("/gateways/{id}", { params: { path: { id: was.gateway.id } }, body, headers: ifMatch(was.gateway.version) }));
      begun.current = { gateway, sent: JSON.stringify(body) };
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
function StartSheet({ made: { gateway, token, path, again }, onClose }: { made: Made; onClose: () => void }) {
  const { t } = useT();
  const info = useInfo().data;
  const [how, setHow] = useState<How>("docker");
  // What people open is not always what another network reaches: somebody at the server itself has localhost here.
  const [typed, setTyped] = useState<string | null>(null);
  const address = typed ?? (info?.public_url || window.location.origin + base);
  const server = serverOf(address);
  // One that was held to some networks is not let into all of them by a new token.
  const [to, setTo] = useState(() => (again ? namedOf(gateway.networks) : ""));
  const networks = networksOf(to);
  const [leaving, setLeaving] = useState(false);
  const now = useQuery({ queryKey: ["gateways"], queryFn: () => call(api.GET("/gateways")), refetchInterval: 5000 }).data?.items.find((g) => g.id === gateway.id);
  const text = startGateway(how, { server: server ?? "https://dcimsum.example.com", token, version: info?.version ?? "", networks: networks ?? [], again });
  const log = gatewayLog[how];
  return (
    <Sheet
      still
      title={t("gateways.start", { name: gateway.name })}
      onClose={onClose}
      // The token is seen this once, so Escape does not take it away; the button under it does, which says that one is done.
      hold={() => {
        if (!now?.linked) setLeaving(true);
        return !now?.linked;
      }}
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
        <p className="col-span-2 text-ink-2">{t("gateways.start.body")}</p>
        <Field label={t("gateways.start.server")} error={server === null ? t("gateways.start.server.bad") : onlyHere(server) ? t("gateways.start.server.here") : undefined} className="col-span-2 sm:col-span-1">
          {/* Whoever copies the address of this page has it with the page. */}
          {(id) => <input id={id} className="field mono" spellCheck={false} autoComplete="off" value={address} onChange={(e) => setTyped(e.target.value.replace(/\/access\/gateways\/?\s*$/, ""))} aria-invalid={server === null || onlyHere(server)} />}
        </Field>
        <Field label={t("gateways.start.networks")} optional hint={t("gateways.start.networks.hint")} error={networks === null ? t("gateways.start.networks.bad") : undefined} className="col-span-2 sm:col-span-1">
          {(id) => <input id={id} className="field mono" spellCheck={false} autoComplete="off" placeholder="10.40.0.0/16" value={to} onChange={(e) => setTo(e.target.value)} aria-invalid={networks === null} />}
        </Field>
        <div className="col-span-2 flex flex-col gap-3">
          <Segmented label={t("gateways.start.how")} value={how} onChange={setHow} options={hows.map((v) => ({ value: v, label: t(`gateways.start.${v}`) }))} />
          {/* With a field that is wrong it would be another gateway than was meant, let into every private network. */}
          <CodeBlock key={how} lines off={server === null || networks === null} text={text} />
        </div>
      </FormSection>
      <FormSection>
        <div className="col-span-2 flex min-h-[52px] flex-col justify-center gap-1" role="status">
          <span className="flex items-baseline gap-2">
            <span className={`dot ${now?.linked ? "dot-ok" : "dot-wait"} relative -top-px`} />
            <span className="font-medium">{t(now?.linked ? "gateways.state.linked" : "gateways.start.waiting")}</span>
            {now?.linked && <span className="min-w-0 truncate text-ink-3">{[now.host, now.address].filter(Boolean).join(", ")}</span>}
          </span>
          {now?.linked ? path && <span className="text-ink-2">{t("gateways.start.path", { path: path.name })}</span> : <span className="text-ink-2">{withCode(log ? t("gateways.start.log", { log }) : t("gateways.start.log.hand"))}</span>}
        </div>
        {now?.linked && path && (
          <Link className="btn col-span-2 justify-self-start" to={`/devices/find?path=${path.id}`} onClick={onClose}>
            <Radar size={14} /> {t("gateways.start.find")}
          </Link>
        )}
      </FormSection>
      {leaving && <Confirm title={t("gateways.start.leave")} body={t("gateways.start.leave.body")} action={t("action.close")} danger={false} stay onClose={() => setLeaving(false)} onConfirm={async () => onClose()} />}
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

// Facts are what is known of a gateway: whether it is there, from where, and what goes through it.
function Facts({ g }: { g: Gateway }) {
  const ctx = useT();
  const { t } = ctx;
  const info = useInfo().data;
  const facts: [string, React.ReactNode][] = [
    [t("access.col.state"), <State key="s" g={g} />],
    // With more than one: where each is, and where it goes when that is another place than the first one does.
    [t("gateways.col.from"), g.programs.length > 1 ? <Programs key="p" g={g} /> : g.address && [g.host, g.address].filter(Boolean).join(", ")],
    [
      t("gateways.addresses"),
      g.addresses.length > 1 && (
        <ul key="a">
          {g.addresses.map((a) => (
            <li key={a.address}><Ago at={a.first_at} say={(at) => t("gateways.addresses.first", { address: a.address, at })} /></li>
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
  );
}

// GatewaySheet is a gateway for whoever may not change it.
function GatewaySheet({ gateway: g, onClose }: { gateway: Gateway; onClose: () => void }) {
  return (
    <Sheet title={g.name} subtitle={g.description ? <Prose text={g.description} /> : undefined} onClose={onClose} width={560}>
      <FormSection>
        <Facts g={g} />
      </FormSection>
    </Sheet>
  );
}

function GatewayForm({ gateway: g, onClose }: { gateway: Gateway; onClose: () => void }) {
  const { t } = useT();
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  // What it began with: the list is read again while the sheet is open, as its state goes on.
  const [first] = useState(g);
  const start = useMemo(() => shape(first), [first]);
  const [f, setF] = useState(start);
  // What the next change is made from: one that went through and was not followed by its token moves it on.
  const version = useRef(first.version);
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
  return (
    <EditSheet
      title={first.name}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={f.name.trim() !== ""}
      creating={false}
      width={560}
      footerStart={
        <button className="btn btn-quiet btn-danger" onClick={() => setAsking("delete")}>
          <Trash2 size={14} /> {t("action.delete")}
        </button>
      }
    >
      <FormSection>
        <Facts g={g} />
        <button type="button" className="btn col-span-2 justify-self-start" onClick={() => (g.has_token ? setAsking("token") : void renew().catch((e) => toast(problem(e), "bad")))}>
          <KeyRound size={14} /> {t(g.has_token ? "gateways.token.again" : "gateways.token.make")}
        </button>
      </FormSection>
      <FormSection>
        <GatewayFields f={f} set={(v) => setF((x) => ({ ...x, ...v }))} fe={state.fe} />
      </FormSection>
      {asking === "token" && (
        <Confirm title={t("gateways.token.title", { name: first.name })} body={t(g.linked ? "gateways.token.body.linked" : "gateways.token.body")} action={t("gateways.token.again")} onClose={() => setAsking(null)} onConfirm={renew} />
      )}
      {asking === "delete" && g.devices > 0 && <InUse title={t("gateways.used.title", { name: first.name })} body={t("gateways.delete.used")} n={g.devices} by={`gateway=${g.id}`} onClose={() => setAsking(null)} />}
      {asking === "delete" && !g.devices && (
        <Confirm
          title={t("gateways.delete.title", { name: first.name })}
          body={t(g.paths > 0 ? "gateways.delete.paths" : "gateways.delete.body")}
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
    // What was changed in the sheet is saved with it, as the sheet gives way to the command.
    if (JSON.stringify(f) !== JSON.stringify(start)) version.current = (await call(api.PUT("/gateways/{id}", { params: { path: { id: g.id } }, body: { ...f, name: f.name.trim(), description: f.description.trim() }, headers: ifMatch(version.current) }))).version;
    const { token } = await call(api.POST("/gateways/{id}/token", { params: { path: { id: g.id } } }));
    again();
    setAsking(null);
    setMade({ gateway: g, token, again: g.has_token });
  }
}
