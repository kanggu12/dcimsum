// The issues that nobody has said they know of, as many as there is room for, the worst first.
import type { S } from "../../api/client";
import { Ago } from "../../components/Ago";
import { FaultLine, HealthDot } from "../../components/Health";
import { useT } from "../../i18n";
import { ofIssue } from "../../lib/health";
import { useSize } from "../../lib/size";

// A row is no lower than this, and all of them share out what is left.
const ROW = 88;

// of is nothing until it was asked for: that there are none is said once that is known.
export function Issues({ of }: { of?: { items: S["Issue"][]; total: number } }) {
  const { items, total } = of ?? { items: [], total: 0 };
  const { t } = useT();
  const [box, { h }] = useSize<HTMLUListElement>();
  const most = Math.max(1, Math.floor(h / ROW));
  const shown = items.slice(0, most);
  const high = Math.max(ROW, Math.min(108, Math.floor(h / most)));
  return (
    <section className="panel flex min-h-0 min-w-0 flex-col">
      <div className="flex h-[68px] flex-none items-center gap-4 px-7">
        <h2 className="text-[22px]">{t("overview.issues")}</h2>
        {total > shown.length && h > 0 && <span className="ml-auto text-[18px] text-ink-3">{t("overview.issues.more", { n: total - shown.length })}</span>}
      </div>
      <ul ref={box} className="min-h-0 flex-1 overflow-hidden border-t border-line-soft">
        {of && items.length === 0 && (
          <li className="flex h-full items-center justify-center gap-4 text-[22px] text-ink-2">
            <span className="display-mark">
              <span className="dot dot-ok" />
            </span>
            {t("overview.issues.none")}
          </li>
        )}
        {shown.map((i) => (
          <li key={i.id} className="grid grid-cols-[auto_minmax(0,1fr)] content-center items-center gap-x-4 border-b border-line-soft px-7 last:border-b-0" style={{ height: high }}>
            <span className="display-mark">
              <HealthDot state={i.level} />
            </span>
            <span className="min-w-0">
              <span className="flex items-baseline gap-3 leading-8">
                <span className={`truncate text-[26px] font-semibold ${!i.device_id && i.rack_id ? "mono" : ""}`}>{ofIssue(i)}</span>
                {i.device_id > 0 && i.rack_name && (
                  <span className="mono flex-none text-[19px] text-ink-3">
                    {i.rack_name}
                    {i.position_u != null && ` U${i.position_u}`}
                  </span>
                )}
                <span className="ml-auto flex-none text-[19px] text-ink-3">
                  <Ago at={i.opened_at} />
                </span>
              </span>
              <span className="display-fault mt-0.5 block text-[21px] leading-7">
                <FaultLine fault={i} />
              </span>
            </span>
          </li>
        ))}
      </ul>
    </section>
  );
}
