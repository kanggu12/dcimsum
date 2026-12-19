// Drift: every place where what people recorded and what collection saw disagree, by device.
// Each line is the recorded value beside the one found; the filters (kind, room) live in the
// address bar, so a filtered list can be sent as a link. When what was seen is right (a board
// swapped, a host renamed), an operator takes it into the record from here: one line, all of a
// device's, or the lines selected.
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Cable, Check, ChevronRight, X } from "lucide-react";
import { Fragment, useEffect, useMemo, useState } from "react";
import { Link, useParams, useSearchParams } from "react-router";
import { ApiError, api, call, type S } from "../api/client";
import { Empty, ErrorNote, PageHead, Pager, StatusDot, useProblemText } from "../components/Bits";
import { LinksButton, PortCable } from "../components/CableLinks";
import { SkText, SkeletonRows, useArrive } from "../components/Skeleton";
import { Combo } from "../components/Fields";
import { can } from "../components/Header";
import { useToast } from "../components/Layer";
import { ago, formatTime, useT } from "../i18n";
import { driftKinds, driftWhat, takeField } from "../lib/drift";
import { isData } from "../lib/facts";
import { pastEnd } from "../lib/route";
import { DriftTabs, Duplicates, Outliers } from "./drift/Fleet";

type Kind = (typeof driftKinds)[number];
// Devices a page shows; a device's differences are never split over two pages.
const PAGE = 40;

// A line taken is named by its device and the field of the record it goes into.
const keyOf = (deviceID: number, field: string) => `${deviceID}:${field}`;

export default function Drift({ me }: { me: S["Me"] }) {
  const { part } = useParams();
  if (part === "duplicates") return <Duplicates />;
  if (part === "outliers") return <Outliers />;
  return <Records me={me} />;
}

// Records is the first part: each device against its own record.
function Records({ me }: { me: S["Me"] }) {
  const ctx = useT();
  const { t } = ctx;
  const operator = can(me, "operator");
  const admin = can(me, "admin");
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [params, setParams] = useSearchParams();
  // The port whose cable is being put right.
  const [cabling, setCabling] = useState<{ device: { id: number; name: string }; port: string } | null>(null);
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
  // The differences fade in where the skeleton stood, the first time they come.
  const arrive = useArrive(!!drift.data);

  const roomOptions = [
    { value: 0, label: t("devices.any_room") },
    ...(rooms.data?.items ?? []).map((r) => ({ value: r.id, label: r.name, text: r.name, hint: r.site_name })),
  ];
  const never = overview.data?.never_collected ?? 0;
  // Green needs something seen to agree with: before the first collection the page says so.
  const nothingSeen = overview.data?.collected === 0;

  // A selection is of the lines in sight; another filter or page starts again.
  useEffect(() => setSelected(new Set()), [params]);
  // A line that left the page (settled elsewhere, or found gone when a take was refused and the
  // list read again) leaves the selection too. Kept, it was counted in the bar and sent with the
  // next take, which the server refused every time, so the bar could only be cleared.
  useEffect(() => {
    if (!drift.data || drift.isPlaceholderData) return;
    const shown = new Set<string>();
    for (const x of drift.data.items) {
      const f = takeField(x);
      if (f) shown.add(keyOf(x.device_id, f));
    }
    setSelected((s) => ([...s].every((k) => shown.has(k)) ? s : new Set([...s].filter((k) => shown.has(k)))));
  }, [drift.data, drift.isPlaceholderData]);
  const toggle = (keys: string[], on: boolean) =>
    setSelected((cur) => {
      const n = new Set(cur);
      for (const k of keys) {
        if (on) n.add(k);
        else n.delete(k);
      }
      return n;
    });

  // take sends the lines named to the server, each device at the version this page has and
  // each value as this page shows it: a device saved since, or a value a newer collection saw
  // since, is refused whole, and the page reads it again. It gives back which values it sent,
  // for the note: a line no longer shown is not sent, and the note counted it all the same.
  const take = useMutation({
    mutationFn: async (keys: string[]) => {
      const shown = new Map<string, string>();
      for (const [id, items] of page) {
        for (const x of items) {
          const f = takeField(x);
          if (f) shown.set(keyOf(id, f), x.observed);
        }
      }
      const seen = new Map<number, Record<string, string>>();
      for (const k of keys) {
        const [id, field] = k.split(":");
        const v = shown.get(k);
        if (v === undefined) continue;
        seen.set(Number(id), { ...seen.get(Number(id)), [field!]: v });
      }
      const items = [...seen].filter(([id]) => byID.has(id)).map(([id, v]) => ({ device_id: id, version: byID.get(id)!.version, seen: v }));
      // Nothing left to send is said as a refusal is: what was asked for is no longer there.
      if (!items.length) throw new ApiError(409, { status: 409, title: "", code: "conflict", detail: "" });
      const sent = items.flatMap((x) => Object.keys(x.seen).map((f) => keyOf(x.device_id, f)));
      return { r: await call(api.POST("/drift/accept", { body: { items } })), sent };
    },
    onSuccess: ({ r, sent }) => {
      for (const d of r.items) qc.setQueryData(["device", d.id], d);
      // An address taken by someone who is not an admin waits for one, as one typed in the form.
      const waits = !admin && sent.some((k) => k.endsWith(":host_ip")) && r.items.some((d) => d.reach_unconfirmed);
      // All of it was taken or none: the values sent are the values taken.
      toast([t("drift.taken", { n: sent.length }), waits ? t("drift.taken.waits") : ""].filter(Boolean).join(" "), waits ? "warn" : "ok");
      setSelected(new Set());
      for (const k of ["drift", "devices", "overview"]) qc.invalidateQueries({ queryKey: [k] });
    },
    onError: (e) => {
      // Something changed under the page: what is shown is read again, and nothing was taken.
      toast(e instanceof ApiError && e.code === "conflict" ? t("drift.take.gone") : problem(e), "bad");
      for (const k of ["drift", "devices"]) qc.invalidateQueries({ queryKey: [k] });
    },
  });
  // The lines in sight that can be taken, for the box that selects them all.
  const takeable = page.flatMap(([id, items]) => items.flatMap((x) => (takeField(x) ? [keyOf(id, takeField(x)!)] : [])));
  const allSelected = takeable.length > 0 && takeable.every((k) => selected.has(k));

  return (
    <>
      <PageHead
        title={t("drift.title")}
        // Waiting, a block holds the line of facts, so the head is as tall and the list stays put;
        // not when the list could not be read, which is said under it and waits for nothing.
        facts={drift.data ? <span>{t("drift.count", { n: drift.data.all.items, devices: drift.data.all.devices })}</span> : !drift.error && <SkText w={160} />}
        // Neighbors without a cable are often a whole room of them: recorded together.
        actions={operator && <LinksButton />}
      />
      <DriftTabs n={drift.data?.all.items} />
      <div className="mb-3 flex flex-wrap items-center gap-2">
        {/* On a phone the two share a row; from sm up each has its own width. */}
        <div className="min-w-0 flex-1 sm:w-[230px] sm:flex-none">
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
          <div className="min-w-0 flex-1 sm:w-[180px] sm:flex-none">
            <Combo value={room} onChange={(v) => update({ room: v })} options={roomOptions} />
          </div>
        )}
        {filtered && (
          <button className="btn btn-quiet" onClick={() => setParams(new URLSearchParams(), { replace: true })}>
            <X size={14} /> {t("devices.clear_filters")}
          </button>
        )}
      </div>

      {(drift.error && !drift.data) || (devices.error && !devices.data) ? (
        <ErrorNote error={drift.error || devices.error} retry={() => (drift.refetch(), devices.refetch())} />
      ) : (
        <div className="panel overflow-hidden">
          {drift.data && page.length === 0 ? (
            <Empty
              title={
                filtered ? (
                  t("drift.none_match")
                ) : nothingSeen ? (
                  <span className="inline-flex items-center gap-2.5">
                    <span className="dot" />
                    {t("overview.nothing_seen")}
                  </span>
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
              action={
                // The access pages are an admin's to change.
                !filtered && nothingSeen && admin ? (
                  <Link to="/access" className="btn">
                    {t("detail.state.access")}
                  </Link>
                ) : undefined
              }
            />
          ) : (
            <div className="overflow-x-auto">
              <table className="table">
                <thead>
                  <tr>
                    {operator && (
                      <th className="w-[36px] !pr-0">
                        <input
                          type="checkbox"
                          className="check"
                          ref={(el) => {
                            if (el) el.indeterminate = selected.size > 0 && !allSelected;
                          }}
                          checked={allSelected}
                          disabled={takeable.length === 0}
                          onChange={() => setSelected(allSelected ? new Set() : new Set(takeable))}
                          aria-label={t("drift.select_all")}
                        />
                      </th>
                    )}
                    <th className="hidden w-[28%] sm:table-cell">{t("drift.col.what")}</th>
                    <th>{t("detail.recorded")}</th>
                    <th>{t("detail.seen")}</th>
                    <th className="hidden md:table-cell">{t("drift.col.since")}</th>
                    {operator && <th className="hidden w-[1%] sm:table-cell" />}
                  </tr>
                </thead>
                <tbody className={arrive}>
                  {/* The first time only: another filter or page keeps the last one meanwhile. */}
                  {!drift.data && (
                    <SkeletonRows
                      rows={10}
                      cols={[...(operator ? ["!pr-0"] : []), "hidden sm:table-cell", "", "", "hidden md:table-cell", ...(operator ? [{ cls: "hidden sm:table-cell", w: 0 }] : [])]}
                    />
                  )}
                  {page.map(([id, items]) => {
                    const d = byID.get(id);
                    const keys = items.flatMap((x) => (takeField(x) ? [keyOf(id, takeField(x)!)] : []));
                    const all = keys.length > 0 && keys.every((k) => selected.has(k));
                    return (
                      <Fragment key={id}>
                        <tr className="hover:!bg-transparent">
                          {operator && (
                            <td className="!h-10 border-t-0 bg-panel-2 !pr-0">
                              {keys.length > 0 && (
                                <input
                                  type="checkbox"
                                  className="check"
                                  checked={all}
                                  ref={(el) => {
                                    if (el) el.indeterminate = !all && keys.some((k) => selected.has(k));
                                  }}
                                  onChange={() => toggle(keys, !all)}
                                  aria-label={t("drift.select_device", { name: items[0]?.device_name ?? "" })}
                                />
                              )}
                            </td>
                          )}
                          {/* 6 px over and under when the name and the button take two lines (a phone). */}
                          <td colSpan={5} className="!h-10 border-t-0 bg-panel-2 py-1.5">
                            <span className="flex items-center gap-3">
                              <span className="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-0.5">
                                {/* The light, the name and the count are one piece, so that on a
                                    phone the place goes under them: last in the row, the count
                                    alone went under the light beside the button. */}
                                <span className="inline-flex min-w-0 items-center gap-3">
                                  {d && <StatusDot status={d.status} />}
                                  <Link to={`/devices/${id}`} className="font-medium hover:underline">
                                    {items[0]?.device_name}
                                  </Link>
                                  <span className="tag tag-warn">{items.length}</span>
                                </span>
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
                              </span>
                              {/* Every line of the device that can be taken, at once; there only
                                  when there are two, else the line's own button is the same. */}
                              {operator && keys.length > 1 && (
                                <button className="btn btn-sm flex-none" disabled={take.isPending} onClick={() => take.mutate(keys)}>
                                  {t("drift.take_all")}
                                </button>
                              )}
                            </span>
                          </td>
                        </tr>
                        {items.map((x) => {
                          const field = takeField(x);
                          const key = field ? keyOf(id, field) : "";
                          const what = (
                            <Link to={`/devices/${id}/${x.kind === "identity" || x.kind === "hostname" ? "hardware" : "network"}`} className="hover:underline">
                              {driftWhat(t, x)}
                            </Link>
                          );
                          const box = operator && field && (
                            <input type="checkbox" className="check" checked={selected.has(key)} onChange={() => toggle([key], !selected.has(key))} aria-label={t("drift.select", { what: driftWhat(t, x) })} />
                          );
                          // Quiet on each line, so a list of differences is not a column of boxes; the
                          // device's "Take all" above them keeps its edge.
                          const button = operator && field && (
                            <button className="btn btn-sm btn-quiet text-[var(--accent)]" disabled={take.isPending} onClick={() => take.mutate([key])}>
                              <Check size={13} /> {t("drift.take")}
                            </button>
                          );
                          // As high as the button of the other lines, so that its words stand on
                          // the line of the values.
                          // What cannot be taken as it is is settled another way: which of several
                          // addresses is the host's is chosen on the device, and a cable is put right
                          // in its form, filled in with what LLDP sees.
                          const elsewhere =
                            operator &&
                            !field &&
                            (x.kind === "address" ? (
                              <Link to={`/devices/${id}`} className="inline-flex h-[26px] items-center px-2 text-ink-3 underline decoration-line-2 underline-offset-2 hover:text-ink">
                                {t("drift.fix.address")}
                              </Link>
                            ) : (
                              <button className="btn btn-sm btn-quiet text-[var(--accent)]" onClick={() => setCabling({ device: { id, name: x.device_name }, port: x.field })}>
                                <Cable size={13} /> {t(x.kind === "cable" ? "drift.fix.cable" : "drift.fix.neighbor")}
                              </button>
                            ));
                          return (
                            <Fragment key={`${x.kind}-${x.field}`}>
                              {/* On a phone what differs is a line of its own, above the two
                                  values, with the box; lines are taken from the bar there, as
                                  a button on each would leave the values no room. */}
                              <tr className="sm:hidden" aria-selected={selected.has(key) || undefined}>
                                {operator && <td className="!h-auto !border-b-0 pt-2 !pr-0 align-top">{box}</td>}
                                <td colSpan={2} className="!h-auto !border-b-0 pt-2 align-top">
                                  {/* A cable is not taken from the bar, so its button is here. */}
                                  <span className="flex min-h-[26px] items-center justify-between gap-3">
                                    {what}
                                    {elsewhere}
                                  </span>
                                </td>
                              </tr>
                              <tr aria-selected={selected.has(key) || undefined}>
                                {operator && <td className="!h-auto py-2 !pr-0 align-top [&>*]:hidden sm:[&>*]:inline-grid">{box}</td>}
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
                                {operator && <td className="!h-auto hidden py-1.5 text-right align-top sm:table-cell">{button || elsewhere}</td>}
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

      {cabling && <PortCable {...cabling} onClose={() => setCabling(null)} />}

      {/* With lines selected, taking them is a bar across the foot of the window, as on the
          list of devices. */}
      {operator && selected.size > 0 && (
        <div className="glass-strong fixed inset-x-0 bottom-0 z-30 border-x-0 border-b-0 [animation:fade-in_150ms_ease-out]">
          <div className="mx-auto flex h-14 max-w-[1680px] items-center gap-2 px-4 lg:px-6">
            <span className="mr-2 font-medium">{t("drift.selected", { n: selected.size })}</span>
            <button className="btn" disabled={take.isPending} onClick={() => take.mutate([...selected])}>
              <Check size={14} /> {t("drift.take")}
            </button>
            <button className="btn btn-quiet btn-icon ml-auto" onClick={() => setSelected(new Set())} aria-label={t("action.clear")} title={t("action.clear")}>
              <X size={15} />
            </button>
          </div>
        </div>
      )}
    </>
  );
}
