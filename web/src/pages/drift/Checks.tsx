// The part of the drift page that holds what checks at the racks found: a device missing, one
// whose label has another serial, one there that is not on record. Each is settled from here in
// the ways the records are set right elsewhere: the serial taken into the record, the device
// added with the device form, or left as it is. A check that found nothing stands as clean.
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { Fragment, useEffect, useState } from "react";
import { Link, useSearchParams } from "react-router";
import { By, useBy } from "../../components/By";
import { ApiError, api, call, ifMatch, type S } from "../../api/client";
import { Ago } from "../../components/Ago";
import { Empty, ErrorNote, PageHead, useProblemText } from "../../components/Bits";
import { Pager } from "../../components/Pager";
import { DeviceForm } from "../../components/DeviceForm";
import { Segmented } from "../../components/Fields";
import { can } from "../../components/Header";
import { useToast } from "../../components/Layer";
import { SkeletonRows, useArrive } from "../../components/Skeleton";
import { ListBox, ListFoot } from "../../components/ListBox";
import { formatTime, useT } from "../../i18n";
import { offsetOf, pastEnd } from "../../lib/route";
import { ReadSerial, units, VerdictWord, Where } from "../rack/Checked";
import { DriftTabs } from "./Fleet";

type Check = S["RackCheck"];
type Item = S["RackCheckItem"];

// Checks a page shows.
const PAGE = 40;

// setRight is whether a finding of a device missing was set right in the records since: the device
// moved out of that rack and unit, or deleted.
const setRight = (i: Item) => i.verdict === "missing" && (!i.device_id || !i.still_recorded);

// nextFinding is the findings after one in the list, nearest first, then those before it: where
// the keyboard goes once it is settled.
function nextFinding(id: number): number[] {
  const ids = [...document.querySelectorAll<HTMLElement>("[data-finding]")].map((e) => Number(e.dataset.finding));
  const k = ids.indexOf(id);
  return [...ids.slice(k + 1), ...ids.slice(0, Math.max(k, 0)).reverse()];
}

// takeKeyboard gives the keyboard to the first way to settle a finding of those, the nearest one
// still to settle, or to the page's title when none is left.
function takeKeyboard(ids: number[]) {
  for (const id of ids) {
    const row = document.querySelector(`[data-finding="${id}"]`);
    const to = [...(row?.querySelectorAll<HTMLElement>("a.btn, button.btn:not(:disabled)") ?? [])].find((e) => e.getClientRects().length > 0);
    if (to) return to.focus();
  }
  const title = document.querySelector<HTMLElement>("main h1");
  if (title) {
    title.tabIndex = -1;
    title.focus();
  }
}

export function Checks({ me }: { me: S["Me"] }) {
  const ctx = useT();
  const by = useBy();
  const { t } = ctx;
  const qc = useQueryClient();
  const toast = useToast();
  const said = useProblemText();
  // Settled by somebody else a moment ago: the server's word for it is one it has for work orders too.
  const problem = (e: unknown) => (e instanceof ApiError && e.code === "closed" ? t("drift.checks.closed") : said(e));
  const operator = can(me, "operator");
  const [params, setParams] = useSearchParams();
  const show = params.get("show") === "all" ? "all" : "open";
  const offset = offsetOf(params);
  const query = { state: "done" as const, unsettled: show === "open" || undefined, limit: PAGE, offset };
  const list = useQuery({ queryKey: ["rack-checks", query], queryFn: () => call(api.GET("/rack-checks", { params: { query } })), placeholderData: keepPreviousData });
  const arrive = useArrive(!!list.data);
  const [busy, setBusy] = useState<number | null>(null);
  const [adding, setAdding] = useState<{ check: Check; item: Item } | null>(null);
  const refresh = () => Promise.all(["rack-checks", "rack-check", "racks-checked", "device", "devices", "drift"].map((k) => qc.invalidateQueries({ queryKey: [k] })));

  // settle settles a finding, and with how "serial" puts the serial read into its device's record.
  const settle = async (c: Check, i: Item, how: "serial" | "added" | "left", device?: number) => {
    setBusy(i.id);
    const next = nextFinding(i.id);
    try {
      await call(api.POST("/rack-checks/{id}/items/{item}/settle", { params: { path: { id: c.id, item: i.id } }, body: { how, device_id: device }, headers: ifMatch(i.version) }));
      toast(how === "serial" ? t("drift.checks.serial_taken", { name: i.name }) : how === "left" ? t(setRight(i) ? "drift.checks.fixed" : "drift.checks.left") : t("drift.checks.added", { name: i.model || units(t, i.position_u, i.height_u) }));
      await refresh();
      // Its buttons are gone with it: the keyboard goes on to the next finding's, not to the page.
      requestAnimationFrame(() => takeKeyboard(next));
    } catch (e) {
      toast(problem(e), "bad");
      await refresh();
    } finally {
      setBusy(null);
    }
  };

  // settling is the ways a finding not settled yet can be: the serial read taken into the record,
  // the device found added with the device form, the device missing opened to see to it, or left.
  // A device missing whose record was set right since (moved or deleted) is only to be marked as
  // settled: "Leave as is" said nothing was done when it was.
  const settling = (c: Check, i: Item) =>
    setRight(i) ? (
      <button className="btn btn-sm" disabled={busy === i.id} onClick={() => void settle(c, i, "left")}>
        {t("drift.checks.settle")}
      </button>
    ) : (
      <>
        {i.verdict === "different" && i.serial && i.device_id && (
          <button className="btn btn-sm" disabled={busy === i.id} onClick={() => void settle(c, i, "serial")}>
            {t("drift.checks.take_serial")}
          </button>
        )}
        {i.verdict === "added" && (
          <button className="btn btn-sm" disabled={busy === i.id} onClick={() => setAdding({ check: c, item: i })}>
            {t("drift.checks.add")}
          </button>
        )}
        {i.verdict === "missing" && i.device_id && (
          <Link to={`/devices/${i.device_id}`} className="btn btn-sm">
            {t("drift.checks.open_device")}
          </Link>
        )}
        <button className="btn btn-sm btn-quiet" disabled={busy === i.id} onClick={() => void settle(c, i, "left")}>
          {t("drift.checks.leave")}
        </button>
      </>
    );

  const total = list.data?.total ?? 0;
  // The last finding of the last page settled leaves the page past the end of the list: on to the one
  // that is the last now, as the other lists do.
  const past = list.data && !list.isPlaceholderData ? pastEnd(offset, PAGE, total) : null;
  const page = (o: number) => setParams({ ...(show === "all" ? { show: "all" } : {}), ...(o ? { offset: String(o) } : {}) }, { replace: true });
  useEffect(() => {
    if (past !== null) page(past);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [past]);
  // Of every page, not only of the one shown.
  const open = list.data?.open ?? 0;
  return (
    <>
      <PageHead title={t("drift.title")} facts={<span>{t("drift.checks.lead")}</span>} />
      <DriftTabs />
      <div className="mb-3 flex flex-wrap items-center gap-x-6 gap-y-3">
        <Segmented
          value={show}
          label={t("drift.tab.checks")}
          onChange={(v) => setParams(v === "all" ? { show: "all" } : {}, { replace: true })}
          options={[
            { value: "open", label: t("drift.checks.show.open") },
            { value: "all", label: t("drift.checks.show.all") },
          ]}
        />
        {show === "open" && list.data && open > 0 && <span className="text-ink-2">{t("drift.checks.count", { n: open })}</span>}
      </div>
      {list.error && !list.data ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : list.data && total === 0 ? (
        <div className="panel">
          <Empty
            of={show === "open" ? "same" : "work"}
            title={
              show === "open" ? (
                <span className="inline-flex items-center gap-2.5 text-ink">
                  <span className="dot dot-ok" />
                  {t("drift.checks.none_open")}
                </span>
              ) : (
                t("drift.checks.none")
              )
            }
            action={
              show === "open" ? (
                <button className="btn" onClick={() => setParams({ show: "all" }, { replace: true })}>
                  {t("drift.checks.show.all")}
                </button>
              ) : (
                <Link to="/racks" className="btn">
                  {t("check.to_racks")}
                </Link>
              )
            }
          />
        </div>
      ) : (
        <div className="panel overflow-clip">
          <ListBox>
            <table className="table">
              <thead>
                <tr>
                  <th>{t("check.col.rack")}</th>
                  <th>{t("check.col.device")}</th>
                  <th>{t("check.col.found")}</th>
                  {operator && <th className="hidden w-[1%] sm:table-cell" aria-label={t("action.more")} />}
                </tr>
              </thead>
              <tbody className={arrive}>
                {!list.data && <SkeletonRows rows={6} cols={["", "", "", ...(operator ? ["hidden sm:table-cell"] : [])]} />}
                {(list.data?.items ?? []).map((c) => {
                  const when = (
                    <span className="flex flex-col">
                      <Link to={`/checks/${c.id}`} className="mono font-medium hover:underline">
                        {c.rack_name}
                      </Link>
                      <span className="text-xs leading-4 text-ink-3" title={formatTime(ctx, c.ended_at, "long")}>
                        <Ago at={c.ended_at} />, <By of={c.ended_by} />
                      </span>
                      {/* Ended with devices not marked: partial, which it says, with how many. */}
                      {c.unmarked > 0 && <span className="text-xs leading-4 text-warn">{t("check.partial", { n: c.unmarked })}</span>}
                    </span>
                  );
                  // The findings to show: in "to settle" those not settled, else all of them.
                  const shown = c.findings.filter((i) => show === "all" || !i.settled_at);
                  if (shown.length === 0)
                    return (
                      <tr key={c.id}>
                        <td className="py-2 align-top">{when}</td>
                        <td className="py-2 align-top text-ink-3">-</td>
                        <td className="py-2 align-top">
                          {/* A partial check that found nothing is not clean: nobody looked at all of it. */}
                          <span className="inline-flex items-center gap-2">
                            <span className={`dot ${c.unmarked > 0 ? "" : "dot-ok"}`} aria-hidden="true" />
                            {t(c.unmarked > 0 ? "check.nothing_found" : "check.clean")}
                          </span>
                        </td>
                        {operator && <td className="hidden sm:table-cell" />}
                      </tr>
                    );
                  // Lines of two or more rows of words, held at their tops 8 px under the line
                  // over them, so that a finding's rack, device and verdict read across.
                  return (
                    <Fragment key={c.id}>
                      {shown.map((i, n) => (
                        <tr key={i.id} data-finding={i.id}>
                          <td className="py-2 align-top">{n === 0 ? when : null}</td>
                          <td className="py-2 align-top !whitespace-normal">
                            <span className="flex flex-col">
                              {i.device_id ? (
                                <Link to={`/devices/${i.device_id}`} className="font-medium hover:underline">
                                  {i.name}
                                </Link>
                              ) : (
                                <span className="font-medium">{i.name || i.model || t("check.verdict.added")}</span>
                              )}
                              {/* Units in one piece: in a narrow column "U1-U4" broke after its dash. */}
                              <span className="text-xs leading-4 whitespace-nowrap text-ink-3">
                                <Where pos={i.position_u} height={i.height_u} bays={i.bays} bay={i.bay} />
                              </span>
                            </span>
                          </td>
                          <td className="py-2 align-top !whitespace-normal">
                            <span className="flex flex-col gap-0.5">
                              <VerdictWord verdict={i.verdict} />
                              {i.serial && (
                                <span className="text-ink-2">
                                  <ReadSerial serial={i.serial} recorded={i.recorded_serial} />
                                </span>
                              )}
                              {i.note && <span className="text-ink-2 [overflow-wrap:anywhere]">{i.note}</span>}
                              {i.verdict === "missing" && !i.device_id && <span className="text-ink-3">{t("drift.checks.gone_device")}</span>}
                              {i.settled_at && (
                                <span className="text-ink-3" title={formatTime(ctx, i.settled_at, "long")}>
                                  {t(i.settled_how === "left" && setRight(i) ? "drift.checks.settled.fixed" : `drift.checks.settled.${i.settled_how}`, { who: by(i.settled_by) })}
                                </span>
                              )}
                              {/* On a phone the ways to settle it are under what was found: as a
                                  column of their own they stood past the edge of the screen. */}
                              {operator && !i.settled_at && <span className="mt-1.5 flex flex-wrap gap-2.5 sm:hidden">{settling(c, i)}</span>}
                            </span>
                          </td>
                          {operator && <td className="hidden pt-[5px] pb-2 align-top sm:table-cell">{!i.settled_at && <span className="flex justify-end gap-2.5">{settling(c, i)}</span>}</td>}
                        </tr>
                      ))}
                    </Fragment>
                  );
                })}
              </tbody>
            </table>
          </ListBox>
          {total > PAGE && (
            <ListFoot>
              <Pager offset={offset} limit={PAGE} total={total} onChange={page} />
            </ListFoot>
          )}
        </div>
      )}
      {adding && (
        <DeviceForm
          initial={{
            rack_id: adding.check.rack_id,
            position_u: adding.item.position_u ?? null,
            height_u: adding.item.height_u,
            recorded_model: adding.item.model,
            recorded_serial: adding.item.serial,
            description: adding.item.note,
          }}
          onClose={() => setAdding(null)}
          onSaved={(id) => void settle(adding.check, adding.item, "added", id)}
          one
        />
      )}
    </>
  );
}
