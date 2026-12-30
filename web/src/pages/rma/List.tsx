// The returns: the open ones first, those with an old part to send back by its day, each with how far it is and what comes
// next. The filters live in the address bar, as on the other lists. A form for a new one opens over it, from here or from
// a device, one of its parts or an issue (newRma).
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Download, Plus, Search, X } from "lucide-react";
import { useEffect, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";
import { ask } from "../../api/ask";
import { api, type S } from "../../api/client";
import { Empty, ErrorNote, PageHead } from "../../components/Bits";
import { useThisDay } from "../../components/Calendar";
import { Segmented } from "../../components/Fields";
import { can } from "../../components/Header";
import { useToast } from "../../components/Layer";
import { ListBox } from "../../components/ListBox";
import { MoreMenu } from "../../components/MoreMenu";
import { PageFoot, useTurned } from "../../components/Paged";
import { Sign } from "../../components/Signs";
import { SkText, SkeletonRows, useArrive } from "../../components/Skeleton";
import { useT } from "../../i18n";
import { dueText } from "../../lib/due";
import { nameOf, save } from "../../lib/file";
import { useSought } from "../../lib/listquery";
import { dayOf, modelOf, partName, nextName, type Kind, type Rma, type StepName } from "../../lib/rma";
import { offsetOf } from "../../lib/route";
import { noneFor } from "../../lib/where";
import { RmaForm, type From } from "./Form";
import { Track } from "./Track";

type Show = "open" | "closed" | "all" | "late";

export function RmaList({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const today = useThisDay();
  const go = useNavigate();
  const toast = useToast();
  const operator = can(me, "operator");
  const [params, setParams] = useSearchParams();
  const get = (k: string) => params.get(k) ?? "";
  const show = (["closed", "all", "late"].includes(get("show")) ? get("show") : "open") as Show;
  const q = get("q");
  const device = Number(get("add") ? 0 : get("device")) || 0;
  const update = (changes: Record<string, string | number | null>) => {
    const next = new URLSearchParams(params);
    for (const [k, v] of Object.entries(changes)) {
      if (v === null || v === "" || v === 0) next.delete(k);
      else next.set(k, String(v));
    }
    if (!("offset" in changes)) next.delete("offset");
    setParams(next, { replace: true });
  };
  const [text, setText] = useSought(q, (typed) => update({ q: typed }));
  const query = { state: show === "all" ? undefined : show, q: q || undefined, device: device || undefined };
  const list = useQuery({ ...ask.rmas(query), placeholderData: keepPreviousData });
  const late = useQuery(ask.rmas({ state: "late" }));
  const { items, page } = useTurned<Rma>(list.data?.items ?? [], offsetOf(params));
  const arrive = useArrive(!!list.data);

  // A form that another page began: the address loses it at once, as in lib/adding.ts.
  const [from, setFrom] = useState<From | null>(null);
  const asked = get("add") === "1";
  useEffect(() => {
    if (!asked) return;
    if (operator) setFrom({ device: Number(get("device")) || 0, serial: get("serial"), issue: Number(get("issue")) || 0 });
    const next = new URLSearchParams(params);
    for (const k of ["add", "device", "serial", "issue"]) next.delete(k);
    setParams(next, { replace: true });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [asked]);

  const filtered = !!(q || device || show !== "open");
  const none = !!list.data && list.data.total === 0 && !filtered;
  const add = (
    <button className="btn btn-primary" onClick={() => setFrom({})}>
      <Plus size={14} /> {t("rma.add")}
    </button>
  );
  const file = async (format: "csv" | "xlsx") => {
    const { data, response } = await api.GET("/rmas/export", { params: { query: { ...query, format } }, parseAs: "blob" }).catch(() => ({ data: undefined, response: undefined }));
    if (!response?.ok || !data) return toast(t("error.offline"), "bad");
    save(data as unknown as Blob, nameOf(response, `rma.${format}`));
  };
  return (
    <>
      <PageHead
        title={t("rma.title")}
        facts={
          list.data ? (
            <>
              <span>{t(show === "open" ? "rma.count" : "rma.count.all", { n: list.data.total })}</span>
              {(late.data?.total ?? 0) > 0 && (
                <button type="button" className="inline-flex items-center gap-2 hover:text-ink" onClick={() => update({ show: show === "late" ? null : "late" })}>
                  <span className="dot dot-bad" />
                  {t("rma.late", { n: late.data!.total })}
                </button>
              )}
            </>
          ) : (
            !list.error && <SkText w={90} />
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
                  { label: "Excel (.xlsx)", icon: Download, run: () => void file("xlsx") },
                  { label: "CSV (.csv)", icon: Download, run: () => void file("csv") },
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
          <input className="field pl-8" placeholder={t("rma.search")} value={text} onChange={(e) => setText(e.target.value)} aria-label={t("rma.search")} />
        </div>
        <Segmented<Show> value={show} onChange={(v) => update({ show: v === "open" ? null : v })} options={(["open", "late", "closed", "all"] as const).map((v) => ({ value: v, label: t(`rma.show.${v}`) }))} />
        {device > 0 && (
          <button className="btn btn-quiet" onClick={() => update({ device: null })}>
            <X size={14} /> {items[0]?.items.find((i) => i.device_id === device)?.device_name || t("audit.entity.device")}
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
                  <th className="min-[1900px]:w-[32%]">{t("rma.col.what")}</th>
                  <th className="hidden xl:table-cell">{t("device.serial")}</th>
                  <th className="hidden md:table-cell">{t("rma.field.vendor")}</th>
                  <th className="hidden sm:table-cell sm:w-[210px]">{t("rma.col.stage")}</th>
                  <th className="sm:w-[210px]">{t("rma.col.next")}</th>
                </tr>
              </thead>
              <tbody ref={page.body} className={`${arrive} ${list.isPlaceholderData ? "opacity-60 transition-opacity" : ""}`}>
                {!list.data && <SkeletonRows rows={6} cols={["", "hidden xl:table-cell", "hidden md:table-cell", "hidden sm:table-cell", ""]} />}
                {items.map((r) => {
                  const it = r.items[0]!;
                  const number = r.rma_number || r.case_number;
                  return (
                    <tr key={r.id}>
                      <td className="!whitespace-normal">
                        <Link to={`/rma/${r.id}`} className="signed min-w-[150px] py-[7px] hover:underline">
                          <Sign of="part" kind={it.part ?? "other"} size={16} />
                          <span className="flex min-w-0 flex-col">
                            <span className="font-medium">
                              {[it.device_name, it.part === "device" && it.device_name ? "" : partName(t, it)].filter(Boolean).join(" ")}
                              {r.items.length > 1 && <span className="ml-2 font-normal text-ink-3">{t("rma.more_items", { n: r.items.length - 1 })}</span>}
                            </span>
                            <span className="text-xs text-ink-3">
                              {modelOf(it)}
                              <span className="md:hidden">{modelOf(it) && ", "}{r.vendor}</span>
                            </span>
                            <span className="mt-1 sm:hidden">
                              <Track of={r} />
                            </span>
                          </span>
                        </Link>
                      </td>
                      <td className="mono hidden text-ink-2 xl:table-cell">{it.serial}</td>
                      <td className="hidden md:table-cell">
                        <span className="flex flex-col">
                          <span className="truncate">{r.vendor}</span>
                          {number && <span className="mono text-xs text-ink-3">{number}</span>}
                        </span>
                      </td>
                      <td className="hidden sm:table-cell">
                        <Track of={r} />
                      </td>
                      <td>
                        <Next r={r} today={today} />
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
            {list.data && items.length === 0 && (
              <Empty
                of={filtered ? "search" : "returns"}
                title={filtered ? t("rma.none_match") : t(noneFor(me, "rma.none"))}
                action={
                  filtered ? (
                    <button className="btn" onClick={() => (setText(""), setParams(new URLSearchParams(), { replace: true }))}>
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
      {from && <RmaForm me={me} from={from} onClose={() => setFrom(null)} onDone={(r) => go(`/rma/${r.id}`)} />}
    </>
  );
}

// Next is what is to be done, and by when; for one that is over, the day of that.
function Next({ r, today }: { r: Rma; today: string }) {
  const { t } = useT();
  if (!r.next) return <span className="mono text-ink-3">{r.closed_on}</span>;
  const owes = r.next === "sent" && r.return_due;
  const last = r.steps.map((s) => dayOf(r, s as StepName)).filter(Boolean).at(-1);
  return (
    <span className="flex flex-col">
      <span className="whitespace-nowrap">{nextName(t, r.kind as Kind, r.next as StepName)}</span>
      {owes ? (
        <span className={`text-xs whitespace-nowrap ${r.late ? "text-bad" : "text-ink-3"}`}>{t("rma.back_by", { day: r.return_due!.slice(5), left: dueText(t, today, r.return_due!) })}</span>
      ) : (
        last && <span className="mono text-xs text-ink-3">{t("rma.since", { day: last })}</span>
      )}
    </span>
  );
}
