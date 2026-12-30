// The firmware versions the devices run, a row for each model of a part: how many have which, the one that is wanted, and
// how many have another. A press on a version opens the devices that have it, where it is made the baseline. The filters,
// the page and what is open are in the address bar.
import { useQuery } from "@tanstack/react-query";
import { Download, Search, X } from "lucide-react";
import { useMemo, useState } from "react";
import { ask } from "../api/ask";
import type { S } from "../api/client";
import { Empty, ErrorNote, PageHead } from "../components/Bits";
import { FileList, fileHref } from "../components/DevicesFile";
import { Combo, Toggle } from "../components/Fields";
import { ListBox } from "../components/ListBox";
import { ModelTabs } from "../components/ModelTabs";
import { NothingYet } from "../components/NothingYet";
import { PageFoot, useTurned } from "../components/Paged";
import { SkeletonRows, SkText, useArrive } from "../components/Skeleton";
import { VersionStrip } from "../components/VersionStrip";
import { useT } from "../i18n";
import { openOf, openText, parts, rowOf, type FirmwareRow, type Part } from "../lib/firmware";
import { numberText } from "../lib/facts";
import { useListQuery } from "../lib/listquery";
import { everywhere } from "../lib/where";
import { Baseline } from "./firmware/Baseline";
import { FirmwareSheet } from "./firmware/FirmwareSheet";
import { Wanted } from "./firmware/Wanted";

export default function Firmware({ me }: { me: S["Me"] }) {
  const { t, locale } = useT();
  // A baseline is of every place.
  const operator = everywhere(me, "operator");
  const { params, q, text, setText, offset, update, clear } = useListQuery();
  const part = parts.find((p) => p === params.get("kind")) ?? "";
  const differ = params.get("differ") === "1";
  const list = useQuery(ask.firmware());
  const all = list.data?.items;
  const rows = useMemo(() => {
    const words = q.toLowerCase().split(/\s+/).filter(Boolean);
    return (all ?? []).filter((r) => (!part || r.part === part) && (!differ || r.differ > 0) && words.every((w) => `${r.manufacturer} ${r.model}`.toLowerCase().includes(w)));
  }, [all, q, part, differ]);
  const { items, page } = useTurned(rows, offset);
  const off = rows.filter((r) => r.differ > 0).length;
  // Only the kinds there are.
  const there = useMemo(() => parts.filter((p) => all?.some((r) => r.part === p)), [all]);
  // With nothing read, whether there is anything that could be.
  const overview = useQuery({ ...ask.overview(), enabled: all?.length === 0 });
  const arrive = useArrive(!!all);
  const [taking, setTaking] = useState(false);
  // A new baseline of a model, or the one it has.
  const [setting, setSetting] = useState<{ row: FirmwareRow; version?: string; still?: boolean } | null>(null);
  const opened = openOf(params.get("at") ?? "");
  const row = opened && all && rowOf(all, opened);
  const open = (r: FirmwareRow, show: "" | "differ" | "version" = "", version = "") => update({ at: openText({ part: r.part, maker: r.manufacturer, model: r.model, show, version }) }, true);
  const close = () => update({ at: null }, true);
  const filtered = !!(q || part || differ);
  const nameOf = (r: FirmwareRow) => r.model || t("firmware.no_model");
  const name = (r: FirmwareRow) => (
    <>
      {r.manufacturer && <span className="text-ink-2">{r.manufacturer} </span>}
      <span className={`inline-block max-w-full ${r.model ? "font-medium" : "text-ink-2"}`}>{nameOf(r)}</span>
    </>
  );
  const dash = <span className="text-ink-3">-</span>;
  const wanted = (r: FirmwareRow) =>
    r.want ? (
      operator ? (
        <button type="button" className="max-w-full text-left break-words underline-offset-3 hover:underline" aria-label={t("firmware.edit.of", { model: nameOf(r) })} onClick={(e) => (e.stopPropagation(), setSetting({ row: r }))}>
          <Wanted want={r.want} />
        </button>
      ) : (
        <span className="break-words">
          <Wanted want={r.want} />
        </span>
      )
    ) : operator && r.model ? (
      <button type="button" className="btn btn-sm whitespace-nowrap" aria-label={t("firmware.set.of", { model: nameOf(r) })} onClick={(e) => (e.stopPropagation(), setSetting({ row: r }))}>
        {t("firmware.set")}
      </button>
    ) : (
      dash
    );
  const others = (r: FirmwareRow) =>
    r.differ > 0 ? (
      <button type="button" className="inline-flex items-center gap-1.5 whitespace-nowrap text-warn underline-offset-3 hover:underline" onClick={(e) => (e.stopPropagation(), open(r, "differ"))}>
        <span className="dot dot-warn" />
        {t("firmware.differ", { n: r.differ })}
      </button>
    ) : r.want && r.devices > 0 ? (
      <span className="text-ink-3">{numberText(locale, 0)}</span>
    ) : (
      dash
    );
  const strip = (r: FirmwareRow) => <VersionStrip row={r} most={6} onPick={(v) => open(r, "version", v)} onAll={() => open(r)} />;

  return (
    <>
      <PageHead
        title={t("models.title")}
        facts={
          all ? (
            <>
              <span>{t("models.count", { n: rows.length })}</span>
              {off > 0 && (
                <button type="button" aria-pressed={differ} className="inline-flex items-center gap-2 hover:text-ink" onClick={() => update({ differ: differ ? null : "1" })}>
                  <span className="dot dot-warn" />
                  {t("firmware.off", { n: off })}
                </button>
              )}
            </>
          ) : (
            !list.error && <SkText w={160} />
          )
        }
        actions={
          rows.length > 0 && (
            <button className="btn" onClick={() => setTaking(true)}>
              <Download size={14} /> {t("devices.file.open")}
            </button>
          )
        }
      />
      <ModelTabs />
      <div className="mb-3 flex flex-wrap items-center gap-2.5">
        <div className="relative w-full min-w-0 md:w-auto md:max-w-[420px] md:flex-1">
          <Search size={14} className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-ink-3" />
          <input className="field pl-8" placeholder={t("firmware.search")} value={text} onChange={(e) => setText(e.target.value)} aria-label={t("firmware.search")} />
        </div>
        <div className="min-w-0 flex-1 sm:w-[190px] sm:flex-none">
          <Combo<Part | ""> value={part} label={t("firmware.part")} onChange={(v) => update({ kind: v })} options={[{ value: "", label: t("firmware.any_part") }, ...there.map((p) => ({ value: p, label: t(`firmware.part.${p}`) }))]} />
        </div>
        <Toggle checked={differ} onChange={(v) => update({ differ: v ? "1" : null })} label={t("firmware.only_differ")} />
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
          <ListBox of={`${q} ${part} ${differ} ${offset}`}>
            <table className="table md:table-fixed">
              <thead>
                <tr>
                  <th className="md:w-[24%]">{t("models.col.model")}</th>
                  <th className="hidden w-[132px] xl:table-cell">{t("firmware.part")}</th>
                  <th className="num hidden w-[84px] md:table-cell">{t("models.col.devices")}</th>
                  <th className="hidden md:table-cell">{t("firmware.col.versions")}</th>
                  <th className="hidden w-[200px] md:table-cell">{t("firmware.col.baseline")}</th>
                  <th className="hidden w-[136px] md:table-cell">{t("firmware.col.differ")}</th>
                </tr>
              </thead>
              <tbody className={arrive} ref={page.body}>
                {!all && <SkeletonRows rows={8} cols={["", "hidden xl:table-cell", "num hidden md:table-cell", "hidden md:table-cell", "hidden md:table-cell", "hidden md:table-cell"]} />}
                {items.map((r) => (
                  <tr key={`${r.part}\n${r.manufacturer}\n${r.model}`} className="cursor-pointer align-top" onClick={() => open(r)} tabIndex={0} onKeyDown={(e) => e.key === "Enter" && e.target === e.currentTarget && open(r)}>
                    <td className="py-2.5 whitespace-normal">
                      <span className="block break-words">{name(r)}</span>
                      <span className="mt-0.5 block text-xs text-ink-3 xl:hidden">
                        {t(`firmware.part.${r.part}`)}
                        <span className="md:hidden">, {t("firmware.differ", { n: r.devices })}</span>
                      </span>
                      {/* On a phone the strip has the width of the page, and what is wanted stands under it. */}
                      <span className="mt-2.5 block md:hidden">{strip(r)}</span>
                      {(r.want || (operator && r.model)) && (
                        <span className="mt-2 flex items-center justify-between gap-3 md:hidden">
                          <span className="min-w-0">{wanted(r)}</span>
                          {r.differ > 0 && others(r)}
                        </span>
                      )}
                    </td>
                    <td className="hidden py-2.5 whitespace-normal text-ink-2 xl:table-cell">{t(`firmware.part.${r.part}`)}</td>
                    <td className="num hidden py-2.5 md:table-cell">{r.devices ? numberText(locale, r.devices) : dash}</td>
                    <td className="hidden py-2.5 whitespace-normal md:table-cell">{strip(r)}</td>
                    <td className="hidden py-2.5 whitespace-normal md:table-cell">{wanted(r)}</td>
                    <td className="hidden py-2.5 md:table-cell">{others(r)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            {all && rows.length === 0 && all.length > 0 && (
              <Empty
                of="search"
                title={t("firmware.none_match")}
                action={
                  filtered && (
                    <button className="btn" onClick={clear}>
                      {t("devices.clear_filters")}
                    </button>
                  )
                }
              />
            )}
            {all?.length === 0 && overview.data && <NothingYet me={me} devices={overview.data.devices} words={t("firmware.none")} />}
          </ListBox>
          <PageFoot page={page} onChange={(o) => update({ offset: o }, true)} />
        </div>
      )}
      {opened && row && !setting && <FirmwareSheet key={openText({ ...opened, show: "" })} row={row} opened={opened} operator={operator} onOpen={(show, version) => open(row, show, version)} onEdit={(version) => (close(), setSetting({ row, version, still: true }))} onClose={close} />}
      {setting && <Baseline row={setting.row} version={setting.version} still={setting.still} onClose={() => setSetting(null)} />}
      {taking && (
        <FileList
          title={t("firmware.file.title")}
          subtitle={t("models.count", { n: rows.length })}
          onClose={() => setTaking(false)}
          files={(["models", "devices"] as const).flatMap((of) =>
            (["xlsx", "csv"] as const).map((format) => ({
              name: t(`firmware.file.${of}`, { format: format === "xlsx" ? "Excel" : "CSV" }),
              body: t(`firmware.file.${of}.body`),
              href: fileHref("/firmware/export", { of, format, part: part || undefined, q, differ }),
            })),
          )}
        />
      )}
    </>
  );
}
