// Every photo of every rack and device, newest first: what was photographed lately, and where a
// photo is whose rack nobody remembers. The search, the room and the page are in the address.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { X } from "lucide-react";
import { useEffect, useState } from "react";
import { Link, useSearchParams } from "react-router";
import { api, call, type S } from "../api/client";
import { Empty, ErrorNote, PageHead } from "../components/Bits";
import { Pager } from "../components/Pager";
import { Combo, SearchField, useDebounced } from "../components/Fields";
import { can } from "../components/Header";
import { PhotoRows, PhotoTile, PhotoWait } from "../components/photos/Tiles";
import { PhotoLayer, useShown } from "../components/photos/Viewer";
import { SkText, useArrive } from "../components/Skeleton";
import { ListBox, ListFoot } from "../components/ListBox";
import { useT } from "../i18n";
import { pastEnd } from "../lib/route";
import { inOrder } from "../lib/text";
import { noneFor } from "../lib/where";

const PAGE = 60;

export default function Photos({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const { show } = useShown();
  const [params, setParams] = useSearchParams();
  const q = params.get("q") ?? "";
  const room = Number(params.get("room")) || 0;
  // One rack or device, as its own page links here when it has more photos than it shows.
  const rack = Number(params.get("rack")) || 0;
  const device = Number(params.get("device")) || 0;
  const offset = Number(params.get("offset")) || 0;
  const [text, setText] = useState(q);
  const typed = useDebounced(text.trim(), 250);
  // The address bar and the field follow each other, as on the other lists.
  useEffect(() => {
    if (q !== typed) setText(q);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [q]);
  const update = (changes: Record<string, string | number | null>, keepPage = false) => {
    const next = new URLSearchParams(params);
    for (const [k, v] of Object.entries(changes)) {
      if (v === null || v === "" || v === 0) next.delete(k);
      else next.set(k, String(v));
    }
    if (!keepPage) next.delete("offset");
    setParams(next, { replace: true });
  };
  useEffect(() => {
    if (typed !== q) update({ q: typed });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [typed]);

  const query = { q: q || undefined, room_id: room || undefined, rack_id: rack || undefined, device_id: device || undefined, limit: PAGE, offset };
  const list = useQuery({ queryKey: ["photos", query], queryFn: () => call(api.GET("/photos", { params: { query } })), placeholderData: keepPreviousData });
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")) });
  // An offset past the end goes to the last page.
  const past = list.data && !list.isPlaceholderData ? pastEnd(offset, PAGE, list.data.total) : null;
  useEffect(() => {
    if (past !== null) update({ offset: past }, true);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [past]);

  const items = list.data?.items ?? [];
  const total = list.data?.total ?? 0;
  const arrive = useArrive(!!list.data);
  const many = (rooms.data?.items.length ?? 0) > 1;
  const filtered = !!(q || room || rack || device);
  const clear = () => {
    setText("");
    setParams({}, { replace: true });
  };
  // The one rack or device is called as its photos call it.
  const only = device ? items[0]?.device_name : rack ? items[0]?.rack_name : undefined;
  const nothing = !!list.data && total === 0;

  return (
    <>
      <PageHead title={t("photos.title")} facts={list.data ? <span>{t("photos.count", { n: total })}</span> : !list.error && <SkText w={80} />} />
      {/* With no photo at all there is nothing to look through. */}
      {!(nothing && !filtered) && (
        <div className="mb-3 flex flex-wrap items-center gap-2.5">
          <SearchField label={t("photos.find")} text={text} setText={setText} className="w-full" />
          {many && (
            <div className="w-full sm:w-[200px]">
              <Combo
                value={room}
                onChange={(v) => update({ room: v })}
                label={t("racks.col.room")}
                options={[{ value: 0, label: t("devices.any_room") }, ...[...rooms.data!.items].sort((a, b) => inOrder(a.name, b.name)).map((r) => ({ value: r.id, label: r.name }))]}
              />
            </div>
          )}
          {only && (
            <button className="btn" onClick={() => update({ rack: null, device: null })} title={t("photos.only.clear")}>
              {t("photos.only", { name: only })} <X size={14} />
            </button>
          )}
          {filtered && (
            <button className="btn btn-quiet" onClick={clear}>
              <X size={14} /> {t("devices.clear_filters")}
            </button>
          )}
        </div>
      )}
      {list.error && !list.data ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : (
        <div className="panel overflow-clip">
          {nothing ? (
            <Empty
              title={t(filtered ? "photos.none_match" : noneFor(me, "photos.none"))}
              action={
                filtered ? (
                  <button className="btn" onClick={clear}>
                    {t("devices.clear_filters")}
                  </button>
                ) : (
                  <Link to="/racks" className="btn btn-primary">
                    {t("photos.to_racks")}
                  </Link>
                )
              }
            />
          ) : (
            <ListBox>
              <div className={`p-4 pb-3 transition-opacity sm:p-5 sm:pb-4 ${arrive} ${list.isPlaceholderData ? "opacity-60" : ""}`}>
                <PhotoRows tall>
                  {list.data ? items.map((p) => <PhotoTile key={p.id} photo={p} place={[p.device_name || p.rack_name, many && p.room_name].filter(Boolean).join(", ")} onOpen={() => show(p.id)} />) : Array.from({ length: 18 }, (_, i) => <PhotoWait key={i} i={i} />)}
                </PhotoRows>
              </div>
            </ListBox>
          )}
          {total > PAGE && (
            <ListFoot>
              <Pager offset={offset} limit={PAGE} total={total} onChange={(o) => update({ offset: o }, true)} />
            </ListFoot>
          )}
        </div>
      )}
      <PhotoLayer photos={list.data?.items} operator={can(me, "operator")} />
    </>
  );
}
