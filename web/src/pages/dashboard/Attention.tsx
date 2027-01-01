// What needs a look, each with how many there are of it and the way to them.
import type { CSSProperties } from "react";
import { Link } from "react-router";
import type { S } from "../../api/client";
import { can } from "../../components/Header";
import { HealthDot } from "../../components/Health";
import { Figure } from "../../components/Mini";
import { useT } from "../../i18n";
import { attentionOf, calmOf, tone } from "./attention";

// Sign is the light of one of them, in the middle of a place as wide as the widest of the shapes: the words after them begin on
// one line.
function Sign({ of: key }: { of: string }) {
  return <span className="grid w-2.5 flex-none place-items-center">{key === "overview.critical" || key === "overview.warning" ? <HealthDot state={key.slice(9)} /> : <span className={`dot ${tone(key)}`} />}</span>;
}

// inkOf is how loud a number of them is: red for what failed, and quiet for what waits for nobody.
const inkOf = (key: string) => (key === "overview.warning" || tone(key) === "dot-warn" ? "" : tone(key) === "dot-bad" ? "text-bad" : "text-ink-2");

// strip is all of it in one line across the page, for a window that has no room for a pane.
export function Attention({ o: d, me, high, strip }: { o: S["Overview"]; me: S["Me"]; high?: number; strip?: boolean }) {
  const { t } = useT();
  const list = attentionOf(d, me);
  // A collection that was tried and failed is said by its own line: "nothing collected yet" beside it was not so.
  const nothingSeen = d.collected === 0 && d.failing === 0;
  const says = nothingSeen ? "overview.nothing_seen" : calmOf(list, true) ? "overview.calm" : "";
  if (strip)
    return (
      <section className="panel flex overflow-hidden lg:col-span-full" aria-label={t("overview.attention")} style={{ minHeight: high }}>
        {/* Where nothing was read yet that comes first, with the way to what it takes. */}
        {(list.length === 0 || nothingSeen) && (
          <p className={`flex h-12 items-center gap-2.5 px-4 whitespace-nowrap text-ink-2 ${list.length ? "flex-none border-r border-line-soft" : "flex-1 justify-center"}`}>
            <span className={`dot flex-none ${nothingSeen ? "" : "dot-ok"}`} />
            {t(says || "overview.calm")}
            {nothingSeen && can(me, "admin") && (
              <Link to="/access" className="btn btn-sm ml-2">
                {t("detail.state.access")}
              </Link>
            )}
          </p>
        )}
        {list.length > 0 && (
          // Each as wide as its words, and all of them share what is left.
          <ul className={`-mr-px -mb-px flex min-w-0 flex-1 ${list.length > 8 ? "flex-wrap" : ""}`}>
            {list.map(({ n, key, to }) => (
              <li key={key} className="group/tile min-w-0 flex-auto border-r border-b border-line-soft">
                {/* The first begins where the words of the panes over it do. */}
                <Link to={to} aria-label={`${n} ${t(`${key}.tile`)}`} title={t(`${key}.tile`)} className="flex h-12 items-center gap-2 px-2.5 whitespace-nowrap group-first/tile:pl-5 hover:bg-[var(--hover)] focus-visible:outline-offset-[-3px]">
                  <Sign of={key} />
                  <span className="min-w-0 truncate text-ink-2 group-hover/tile:text-ink">{t(`${key}.short`)}</span>
                  <Figure value={n} className={`text-[16px] ${inkOf(key)}`} />
                </Link>
              </li>
            ))}
          </ul>
        )}
      </section>
    );
  return (
    <section className="panel @container flex min-w-0 flex-col overflow-hidden" style={{ minHeight: high }}>
      <div className="pane-head">
        <h2>{t("overview.attention")}</h2>
        {nothingSeen && can(me, "admin") && (
          <Link to="/access" className="btn btn-sm ml-auto">
            {t("detail.state.access")}
          </Link>
        )}
      </div>
      {says && (
        <p className={`flex items-baseline gap-2.5 px-4 pb-4 text-ink-2 sm:px-5 ${list.length ? "" : "flex-1 items-center justify-center"}`}>
          <span className={`dot flex-none ${nothingSeen ? "" : "dot-ok"}`} />
          {t(says)}
        </p>
      )}
      {list.length > 0 && (
        // The rows share out the height of the pane, as far as they still read as one list, in two columns where there is room.
        // In each the signs, the words and the numbers stand under each other: the numbers at its end, where the pane above has
        // its times, so that they are read down as a column. Under the last of them there is no line: it ran beside the edge of the pane.
        <ul
          className="-mb-px grid max-h-[calc(var(--rows)*50px+1px)] flex-1 border-t border-line-soft @min-[400px]:max-h-[calc(var(--half)*50px+1px)] @min-[400px]:grid-cols-2"
          style={{ gridAutoRows: "minmax(34px, auto)", "--rows": list.length, "--half": Math.ceil(list.length / 2) } as CSSProperties}
        >
          {list.map(({ n, key, to }) => (
            <li key={key} className="group/tile flex min-w-0 border-b border-line-soft last:border-b-0 @min-[400px]:odd:border-r @min-[400px]:nth-last-2:odd:border-b-0">
              {/* The ring of the keyboard is drawn inside the line: the pane clips what is outside it. */}
              <Link to={to} aria-label={`${n} ${t(`${key}.tile`)}`} className="flex min-w-0 flex-1 items-center px-4 max-lg:min-h-[46px] hover:bg-[var(--hover)] focus-visible:outline-offset-[-3px] sm:px-5">
                <Sign of={key} />
                <span className="ml-2.5 min-w-0 flex-1 truncate text-ink-2 group-hover/tile:text-ink" title={t(`${key}.tile`)}>
                  {t(`${key}.short`)}
                </span>
                <Figure value={n} className={`ml-3 text-[16px] ${inkOf(key)}`} />
              </Link>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
