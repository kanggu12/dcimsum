// The other two parts of the drift page, which compare devices with each other: what looks like
// one machine recorded twice, and the device that is not like the others of its role and model.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { ChevronRight } from "lucide-react";
import { Fragment, useEffect, type ReactNode } from "react";
import { Link, useSearchParams } from "react-router";
import { api, call, type S } from "../../api/client";
import { Empty, ErrorNote, PageHead, Pager, StatusDot } from "../../components/Bits";
import { SkeletonRows, useArrive, type Col } from "../../components/Skeleton";
import { Tabs } from "../../components/Tabs";
import { useT } from "../../i18n";
import { factLabel, withUnit } from "../../lib/facts";
import { pastEnd } from "../../lib/route";

// Groups or lines a page shows.
const PAGE = 100;

const useDuplicates = (offset = 0) =>
  useQuery({ queryKey: ["fleet", "duplicates", offset], queryFn: () => call(api.GET("/drift/duplicates", { params: { query: { limit: PAGE, offset } } })), placeholderData: keepPreviousData });
const useOutliers = (offset = 0) =>
  useQuery({ queryKey: ["fleet", "outliers", offset], queryFn: () => call(api.GET("/drift/outliers", { params: { query: { limit: PAGE, offset } } })), placeholderData: keepPreviousData });

// DriftTabs are the four parts with how much each holds. The page of the first has its number
// already and gives it as n, undefined while it waits; the others ask for it here.
export function DriftTabs(props: { n?: number }) {
  const { t } = useT();
  const given = "n" in props;
  const first = useQuery({ queryKey: ["drift", "count"], queryFn: () => call(api.GET("/drift", { params: { query: { limit: 1 } } })), enabled: !given });
  const n = given ? props.n : first.data?.all.items;
  const twins = useDuplicates().data?.total;
  const odd = useOutliers().data?.total;
  // What the checks at the racks found and is not settled yet, as the page of that part counts it: the
  // number was of the checks, beside the findings of the others and over "4 to settle".
  const unsettled = useQuery({ queryKey: ["rack-checks", "unsettled"], queryFn: () => call(api.GET("/rack-checks", { params: { query: { state: "done", unsettled: true, limit: 1 } } })) }).data?.open;
  const count = (v?: number) => (v ? <span className="text-xs text-ink-3">{v}</span> : null);
  return (
    <Tabs
      label={t("drift.title")}
      pairs
      items={[
        { to: "/drift", end: true, label: t("drift.tab.record"), badge: count(n) },
        { to: "/drift/duplicates", label: t("drift.tab.duplicates"), badge: count(twins) },
        { to: "/drift/outliers", label: t("drift.tab.outliers"), badge: count(odd) },
        { to: "/drift/checks", label: t("drift.tab.checks"), badge: count(unsettled) },
      ]}
    />
  );
}

// useOffset is the page's place in its list, in the address bar, put back when the list shrank.
function useOffset(total: number | undefined): [number, (o: number) => void] {
  const [params, setParams] = useSearchParams();
  const offset = Number(params.get("offset")) || 0;
  const go = (o: number) => setParams(o ? { offset: String(o) } : {}, { replace: true });
  const past = total === undefined ? null : pastEnd(offset, PAGE, total);
  useEffect(() => {
    if (past !== null) go(past);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [past]);
  return [offset, go];
}

// Place is where a device stands: its room, rack and unit.
function Place({ d }: { d: S["FleetDevice"] }) {
  if (!d.rack_name) return null;
  return (
    <span className="inline-flex items-center gap-1.5 text-ink-2">
      {d.room_name}
      <ChevronRight size={14} className="text-ink-3" />
      <span className="mono">
        {d.rack_name}
        {d.position_u ? ` U${d.position_u}` : ""}
      </span>
    </span>
  );
}

// Name is a device's light and its name, which opens it.
function Name({ d, to = "" }: { d: S["FleetDevice"]; to?: string }) {
  return (
    <span className="inline-flex items-center gap-2.5">
      <StatusDot status={d.status} />
      <Link to={`/devices/${d.id}${to}`} className="font-medium hover:underline">
        {d.name}
      </Link>
    </span>
  );
}

// Part is the frame the two share: the head, the tabs, what the list is of, and the table.
function Part({ body, list, heads, cols, empty, offset, go, children }: {
  body: string;
  list: { data?: { total: number }; error: Error | null; refetch: () => unknown };
  heads: ReactNode;
  cols: Col[];
  empty: string;
  offset: number;
  go: (o: number) => void;
  children: ReactNode;
}) {
  const { t } = useT();
  const arrive = useArrive(!!list.data);
  return (
    <>
      <PageHead title={t("drift.title")} facts={<span>{body}</span>} />
      <DriftTabs />
      {list.error && !list.data ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : (
        <div className="panel overflow-hidden">
          {list.data?.total === 0 ? (
            <Empty
              title={
                <span className="inline-flex items-center gap-2.5 text-ink">
                  <span className="dot dot-ok" />
                  {empty}
                </span>
              }
            />
          ) : (
            <div className="overflow-x-auto">
              <table className="table">
                <thead>{heads}</thead>
                <tbody className={arrive}>{list.data ? children : <SkeletonRows rows={8} cols={cols} />}</tbody>
              </table>
            </div>
          )}
          {list.data && list.data.total > PAGE && (
            <div className="flex justify-end border-t border-line px-4 py-2 sm:px-5">
              <Pager offset={offset} limit={PAGE} total={list.data.total} onChange={go} />
            </div>
          )}
        </div>
      )}
    </>
  );
}

// Duplicates are the serials and hostnames that several devices have.
export function Duplicates() {
  const { t } = useT();
  const [params] = useSearchParams();
  const list = useDuplicates(Number(params.get("offset")) || 0);
  const [offset, go] = useOffset(list.data?.total);
  return (
    <Part
      body={t("drift.duplicates.body")}
      list={list}
      cols={["", "", "hidden sm:table-cell"]}
      empty={t("drift.duplicates.none")}
      offset={offset}
      go={go}
      heads={
        <tr>
          <th className="w-[40%]">{t("drift.col.device")}</th>
          <th className="hidden sm:table-cell">{t("drift.col.place")}</th>
          <th>{t("drift.col.from")}</th>
        </tr>
      }
    >
      {list.data?.items.map((g) => (
        <Fragment key={`${g.kind} ${g.value}`}>
          <tr className="hover:!bg-transparent">
            <td colSpan={3} className="!h-10 border-t-0 bg-panel-2">
              <span className="flex items-center gap-3">
                <span className="text-ink-2">{t(`drift.duplicates.${g.kind}`)}</span>
                <span className="mono min-w-0 truncate font-medium">{g.value}</span>
                <span className="tag tag-warn">{g.devices.length}</span>
              </span>
            </td>
          </tr>
          {g.devices.map((d) => (
            <tr key={d.id}>
              <td>
                <Name d={d} to="/hardware" />
              </td>
              <td className="hidden sm:table-cell">
                <Place d={d} />
              </td>
              <td className="text-ink-2">{d.from.map((f) => t(`drift.from.${f}`)).join(", ")}</td>
            </tr>
          ))}
        </Fragment>
      ))}
    </Part>
  );
}

// Outliers are the devices that differ from the rest of their group, one line for each thing.
export function Outliers() {
  const { t, locale } = useT();
  const [params] = useSearchParams();
  const list = useOutliers(Number(params.get("offset")) || 0);
  const [offset, go] = useOffset(list.data?.total);
  // The memory is the only number compared.
  const text = (v: unknown) => (typeof v === "number" ? withUnit(locale, v, "bytes") : String(v));
  const groups = new Map<string, S["Outlier"][]>();
  for (const o of list.data?.items ?? []) {
    const k = `${o.role}\n${o.model}`;
    groups.set(k, [...(groups.get(k) ?? []), o]);
  }
  return (
    <Part
      body={t("drift.outliers.body")}
      list={list}
      cols={["", "hidden sm:table-cell", "", "", "hidden md:table-cell"]}
      empty={t("drift.outliers.none")}
      offset={offset}
      go={go}
      heads={
        <tr>
          <th className="w-[26%]">{t("drift.col.device")}</th>
          <th className="hidden sm:table-cell">{t("drift.col.what")}</th>
          <th>{t("drift.col.this")}</th>
          <th>{t("drift.col.usual")}</th>
          <th className="hidden md:table-cell">{t("drift.col.share")}</th>
        </tr>
      }
    >
      {[...groups.entries()].map(([k, items]) => (
        <Fragment key={k}>
          <tr className="hover:!bg-transparent">
            <td colSpan={5} className="!h-10 border-t-0 bg-panel-2">
              <span className="flex items-center gap-3">
                <span className="font-medium">{items[0]!.model}</span>
                <span className="text-ink-2">{items[0]!.role || t("drift.outliers.no_role")}</span>
                <span className="tag tag-warn">{new Set(items.map((o) => o.device.id)).size}</span>
              </span>
            </td>
          </tr>
          {items.map((o, i) => (
            <tr key={`${o.device.id} ${o.key}`}>
              <td className="max-sm:py-2">
                {/* A device that differs in several things is named on its first line. */}
                {items[i - 1]?.device.id !== o.device.id && <Name d={o.device} to="/hardware" />}
                <span className="block text-ink-2 sm:hidden">{factLabel(t, o.key)}</span>
              </td>
              <td className="hidden sm:table-cell">{factLabel(t, o.key)}</td>
              <td className="mono text-warn max-sm:!whitespace-normal max-sm:py-2 max-sm:[overflow-wrap:anywhere]">{text(o.value)}</td>
              <td className="mono max-sm:!whitespace-normal max-sm:py-2 max-sm:[overflow-wrap:anywhere]">{text(o.usual)}</td>
              <td className="hidden text-ink-2 md:table-cell">{t("drift.outliers.share", { same: o.same, of: o.of })}</td>
            </tr>
          ))}
        </Fragment>
      ))}
    </Part>
  );
}
