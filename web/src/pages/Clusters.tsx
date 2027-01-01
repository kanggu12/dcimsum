// The clusters: the Kubernetes, Slurm and Prometheus that are read, each with how its nodes are, and
// under them the nodes themselves with the device each is. The filters live in the address bar, so
// that the nodes that are down, or those no device was found for, can be sent as a link.
import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Pencil, Plus, RefreshCw, Search, X } from "lucide-react";
import { useEffect, useMemo, useState, type ReactNode } from "react";
import { Link, useSearchParams } from "react-router";
import { ask } from "../api/ask";
import { ApiError, api, call, type S } from "../api/client";
import { Ago } from "../components/Ago";
import { Empty, ErrorNote, PageHead, useProblemText } from "../components/Bits";
import { Fact, Flag } from "../components/Emphasis";
import { Combo } from "../components/Fields";
import { can } from "../components/Header";
import { useToast } from "../components/Layer";
import { Parts } from "../components/Mini";
import { NodeDot, NodeReason, NodeWord } from "../components/NodeState";
import { Sk, SkButton, SkText, SkeletonRows, useArrive } from "../components/Skeleton";
import { ListBox } from "../components/ListBox";
import { useT } from "../i18n";
import { nodePaint, nodeStates, type NodeState } from "../lib/cluster";
import { useSought } from "../lib/listquery";
import { LOW, useMatch } from "../lib/match";
import { offsetOf } from "../lib/route";
import { ClusterForm } from "./clusters/ClusterForm";
import { NodeSheet } from "./clusters/NodeSheet";
import { useWhy } from "./clusters/words";
import { Since } from "./device/parts";
import { everywhere, noneFor } from "../lib/where";
import { plain } from "../lib/markdown";
import { PageFoot, usePaged } from "../components/Paged";

const PIECE = 50;

export default function Clusters({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const admin = can(me, "admin");
  const [adding, setAdding] = useState(false);
  const [editing, setEditing] = useState<S["Cluster"] | null>(null);
  const [params, setParams] = useSearchParams();
  const list = useQuery(ask.clusters());
  const items = list.data?.items ?? [];
  const arrive = useArrive(!!list.data);
  const total = items.reduce((a, c) => a + c.nodes.total, 0);
  const down = items.reduce((a, c) => a + (c.enabled ? c.nodes.down : 0), 0);
  const add = (
    <button className="btn btn-primary" onClick={() => setAdding(true)}>
      <Plus size={14} /> {t("clusters.add")}
    </button>
  );
  // Another filter starts from the first page again.
  const update = (changes: Record<string, string | null>) => {
    const next = new URLSearchParams(params);
    for (const [k, v] of Object.entries(changes)) {
      if (v) next.set(k, v);
      else next.delete(k);
    }
    if (!("offset" in changes)) next.delete("offset");
    setParams(next, { replace: true });
  };

  return (
    <>
      <PageHead
        title={t("clusters.title")}
        facts={list.data ? total > 0 && (
              <>
                <Fact of="clusters.count" with={{ n: total }} />
                {down > 0 && <Flag level="bad" of="clusters.down" with={{ n: down }} on={params.get("state") === "down"} onClick={() => update({ state: params.get("state") === "down" ? null : "down" })} />}
              </>
            ) : !list.error && <SkText w={80} />}
        // With none yet the empty page has the button itself.
        actions={admin && (!list.data ? !list.error && <SkButton w={126} /> : items.length > 0 && add)}
      />
      {list.error && !list.data ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : list.data && items.length === 0 ? (
        <div className="panel">
          <Empty
            of="clusters"
            title={
              <span className="flex flex-col items-center gap-1.5">
                <span className="text-ink">{t(noneFor(me, "clusters.none"))}</span>
                {admin && <span className="max-w-[560px] text-balance">{t("clusters.none.body")}</span>}
              </span>
            }
            action={admin ? add : undefined}
          />
        </div>
      ) : (
        <>
          <section className="panel mb-4 overflow-hidden low:mb-3">
            <ul className={arrive}>
              {!list.data && [0, 1].map((i) => <RowSkeleton key={i} />)}
              {items.map((c) => (
                <Row key={c.id} cluster={c} me={me} onEdit={() => setEditing(c)} onShow={(state) => update({ cluster: items.length > 1 ? String(c.id) : null, state, q: null })} />
              ))}
            </ul>
          </section>
          <Nodes me={me} clusters={items} waiting={!list.data} params={params} update={update} clear={() => setParams(new URLSearchParams(), { replace: true })} />
        </>
      )}
      {(adding || editing) && (
        <ClusterForm
          cluster={editing ?? undefined}
          onClose={() => {
            setEditing(null);
            setAdding(false);
          }}
        />
      )}
    </>
  );
}

// The columns of a cluster's line on a wide window: what it is, its nodes, when it was read, and the
// buttons. Under that they stand over each other, the buttons beside the name.
const line = "grid grid-cols-[minmax(0,1fr)_auto] gap-x-6 gap-y-3 border-b border-line-soft px-5 py-4 last:border-b-0 lg:pt-5 lg:grid-cols-[minmax(160px,220px)_minmax(0,1fr)_minmax(150px,210px)_auto] lg:items-center max-sm:px-4 max-sm:pointer-coarse:pb-3 low:py-1.5";

function Row({ cluster: c, me, onEdit, onShow }: { cluster: S["Cluster"]; me: S["Me"]; onEdit: () => void; onShow: (state: string | null) => void }) {
  const ctx = useT();
  const { t } = ctx;
  const toast = useToast();
  const qc = useQueryClient();
  const problem = useProblemText();
  const why = useWhy();
  const read = useMutation({
    mutationFn: () => call(api.POST("/clusters/{id}/read", { params: { path: { id: c.id } } })),
    onSuccess: (v) => (v.error ? toast(t("clusters.read.bad", { name: c.name, why: why(v.error) }), "bad") : toast(t("clusters.read.done", { name: c.name }))),
    onError: (e) => (e instanceof ApiError && e.code === "not_running" ? toast(t("clusters.read.off"), "info") : toast(problem(e), "bad")),
    onSettled: () => {
      for (const k of ["clusters", "cluster-nodes"]) qc.invalidateQueries({ queryKey: [k] });
    },
  });
  const prometheus = c.kind === "prometheus";
  // In a low window the nodes under these lines are given some of their room.
  const low = useMatch(LOW);
  const states = nodeStates.filter((s) => c.nodes[s] > 0);
  return (
    <li className={line}>
      <div className="min-w-0">
        <p className="flex items-center gap-2.5">
          <span className={`truncate text-[15px] font-semibold ${c.enabled ? "" : "text-ink-2"}`} title={plain(c.description ?? "") || undefined}>
            {c.name}
          </span>
          {!c.enabled && <span className="tag">{t("clusters.off")}</span>}
        </p>
        <p className="truncate text-ink-3">
          {c.software || t(`clusters.kind.${c.kind}`)}
        </p>
      </div>
      <div className={`min-w-0 max-lg:order-last max-lg:col-span-2 ${c.nodes.total > 0 || c.answered_at ? "" : "max-lg:hidden"}`}>
        {c.nodes.total > 0 ? (
          <div className={c.error || !c.enabled ? "opacity-60" : ""}>
            <Parts height={low ? 14 : 22} parts={nodeStates.map((s) => ({ key: s, value: c.nodes[s], label: t(`node.state.${s}`), ...nodePaint[s] }))} />
            <ul className="mt-2 flex flex-wrap gap-x-5 gap-y-1 low:mt-1">
              {states.map((s) => (
                <li key={s}>
                  <button className="flex items-center gap-2 text-ink-2 hover:text-ink" onClick={() => onShow(s)}>
                    <Slat state={s} />
                    {t(`node.state.${s}`)}
                    <span className={`font-semibold tabular-nums ${s === "down" ? "text-bad" : s === "firing" ? "text-warn" : "text-ink"}`}>{c.nodes[s]}</span>
                  </button>
                </li>
              ))}
            </ul>
          </div>
        ) : (
          c.answered_at && (
            <p className="flex items-center gap-2.5 text-ink-2">
              {prometheus && !c.error && <span className="dot dot-ok" />}
              {t(prometheus ? "clusters.no_alerts" : "clusters.no_nodes")}
            </p>
          )
        )}
        {c.left_out > 0 && <p className="mt-2 text-ink-3">{t("clusters.left_out", { n: c.left_out })}</p>}
      </div>
      <div className="min-w-0 max-lg:order-last max-lg:col-span-2">
        {c.error ? (
          <>
            <p className="flex items-start gap-2 text-bad" title={c.detail || undefined}>
              <span className="dot dot-bad mt-1.5" />
              {why(c.error)}
            </p>
            {c.answered_at && <p className="mt-0.5 pl-4 text-ink-3"><Ago at={c.answered_at} say={(at) => t("clusters.states_of", { at })} /></p>}
          </>
        ) : (
          <p className="text-ink-3">{c.answered_at ? <Ago at={c.answered_at} say={(at) => t("clusters.read_at", { at })} /> : t("clusters.waiting")}</p>
        )}
      </div>
      {/* Beside the two lines of the name on a narrow window: in their middle. */}
      <div className="flex items-center gap-2.5">
        {everywhere(me, "operator") && (
          <button className="btn btn-sm btn-icon" disabled={read.isPending} onClick={() => read.mutate()} aria-label={`${t("clusters.read")}: ${c.name}`} title={t("clusters.read")}>
            <RefreshCw size={14} />
          </button>
        )}
        {can(me, "admin") && (
          <button className="btn btn-sm btn-icon" onClick={onEdit} aria-label={t("clusters.edit", { name: c.name })} title={t("action.edit")}>
            <Pencil size={14} />
          </button>
        )}
      </div>
    </li>
  );
}

function RowSkeleton() {
  return (
    <li className={line}>
      <div>
        <div className="flex h-[22px] items-center">
          <SkText w={96} h={13} />
        </div>
        <div className="flex h-5 items-center">
          <SkText w={120} />
        </div>
      </div>
      <div className="max-lg:order-last max-lg:col-span-2">
        <Sk h={22} />
        <div className="mt-2 flex h-5 items-center gap-5">
          <SkText w={72} />
          <SkText w={72} />
        </div>
      </div>
      <div className="max-lg:order-last max-lg:col-span-2">
        <SkText w={110} />
      </div>
      <div />
    </li>
  );
}

// Slat is the swatch of a state in the strip over it.
function Slat({ state }: { state: NodeState }) {
  const { colour, hollow } = nodePaint[state];
  return <span aria-hidden="true" className="h-2.5 w-1.5 flex-none" style={hollow ? { border: `1px solid ${colour}` } : { background: colour }} />;
}

// Nodes is the list of them, the worst first, as the server puts them.
function Nodes({ me, clusters, waiting, params, update, clear }: { me: S["Me"]; clusters: S["Cluster"][]; waiting: boolean; params: URLSearchParams; update: (v: Record<string, string | null>) => void; clear: () => void }) {
  const { t } = useT();
  // Which device a node is belongs to the cluster, and no place has one of its own.
  const operator = everywhere(me, "operator");
  const [open, setOpen] = useState<{ node: S["ClusterNode"]; pick: boolean } | null>(null);
  const q = params.get("q") ?? "";
  const cluster = Number(params.get("cluster")) || 0;
  const state = params.get("state") ?? "";
  const offset = offsetOf(params);
  const [text, setText] = useSought(q, (typed) => update({ q: typed || null }));
  const query = {
    q: q || undefined,
    cluster: cluster || undefined,
    unmatched: state === "unmatched" || undefined,
    state: nodeStates.find((s) => s === state),
  };
  const list = usePaged(
    (at) => queryOptions({ queryKey: ["cluster-nodes", { ...query, ...at }], queryFn: () => call(api.GET("/cluster-nodes", { params: { query: { ...query, ...at } } })) }),
    offset,
    { piece: PIECE },
  );
  const items = list.data?.items ?? [];
  const arrive = useArrive(!!list.data);
  const past = list.past;
  useEffect(() => {
    if (past !== null) update({ offset: past ? String(past) : null });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [past]);
  const filtered = !!(q || cluster || state);
  // With one cluster its name on every line says nothing.
  const many = clusters.length > 1;
  // How many are in each state, of the cluster that is picked or of all.
  const count = useMemo(() => {
    const of = clusters.filter((c) => !cluster || c.id === cluster);
    return (k: NodeState | "unmatched") => of.reduce((a, c) => a + c.nodes[k], 0);
  }, [clusters, cluster]);
  const cols = ["", ...(many ? ["hidden lg:table-cell"] : []), "hidden sm:table-cell", "hidden sm:table-cell", "hidden md:table-cell", ""];
  return (
    <>
      <div className="mb-3 flex flex-wrap items-center gap-2.5">
        <div className="relative min-w-0 flex-1 max-sm:basis-full sm:max-w-[300px]">
          <Search size={14} className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-ink-3" />
          <input className="field pl-8" placeholder={t("clusters.nodes.search")} value={text} onChange={(e) => setText(e.target.value)} aria-label={t("clusters.nodes.search")} spellCheck={false} />
        </div>
        {many && (
          <div className="min-w-0 flex-1 sm:w-[180px] sm:flex-none">
            <Combo value={cluster} onChange={(v) => update({ cluster: v ? String(v) : null })} label={t("clusters.col.cluster")} options={[{ value: 0, label: t("clusters.nodes.any_cluster") }, ...clusters.map((c) => ({ value: c.id, label: c.name, text: c.name, hint: String(c.nodes.total) }))]} />
          </div>
        )}
        <div className="min-w-0 flex-1 sm:w-[190px] sm:flex-none">
          <Combo
            value={state}
            onChange={(v) => update({ state: v || null })}
            label={t("clusters.col.state")}
            options={[
              { value: "", label: t("clusters.nodes.any_state") },
              ...nodeStates.filter((s) => count(s) > 0 || s === state).map((s) => ({ value: s as string, label: <NodeWord state={s} />, text: t(`node.state.${s}`), hint: String(count(s)) })),
              ...(count("unmatched") > 0 || state === "unmatched" ? [{ value: "unmatched", label: t("clusters.nodes.unmatched"), text: t("clusters.nodes.unmatched"), hint: String(count("unmatched")) }] : []),
            ]}
          />
        </div>
        {filtered && (
          <button
            className="btn btn-quiet"
            onClick={() => {
              setText("");
              clear();
            }}
          >
            <X size={14} /> {t("devices.clear_filters")}
          </button>
        )}
      </div>
      {list.error && !list.data ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : (
        <div className="panel overflow-clip">
          <ListBox>
            <table className="table">
              <thead>
                <tr>
                  <th>{t("clusters.col.node")}</th>
                  {many && <th className="hidden lg:table-cell">{t("clusters.col.cluster")}</th>}
                  <th className="hidden sm:table-cell">{t("clusters.col.state")}</th>
                  <th className="hidden sm:table-cell">{t("clusters.col.since")}</th>
                  <th className="hidden min-[1900px]:w-[26%] min-[2800px]:w-[18%] md:table-cell">{t("clusters.col.reason")}</th>
                  <th>{t("clusters.col.device")}</th>
                </tr>
              </thead>
              <tbody ref={list.page.body} className={`${arrive} ${list.isPlaceholderData ? "opacity-60 transition-opacity" : ""}`}>
                {(!list.data || waiting) && <SkeletonRows rows={list.page.size} cols={cols} />}
                {!waiting &&
                  items.map((n) => {
                    // A cluster that does not answer keeps what it said last, paler; its line says since when.
                    const tone = n.stale || n.state === "ready" ? "text-ink-2" : n.state === "down" ? "text-bad" : n.state === "firing" ? "text-warn" : "";
                    return (
                      <tr key={n.id} data-call={n.state === "down" && !n.stale ? "bad" : undefined} className="cursor-default" tabIndex={0} onClick={() => setOpen({ node: n, pick: false })} onKeyDown={(e) => e.key === "Enter" && e.target === e.currentTarget && setOpen({ node: n, pick: false })}>
                        <td className="max-md:py-2">
                          <span className="flex items-baseline gap-2">
                            <span className="self-center sm:hidden">
                              <NodeDot state={n.state} />
                            </span>
                            <span className="max-w-[40vw] truncate font-medium sm:max-w-[260px]" title={n.name.length > 24 ? n.name : undefined}>
                              {n.name}
                            </span>
                            <span className="hidden truncate text-ink-3 2xl:inline">{(n.about.roles ?? n.about.partitions ?? []).join(", ")}</span>
                          </span>
                          {/* On a narrow window the reason stands under the name, and on a phone the
                              state before it, as there is no column for them. */}
                          <span className="flex max-w-[48vw] gap-2 text-xs md:hidden max-sm:pl-4">
                            <span className={`flex-none sm:hidden ${tone}`}>{t(`node.state.${n.state}`)}</span>
                            <NodeReason node={n} className="truncate text-ink-2" />
                          </span>
                        </td>
                        {many && <td className="hidden text-ink-2 lg:table-cell">{n.cluster_name}</td>}
                        <td className="hidden sm:table-cell">
                          <NodeWord state={n.state} title={n.says} className={`${tone} ${n.stale ? "opacity-60" : ""}`} />
                        </td>
                        <td className="hidden text-ink-3 sm:table-cell">
                          <Since at={n.since} />
                        </td>
                        <td className="hidden max-w-[420px] md:table-cell">
                          <NodeReason node={n} className="block truncate" />
                        </td>
                        <td>
                          <DeviceOf node={n} operator={operator} onPick={() => setOpen({ node: n, pick: true })} />
                        </td>
                      </tr>
                    );
                  })}
              </tbody>
            </table>
          </ListBox>
          {list.data && !waiting && items.length === 0 && past === null && <p className="px-5 py-8 text-center text-ink-2">{t(filtered ? "clusters.nodes.none" : "clusters.nodes.empty")}</p>}
          <PageFoot page={list.page} onChange={(o) => update({ offset: o ? String(o) : null })} />
        </div>
      )}
      {open && <NodeSheet node={items.find((n) => n.id === open.node.id) ?? open.node} operator={operator} pick={open.pick} onClose={() => setOpen(null)} />}
    </>
  );
}

// DeviceOf is the device a node is, with the way to it, or what there is to do where none was found.
function DeviceOf({ node: n, operator, onPick }: { node: S["ClusterNode"]; operator: boolean; onPick: () => void }) {
  const { t } = useT();
  const own = (e: { stopPropagation: () => void }) => e.stopPropagation();
  if (n.device_id)
    return (
      <span className="flex items-baseline gap-2">
        <Link to={`/devices/${n.device_id}`} onClick={own} className="max-w-[30vw] truncate hover:underline sm:max-w-[220px]">
          {n.device_name}
        </Link>
        <span className="mono text-ink-3 max-sm:hidden">{n.rack_name}</span>
      </span>
    );
  if (n.matched === "none") return <span className="text-ink-3">{t("clusters.match.none")}</span>;
  const say: ReactNode = n.matched === "many" ? t("clusters.match.many") : t("clusters.nodes.unmatched");
  if (!operator) return <span className="text-ink-3">{say}</span>;
  return (
    <button
      className="btn btn-sm"
      title={typeof say === "string" ? say : undefined}
      onClick={(e) => {
        own(e);
        onPick();
      }}
    >
      {t("clusters.match.pick")}
    </button>
  );
}
