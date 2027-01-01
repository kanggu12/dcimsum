// The models devices are of: how high and how heavy one is, what it draws and may draw, until when it is
// supported, and how many of its devices lack what is known of it. A row opens the model, where what it is
// like is entered once for all of them; the last column puts it into the devices. The search, the filters
// and the order are in the address bar, as those of the other lists are.
import { useQuery } from "@tanstack/react-query";
import { ArrowDown, ArrowUp, Download, Plus, Search, X } from "lucide-react";
import { useEffect, useMemo, useState, type ReactNode } from "react";
import { useSearchParams } from "react-router";
import { ask } from "../api/ask";
import type { S } from "../api/client";
import { Empty, ErrorNote, PageHead } from "../components/Bits";
import { FileList, fileHref } from "../components/DevicesFile";
import { Fact } from "../components/Emphasis";
import { Combo } from "../components/Fields";
import { KindIcon } from "../components/KindIcon";
import { ListBox } from "../components/ListBox";
import { ModelFill } from "../components/ModelFill";
import { ModelSheet, sameModel } from "../components/ModelForm";
import { ModelTabs } from "../components/ModelTabs";
import { SkText, SkeletonRows, useArrive } from "../components/Skeleton";
import { useT } from "../i18n";
import { useAdding } from "../lib/adding";
import { numberText } from "../lib/facts";
import { kinds } from "../lib/kinds";
import { useSought } from "../lib/listquery";
import { nameOf, sorted, stands, toFill, wattText, type Col, type ModelRow } from "../lib/models";
import { kgText } from "../lib/weight";
import { everywhere } from "../lib/where";
import { ModelMini } from "../components/ModelFace";
import { slat } from "../lib/slat";

const shows = ["gaps", "unsupported", "unused"] as const;

export default function Models({ me }: { me: S["Me"] }) {
  const { t, locale } = useT();
  // A model is of every place.
  const operator = everywhere(me, "operator");
  const [params, setParams] = useSearchParams();
  const get = (k: string) => params.get(k) ?? "";
  const q = get("q");
  const kind = kinds.find((k) => k === get("kind")) ?? "";
  const show = shows.find((s) => s === get("show")) ?? "";
  const sort = get("sort") || "-devices";
  const update = (changes: Record<string, string | null>) => {
    const next = new URLSearchParams(params);
    for (const [k, v] of Object.entries(changes)) {
      if (!v) next.delete(k);
      else next.set(k, v);
    }
    setParams(next, { replace: true });
  };
  const [text, setText] = useSought(q, (typed) => update({ q: typed }), 150);

  // With the devices that have no model on record and say one themselves.
  const list = useQuery(ask.models());
  const today = useQuery(ask.warranties()).data?.today;
  const all = list.data?.items;
  const over = (m: ModelRow) => !!m.end_of_support && !!today && m.end_of_support < today;
  const rows = useMemo(() => {
    const words = q.toLowerCase().split(/\s+/).filter(Boolean);
    const is = { gaps: (m: ModelRow) => toFill(m) > 0, unsupported: over, unused: (m: ModelRow) => m.devices === 0 };
    return sorted(
      (all ?? []).filter((m) => (!kind || m.kind === kind) && (!show || is[show](m)) && words.every((w) => `${nameOf(m)} ${m.part_number ?? ""}`.toLowerCase().includes(w))),
      sort,
    );
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [all, q, kind, show, sort, today]);
  const arrive = useArrive(!!all);
  const filtered = !!(q || kind || show);
  const clear = () => {
    setText("");
    setParams(new URLSearchParams(sort !== "-devices" ? { sort } : {}), { replace: true });
  };

  const [open, setOpen] = useState<{ maker: string; model: string } | null>(null);
  const [adding, setAdding] = useState(false);
  useAdding(() => setAdding(true), operator);
  const [filling, setFilling] = useState<ModelRow | null>(null);
  const [taking, setTaking] = useState(false);
  // A link names a model to open or to fill in (the toast after a save, a device's page).
  const wanted = get("model") || get("fill");
  useEffect(() => {
    if (!wanted || !all) return;
    const [maker = "", model = ""] = wanted.split("\n");
    const row = sameModel(all, maker, model);
    if (get("fill")) {
      if (operator && row && toFill(row) > 0) setFilling(row);
    } else setOpen({ maker, model });
    update({ model: null, fill: null });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [wanted, all]);

  const devices = rows.reduce((n, m) => n + m.devices, 0);
  const unweighed = rows.reduce((n, m) => n + m.unweighed, 0);
  const Th = ({ col, className, children }: { col: Col; className?: string; children: ReactNode }) => {
    const on = sort === col || sort === `-${col}`;
    return (
      <th className={className} aria-sort={on ? (sort === col ? "ascending" : "descending") : undefined}>
        {/* Words from A and days from the first to come; a number is asked for to see the most of it. */}
        <button className="inline-flex items-center gap-1 hover:text-ink" onClick={() => update({ sort: on ? (sort === col ? `-${col}` : col) : col === "model" || col === "support" ? col : `-${col}` })}>
          {children}
          {on && (sort === col ? <ArrowUp size={12} /> : <ArrowDown size={12} />)}
        </button>
      </th>
    );
  };
  const dash = <span className="text-ink-3">-</span>;
  const gaps = (m: ModelRow) =>
    [
      m.from.weight_kg && m.unweighed > 0 && t("models.gap.unweighed", { n: m.unweighed }),
      m.other_weight > 0 && t("models.gap.other_weight", { n: m.other_weight }),
      m.other_height > 0 && t("models.gap.other_height", { n: m.other_height }),
      m.no_inlets > 0 && t("models.gap.no_inlets", { n: m.no_inlets }),
      m.unrecorded > 0 && t("models.gap.unrecorded", { n: m.unrecorded }),
    ].filter(Boolean) as string[];

  return (
    <>
      <PageHead
        title={t("models.title")}
        facts={
          all ? (
            <>
              <Fact of="models.count" with={{ n: rows.length }} />
              {devices > 0 && <Fact of="models.devices" with={{ n: devices }} />}
              {unweighed > 0 && <Fact of="models.unweighed" with={{ n: unweighed }} />}
            </>
          ) : (
            !list.error && <SkText w={160} />
          )
        }
        actions={
          <>
            {rows.length > 0 && (
              <button className="btn" onClick={() => setTaking(true)}>
                <Download size={14} /> {t("devices.file.open")}
              </button>
            )}
            {/* With no model yet, the empty list's own button is the one. */}
            {operator && all?.length !== 0 && (
              <button className="btn btn-primary" onClick={() => setAdding(true)}>
                <Plus size={14} /> {t("models.add")}
              </button>
            )}
          </>
        }
      />
      <ModelTabs />
      <div className="mb-3 flex flex-wrap items-center gap-2.5">
        <div className="relative w-full min-w-0 md:w-auto md:max-w-[420px] md:flex-1">
          <Search size={14} className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-ink-3" />
          <input className="field pl-8" placeholder={t("models.search")} value={text} onChange={(e) => setText(e.target.value)} aria-label={t("models.search")} />
        </div>
        <div className="min-w-0 flex-1 sm:w-[160px] sm:flex-none">
          <Combo value={kind} label={t("device.kind")} onChange={(v) => update({ kind: v })} options={[{ value: "" as typeof kind, label: t("devices.any_kind") }, ...kinds.map((k) => ({ value: k as typeof kind, label: t(`kind.${k}`), icon: <KindIcon kind={k} plain className="text-ink-3" /> }))]} />
        </div>
        <div className="min-w-0 flex-1 sm:w-[200px] sm:flex-none">
          <Combo value={show} label={t("devices.filter.show")} onChange={(v) => update({ show: v })} options={[{ value: "" as typeof show, label: t("models.show_all") }, ...shows.map((s) => ({ value: s as typeof show, label: t(`models.only_${s}`) }))]} />
        </div>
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
          <ListBox>
            <table className="table">
              <thead>
                <tr>
                  <Th col="model">{t("models.col.model")}</Th>
                  <Th col="devices" className="num">
                    {t("models.col.devices")}
                  </Th>
                  <Th col="height" className="num hidden sm:table-cell">
                    {t("models.col.height")}
                  </Th>
                  <Th col="weight" className="num hidden sm:table-cell">
                    {t("models.col.weight")}
                  </Th>
                  <Th col="max" className="num hidden xl:table-cell">
                    {t("models.col.max")}
                  </Th>
                  {/* At the bar, where there is one. */}
                  <Th col="watts" className="num hidden lg:table-cell 2xl:text-left">
                    {t("models.col.watts")}
                  </Th>
                  <Th col="support" className="hidden md:table-cell">
                    {t("models.col.support")}
                  </Th>
                  <Th col="gaps" className="hidden md:table-cell">
                    {t("models.col.gaps")}
                  </Th>
                  {operator && <th className="w-[1%]" aria-label={t("models.fill")} />}
                </tr>
              </thead>
              <tbody className={arrive}>
                {!all && <SkeletonRows rows={10} cols={["", "num", "num hidden sm:table-cell", "num hidden sm:table-cell", "num hidden xl:table-cell", "num hidden lg:table-cell", "hidden md:table-cell", "hidden md:table-cell", ...(operator ? [""] : [])]} />}
                {rows.map((m) => {
                  const lacks = gaps(m);
                  const seen = m.seen_watts;
                  const most = m.max_watts;
                  const what = { maker: m.manufacturer, model: m.model };
                  return (
                    <tr key={`${m.manufacturer}\n${m.model}`} className="cursor-pointer" onClick={() => setOpen(what)} tabIndex={0} onKeyDown={(e) => e.key === "Enter" && e.target === e.currentTarget && setOpen(what)}>
                      <td className="py-2 whitespace-normal lg:min-w-[240px]">
                        <span className="flex items-center gap-2.5">
                          <span className="flex max-sm:hidden" title={t(`kind.${m.kind}`)}>
                            <ModelMini kind={m.kind} u={stands(m) ? m.height_u : null} />
                          </span>
                          <KindIcon kind={m.kind} plain className="flex-none text-ink-3 sm:hidden" />
                          <span className="min-w-0 break-words">
                            {m.manufacturer && <span className="text-ink-2">{m.manufacturer} </span>}
                            {/* The name of a model is whole on the next line before it is broken at a hyphen. */}
                            <span className="inline-block max-w-full font-medium">{m.model}</span>
                          </span>
                        </span>
                        {/* On a narrow window what its devices lack stands under it. */}
                        {lacks.length > 0 && <span className="mt-0.5 block pl-6 text-xs text-ink-3 sm:pl-[102px] md:hidden">{lacks.join(", ")}</span>}
                      </td>
                      <td className="num">{m.devices || dash}</td>
                      <td className="num hidden sm:table-cell">{stands(m) ? `${m.height_u}U` : dash}</td>
                      <td className="num hidden sm:table-cell">{m.weight_kg != null ? `${kgText(locale, m.weight_kg, 2)} kg` : dash}</td>
                      <td className="num hidden xl:table-cell">{wattText(locale, most) || dash}</td>
                      <td className="num hidden lg:table-cell">
                        <span className="flex items-center justify-end gap-2.5 2xl:justify-start" title={seen != null && most != null ? t("models.watts.title", { seen: numberText(locale, seen, 0), max: numberText(locale, most, 0) }) : undefined}>
                          {/* What one drew of what one may: with one of them alone there is no share to draw. */}
                          {seen != null && most != null ? (
                            <span data-drawing className="track hidden h-2.5 w-28 flex-none text-left 2xl:block" aria-hidden="true">
                              <span className="in-grow block h-full" style={{ width: slat((100 * seen) / most), background: seen > most ? "var(--bad-dot)" : "var(--watt)" }} />
                            </span>
                          ) : (
                            <span className="hidden w-28 flex-none 2xl:block" />
                          )}
                          <span className="2xl:min-w-[60px]">{wattText(locale, seen) || dash}</span>
                        </span>
                      </td>
                      <td className="hidden md:table-cell">
                        {m.end_of_support ? (
                          <span className="mono inline-flex items-center gap-2">
                            {over(m) && <span className="dot dot-warn" />}
                            {m.end_of_support}
                            {over(m) && <span className="font-sans text-ink-2">{t("models.support.ended")}</span>}
                          </span>
                        ) : (
                          dash
                        )}
                      </td>
                      <td className="hidden py-2 whitespace-normal md:table-cell">{lacks.length ? <span className="text-ink-2">{lacks.join(", ")}</span> : dash}</td>
                      {operator && (
                        <td onClick={(e) => e.stopPropagation()}>
                          {toFill(m) > 0 && (
                            <button className="btn btn-sm whitespace-nowrap" onClick={() => setFilling(m)} aria-label={t("models.fill.of", { model: nameOf(m) })}>
                              {t("models.fill")}
                            </button>
                          )}
                        </td>
                      )}
                    </tr>
                  );
                })}
              </tbody>
            </table>
            {all && rows.length === 0 && (
              <Empty
                of={all.length ? "search" : "model"}
                title={t(all.length === 0 ? "models.none" : "models.none_match")}
                action={
                  all.length === 0
                    ? operator && (
                        <button className="btn btn-primary" onClick={() => setAdding(true)}>
                          <Plus size={14} /> {t("models.add")}
                        </button>
                      )
                    : filtered && (
                        <button className="btn" onClick={clear}>
                          {t("devices.clear_filters")}
                        </button>
                      )
                }
              />
            )}
          </ListBox>
        </div>
      )}
      {open && <ModelSheet key={`${open.maker}\n${open.model}`} maker={open.maker} model={open.model} operator={operator} onClose={() => setOpen(null)} />}
      {adding && <ModelSheet operator={operator} onClose={() => setAdding(false)} />}
      {filling && <ModelFill row={filling} onClose={() => setFilling(null)} />}
      {taking && (
        <FileList
          title={t("models.file.title")}
          subtitle={t("models.count", { n: rows.length })}
          onClose={() => setTaking(false)}
          files={(["xlsx", "csv"] as const).map((format) => ({
            name: t(`models.file.${format}`),
            body: t(`models.file.${format}.body`),
            href: fileHref("/device-models/export", { format, seen: true, q, kind, gaps: show === "gaps" }),
          }))}
        />
      )}
    </>
  );
}
