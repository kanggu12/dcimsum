// The units of racks that are reserved, one row for each: what for and by whom, where, what is to come
// and until when. Those whose day comes first are at the top. One is changed in its sheet; several are
// extended or released together. The filters are in the address, as those of the racks are.
import { useQuery } from "@tanstack/react-query";
import { CalendarPlus, Download, MapPinned, Plus, Search, Server, X } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router";
import { api, call, type S } from "../api/client";
import { Empty, ErrorNote, PageHead } from "../components/Bits";
import { FileList, fileHref } from "../components/DevicesFile";
import { DateField } from "../components/Calendar";
import { Combo, Field, withGone } from "../components/Fields";
import { FootBar } from "../components/FootBar";
import { can } from "../components/Header";
import { useReservations } from "../components/kept";
import { Dialog } from "../components/Layer";
import { ListBox } from "../components/ListBox";
import { SkText, SkeletonRows, useArrive } from "../components/Skeleton";
import { useT } from "../i18n";
import { kwText } from "../lib/facts";
import { useSought } from "../lib/listquery";
import { daysLeft, daysOn, spanOf, type Kept } from "../lib/reserve";
import { kgText } from "../lib/weight";
import { RackTabs } from "./rack/RackTabs";
import { DayPicks, EndReservations, FillReservation, ReservationSheet, useExtend, useKeptSheets, useToday } from "./rack/Reservation";
import { noneFor } from "../lib/where";
import { ModelMini } from "../components/ModelFace";

const shows = ["mine", "over"] as const;

export default function Reserved({ me }: { me: S["Me"] }) {
  const { t, locale } = useT();
  const operator = can(me, "operator");
  const [params, setParams] = useSearchParams();
  const q = params.get("q") ?? "";
  const room = Number(params.get("room")) || 0;
  const show = shows.find((s) => s === params.get("show")) ?? "";
  const update = (changes: Record<string, string | number | null>) => {
    const next = new URLSearchParams(params);
    for (const [k, v] of Object.entries(changes)) {
      if (v === null || v === "" || v === 0) next.delete(k);
      else next.set(k, String(v));
    }
    setParams(next, { replace: true });
  };
  const [text, setText] = useSought(q, (typed) => update({ q: typed }), 150);

  const list = useReservations();
  const all = list.data?.items;
  const today = useToday();
  const rooms = useMemo(() => [...new Map((all ?? []).map((r) => [r.room_id, r.room_name]))], [all]);
  const rows = useMemo(() => {
    const words = q.toLowerCase().split(/\s+/).filter(Boolean);
    return (all ?? []).filter((r) => {
      if ((room && r.room_id !== room) || (show === "mine" && r.user_id !== me.user.id) || (show === "over" && !r.over)) return false;
      const said = [r.name, r.kept_by, r.device_name, r.manufacturer, r.model, r.note, r.rack_name, r.room_name].join("\n").toLowerCase();
      return words.every((w) => said.includes(w));
    });
  }, [all, q, room, show, me.user.id]);
  const arrive = useArrive(!!all);
  const filtered = !!(q || room || show);
  const clear = () => (setText(""), setParams(new URLSearchParams(), { replace: true }));

  const sheets = useKeptSheets(operator);
  const [filling, setFilling] = useState<Kept | null>(null);
  const [making, setMaking] = useState(false);
  const [taking, setTaking] = useState(false);
  const [ending, setEnding] = useState(false);
  const [extending, setExtending] = useState(false);
  // One reservation, as the search, the audit log and a refusal name it: its sheet opens over the list. One
  // that is over by now leaves the list alone.
  const asked = Number(params.get("reservation")) || 0;
  const one = useQuery({ queryKey: ["rack-reservations", "one", asked], queryFn: () => call(api.GET("/rack-reservations/{id}", { params: { path: { id: asked } } })), enabled: asked > 0, retry: false });
  useEffect(() => {
    if (!asked || one.isFetching || (!one.data && !one.error)) return;
    if (one.data) sheets.open(one.data);
    update({ reservation: null });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [asked, one.isFetching, one.data, one.error]);

  const [picked, setPicked] = useState<ReadonlySet<number>>(new Set());
  const chosen = rows.filter((r) => picked.has(r.id));
  const pick = (id: number) =>
    setPicked((s) => {
      const n = new Set(s);
      if (!n.delete(id)) n.add(id);
      return n;
    });
  const over = (all ?? []).filter((r) => r.over).length;
  const units = rows.reduce((n, r) => n + (r.height_u ?? 1), 0);
  const file = { room: room || undefined, mine: show === "mine" || undefined, over: show === "over" || undefined, q: q || undefined };
  const none = <span className="text-ink-3">-</span>;
  const cols = [...(operator ? ["!pr-2.5 max-sm:hidden"] : []), "", "hidden md:table-cell", "", "hidden lg:table-cell", "num hidden xl:table-cell", "num hidden xl:table-cell", "", ...(operator ? [""] : [])];

  return (
    <>
      <PageHead
        title={t("racks.title")}
        facts={
          all ? (
            <>
              <span>{t("reserved.count", { n: rows.length })}</span>
              {units > 0 && <span>{t("reserved.units", { n: units })}</span>}
              {over > 0 && (
                <button type="button" className="inline-flex items-center gap-2 hover:text-ink" onClick={() => update({ show: show === "over" ? null : "over" })}>
                  <span className="dot dot-warn" />
                  {t("reserved.over", { n: over })}
                </button>
              )}
            </>
          ) : (
            !list.error && <SkText w={160} />
          )
        }
        actions={
          <>
            {rows.length > 0 && (
              <button className="btn btn-icon" onClick={() => setTaking(true)} aria-label={t("reserved.save_as")} title={t("reserved.save_as")}>
                <Download size={14} />
              </button>
            )}
            {operator && (
              <button className="btn" onClick={() => setMaking(true)}>
                <Plus size={14} /> {t("reserved.new")}
              </button>
            )}
            {/* One primary button on a screen: with nothing reserved, the empty list's own is the one. */}
            {!(all && !all.length) && (
              <Link to="/racks/find" className="btn btn-primary">
                <MapPinned size={14} /> {t("racks.find_place")}
              </Link>
            )}
          </>
        }
      />
      <RackTabs />
      <div className="mb-3 flex flex-wrap items-center gap-2.5">
        <div className="relative w-full min-w-0 sm:w-auto sm:max-w-[420px] sm:flex-1">
          <Search size={14} className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-ink-3" />
          <input className="field pl-8" placeholder={t("reserved.find")} value={text} onChange={(e) => setText(e.target.value)} aria-label={t("reserved.find")} />
        </div>
        {(rooms.length > 1 || (room > 0 && !!all)) && (
          <div className="w-full sm:w-[200px]">
            <Combo value={room} onChange={(v) => update({ room: v })} label={t("racks.col.room")} options={withGone([{ value: 0, label: t("devices.any_room") }, ...rooms.map(([id, name]) => ({ value: id, label: name }))], room, !!all, t("views.gone"))} />
          </div>
        )}
        <div className="w-full sm:w-[180px]">
          <Combo value={show} onChange={(v) => update({ show: v })} label={t("devices.filter.show")} options={[{ value: "" as typeof show, label: t("reserved.show_all") }, ...shows.map((s) => ({ value: s as typeof show, label: t(`reserved.show_${s}`) }))]} />
        </div>
        {filtered && (
          <button className="btn btn-quiet" onClick={clear}>
            <X size={14} /> {t("devices.clear_filters")}
          </button>
        )}
      </div>
      {list.error && !all ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : (
        <div className="panel overflow-clip">
          <ListBox>
            <table className="table">
              <thead>
                <tr>
                  {operator && (
                    <th className="w-[1%] !pr-2.5 max-sm:hidden">
                      <input
                        type="checkbox"
                        className="check"
                        ref={(el) => {
                          if (el) el.indeterminate = chosen.length > 0 && chosen.length < rows.length;
                        }}
                        checked={rows.length > 0 && chosen.length === rows.length}
                        onChange={() => setPicked(chosen.length ? new Set() : new Set(rows.map((r) => r.id)))}
                        aria-label={t("reserved.select_all")}
                      />
                    </th>
                  )}
                  <th>{t("reserved.col.name")}</th>
                  <th className="hidden md:table-cell">{t("reserved.col.by")}</th>
                  <th>{t("reserved.col.place")}</th>
                  <th className="hidden lg:table-cell">{t("reserved.col.devices")}</th>
                  <th className="num hidden xl:table-cell">{t("reserved.col.power")}</th>
                  <th className="num hidden xl:table-cell">{t("reserved.col.weight")}</th>
                  <th>{t("reserved.col.until")}</th>
                  {operator && <th className="w-[1%]" aria-label={t("reserved.fill")} />}
                </tr>
              </thead>
              <tbody className={arrive}>
                {!all && <SkeletonRows rows={6} cols={cols} />}
                {rows.map((r) => (
                  <tr key={r.id} aria-selected={operator && picked.has(r.id)} className="cursor-pointer" onClick={() => sheets.open(r)}>
                    {operator && (
                      <td className="!pr-2.5 max-sm:hidden" onClick={(e) => e.stopPropagation()}>
                        <input type="checkbox" className="check" checked={picked.has(r.id)} onChange={() => pick(r.id)} aria-label={t("reserved.select", { name: r.name })} />
                      </td>
                    )}
                    <td className="py-1.5 whitespace-normal max-md:py-2">
                      <button type="button" className="text-left font-medium [overflow-wrap:anywhere] hover:underline" onClick={(e) => (e.stopPropagation(), sheets.open(r))}>
                        {r.name}
                      </button>
                      {/* Without its column whom it is for stands under the name. */}
                      <span className="block text-xs text-ink-3 md:hidden">{r.kept_by}</span>
                    </td>
                    <td className="hidden text-ink-2 md:table-cell">{r.kept_by}</td>
                    <td className="py-1.5 max-md:py-2">
                      <Link to={`/racks/${r.rack_id}`} className="mono whitespace-nowrap hover:underline" onClick={(e) => e.stopPropagation()}>
                        {r.rack_name}
                      </Link>{" "}
                      <span className="mono whitespace-nowrap text-ink-2 max-sm:block">{spanOf(r)}</span>
                      {/* Units of it that somebody put a device into all the same. */}
                      {r.open_u < (r.height_u ?? 1) && <span className="block text-xs text-warn">{t("reserved.taken", { n: (r.height_u ?? 1) - r.open_u })}</span>}
                    </td>
                    <td className="hidden text-ink-2 lg:table-cell">
                      {r.devices ? (
                        <span className="flex items-center gap-2.5">
                          <ModelMini kind={r.kind} u={r.device_u} />
                          {r.model ? t("reserved.devices", { n: r.devices, model: r.model }) : r.devices}
                        </span>
                      ) : (
                        none
                      )}
                    </td>
                    <td className="num hidden xl:table-cell">{r.power_w ? `${kwText(locale, r.power_w)} kW` : none}</td>
                    <td className="num hidden xl:table-cell">{r.weight_kg ? `${kgText(locale, r.weight_kg)} kg` : none}</td>
                    <td className="py-1.5 max-md:py-2">
                      <Until r={r} today={today} />
                    </td>
                    {operator && (
                      <td className="max-sm:!pl-0" onClick={(e) => e.stopPropagation()}>
                        <button className="btn btn-sm btn-icon-phone whitespace-nowrap" onClick={() => setFilling(r)} aria-label={`${t("reserved.fill")}: ${r.name}`}>
                          <Server size={14} /> <span className="max-sm:hidden">{t("reserved.fill")}</span>
                        </button>
                      </td>
                    )}
                  </tr>
                ))}
              </tbody>
            </table>
            {all && rows.length === 0 && (
              <Empty
                of={filtered ? "search" : "racks"}
                title={filtered ? t("reserved.none_match") : t(noneFor(me, "reserved.none"))}
                action={
                  filtered ? (
                    <button className="btn" onClick={clear}>
                      {t("devices.clear_filters")}
                    </button>
                  ) : (
                    <Link to="/racks/find" className="btn btn-primary">
                      <MapPinned size={14} /> {t("racks.find_place")}
                    </Link>
                  )
                }
              />
            )}
          </ListBox>
        </div>
      )}
      {operator && chosen.length > 0 && (
        <FootBar>
          <div className="frame flex h-14 pointer-coarse:h-16 items-center gap-2.5">
            <span className="mr-2 font-medium whitespace-nowrap">{t("reserved.selected", { n: chosen.length })}</span>
            <button className="btn" onClick={() => setExtending(true)}>
              <CalendarPlus size={14} /> {t("reserved.extend")}
            </button>
            <button className="btn btn-danger" onClick={() => setEnding(true)}>
              {t("reserved.end")}
            </button>
            <button className="btn btn-quiet btn-icon ml-auto" onClick={() => setPicked(new Set())} aria-label={t("action.clear")} title={t("action.clear")}>
              <X size={16} />
            </button>
          </div>
        </FootBar>
      )}
      {extending && <Extend list={chosen} today={today} onClose={() => setExtending(false)} onDone={() => (setExtending(false), setPicked(new Set()))} />}
      {ending && <EndReservations list={chosen} onClose={() => setEnding(false)} onEnded={() => setPicked(new Set())} />}
      {filling && <FillReservation reservation={filling} onClose={() => setFilling(null)} />}
      {taking && (
        <FileList
          title={t("reserved.file.title")}
          subtitle={t("reserved.count", { n: rows.length })}
          onClose={() => setTaking(false)}
          files={(["xlsx", "csv", "json"] as const).map((format) => ({ name: t(`reserved.file.${format}`), body: t(`reserved.file.${format}.body`), href: fileHref("/rack-reservations/export", { format, ...file }) }))}
        />
      )}
      {making && <ReservationSheet onClose={() => setMaking(false)} />}
      {sheets.sheets}
    </>
  );
}

// Until is the last day of a reservation, and how far it is from today.
function Until({ r, today }: { r: Kept; today: string }) {
  const { t } = useT();
  if (!r.until) return <span className="text-ink-3">{t("reserved.no_end")}</span>;
  const n = daysLeft(r.until, today);
  return (
    <span className="flex flex-wrap items-baseline gap-x-2.5">
      <span className="mono whitespace-nowrap">{r.until}</span>
      <span className={`text-xs whitespace-nowrap ${n < 0 ? "text-warn" : "text-ink-3"}`}>{n < 0 ? t("reserved.late", { n: -n }) : n === 0 ? t("reserved.today") : t("reserved.days", { n })}</span>
    </span>
  );
}

// Extend asks for the new last day of the reservations that are selected.
function Extend({ list, today, onClose, onDone }: { list: Kept[]; today: string; onClose: () => void; onDone: () => void }) {
  const { t } = useT();
  // From the later of today and the last day they have, as an order that is late is late by weeks.
  const from = list.reduce((d, r) => (r.until && r.until > d ? r.until : d), today);
  const [until, setUntil] = useState(daysOn(from, 14));
  const extend = useExtend(onDone);
  return (
    <Dialog
      title={t("reserved.extend.title")}
      onClose={onClose}
      hold={() => extend.isPending}
      actions={
        <>
          <button className="btn" onClick={onClose} disabled={extend.isPending}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" onClick={() => extend.mutate({ list, until: until || null })} disabled={extend.isPending}>
            {extend.isPending ? t("action.saving") : t("reserved.extend")}
          </button>
        </>
      }
    >
      <Field label={t("take.until")} optional className="pt-1">
        {(id) => <DateField id={id} value={until} onChange={setUntil} />}
      </Field>
      <div className="mt-3 flex flex-wrap gap-2.5">
        <DayPicks from={from} value={until} onPick={setUntil} />
      </div>
      {extend.error && (
        <div className="mt-4">
          <ErrorNote error={extend.error} />
        </div>
      )}
    </Dialog>
  );
}
