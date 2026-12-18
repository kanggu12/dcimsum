// Drift: every place where what people recorded and what collection saw disagree, by device.
// Each line is the recorded value beside the one found; the filters (kind, room) live in the
// address bar, so a filtered list can be sent as a link.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { ChevronRight, X } from "lucide-react";
import { Fragment, useEffect, useMemo } from "react";
import { Link, useSearchParams } from "react-router";
import { api, call, type S } from "../api/client";
import { Empty, ErrorNote, PageHead, Pager, StatusDot } from "../components/Bits";
import { Combo } from "../components/Fields";
import { ago, formatTime, useT } from "../i18n";
import { driftKinds, driftWhat } from "../lib/drift";
import { isData } from "../lib/facts";
import { pastEnd } from "../lib/route";

type Kind = (typeof driftKinds)[number];
// Devices a page shows; a device's differences are never split over two pages.
const PAGE = 40;

export default function Drift(_: { me: S["Me"] }) {
  const ctx = useT();
  const { t } = ctx;
  const [params, setParams] = useSearchParams();
  const kind = (params.get("kind") ?? "") as Kind | "";
  const room = Number(params.get("room")) || 0;
  const offset = Number(params.get("offset")) || 0;
  const update = (changes: Record<string, string | number | null>) => {
    const next = new URLSearchParams(params);
    for (const [k, v] of Object.entries(changes)) {
      if (v === null || v === "" || v === 0) next.delete(k);
      else next.set(k, String(v));
    }
    if (!("offset" in changes)) next.delete("offset");
    setParams(next, { replace: true });
  };

  // The server filters and pages by device, in the order of the device names: the page read every
  // difference and a device list cut at 5000 to filter by room, which missed whole rooms.
  const query = { kind: kind || undefined, room: room || undefined, limit: PAGE, offset };
  const drift = useQuery({
    queryKey: ["drift", query],
    queryFn: () => call(api.GET("/drift", { params: { query } })),
    placeholderData: keepPreviousData,
  });
  // The devices of the page, for their place and status.
  const ids = useMemo(() => [...new Set((drift.data?.items ?? []).map((x) => x.device_id))], [drift.data]);
  const devices = useQuery({
    queryKey: ["devices", { id: ids }],
    queryFn: () => call(api.GET("/devices", { params: { query: { id: ids, limit: PAGE } } })),
    enabled: ids.length > 0,
    placeholderData: keepPreviousData,
  });
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")) });
  const overview = useQuery({ queryKey: ["overview"], queryFn: () => call(api.GET("/overview")) });

  const byID = useMemo(() => new Map((devices.data?.items ?? []).map((d) => [d.id, d])), [devices.data]);
  // Grouped by device, in the order the server gives.
  const page = useMemo(() => {
    const m = new Map<number, S["DriftItem"][]>();
    for (const x of drift.data?.items ?? []) {
      const g = m.get(x.device_id);
      if (g) g.push(x);
      else m.set(x.device_id, [x]);
    }
    return [...m.entries()];
  }, [drift.data]);
  const total = drift.data?.total ?? 0;
  // An offset past the end (the last drift on a page cleared) goes to the last page.
  const past = drift.data ? pastEnd(offset, PAGE, total) : null;
  useEffect(() => {
    if (past !== null) update({ offset: past });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [past]);
  const filtered = !!(kind || room);
  const counts = drift.data?.all.kinds ?? {};

  const roomOptions = [
    { value: 0, label: t("devices.any_room") },
    ...(rooms.data?.items ?? []).map((r) => ({ value: r.id, label: r.name, text: r.name, hint: r.site_name })),
  ];
  const never = overview.data?.never_collected ?? 0;

  return (
    <>
      <PageHead
        title={t("drift.title")}
        facts={drift.data && <span>{t("drift.count", { n: drift.data.all.items, devices: drift.data.all.devices })}</span>}
      />
      <div className="mb-3 flex flex-wrap items-center gap-2">
        <div className="w-[230px]">
          <Combo
            value={kind}
            onChange={(v) => update({ kind: v })}
            options={[
              { value: "" as Kind | "", label: t("drift.any_kind") },
              ...driftKinds.map((k) => ({ value: k as Kind | "", label: t(`drift.kind.${k}`), hint: counts[k] ? String(counts[k]) : undefined })),
            ]}
          />
        </div>
        {roomOptions.length > 2 && (
          <div className="w-[180px]">
            <Combo value={room} onChange={(v) => update({ room: v })} options={roomOptions} />
          </div>
        )}
        {filtered && (
          <button className="btn btn-quiet" onClick={() => setParams(new URLSearchParams(), { replace: true })}>
            <X size={14} /> {t("devices.clear_filters")}
          </button>
        )}
      </div>

      {drift.error || devices.error ? (
        <ErrorNote error={drift.error || devices.error} retry={() => (drift.refetch(), devices.refetch())} />
      ) : (
        <div className="panel overflow-hidden">
          {drift.data && page.length === 0 ? (
            <Empty
              title={
                filtered ? (
                  t("drift.none_match")
                ) : (
                  <span className="flex flex-col items-center gap-1.5">
                    <span className="inline-flex items-center gap-2.5 text-ink">
                      <span className="dot dot-ok" />
                      {t("drift.none")}
                    </span>
                    {never > 0 && (
                      <Link to="/devices?never=1" className="underline decoration-line-2 underline-offset-2 hover:decoration-[var(--ink)]">
                        {t("drift.never", { n: never })}
                      </Link>
                    )}
                  </span>
                )
              }
            />
          ) : (
            <div className="overflow-x-auto">
              <table className="table">
                <thead>
                  <tr>
                    <th className="hidden w-[28%] sm:table-cell">{t("drift.col.what")}</th>
                    <th>{t("detail.recorded")}</th>
                    <th>{t("detail.seen")}</th>
                    <th className="hidden md:table-cell">{t("drift.col.since")}</th>
                  </tr>
                </thead>
                <tbody>
                  {page.map(([id, items]) => {
                    const d = byID.get(id);
                    return (
                      <Fragment key={id}>
                        <tr className="hover:!bg-transparent">
                          <td colSpan={4} className="!h-10 border-t-0 bg-panel-2">
                            <span className="flex flex-wrap items-center gap-x-3 gap-y-0.5">
                              {d && <StatusDot status={d.status} />}
                              <Link to={`/devices/${id}`} className="font-medium hover:underline">
                                {items[0]?.device_name}
                              </Link>
                              {d?.rack_name && (
                                <span className="inline-flex items-center gap-1.5 text-ink-2">
                                  {d.room_name}
                                  <ChevronRight size={13} className="text-ink-3" />
                                  <span className="mono">
                                    {d.rack_name}
                                    {d.position_u ? ` U${d.position_u}` : ""}
                                  </span>
                                </span>
                              )}
                              <span className="tag tag-warn mono">{items.length}</span>
                            </span>
                          </td>
                        </tr>
                        {items.map((x) => {
                          const what = (
                            <Link to={`/devices/${id}/${x.kind === "identity" || x.kind === "hostname" ? "hardware" : "network"}`} className="hover:underline">
                              {driftWhat(t, x)}
                            </Link>
                          );
                          return (
                            <Fragment key={`${x.kind}-${x.field}`}>
                              {/* On a phone what differs is a line of its own, above the two values. */}
                              <tr className="sm:hidden">
                                <td colSpan={2} className="!h-auto !border-b-0 pt-2">
                                  {what}
                                </td>
                              </tr>
                              <tr>
                                <td className="!h-auto hidden py-2 align-top sm:table-cell">{what}</td>
                                <td className={`!h-auto max-w-[420px] pt-0.5 pb-2 align-top !whitespace-normal break-words sm:pt-2 ${isData(x.recorded) ? "mono" : ""}`}>
                                  {x.recorded || <span className="text-ink-3">{t("drift.nothing_recorded")}</span>}
                                </td>
                                <td className={`!h-auto max-w-[420px] pt-0.5 pb-2 align-top !whitespace-normal break-words text-warn sm:pt-2 ${isData(x.observed) || x.observed.includes(",") ? "mono" : ""}`}>
                                  {x.observed}
                                </td>
                                <td className="!h-auto hidden py-2 align-top text-ink-3 md:table-cell" title={formatTime(ctx, x.since, "long")}>
                                  {ago(ctx, x.since)}
                                </td>
                              </tr>
                            </Fragment>
                          );
                        })}
                      </Fragment>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
          {total > PAGE && (
            <div className="flex justify-end border-t border-line px-3 py-2">
              <Pager offset={offset} limit={PAGE} total={total} onChange={(o) => update({ offset: o })} />
            </div>
          )}
        </div>
      )}
    </>
  );
}
