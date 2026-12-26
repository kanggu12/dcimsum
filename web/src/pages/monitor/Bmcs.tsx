// All machines as their BMCs say they are: the hardware, also of one that is off or whose system hangs. What is asked here
// is what is near a limit of its maker's and what has lost its spare: power supplies, fans, the hottest sensor of each
// machine against its own limit, the air, what the logs of the BMCs tell, and who was left out of a firmware update.
import { useMemo, useState } from "react";
import { Link } from "react-router";
import type { S } from "../../api/client";
import { EventLog } from "../../components/EventLog";
import { Figure, Parts } from "../../components/Mini";
import { StateKey } from "../../components/Strip";
import { useT } from "../../i18n";
import { beside } from "../../lib/beside";
import { evenly } from "../../lib/even";
import { kwText, numberText, withUnit } from "../../lib/facts";
import { useHeat } from "../../lib/heat";
import { heatOf, shadeOf, type Shade, type Warmth } from "../../lib/hues";
import { spreadOf, versions } from "../../lib/spread";
import { inOrder } from "../../lib/text";
import { Columns, Median, Silent, Tile } from "./parts";

type Row = S["BMCRow"];

// Under so many degrees from the limit of its maker a sensor is close, and under so many as good as there.
const CLOSE = 10;
const THERE = 5;
const NEAREST = 10;

const marginShade = (v: number): Shade => (v < THERE ? { key: "there", css: "var(--bad-dot)" } : v < CLOSE ? { key: "close", css: "var(--warn-dot)" } : shadeOf("air", Math.max(0.25, 1 - v / 70)));

export function Bmcs({ rows, room }: { rows: Row[]; room: number }) {
  const { t, locale } = useT();
  const [older, setOlder] = useState(false);
  const heat = useHeat();
  const warmth: Warmth = { low: 15, warm: heat.warm, hot: heat.hot };
  const up = rows.filter((r) => r.answers);
  const on = up.filter((r) => r.power === "on");
  const off = up.filter((r) => r.power === "off");
  const silent = rows.filter((r) => !r.answers);
  const degrees = (v: number) => withUnit(locale, Math.round(v), "celsius");
  const watts = on.reduce((a, r) => a + (r.watts ?? 0), 0);
  const supply = on.reduce((a, r) => a + (r.watts != null ? (r.supply_watts ?? 0) : 0), 0);
  const margins = useMemo(() => spreadOf(on.map((r) => r.margin_c), 0, 60, 20), [rows]);
  const inlets = useMemo(() => spreadOf(up.map((r) => r.inlet_c), 14, 46, 16), [rows]);
  const nearest = useMemo(() => on.filter((r) => r.margin_c != null).sort((a, b) => a.margin_c! - b.margin_c! || inOrder(a.name, b.name)).slice(0, NEAREST), [rows]);
  const warmest = up.reduce<Row | null>((a, r) => ((r.inlet_c ?? -99) > (a?.inlet_c ?? -99) ? r : a), null);
  const supplied = up.filter((r) => r.psus > 0);
  const broken = supplied.filter((r) => r.psus_ok < r.psus);
  const single = supplied.filter((r) => r.psus === 1 && r.psus_ok === 1);
  const fanned = on.filter((r) => r.fans > 0);
  const stopped = fanned.filter((r) => r.fans_ok < r.fans);
  const names = (list: Row[]) => (list.length === 0 ? "" : list.length === 1 ? list[0]!.name : t("monitor.and_more", { name: list[0]!.name, n: numberText(locale, list.length - 1) }));
  const row = evenly(5);
  return (
    <>
      <section className="panel @container mb-4 overflow-hidden">
        <ul data-flow className={`-mr-px -mb-px grid ${row.grid}`}>
          <Tile
            span={row.lead}
            label={t("monitor.bmc.power")}
            figure={<Figure value={watts / 1000} unit="kW" digits={1} />}
            more={supply > 0 && t("monitor.bmc.of_supply", { n: Math.round((100 * watts) / supply), kw: kwText(locale, supply) })}
            picture={
              <>
                <Parts fill height={64} parts={[{ key: "on", value: on.length, label: t("power.on"), colour: "var(--fine)" }, { key: "off", value: off.length, label: t("power.off"), colour: "var(--off-dot)" }, { key: "silent", value: silent.length, label: t("monitor.silent"), colour: "var(--warn-dot)", hollow: true }]} />
                <Under items={[[t("power.on"), on.length, "var(--fine)"], [t("power.off"), off.length, "var(--off-dot)"], [t("monitor.silent"), silent.length, "var(--warn-dot)"]]} />
              </>
            }
          />
          <Tile
            span=""
            label={t("monitor.bmc.margin")}
            figure={nearest[0] ? <Figure value={Math.round(nearest[0].margin_c!)} unit="°C" /> : null}
            more={nearest[0]?.name}
            picture={<Columns spread={margins} shade={marginShade} limits={[{ value: CLOSE, level: "warning" }]} text={degrees} label={t("monitor.bmc.margin")} />}
          />
          <Tile
            span=""
            label={t("monitor.bmc.inlet")}
            figure={inlets.median != null ? <Median value={inlets.median} unit="°C" digits={1} /> : null}
            more={warmest?.inlet_c != null && t("monitor.most", { v: withUnit(locale, warmest.inlet_c, "celsius"), name: warmest.name })}
            picture={<Columns spread={inlets} shade={(v) => heatOf(v, warmth)} limits={[{ value: heat.warm, level: "warning" }, { value: heat.hot, level: "critical" }]} text={degrees} label={t("monitor.bmc.inlet")} />}
          />
          <Tile
            span=""
            label={t("monitor.bmc.psus")}
            figure={<Count n={broken.length} of={supplied.length} bad={broken.length > 0} />}
            more={names(broken)}
            picture={
              <>
                <Parts fill height={64} parts={[{ key: "broken", value: broken.length, label: t("monitor.bmc.psus.broken"), colour: "var(--bad-dot)" }, { key: "single", value: single.length, label: t("monitor.bmc.psus.single"), colour: "var(--warn-dot)" }, { key: "ok", value: supplied.length - broken.length - single.length, label: t("monitor.bmc.psus.ok"), colour: "var(--fine)" }]} />
                <Under items={[[t("monitor.bmc.psus.ok"), supplied.length - broken.length - single.length, "var(--fine)"], [t("monitor.bmc.psus.broken"), broken.length, "var(--bad-dot)"], [t("monitor.bmc.psus.single"), single.length, "var(--warn-dot)"]]} />
              </>
            }
          />
          <Tile
            span=""
            label={t("monitor.bmc.fans")}
            figure={<Count n={stopped.length} of={fanned.length} bad={stopped.length > 0} />}
            more={names(stopped)}
            picture={
              <>
                <Parts fill height={64} parts={[{ key: "stopped", value: stopped.length, label: t("monitor.bmc.fans.bad"), colour: "var(--bad-dot)" }, { key: "ok", value: fanned.length - stopped.length, label: t("monitor.bmc.fans.ok"), colour: "var(--fine)" }]} />
                <Under items={[[t("monitor.bmc.fans.ok"), fanned.length - stopped.length, "var(--fine)"], [t("monitor.bmc.fans.bad"), stopped.length, "var(--bad-dot)"]]} />
              </>
            }
          />
        </ul>
        <Silent items={silent} tab="/history" title={t("monitor.silent.bmc", { n: numberText(locale, silent.length) })} />
      </section>
      <div data-flow className="grid gap-4 lg:grid-cols-[minmax(0,2fr)_minmax(0,3fr)] 3xl:grid-cols-[minmax(0,4fr)_minmax(0,6fr)_minmax(0,5fr)]">
        <section ref={beside} className={`panel flex min-w-0 flex-col ${older ? "lg:sticky lg:self-start" : ""}`}>
          <div className="pane-head">
            <h2 className="mr-auto">{t("monitor.bmc.nearest")}</h2>
          </div>
          {/* As high as the log beside it, its rows shared out over that, until older entries are asked for. */}
          <ol className="flex grow flex-col border-t border-line-soft px-4 pt-3 pb-4 sm:px-5">
            {nearest.map((r) => (
              <Gauge key={r.id} row={r} degrees={degrees} />
            ))}
          </ol>
        </section>
        <EventLog source="bmc" title={t("monitor.bmc.log")} room={room} page={8} onOlder={() => setOlder(true)} />
        <Firmware rows={rows} />
      </div>
    </>
  );
}

// Count is how many of all have something wrong.
function Count({ n, of, bad }: { n: number; of: number; bad: boolean }) {
  const { t, locale } = useT();
  return (
    <span className={bad ? "text-bad" : ""}>
      <Figure value={n} unit={t("monitor.of", { n: numberText(locale, of) })} />
    </span>
  );
}

// Under names the parts of a strip with how many there are of each, as far below it as the ends of a scale are.
function Under({ items }: { items: [string, number, string][] }) {
  const { locale } = useT();
  return (
    <ul className="mt-1.5 flex min-h-4 flex-wrap content-start items-center gap-x-3 text-[11px] leading-4 text-ink-3">
      {items
        .filter(([, n]) => n > 0)
        .map(([label, n, css]) => (
          <li key={label} className="flex items-center gap-1.5 whitespace-nowrap">
            <span aria-hidden="true" className="h-2 w-2 flex-none" style={{ background: css }} />
            {label} <span className="text-ink-2 tabular-nums">{numberText(locale, n)}</span>
          </li>
        ))}
    </ul>
  );
}

// Gauge is a sensor on its way to the limit its maker set: filled as far as it reads, the limit at the end of the bar, and
// what is left between them in words.
function Gauge({ row: r, degrees }: { row: Row; degrees: (v: number) => string }) {
  const { t } = useT();
  const limit = r.sensor_c! + r.margin_c!;
  return (
    <li className="grid max-h-[72px] flex-auto grid-cols-[minmax(0,1fr)_auto] content-start gap-x-3 py-1.5">
      <Link to={`/devices/${r.id}/bmc`} className="flex min-w-0 items-baseline gap-2 hover:underline">
        <span className="flex-none font-medium">{r.name}</span>
        <span className="truncate text-ink-2">{r.sensor}</span>
      </Link>
      <span className="whitespace-nowrap tabular-nums">
        {degrees(r.sensor_c!)} <span className="text-ink-3">{t("monitor.bmc.limit", { v: degrees(limit) })}</span>
      </span>
      <span data-drawing aria-hidden="true" className="track col-span-2 mt-1 block h-1.5">
        <span className="in-grow block h-full" style={{ width: `${Math.max(0, Math.min(100, (100 * r.sensor_c!) / limit))}%`, background: marginShade(r.margin_c!).css }} />
      </span>
    </li>
  );
}

// NAMED is how many machines of a version are named at first: of some there are a thousand.
const NAMED = 48;

// The steps of the ice blue for versions, the newest the strongest: a version is an amount of age and no state.
const ages = ["var(--data-1)", "var(--data-2)", "var(--data-3)", "var(--data-4)", "var(--data-5)"];

// Firmware is which versions the machines of each model run, the newest first: who was left out of an update is the part at
// the end. A version that is pressed names its machines.
function Firmware({ rows }: { rows: Row[] }) {
  const { t, locale } = useT();
  const [open, setOpen] = useState<string | null>(null);
  const [whole, setWhole] = useState(false);
  const models = useMemo(() => {
    const by = new Map<string, Row[]>();
    for (const r of rows) {
      if (!r.model || !(r.firmware || r.bios)) continue;
      const same = by.get(r.model);
      if (same) same.push(r);
      else by.set(r.model, [r]);
    }
    return [...by].sort((a, b) => b[1].length - a[1].length || inOrder(a[0], b[0]));
  }, [rows]);
  if (!models.length) return null;
  const strip = (model: string, what: "firmware" | "bios", list: Row[]) => {
    const v = versions(list, (r) => r[what]);
    return (
      <div className="min-w-0">
        {/* The heads of the columns are not there where the pane is narrow. */}
        <span className="mb-1.5 block text-xs text-ink-3 @min-[700px]:hidden">{what === "firmware" ? t("monitor.bmc.own_firmware") : "BIOS"}</span>
        <Parts fill height={14} parts={v.map((x, i) => ({ key: x.version, value: x.items.length, label: x.version, colour: ages[Math.min(i, ages.length - 1)]! }))} />
        <ul className="mt-2 flex flex-wrap gap-x-4 gap-y-1">
          {v.map((x, i) => {
            const key = `${model}/${what}/${x.version}`;
            return (
              <li key={x.version}>
                <button type="button" aria-expanded={open === key} onClick={() => (setOpen(open === key ? null : key), setWhole(false))} className="flex items-center gap-2 hover:underline">
                  <span aria-hidden="true" className="h-2.5 w-2.5 flex-none" style={{ background: ages[Math.min(i, ages.length - 1)] }} />
                  <span className="mono text-xs">{x.version}</span>
                  <span className="text-ink-3 tabular-nums">{numberText(locale, x.items.length)}</span>
                </button>
              </li>
            );
          })}
        </ul>
        {v.map((x) =>
          open === `${model}/${what}/${x.version}` ? (
            <p key={x.version} className="mt-2 flex flex-wrap gap-x-3 gap-y-0.5 text-ink-2">
              {(whole ? x.items : x.items.slice(0, NAMED)).map((r) => (
                <Link key={r.id} to={`/devices/${r.id}/bmc`} className="hover:underline">
                  {r.name}
                </Link>
              ))}
              {!whole && x.items.length > NAMED && (
                <button type="button" onClick={() => setWhole(true)} className="text-ink-3 hover:underline">
                  {t("monitor.more", { n: numberText(locale, x.items.length - NAMED) })}
                </button>
              )}
            </p>
          ) : null,
        )}
      </div>
    );
  };
  return (
    <section className="panel @container min-w-0 lg:max-3xl:col-span-2">
      <div className="pane-head">
        <h2 className="mr-auto">{t("monitor.bmc.firmware")}</h2>
        <StateKey items={[{ css: ages[0]!, label: t("monitor.bmc.newest") }, { css: ages[3]!, label: t("monitor.bmc.older") }]} />
      </div>
      <div className="hidden grid-cols-[minmax(0,1fr)_minmax(0,2fr)_minmax(0,2fr)] gap-x-8 @min-[700px]:grid border-t border-line-soft px-5 pt-3 text-xs text-ink-3">
        <span>{t("device.model")}</span>
        <span>{t("monitor.bmc.own_firmware")}</span>
        <span>BIOS</span>
      </div>
      <ul>
        {models.map(([model, list], i) => (
          <li key={model} className={`grid items-start gap-x-8 gap-y-3 px-4 py-4 sm:px-5 @min-[700px]:grid-cols-[minmax(0,1fr)_minmax(0,2fr)_minmax(0,2fr)] ${i ? "border-t border-line-soft" : "@max-[700px]:border-t @max-[700px]:border-line-soft @min-[700px]:pt-2.5"}`}>
            <span className="min-w-0">
              <span className="block truncate font-medium">{model}</span>
              <span className="text-ink-3">{t("monitor.machines", { n: numberText(locale, list.length) })}</span>
            </span>
            {strip(model, "firmware", list)}
            {strip(model, "bios", list)}
          </li>
        ))}
      </ul>
    </section>
  );
}
