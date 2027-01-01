// What the time down is made of, one way at a time: the longest outages, and the devices, the models and the kinds of
// issues that there was most of it with. Each with a bar for how much beside the most, as the order alone does not say how
// far the first is ahead.
import { useState, type ReactNode } from "react";
import { Link } from "react-router";
import { Empty } from "../../components/Bits";
import { Segmented } from "../../components/Fields";
import { ListBox } from "../../components/ListBox";
import { ReportOf, useReports } from "../../components/Reports";
import { SkeletonRows } from "../../components/Skeleton";
import { formatNumber, formatTime, useT } from "../../i18n";
import { faultName } from "../../lib/health";
import { shareText, spanText, type Report } from "./words";

export const views = ["outages", "devices", "models", "kinds"] as const;
export type View = (typeof views)[number];

// As many as are read at a glance; the rest comes when it is asked for.
const FEW = 8;

export function Worst({ report, view, operator, onView }: { report?: Report; view: View; operator: boolean; onView: (v: View) => void }) {
  const ctx = useT();
  const { t, locale } = ctx;
  const [all, setAll] = useState<View | null>(null);
  const reports = useReports(view === "outages");
  const dash = <span className="text-ink-3">-</span>;
  const total = report?.[view].length ?? 0;
  const cut = <T,>(list: T[]) => (all === view ? list : list.slice(0, total > FEW + 2 ? FEW : total));
  const middle = "num hidden md:table-cell";
  const place = (x: { room: string; rack: string }) => (
    <span className="flex items-baseline gap-1.5">
      {x.room && <span className="max-w-[140px] truncate text-ink-3">{x.room}</span>}
      <span className="mono">{x.rack}</span>
    </span>
  );
  const device = (id: number, name: string, gone: boolean) =>
    gone ? (
      <span className="text-ink-2" title={t("reliability.gone")}>
        {name}
      </span>
    ) : (
      <Link to={`/devices/${id}`} className="font-medium hover:underline">
        {name}
      </Link>
    );
  const body: Record<View, () => { head: ReactNode; rows: ReactNode }> = {
    outages: () => {
      const most = Math.max(1, ...report!.outages.map((o) => o.seconds));
      return {
        head: (
          <tr>
            <th>{t("issues.col.device")}</th>
            <th className="hidden md:table-cell">{t("issues.col.what")}</th>
            <th className="hidden lg:table-cell">{t("issues.col.place")}</th>
            <th className="hidden sm:table-cell">{t("reliability.from")}</th>
            <th className="hidden xl:table-cell">{t("reliability.to")}</th>
            <th className="num">{t("reliability.down")}</th>
            <th className="hidden w-[24%] sm:table-cell" />
            <th className="w-[1%]" aria-label={t("rca.title")} />
          </tr>
        ),
        rows: cut(report!.outages).map((o) => (
          <tr key={`${o.issue_id}-${o.from}`}>
            <td>{device(o.device_id, o.device, o.gone)}</td>
            <td className="hidden md:table-cell">
              {o.gone ? (
                faultName(t, o.code)
              ) : (
                <Link to={`/issues?id=${o.issue_id}`} className="hover:underline">
                  {faultName(t, o.code)}
                </Link>
              )}
            </td>
            <td className="hidden lg:table-cell">{place(o)}</td>
            <td className="hidden text-ink-2 sm:table-cell" title={formatTime(ctx, o.from, "long")}>
              {formatTime(ctx, o.from)}
            </td>
            <td className="hidden text-ink-2 xl:table-cell" title={o.to ? formatTime(ctx, o.to, "long") : undefined}>
              {o.to ? formatTime(ctx, o.to) : <span className="text-[var(--bad)]">{t("reliability.not_over")}</span>}
            </td>
            <td className="num">{spanText(locale, o.seconds)}</td>
            <td className="hidden sm:table-cell">
              <Much share={o.seconds / most} />
            </td>
            <td className="!py-0">
              <ReportOf issue={o.issue_id} of={reports} start={operator && !o.gone} />
            </td>
          </tr>
        )),
      };
    },
    devices: () => {
      const most = Math.max(1, ...report!.devices.map((d) => d.down_s));
      return {
        head: (
          <tr>
            <th>{t("issues.col.device")}</th>
            <th className="hidden lg:table-cell">{t("reliability.model")}</th>
            <th className="hidden md:table-cell">{t("issues.col.place")}</th>
            <th className="num hidden sm:table-cell">{t("reliability.issues")}</th>
            <th className={middle}>MTTR</th>
            <th className="num">{t("reliability.availability")}</th>
            <th className="num">{t("reliability.down")}</th>
            <th className="hidden w-[20%] sm:table-cell" />
          </tr>
        ),
        rows: cut(report!.devices).map((d) => (
          <tr key={d.id}>
            <td>{device(d.id, d.name, d.gone)}</td>
            <td className="hidden text-ink-2 lg:table-cell">{[d.maker, d.model].filter(Boolean).join(" ") || dash}</td>
            <td className="hidden md:table-cell">{place(d)}</td>
            <td className="num hidden sm:table-cell">{formatNumber(locale, d.issues)}</td>
            <td className={middle}>{d.repair ? spanText(locale, d.repair.mean_s) : dash}</td>
            <td className="num">{shareText(locale, d.availability) ?? dash}</td>
            <td className="num">{d.down_s ? spanText(locale, d.down_s) : dash}</td>
            <td className="hidden sm:table-cell">
              <Much share={d.down_s / most} />
            </td>
          </tr>
        )),
      };
    },
    models: () => {
      // Of a model there is as much down as it has devices: what one of them was down for tells the models apart.
      const each = (m: Report["models"][number]) => m.down_s / Math.max(1, m.devices);
      const most = Math.max(1, ...report!.models.map(each));
      return {
        head: (
          <tr>
            <th>{t("reliability.model")}</th>
            <th className="num">{t("reliability.devices")}</th>
            <th className="num hidden sm:table-cell">{t("reliability.issues")}</th>
            <th className={middle}>MTBF</th>
            <th className="num">{t("reliability.availability")}</th>
            <th className="num hidden sm:table-cell">{t("reliability.down_each")}</th>
            <th className="hidden w-[20%] sm:table-cell" />
          </tr>
        ),
        rows: cut([...report!.models].sort((a, b) => each(b) - each(a))).map((m) => (
          <tr key={`${m.maker}/${m.model}`}>
            <td className="font-medium">{[m.maker, m.model].filter(Boolean).join(" ") || t("reliability.no_model")}</td>
            <td className="num">{formatNumber(locale, m.devices)}</td>
            <td className="num hidden sm:table-cell">{formatNumber(locale, m.issues)}</td>
            <td className={middle}>{m.between_s != null ? spanText(locale, m.between_s) : dash}</td>
            <td className="num">{shareText(locale, m.availability) ?? dash}</td>
            <td className="num hidden sm:table-cell">{m.down_s ? spanText(locale, each(m)) : dash}</td>
            <td className="hidden sm:table-cell">
              <Much share={each(m) / most} />
            </td>
          </tr>
        )),
      };
    },
    kinds: () => {
      const most = Math.max(1, ...report!.kinds.map((k) => k.issues));
      return {
        head: (
          <tr>
            <th>{t("issues.col.what")}</th>
            <th className="num hidden sm:table-cell">{t("reliability.devices")}</th>
            <th className="num hidden sm:table-cell">MTTR</th>
            <th className={middle}>{t("reliability.median")}</th>
            <th className="num">{t("reliability.issues")}</th>
            <th className="hidden w-[30%] sm:table-cell" />
          </tr>
        ),
        rows: cut(report!.kinds).map((k) => (
          <tr key={k.code}>
            <td className="font-medium">{faultName(t, k.code)}</td>
            <td className="num hidden sm:table-cell">{formatNumber(locale, k.devices)}</td>
            <td className="num hidden sm:table-cell">{k.repair ? spanText(locale, k.repair.mean_s) : dash}</td>
            <td className={middle}>{k.repair && k.repair.count >= 5 ? spanText(locale, k.repair.median_s) : dash}</td>
            <td className="num">{formatNumber(locale, k.issues)}</td>
            <td className="hidden sm:table-cell">
              <Much share={k.issues / most} />
            </td>
          </tr>
        )),
      };
    },
  };
  const shown = report && total > 0 ? body[view]() : null;
  return (
    <section className="panel overflow-clip" aria-label={t("reliability.worst")}>
      <div className="pane-head flex-wrap gap-x-5 gap-y-1.5">
        <Segmented<View> label={t("reliability.worst")} value={view} onChange={onView} options={views.map((v) => ({ value: v, label: t(`reliability.view.${v}`) }))} />
      </div>
      {report && !shown ? (
        <Empty of="calm" title={t(view === "outages" ? "reliability.none_down" : "issues.none")} />
      ) : (
        <ListBox of={`reliability-${view}`}>
          <table className="table">
            <thead>{shown?.head}</thead>
            <tbody>{shown?.rows ?? <SkeletonRows rows={FEW} cols={["", "hidden md:table-cell", "hidden lg:table-cell", "hidden sm:table-cell", "num"]} />}</tbody>
          </table>
        </ListBox>
      )}
      {shown && all !== view && total > FEW + 2 && (
        <div className="border-t border-line-soft px-4 py-2 sm:px-5">
          <button type="button" className="btn btn-quiet btn-sm -ml-2" onClick={() => setAll(view)}>
            {t("reliability.more", { n: total - FEW })}
          </button>
        </div>
      )}
    </section>
  );
}

const Much = ({ share }: { share: number }) => (
  <span aria-hidden="true" className="block h-1.5">
    <span className="block h-full bg-[var(--fine)]" style={{ width: `${Math.max(share > 0 ? 1 : 0, share * 100)}%` }} />
  </span>
);
