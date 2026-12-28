// Cables: every recorded cable as a dense table, both ends first, since "what is plugged into
// this port" is the question people bring here. A cable whose port LLDP sees something else at
// is marked amber at that end. Filters live in the address bar, like the device list's.
import { useQuery } from "@tanstack/react-query";
import { Plus, Search, Tag, X } from "lucide-react";
import { useEffect, useMemo, useState, type CSSProperties } from "react";
import { Link, useParams, useSearchParams } from "react-router";
import { ask, sizes } from "../api/ask";
import type { S } from "../api/client";
import { Empty, ErrorNote, PageHead } from "../components/Bits";
import { CableForm, CableStatus, Run, WireKind, cableKinds, type CableKind } from "../components/CableForm";
import { LinksButton } from "../components/CableLinks";
import { DevicePicker } from "../components/DevicePicker";
import { Combo, Toggle } from "../components/Fields";
import { can } from "../components/Header";
import { SkText, SkeletonRows, useArrive } from "../components/Skeleton";
import { FollowButton, TraceSheet } from "../components/Trace";
import { ListBox } from "../components/ListBox";
import { useT } from "../i18n";
import { useAdding } from "../lib/adding";
import { nearestName } from "../lib/colour";
import { useSought } from "../lib/listquery";
import { offsetOf } from "../lib/route";
import { mayCable, noneFor } from "../lib/where";
import { CableMap } from "./cables/CableMap";
import { CableTabs } from "./cables/Tabs";
import { PageFoot, usePaged } from "../components/Paged";


export default function Cables({ me }: { me: S["Me"] }) {
  return useParams().view === "map" ? <CableMap me={me} /> : <CableList me={me} />;
}

function CableList({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const [params, setParams] = useSearchParams();
  // As on the device list: the list asks with the address bar's text, and an address changed by
  // other means puts its text in the field.
  const q = params.get("q") ?? "";
  const [editing, setEditing] = useState<S["Cable"] | "new" | null>(null);
  // The cable whose way through the patch panels is open in its sheet.
  const [follow, setFollow] = useState(0);
  const operator = can(me, "operator");
  useAdding(() => setEditing("new"), operator);

  const device = Number(params.get("device")) || 0;
  // One that there is no cable of, as in an old link, is no filter: the server refuses it.
  const kind: CableKind | "" = cableKinds.find((k) => k === params.get("kind")) ?? "";
  // One cable, as the audit log links to it, and the cables with one end on record.
  const one = Number(params.get("cable")) || 0;
  const open = params.get("open") === "1";
  const offset = offsetOf(params);
  const update = (changes: Record<string, string | number | null>, keepPage = false) => {
    const next = new URLSearchParams(params);
    for (const [k, v] of Object.entries(changes)) {
      if (v === null || v === "" || v === 0) next.delete(k);
      else next.set(k, String(v));
    }
    if (!keepPage) next.delete("offset");
    setParams(next, { replace: true });
  };
  const [text, setText] = useSought(q, (typed) => update({ q: typed }));

  const query = { q: q || undefined, device_id: device || undefined, kind: kind || undefined, id: one || undefined, open: open || undefined, };
  const list = usePaged((at) => ask.cables({ ...query, ...at }), offset, { piece: sizes.cables });
  // An offset past the end goes to the last page, as on the device list.
  const past = list.past;
  useEffect(() => {
    if (past !== null) update({ offset: past }, true);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [past]);
  // What LLDP saw differently at a recorded cable's port, by device and port.
  // Only the cable kind, filtered on the server: every difference was megabytes on a large site.
  const drift = useQuery(ask.drift({ kind: "cable" }));
  const differs = useMemo(() => {
    const m = new Map<string, string>();
    for (const d of drift.data?.items ?? []) m.set(`${d.device_id}|${d.field}`, d.observed);
    return m;
  }, [drift.data]);
  const driftCount = drift.data?.items.length ?? 0;

  const items = list.data?.items ?? [];
  const longA = Math.max(0, ...items.map((c) => c.a.device_name?.length ?? 0));
  const longB = Math.max(0, ...items.map((c) => c.b?.device_name?.length ?? 0));
  const total = list.data?.total ?? 0;
  // The rows fade in where the skeleton stood, the first time they come (not on paging).
  const arrive = useArrive(!!list.data);
  const filtered = !!(q || device || kind || one || open);

  return (
    <>
      <PageHead
        title={t("cables.title")}
        facts={
          // Waiting, a block holds the line of facts, so the head is as tall and the list stays put;
          // not when the list could not be read, which is said under it and waits for nothing.
          !list.data ? (
            !list.error && <SkText w={120} />
          ) : (
            <>
              <span>{t(filtered ? "cables.count_match" : "cables.count", { n: total })}</span>
              {driftCount > 0 && (
                <span className="inline-flex items-center gap-2 text-warn">
                  <span className="dot dot-warn" />
                  {t("cables.differ_count", { n: driftCount })}
                </span>
              )}
            </>
          )
        }
        actions={
          <>
            {/* The labels of the cables shown, chosen on the page of labels. */}
            {items.length > 0 && (
              <Link to={`/labels?tab=cable${q ? `&q=${encodeURIComponent(q)}` : ""}`} className="btn">
                <Tag size={14} /> {t("nav.labels")}
              </Link>
            )}
            {/* One primary button on a screen: with no cable yet, the empty list's own is the one. */}
            {operator && !(list.data && items.length === 0 && !filtered) && (
              <>
                <LinksButton />
                <button className="btn btn-primary" onClick={() => setEditing("new")}>
                  <Plus size={14} /> {t("cables.add")}
                </button>
              </>
            )}
          </>
        }
      />

      <CableTabs />
      <div className="mb-3 flex flex-wrap items-center gap-2.5">
        <div className="relative w-full min-w-0 md:w-auto md:max-w-[340px] md:flex-[2_1_180px]">
          <Search size={14} className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-ink-3" />
          <input className="field pl-8" placeholder={t("cables.search")} value={text} onChange={(e) => setText(e.target.value)} aria-label={t("cables.search")} />
        </div>
        {/* On a phone the two pickers share a row; wider they give way, so that all of them stay in one. */}
        <DevicePicker className="min-w-0 flex-[1_1_calc(50%-5px)] sm:max-w-[200px] sm:flex-[1_1_130px]" value={device || null} onChange={(id) => update({ device: id })} placeholder={t("cables.any_device")} filter clearable />
        <div className="min-w-0 flex-[1_1_calc(50%-5px)] sm:max-w-[150px] sm:flex-[1_1_120px]">
          <Combo value={kind} onChange={(v) => update({ kind: v })} options={[{ value: "" as CableKind | "", label: t("cables.any_kind") }, ...cableKinds.map((k) => ({ value: k as CableKind | "", label: <WireKind kind={k} />, text: t(`cables.kind.${k}`) }))]} />
        </div>
        <Toggle checked={open} onChange={(v) => update({ open: v ? 1 : null })} label={t("cables.only_open")} />
        {filtered && (
          <button
            className="btn btn-quiet"
            onClick={() => {
              setText("");
              setParams(new URLSearchParams(), { replace: true });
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
                  {/* One end is not half a large window from the other. */}
                  <th className="min-[1900px]:w-[20%] min-[2800px]:w-[14%]">{t("cables.col.a")}</th>
                  {/* The cable itself, from the one to the other. */}
                  <th className="hidden w-[1%] md:table-cell" aria-hidden="true" />
                  <th className="min-[1900px]:w-[22%] min-[2800px]:w-[16%]">{t("cables.col.b")}</th>
                  <th className="hidden md:table-cell">{t("cables.col.kind")}</th>
                  <th className="num hidden lg:table-cell">{t("cables.col.length")}</th>
                  <th className="hidden min-[1120px]:table-cell">{t("cables.col.color")}</th>
                  <th className="hidden md:table-cell">{t("cables.col.label")}</th>
                  <th className="hidden sm:table-cell">{t("cables.col.status")}</th>
                  <th className="w-[1%]" aria-label={t("trace.follow")} />
                </tr>
              </thead>
              <tbody ref={list.page.body} className={`${arrive} ${list.isPlaceholderData ? "opacity-60 transition-opacity" : ""}`}>
                {/* The first time only: the next page keeps the last one's rows, dimmed, meanwhile. */}
                {!list.data && <SkeletonRows rows={list.page.size} cols={["", { cls: "hidden md:table-cell", w: 72 }, "", "hidden md:table-cell", "num hidden lg:table-cell", "hidden min-[1120px]:table-cell", "hidden md:table-cell", "hidden sm:table-cell", ""]} />}
                {items.map((c) => (
                  <tr
                    key={c.id}
                    className={mayCable(me, c) ? "cursor-default" : ""}
                    onClick={mayCable(me, c) ? () => setEditing(c) : undefined}
                    tabIndex={mayCable(me, c) ? 0 : undefined}
                    // Only the row's own Enter: one on a button in it (the way's) bubbled here and
                    // opened the cable's form under the sheet of its way.
                    onKeyDown={mayCable(me, c) ? (e) => e.key === "Enter" && e.target === e.currentTarget && setEditing(c) : undefined}
                  >
                    <td>
                      <End name={longA} end={c.a} differs={differs.get(`${c.a.device_id}|${c.a.port}`)} />
                    </td>
                    <td className="hidden md:table-cell">
                      <Run kind={c.kind ?? "other"} status={c.status} open={!c.b && !c.elsewhere} />
                    </td>
                    <td>
                      {c.b ? <End name={longB} end={c.b} differs={differs.get(`${c.b.device_id}|${c.b.port}`)} /> : <span className="text-ink-3">{t(c.elsewhere ? "teams.elsewhere.device" : "cables.open_end")}</span>}
                      {/* On a phone the state goes under the second end, and the way stays in sight. */}
                      <span className="-mt-1 flex pb-1.5 sm:hidden">
                        <CableStatus status={c.status} />
                      </span>
                    </td>
                    <td className="hidden text-ink-2 md:table-cell">{t(`cables.kind.${c.kind ?? "other"}`)}</td>
                    <td className="num hidden lg:table-cell">{c.length_m != null ? `${c.length_m} m` : ""}</td>
                    <td className="hidden min-[1120px]:table-cell">{c.color && <Swatch color={c.color} />}</td>
                    <td className="mono hidden max-w-[220px] truncate md:table-cell">{c.label}</td>
                    <td className="hidden sm:table-cell">
                      <CableStatus status={c.status} />
                    </td>
                    {/* Its way through the patch panels, for a viewer as well. */}
                    <td className="!py-0 text-right">
                      <FollowButton onClick={() => setFollow(c.id)} of={c.label || `${c.a.device_name} ${c.a.port}`} />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            {list.data && items.length === 0 && past === null && (
              <Empty
                of={filtered ? "search" : "cables"}
                title={filtered ? t("cables.none_match") : t(noneFor(me, "cables.none"))}
                action={
                  !filtered && operator ? (
                    <div className="flex flex-wrap justify-center gap-3">
                      <LinksButton />
                      <button className="btn btn-primary" onClick={() => setEditing("new")}>
                        <Plus size={14} /> {t("cables.add")}
                      </button>
                    </div>
                  ) : undefined
                }
              />
            )}
          </ListBox>
          <PageFoot page={list.page} onChange={(o) => update({ offset: o }, true)} />
        </div>
      )}

      {follow > 0 && <TraceSheet of={{ cable: follow }} onClose={() => setFollow(0)} />}
      {editing && <CableForm show cable={editing === "new" ? undefined : editing} from={device ? { a: { device_id: device, port: "" } } : undefined} onClose={() => setEditing(null)} />}
    </>
  );
}

// End is one end of a cable: the device, linked, and its port. A port where LLDP sees another
// neighbour carries an amber note with what it sees.
// name is how many letters the longest name of its column has, so that the ports stand under one another.
function End({ end, differs, name }: { end: S["CableEnd"]; differs?: string; name: number }) {
  const { t } = useT();
  return (
    // On a phone the port is a line under its device: side by side, the B end and the cable's status
    // ran out over the table's edge.
    <span className="flex items-center gap-x-2 max-sm:flex-wrap max-sm:py-1.5" style={{ "--name": `${name}ch` } as CSSProperties}>
      <Link to={`/devices/${end.device_id}`} title={end.device_name} className="max-w-[320px] sm:min-w-[min(var(--name),190px)] truncate font-medium hover:underline max-lg:max-w-[190px] max-sm:w-full max-sm:max-w-[34vw]" onClick={(e) => e.stopPropagation()}>
        {end.device_name}
      </Link>
      <span className={`mono ${differs ? "text-warn" : "text-ink-2"}`}>{end.port}</span>
      {differs && (
        <span className="tag tag-warn" title={t("cables.lldp_sees", { what: differs })}>
          <span className="hidden xl:inline">{t("cables.lldp_sees", { what: differs })}</span>
          <span className="xl:hidden">{t("detail.differs")}</span>
        </span>
      )}
    </span>
  );
}

// Swatch is a cable's colour as written on record, with a chip of it when it is a colour the
// browser knows; a word it does not know shows the word alone. A code ("#2f6fb3") reads as the
// name of the colour nearest it, the code itself on hover.
function Swatch({ color }: { color: string }) {
  const { t } = useT();
  const known = typeof CSS !== "undefined" && CSS.supports("color", color);
  const near = nearestName(color);
  return (
    <span className="inline-flex items-center gap-2" title={near ? color : undefined}>
      {known && <span className="h-2.5 w-2.5 flex-none rounded-xs border border-line-2" style={{ background: color }} />}
      <span className="text-ink-2">{near ? t(`cables.colour.${near}`) : color}</span>
    </span>
  );
}
