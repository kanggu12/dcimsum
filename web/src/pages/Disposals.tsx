// Devices that leave: those that are to go, by their day, and the record of those that have gone, with what was done with
// their disks. Several that left together are finished together. The filters live in the address bar; ?disposal=ID opens
// one, and ?add=1&device=ID begins with a device.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Check, Download, FileText, HardDrive, Plus, Search, X } from "lucide-react";
import { useEffect, useState } from "react";
import { useSearchParams } from "react-router";
import { ask } from "../api/ask";
import { api, call, type S } from "../api/client";
import { Dash, Empty, ErrorNote, PageHead } from "../components/Bits";
import { useThisDay } from "../components/Calendar";
import { Fact } from "../components/Emphasis";
import { Combo, Segmented } from "../components/Fields";
import { FootBar } from "../components/FootBar";
import { can } from "../components/Header";
import { useToast } from "../components/Layer";
import { ListBox } from "../components/ListBox";
import { MoreMenu } from "../components/MoreMenu";
import { PageFoot, useTurned } from "../components/Paged";
import { KindIcon } from "../components/KindIcon";
import { SkText, SkeletonRows, useArrive } from "../components/Skeleton";
import { useT } from "../i18n";
import { dueText } from "../lib/due";
import { nameOf, save } from "../lib/file";
import { useSought } from "../lib/listquery";
import { modelOf } from "../lib/rma";
import { idOf, offsetOf } from "../lib/route";
import { mayAt, noneFor } from "../lib/where";
import { Certificate, type Disposal } from "./disposals/Certificate";
import { Finish } from "./disposals/Finish";
import { AddDisposals, EditDisposal } from "./disposals/Form";

type Show = "all" | "open" | "done";

export default function Disposals({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const today = useThisDay();
  const toast = useToast();
  // Somebody of some rooms or teams reads more than they may change.
  const operator = can(me, "operator");
  const may = (d: Disposal) => operator && mayAt(me, "operator", { room_id: d.room_id, team: d.team_id ? { id: d.team_id } : null });
  const [params, setParams] = useSearchParams();
  const get = (k: string) => params.get(k) ?? "";
  const show = (["open", "done"].includes(get("show")) ? get("show") : "all") as Show;
  const year = /^\d{4}$/.test(get("year")) ? get("year") : "";
  const q = get("q");
  const update = (changes: Record<string, string | number | null>) => {
    const next = new URLSearchParams(params);
    for (const [k, v] of Object.entries(changes)) {
      if (v === null || v === "" || v === 0) next.delete(k);
      else next.set(k, String(v));
    }
    if (!("offset" in changes || "disposal" in changes)) next.delete("offset");
    setParams(next, { replace: true });
  };
  const [text, setText] = useSought(q, (typed) => update({ q: typed }));
  const query = { state: show === "all" ? undefined : show, q: q || undefined, ...(year && { from: `${year}-01-01`, to: `${year}-12-31` }) };
  const list = useQuery({ ...ask.disposals(query), placeholderData: keepPreviousData });
  // The years there are, whatever is looked for.
  const every = useQuery(ask.disposals({})).data?.items ?? [];
  const years = [...new Set(every.map((d) => d.done_on?.slice(0, 4)).filter((y): y is string => !!y))].sort().reverse();
  const { items, page } = useTurned<Disposal>(list.data?.items ?? [], offsetOf(params));
  const arrive = useArrive(!!list.data);

  const [adding, setAdding] = useState<{ id: number; name: string }[] | null>(null);
  const [finishing, setFinishing] = useState<Disposal[] | null>(null);
  const [papers, setPapers] = useState<Disposal[] | null>(null);
  const [picked, setPicked] = useState<ReadonlySet<number>>(new Set());
  const chosen = (list.data?.items ?? []).filter((d) => picked.has(d.id));
  const waiting = chosen.filter((d) => !d.done_on && may(d));

  // Begun elsewhere, with a device or several: the address loses it at once.
  const asked = get("add") === "1";
  const from = get("device");
  useEffect(() => {
    if (!asked) return;
    const ids = from.split(",").map(idOf).filter(Boolean);
    const next = new URLSearchParams(params);
    for (const k of ["add", "device"]) next.delete(k);
    setParams(next, { replace: true });
    if (!operator) return;
    if (!ids.length) return setAdding([]);
    void call(api.GET("/devices", { params: { query: { id: ids, limit: 5000 } } })).then((r) => setAdding(r.items.map((d) => ({ id: d.id, name: d.name }))), () => setAdding([]));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [asked]);

  // The paper has the disks, which the list only counts.
  const paper = (of: Disposal[]) => void Promise.all(of.map((d) => call(api.GET("/disposals/{id}", { params: { path: { id: d.id } } })))).then(setPapers, () => toast(t("error.offline"), "bad"));
  const file = (rows: "devices" | "disks", format: "csv" | "xlsx") => async () => {
    const { data, response } = await api.GET("/disposals/export", { params: { query: { ...query, rows, format } }, parseAs: "blob" }).catch(() => ({ data: undefined, response: undefined }));
    if (!response?.ok || !data) return toast(t("error.offline"), "bad");
    save(data as unknown as Blob, nameOf(response, `disposals.${format}`));
  };
  const filtered = !!(q || year || show !== "all");
  const none = !!list.data && list.data.total === 0 && !filtered;
  const open = every.filter((d) => !d.done_on);
  const clear = () => (setText(""), setParams(new URLSearchParams(), { replace: true }));
  const add = (
    <button className="btn btn-primary" onClick={() => setAdding([])}>
      <Plus size={14} /> {t("disposal.add")}
    </button>
  );
  const toggle = (id: number) =>
    setPicked((s) => {
      const n = new Set(s);
      if (!n.delete(id)) n.add(id);
      return n;
    });
  const all = items.length > 0 && items.every((d) => picked.has(d.id));
  return (
    <>
      <PageHead
        title={t("disposal.title")}
        facts={
          list.data ? (
            <>
              <Fact of="disposal.count" with={{ n: list.data.total }} />
              {open.length > 0 && show !== "open" && <Fact of="disposal.count.open" with={{ n: open.length }} />}
            </>
          ) : (
            !list.error && <SkText w={110} />
          )
        }
        actions={
          <>
            {!none && (
              <MoreMenu
                label={t("paper.file")}
                bare="phone"
                icon={Download}
                actions={[
                  { label: t("disposal.file.devices", { type: "Excel (.xlsx)" }), icon: Download, run: () => void file("devices", "xlsx")() },
                  { label: t("disposal.file.devices", { type: "CSV (.csv)" }), icon: Download, run: () => void file("devices", "csv")() },
                  { label: t("disposal.file.disks", { type: "Excel (.xlsx)" }), icon: HardDrive, rule: true, run: () => void file("disks", "xlsx")() },
                  { label: t("disposal.file.disks", { type: "CSV (.csv)" }), icon: HardDrive, run: () => void file("disks", "csv")() },
                ]}
              />
            )}
            {operator && !none && add}
          </>
        }
      />
      <div className="mb-3 flex flex-wrap items-center gap-2.5">
        <div className="relative min-w-0 basis-full sm:max-w-[420px] sm:flex-[2_1_240px]">
          <Search size={14} className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-ink-3" />
          <input className="field pl-8" placeholder={t("disposal.search")} value={text} onChange={(e) => setText(e.target.value)} aria-label={t("disposal.search")} />
        </div>
        <Segmented<Show> value={show} onChange={(v) => update({ show: v === "all" ? null : v, ...(v === "open" ? { year: null } : {}) })} options={(["all", "open", "done"] as const).map((v) => ({ value: v, label: t(`disposal.show.${v}`) }))} />
        {years.length > 1 && show !== "open" && (
          <div className="w-[130px]">
            <Combo<string> label={t("disposal.year")} value={year} onChange={(v) => update({ year: v })} options={[{ value: "", label: t("disposal.year.all"), text: t("disposal.year.all") }, ...years.map((y) => ({ value: y, label: t("disposal.year.n", { y }), text: y }))]} />
          </div>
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
                  {operator && (
                    <th className="w-[1%]">
                      <input type="checkbox" className="check" checked={all} disabled={items.length === 0} onChange={() => setPicked(all ? new Set() : new Set([...picked, ...items.map((d) => d.id)]))} aria-label={t("disposal.pick_page")} />
                    </th>
                  )}
                  <th>{t("audit.entity.device")}</th>
                  <th className="hidden xl:table-cell">{t("device.serial")}</th>
                  <th className="hidden 2xl:table-cell">{t("device.asset_tag")}</th>
                  <th className="hidden md:table-cell">{t("disposal.field.way")}</th>
                  <th className="hidden sm:table-cell sm:w-[150px]">{t("disposal.disks")}</th>
                  <th className="sm:w-[170px]">{t("disposal.col.day")}</th>
                </tr>
              </thead>
              <tbody ref={page.body} className={`${arrive} ${list.isPlaceholderData ? "opacity-60 transition-opacity" : ""}`}>
                {!list.data && <SkeletonRows rows={6} cols={[...(operator ? [""] : []), "", "hidden xl:table-cell", "hidden 2xl:table-cell", "hidden md:table-cell", "hidden sm:table-cell", ""]} />}
                {items.map((d) => (
                  <tr key={d.id} data-call={d.late ? "bad" : undefined} aria-selected={picked.has(d.id)}>
                    {operator && (
                      <td>
                        <input type="checkbox" className="check" checked={picked.has(d.id)} onChange={() => toggle(d.id)} aria-label={t("devices.select", { name: d.name ?? "" })} />
                      </td>
                    )}
                    <td className="!whitespace-normal">
                      <button type="button" className="signed min-w-[140px] py-[7px] text-left hover:underline" onClick={() => update({ disposal: d.id })}>
                        <KindIcon kind={d.kind || "other"} />
                        <span className="flex min-w-0 flex-col">
                          <span className="font-medium">{d.name}</span>
                          <span className="text-xs text-ink-3">{modelOf(d)}</span>
                          <span className="text-xs text-ink-2 md:hidden">{[t(`disposal.way.${d.way ?? "recycled"}`), d.receiver].filter(Boolean).join(", ")}</span>
                        </span>
                      </button>
                    </td>
                    <td className="mono hidden text-ink-2 xl:table-cell">{d.serial}</td>
                    <td className="mono hidden text-ink-2 2xl:table-cell">{d.asset_tag}</td>
                    <td className="hidden md:table-cell">
                      <span className="flex flex-col">
                        <span>{t(`disposal.way.${d.way ?? "recycled"}`)}</span>
                        {d.receiver && <span className="max-w-[260px] truncate text-xs text-ink-3">{d.receiver}</span>}
                      </span>
                    </td>
                    <td className="hidden sm:table-cell">
                      <Disks n={d.disk_count} left={d.unerased} />
                    </td>
                    <td>
                      <span className="flex flex-col">
                        {d.done_on ? (
                          <>
                            <span className="mono">{d.done_on}</span>
                            <span className="text-xs text-ink-3">{t("disposal.state.done")}</span>
                          </>
                        ) : (
                          <>
                            <span className={d.planned_on ? "mono" : ""}>{d.planned_on || t("disposal.state.open")}</span>
                            {d.planned_on && <span className={`text-xs ${d.late ? "text-bad" : "text-ink-3"}`}>{dueText(t, today, d.planned_on)}</span>}
                          </>
                        )}
                      </span>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            {list.data && items.length === 0 && (
              <Empty
                of={filtered ? "search" : "leaving"}
                title={filtered ? t("disposal.none_match") : t(noneFor(me, "disposal.none"))}
                action={
                  filtered ? (
                    <button className="btn" onClick={clear}>
                      <X size={14} /> {t("devices.clear_filters")}
                    </button>
                  ) : (
                    operator && add
                  )
                }
              />
            )}
          </ListBox>
          <PageFoot page={page} onChange={(o) => update({ offset: o || null })} />
        </div>
      )}
      {chosen.length > 0 && (
        <FootBar>
          <div className="frame flex flex-wrap items-center gap-2.5 py-3">
            <span className="mr-2 font-medium whitespace-nowrap">{t("disposal.picked", { n: chosen.length })}</span>
            {waiting.length > 0 && (
              <button className="btn" onClick={() => setFinishing(waiting)}>
                <Check size={14} /> {t("disposal.finish")}
              </button>
            )}
            <button className="btn" onClick={() => paper(chosen)}>
              <FileText size={14} /> {t("disposal.paper")}
            </button>
            <button className="btn btn-quiet btn-icon ml-auto" onClick={() => setPicked(new Set())} aria-label={t("action.clear")} title={t("action.clear")}>
              <X size={16} />
            </button>
          </div>
        </FootBar>
      )}
      {idOf(get("disposal")) > 0 && <EditDisposal id={idOf(get("disposal"))} may={may} onClose={() => update({ disposal: null })} onFinish={(d) => setFinishing([d])} onPaper={(d) => setPapers([d])} />}
      {adding && <AddDisposals devices={adding} onClose={() => setAdding(null)} onDone={(made) => made.length === 1 && update({ disposal: made[0]!.id })} />}
      {finishing && <Finish of={finishing} onClose={() => setFinishing(null)} onDone={() => (setPicked(new Set()), update({ disposal: null }))} />}
      {papers && <Certificate of={papers} onClose={() => setPapers(null)} />}
    </>
  );
}

// Disks are those of a device as they stand in it, those that something was done with filled.
function Disks({ n, left }: { n: number; left: number }) {
  const { t } = useT();
  if (n === 0) return <Dash />;
  const drawn = Math.min(n, 12);
  const done = n - left;
  return (
    <span className="inline-flex items-center gap-2.5 whitespace-nowrap" title={t("disposal.erased_of", { done, n })}>
      <span data-drawing aria-hidden="true" className="flex gap-[2px]">
        {Array.from({ length: drawn }, (_, i) => (
          <span key={i} className={`h-3 w-[4px] ${i < Math.round((done / n) * drawn) ? "bg-[var(--data)]" : "bg-[var(--track)]"}`} />
        ))}
      </span>
      <span className="mono text-ink-2">
        {done}/{n}
      </span>
    </span>
  );
}
