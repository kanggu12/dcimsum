// Labels to print and stick on cables, racks and devices: chosen from their lists, drawn by the
// server at the size of the labels in the printer, and printed from the browser, one label a page
// for a label printer or side by side on A4 sheets. What is chosen is in the address bar, so that
// the way of a cable can link here with its cables chosen; the size and the paper are remembered
// by this browser, as they are those of its printer.
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Printer, Search, X } from "lucide-react";
import { useEffect, useState } from "react";
import { useSearchParams } from "react-router";
import { ask, sizes } from "../api/ask";
import { api, call, type S } from "../api/client";
import { Empty, ErrorNote, PageHead } from "../components/Bits";
import { Fact } from "../components/Emphasis";
import { Combo, Field, Segmented, Toggle } from "../components/Fields";
import { ListBox } from "../components/ListBox";
import { Sk, SkeletonRows, useArrive } from "../components/Skeleton";
import { useT } from "../i18n";
import { at } from "../lib/base";
import { beside } from "../lib/beside";
import { keep, recall } from "../lib/keep";
import { useSought } from "../lib/listquery";
import { APART, MARGIN, sheetsFor } from "../lib/paper";
import { PageFoot, usePaged } from "../components/Paged";

type Entity = "cable" | "rack" | "device";
const entities: Entity[] = ["cable", "rack", "device"];
// As many as one press takes of a list.
const MOST = 500;

// The sizes of the labels most printers and sheets take, in millimeters.
const presets: [number, number][] = [
  [25, 12],
  [38, 25],
  [50, 25],
  [62, 29],
  [63.5, 38.1],
  [70, 37],
  [100, 50],
];

type Setup = { w: number; h: number; other: boolean; qr: boolean; sheet: boolean };
const plain: Setup = { w: 50, h: 25, other: false, qr: true, sheet: false };

// setupOf is what this browser kept, or the plain setup where it kept nothing it can read.
function setupOf(): Setup {
  try {
    const v = JSON.parse(recall("labels") ?? "null");
    if (v && typeof v.w === "number" && typeof v.h === "number") return { ...plain, ...v };
  } catch {
    // Not kept in a form this page reads: the plain setup.
  }
  return plain;
}

// How many things one request draws: the server takes 500 of a kind and 1000 labels at a time, and a
// cable has two. More than that is asked for in parts.
const PART = 400;

const fits = (v: number) => Number.isFinite(v) && v >= 10 && v <= 300;

// The SVG of a label as an image's address: drawn as a picture, the label's words are never read
// as part of the page.
const picture = (svg: string) => `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`;

export default function Labels() {
  const { t, locale } = useT();
  const [params, setParams] = useSearchParams();
  const tab = (entities.includes(params.get("tab") as Entity) ? params.get("tab") : "cable") as Entity;
  const chosen = (e: Entity) => (params.get(e) ?? "").split(",").map(Number).filter((n) => Number.isInteger(n) && n > 0);
  const fromAddress = () => ({ cable: chosen("cable"), rack: chosen("rack"), device: chosen("device") });
  // What is chosen is the page's own, so that a box ticked is ticked at once; the address follows it,
  // a moment later. An address changed from outside (a link, the back button) is chosen in turn.
  const [ids, setIds] = useState<Record<Entity, number[]>>(fromAddress);
  const said = entities.map((e) => params.get(e) ?? "").join("|");
  const [heard, setHeard] = useState(said);
  if (heard !== said) {
    setHeard(said);
    const fresh = fromAddress();
    if (entities.some((e) => fresh[e].join(",") !== ids[e].join(","))) setIds(fresh);
  }
  const count = ids.cable.length + ids.rack.length + ids.device.length;
  const update = (changes: Record<string, string | null>) => {
    const next = new URLSearchParams(params);
    for (const [k, v] of Object.entries(changes)) {
      if (v) next.set(k, v);
      else next.delete(k);
    }
    setParams(next, { replace: true });
  };
  const choose = (e: Entity, list: number[]) => {
    const one = [...new Set(list)];
    setGone(0);
    setIds((was) => ({ ...was, [e]: one }));
    update({ [e]: one.join(",") || null });
  };

  const [setup, setSetup] = useState(setupOf);
  const change = (v: Partial<Setup>) =>
    setSetup((s) => {
      const next = { ...s, ...v };
      keep("labels", JSON.stringify(next));
      return next;
    });
  const sized = fits(setup.w) && fits(setup.h);
  const look = {
    width_mm: setup.w,
    height_mm: setup.h,
    qr: setup.qr || undefined,
    // The codes lead to the pages where this one is opened.
    base: setup.qr ? window.location.origin + at("") : undefined,
    lang: locale,
    // What was chosen and is gone since is left out and named, not the reason for no label at all.
    skip_missing: true,
  };
  const sheet = useQuery({
    queryKey: ["labels", ids, look],
    queryFn: async () => {
      const out = { items: [] as S["Label"][], missing: [] as S["LabelMissing"][] };
      for (const e of entities) {
        for (let i = 0; i < ids[e].length; i += PART) {
          const part = await call(api.GET("/labels", { params: { query: { [e]: ids[e].slice(i, i + PART), ...look } } }));
          out.items.push(...part.items);
          out.missing.push(...(part.missing ?? []));
        }
      }
      return out;
    },
    enabled: count > 0 && sized,
    placeholderData: keepPreviousData,
  });
  // Something gone is in no list, where it could be unticked: it is taken out of the choice, and how
  // many were is said until something else is chosen.
  const [gone, setGone] = useState(0);
  const missing = sheet.isPlaceholderData ? undefined : sheet.data?.missing;
  useEffect(() => {
    if (!missing?.length) return;
    const left = (e: Entity) => ids[e].filter((id) => !missing.some((m) => m.entity === e && m.id === id));
    const next = { cable: left("cable"), rack: left("rack"), device: left("device") };
    setIds(next);
    update(Object.fromEntries(entities.map((e) => [e, next[e].join(",") || null])));
    setGone(missing.length);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [missing]);
  const drawn = count > 0 && sized ? (sheet.data?.items ?? []) : [];
  const arrive = useArrive(!!sheet.data);

  // printing puts the labels alone on paper: one a page of its own size, or side by side on A4.
  // They are kept until the printing is over, as the browser draws the pages while its window is
  // open.
  const print = async () => {
    if (!drawn.length) return;
    document.querySelector("[data-print]")?.remove();
    const box = document.createElement("div");
    box.dataset.print = "";
    const style = document.createElement("style");
    const { w, h } = setup;
    style.textContent = setup.sheet
      ? `@page { size: A4; margin: ${MARGIN}mm; } [data-print] .print-labels { display: flex; flex-wrap: wrap; gap: ${APART}mm; } [data-print] .print-labels > div { break-inside: avoid; }`
      : `@page { size: ${w}mm ${h}mm; margin: 0; } [data-print] .print-labels > div { break-after: page; } [data-print] .print-labels > div:last-child { break-after: auto; }`;
    style.textContent += ` [data-print] .print-labels > div { width: ${w}mm; height: ${h}mm; overflow: hidden; } [data-print] .print-labels img { display: block; width: ${w}mm; height: ${h}mm; }`;
    const list = document.createElement("div");
    list.className = "print-labels";
    const pictures = drawn.map((l) => {
      const cell = document.createElement("div");
      const img = new Image();
      img.alt = l.name;
      img.src = picture(l.svg);
      cell.append(img);
      list.append(cell);
      return img;
    });
    box.append(style, list);
    document.body.append(box);
    // Every picture is drawn before the pages are made: a label not yet read would print empty.
    await Promise.all(pictures.map((p) => p.decode().catch(() => undefined)));
    window.addEventListener("afterprint", () => box.remove(), { once: true });
    window.print();
  };

  const size = setup.other ? "other" : `${setup.w}x${setup.h}`;
  return (
    <>
      <PageHead
        title={t("labels.title")}
        facts={
          <>
            <Fact of={count ? "labels.chosen" : "labels.chosen_none"} with={{ n: count, labels: drawn.length || "-" }} />
            {setup.sheet && drawn.length > 0 && <Fact of="labels.sheets" with={{ n: sheetsFor(drawn.length, setup.w, setup.h) }} />}
          </>
        }
        actions={
          <>
            {count > 0 && (
              <button className="btn" onClick={() => (setGone(0), setIds({ cable: [], rack: [], device: [] }), update({ cable: null, rack: null, device: null }))}>
                <X size={14} /> {t("labels.clear")}
              </button>
            )}
            <button className="btn btn-primary" onClick={print} disabled={!drawn.length || sheet.isPlaceholderData}>
              <Printer size={14} /> {t("labels.print")}
            </button>
          </>
        }
      />
      {/* What to print and how, in one pane; the labels as they will be, in the other. */}
      <div className="grid gap-4 lg:grid-cols-2 min-[1100px]:grid-cols-[minmax(0,5fr)_minmax(0,6fr)]">
        <section className="panel min-w-0 overflow-clip">
          {/* Its words' capitals stand 20 px under the pane's edge, as the boxes stand from its sides. */}
          <div className="grid grid-cols-2 gap-x-4 gap-y-4 border-b border-line px-4 pt-[15px] pb-5 sm:px-5">
            <Field label={t("labels.size")} className="col-span-2 sm:col-span-1">
              {(id) => (
                <Combo
                  id={id}
                  value={presets.some(([w, h]) => `${w}x${h}` === size) ? size : "other"}
                  onChange={(v) => {
                    if (v === "other") return change({ other: true });
                    const [w, h] = v.split("x").map(Number);
                    change({ w, h, other: false });
                  }}
                  options={[...presets.map(([w, h]) => ({ value: `${w}x${h}`, label: `${w} x ${h} mm` })), { value: "other", label: t("labels.size.other") }]}
                />
              )}
            </Field>
            <Field label={t("labels.paper")} className="col-span-2 sm:col-span-1">
              {() => (
                <Segmented
                  value={setup.sheet ? "sheet" : "roll"}
                  onChange={(v) => change({ sheet: v === "sheet" })}
                  options={[
                    { value: "roll", label: t("labels.paper.roll") },
                    { value: "sheet", label: t("labels.paper.sheet") },
                  ]}
                />
              )}
            </Field>
            {(setup.other || !presets.some(([w, h]) => `${w}x${h}` === size)) && (
              <>
                <Field label={t("labels.width")} error={fits(setup.w) ? undefined : t("labels.error.size")}>
                  {(id) => (
                    <div className="with-unit">
                      <input id={id} className="field mono" type="number" min={10} max={300} step="any" value={Number.isNaN(setup.w) ? "" : setup.w} onChange={(e) => change({ w: e.target.valueAsNumber })} aria-invalid={!fits(setup.w)} />
                      <span className="unit">mm</span>
                    </div>
                  )}
                </Field>
                <Field label={t("labels.height")} error={fits(setup.h) ? undefined : t("labels.error.size")}>
                  {(id) => (
                    <div className="with-unit">
                      <input id={id} className="field mono" type="number" min={10} max={300} step="any" value={Number.isNaN(setup.h) ? "" : setup.h} onChange={(e) => change({ h: e.target.valueAsNumber })} aria-invalid={!fits(setup.h)} />
                      <span className="unit">mm</span>
                    </div>
                  )}
                </Field>
              </>
            )}
            <Field label={t("labels.qr")} className="col-span-2">
              {(id) => <Toggle id={id} checked={setup.qr} onChange={(v) => change({ qr: v })} />}
            </Field>
          </div>
          {/* Another list starts from all of it, with its own words in the search. */}
          <Chooser key={tab} tab={tab} onTab={(e) => update({ tab: e, q: null })} ids={ids} onChoose={choose} q={params.get("q") ?? ""} onQ={(q) => update({ q })} />
        </section>
        {/* In sight beside a long list, where a box ticked is seen at once. */}
        <section ref={beside} className="panel min-w-0 p-5 lg:sticky lg:self-start" aria-label={t("labels.preview")}>
          {gone > 0 && (
            <p className="mb-4 text-ink-2" role="status">
              {t("labels.gone", { n: gone })}
            </p>
          )}
          {count === 0 ? (
            <Empty of="labels" title={t("labels.empty")} />
          ) : sheet.error && !sheet.data ? (
            <ErrorNote error={sheet.error} retry={() => sheet.refetch()} />
          ) : !sheet.data && sized ? (
            <div className="flex flex-wrap gap-3" aria-hidden="true">
              {Array.from({ length: Math.min(count * 2, 6) }, (_, i) => (
                <Sk key={i} w={`${setup.w}mm`} h={`${setup.h}mm`} className="max-w-full" />
              ))}
            </div>
          ) : (
            <ul className={`flex flex-wrap gap-3 ${arrive} ${sheet.isPlaceholderData ? "opacity-60 transition-opacity" : ""}`} aria-label={t("labels.preview")}>
              {drawn.map((l) => (
                <li key={`${l.entity} ${l.id} ${l.side ?? ""}`} className="max-w-full" data-label={`${l.entity} ${l.id}${l.side ? ` ${l.side}` : ""}`}>
                  {/* The label at its size on paper; a phone narrower than it shows it smaller. */}
                  <img src={picture(l.svg)} alt={l.name} className="block h-auto max-w-full border border-line-2" style={{ width: `${setup.w}mm` }} />
                </li>
              ))}
            </ul>
          )}
        </section>
      </div>
    </>
  );
}

type Row = { id: number; name: string; a: string; b: string };

// Chooser is the lists to choose from, one at a time: the cables by their ends, the racks by their
// rooms, the devices by their places.
function Chooser({ tab, onTab, ids, onChoose, q, onQ }: { tab: Entity; onTab: (e: Entity) => void; ids: Record<Entity, number[]>; onChoose: (e: Entity, list: number[]) => void; q: string; onQ: (q: string) => void }) {
  const { t } = useT();
  const qc = useQueryClient();
  const [text, setText] = useSought(q, onQ);
  const query = { q: q || undefined };
  // Each list has the page that it was left at; another search begins at its first.
  const [at, setAt] = useState<Partial<Record<Entity, { q: string; offset: number }>>>({});
  const from = (e: Entity) => (at[e]?.q === q ? at[e].offset : 0);
  const cables = usePaged((p) => ask.labelled.cables({ ...query, ...p }), from("cable"), { piece: sizes.labels, enabled: tab === "cable" });
  const racks = usePaged((p) => ask.labelled.racks({ ...query, ...p }), from("rack"), { piece: sizes.labels, enabled: tab === "rack" });
  const devices = usePaged((p) => ask.labelled.devices({ ...query, ...p }), from("device"), { piece: sizes.labels, enabled: tab === "device" });
  const list = tab === "cable" ? cables : tab === "rack" ? racks : devices;
  const end = (e?: S["CableEnd"] | null, elsewhere?: boolean) => (e ? `${e.device_name} ${e.port}` : t(elsewhere ? "teams.elsewhere.device" : "cables.open_end"));
  const rows: Row[] | undefined =
    tab === "cable"
      ? cables.data?.items.map((c) => ({ id: c.id, name: c.label || `#${c.id}`, a: end(c.a), b: end(c.b, c.elsewhere) }))
      : tab === "rack"
        ? racks.data?.items.map((r) => ({ id: r.id, name: r.name, a: r.room_name, b: r.row_label ?? "" }))
        : devices.data?.items.map((d) => ({ id: d.id, name: d.name, a: d.rack_name ? `${d.rack_name}${d.position_u ? ` U${d.position_u}` : ""}` : "", b: d.recorded_serial ?? "" }));
  const everyOne = useMutation({
    mutationFn: async () => {
      const every = { ...query, limit: MOST, offset: 0 };
      const found = tab === "cable" ? await qc.fetchQuery(ask.labelled.cables(every)) : tab === "rack" ? await qc.fetchQuery(ask.labelled.racks(every)) : await qc.fetchQuery(ask.labelled.devices(every));
      return { of: tab, ids: found.items.map((x) => x.id) };
    },
    onSuccess: (r) => onChoose(r.of, [...new Set([...ids[r.of], ...r.ids])]),
  });
  const picked = new Set(ids[tab]);
  const all = !!rows?.length && rows.every((r) => picked.has(r.id));
  const some = !!rows?.some((r) => picked.has(r.id));
  const flip = (id: number) => onChoose(tab, picked.has(id) ? ids[tab].filter((x) => x !== id) : [...ids[tab], id]);
  const arrive = useArrive(!!list.data);
  return (
    <>
      <div className="flex flex-col gap-3 border-b border-line px-4 py-5 sm:px-5">
        <div className="flex min-h-7 flex-wrap items-center justify-between gap-x-4 gap-y-2">
        <Segmented value={tab} onChange={onTab} label={t("labels.title")} options={entities.map((e) => ({ value: e, label: ids[e].length ? `${t(`labels.tab.${e}`)} ${ids[e].length}` : t(`labels.tab.${e}`) }))} />
        {/* The box at the head is of the page: here all that the search leaves. */}
        {list.page.total > list.page.size && (
          <button className="btn btn-quiet btn-sm" disabled={everyOne.isPending} onClick={() => everyOne.mutate()}>
            {t("labels.all_found", { n: Math.min(MOST, list.page.total) })}
          </button>
        )}
        </div>
        <div className="relative">
          <Search size={14} className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-ink-3" />
          <input className="field pl-8" placeholder={t(`labels.search.${tab}`)} value={text} onChange={(e) => setText(e.target.value)} aria-label={t(`labels.search.${tab}`)} />
        </div>
      </div>
      {list.error && !list.data ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} bare />
      ) : (
        <ListBox of={`${tab} ${q}`}>
          <table className="table">
            <thead>
              <tr>
                <th className="w-[1%] !pr-2.5">
                  <input
                    type="checkbox"
                    className="check"
                    ref={(el) => {
                      if (el) el.indeterminate = some && !all;
                    }}
                    checked={all}
                    disabled={!rows?.length}
                    onChange={() => {
                      const shown = new Set(rows?.map((r) => r.id));
                      onChoose(tab, all ? ids[tab].filter((x) => !shown.has(x)) : [...ids[tab], ...shown]);
                    }}
                    aria-label={t("labels.all_shown")}
                  />
                </th>
                <th>{t(tab === "cable" ? "cables.col.label" : "devices.col.name")}</th>
                <th>
                  {tab === "cable" ? t("cables.col.a") : tab === "rack" ? t("racks.col.room") : t("devices.col.place")}
                  {/* On a phone the other end stands under it in the same column. */}
                  {tab === "cable" && <span className="sm:hidden">, {t("cables.col.b")}</span>}
                </th>
                {tab === "cable" && <th className="hidden sm:table-cell">{t("cables.col.b")}</th>}
              </tr>
            </thead>
            <tbody ref={list.page.body} className={`${arrive} ${list.isPlaceholderData ? "opacity-60 transition-opacity" : ""}`}>
              {!rows && <SkeletonRows rows={list.page.size} cols={tab === "cable" ? ["!pr-2.5", "", "", "hidden sm:table-cell"] : ["!pr-2.5", "", ""]} />}
              {rows?.map((r) => (
                <tr key={r.id} aria-selected={picked.has(r.id)} onClick={() => flip(r.id)} className="cursor-default">
                  <td className="!pr-2.5" onClick={(e) => e.stopPropagation()}>
                    <input type="checkbox" className="check" checked={picked.has(r.id)} onChange={() => flip(r.id)} aria-label={r.name} />
                  </td>
                  <td className={tab === "rack" ? "mono font-medium" : tab === "cable" ? "mono" : "font-medium"}>{r.name}</td>
                  {/* A cable's two ends share the cell on a phone, one under the other. */}
                  <td className={tab === "cable" ? "max-sm:!h-auto max-sm:py-2" : "text-ink-2"}>
                    {tab === "cable" ? (
                      <span className="flex flex-col">
                        <span>{r.a}</span>
                        <span className="text-ink-2 sm:hidden">{r.b}</span>
                      </span>
                    ) : (
                      r.a
                    )}
                  </td>
                  {tab === "cable" && <td className="hidden sm:table-cell">{r.b}</td>}
                </tr>
              ))}
            </tbody>
          </table>
          {rows && rows.length === 0 && <p className="px-4 py-4 text-ink-2 sm:px-5">{t(q ? "labels.none_match" : tab === "rack" ? "overview.no_racks" : `${tab}s.none`)}</p>}
        </ListBox>
      )}
      <PageFoot page={list.page} onChange={(offset) => setAt((was) => ({ ...was, [tab]: { q, offset } }))} />
    </>
  );
}
