// Labels to print and stick on cables, racks and devices: what they look like, chosen from cards; what they are for, chosen
// from the lists; and the labels as they will be, drawn by the server at their size. They are printed from the browser, one
// label a page for a label printer or side by side on A4 sheets, sent to a label printer on the network, or saved for one.
// What is chosen is in the address bar, so that the way of a cable can link here with its cables chosen; the templates, the
// size and the paper are remembered by this browser, as they are those of its printer.
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Download, Pencil, Printer, Search, X } from "lucide-react";
import { useEffect, useState } from "react";
import { useSearchParams } from "react-router";
import { ask, sizes } from "../api/ask";
import { api, call, type S } from "../api/client";
import { useMe } from "../api/queries";
import { Empty, ErrorNote, PageHead, useProblemText } from "../components/Bits";
import { Fact } from "../components/Emphasis";
import { Combo, Field, Segmented } from "../components/Fields";
import { useToast } from "../components/Layer";
import { ListBox } from "../components/ListBox";
import { Sk, SkeletonRows, useArrive } from "../components/Skeleton";
import { useT } from "../i18n";
import { at } from "../lib/base";
import { within } from "../lib/beside";
import { save } from "../lib/file";
import { packed, unpacked } from "../lib/ids";
import { keep, recall } from "../lib/keep";
import { useSought } from "../lib/listquery";
import { APART, MARGIN, sheetsFor } from "../lib/paper";
import { everywhere } from "../lib/where";
import { drawDots, inText, picture, zplOf } from "../lib/zpl";
import { PageFoot, usePaged } from "../components/Paged";
import type { Entity, Template } from "./labels/Design";
import { PrinterForm } from "./labels/PrinterForm";
import { fits, presets, SizeFields } from "./labels/Size";
import { idOf, Templates } from "./labels/Templates";
import "../styles/labels.css";

const entities: Entity[] = ["device", "rack", "cable"];
// As many as one press takes of a list, and as many as an address chooses, of each kind; the server gives 500 at a time.
const MOST = 1000;
const PAGE = 500;

// size is the labels' in the printer, where that is not as the template says: "50x25", or "other" with w and h. out is where
// they go: roll and sheet are paper of the browser's printer, file is for a label printer, and a number is one of the server's.
type Setup = { size: string; w: number; h: number; out: string; dpi: number; copies: number; templates: Partial<Record<Entity, string>> };
const plain: Setup = { size: "", w: 50, h: 25, out: "roll", dpi: 203, copies: 1, templates: {} };

// setupOf is what this browser kept, or the plain setup where it kept nothing it can read.
function setupOf(): Setup {
  try {
    const v = JSON.parse(recall("labels") ?? "null");
    // A number that was being typed when the page was left is none: the others stay as they were.
    if (v && typeof v.out === "string") return { ...plain, ...v, w: v.w ?? plain.w, h: v.h ?? plain.h, copies: v.copies ?? plain.copies };
    if (v && typeof v.w === "number" && typeof v.h === "number") {
      // Kept before there were templates, when every label had the one size.
      const size = v.w === plain.w && v.h === plain.h ? "" : presets.some(([w, h]) => w === v.w && h === v.h) ? `${v.w}x${v.h}` : "other";
      return { ...plain, size, w: v.w, h: v.h, out: v.sheet ? "sheet" : "roll" };
    }
  } catch {
    // Not kept in a form this page reads: the plain setup.
  }
  return plain;
}

// How many things one request draws: the server takes 500 of a kind and 1000 labels at a time, and a
// cable has two. More than that is asked for in parts.
const PART = 400;
// How many bytes of dots go to the server at once.
const LOAD = 4 << 20;

export default function Labels() {
  const { t, locale } = useT();
  const toast = useToast();
  const problem = useProblemText();
  const me = useMe().data;
  // Templates and printers are of no place. Whoever works in some places prints on them, and changes none.
  const write = everywhere(me, "operator");
  const admin = everywhere(me, "admin");
  const prints = !!me && me.role !== "viewer";
  const [params, setParams] = useSearchParams();
  const tab = (entities.includes(params.get("tab") as Entity) ? params.get("tab") : (entities.find((e) => params.get(e)) ?? "device")) as Entity;
  const chosen = (e: Entity) => unpacked(params.get(e) ?? "", MOST);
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
    update({ [e]: packed(one) || null });
  };

  const [setup, setSetup] = useState(setupOf);
  const change = (v: Partial<Setup>) =>
    setSetup((s) => {
      const next = { ...s, ...v };
      keep("labels", JSON.stringify(next));
      return next;
    });
  const custom = setup.size === "other";
  const sized = !custom || (fits(setup.w) && fits(setup.h));
  const [w, h] = custom ? [setup.w, setup.h] : setup.size ? (setup.size.split("x").map(Number) as [number, number]) : [undefined, undefined];

  // What they look like: as the address says, then as it was here last, then the standard, then the first there is.
  const templates = useQuery({ queryKey: ["label-templates", locale], queryFn: () => call(api.GET("/label-templates", { params: { query: { drawn: true, lang: locale } } })), placeholderData: keepPreviousData });
  const list = templates.data?.items;
  const named = (params.get("template") ?? "").split(",").filter(Boolean);
  const templateOf = (e: Entity): Template | undefined => {
    const of = list?.filter((x) => x.entity === e);
    return of?.find((x) => named.includes(idOf(x))) ?? of?.find((x) => idOf(x) === setup.templates[e]) ?? of?.find((x) => x.standard) ?? of?.find((x) => x.key);
  };
  const pick = (id: string) => {
    change({ templates: { ...setup.templates, [tab]: id } });
    // The address names the templates only where a link did, and then the one chosen here in its place.
    if (named.length) update({ template: [...entities.filter((e) => e !== tab).flatMap((e) => list?.find((x) => x.entity === e && named.includes(idOf(x))) ?? []).map(idOf), id].join(",") });
  };
  const look = { width_mm: w, height_mm: h, lang: locale, base: window.location.origin + at(""), skip_missing: true };
  const as = Object.fromEntries(entities.map((e) => [e, templateOf(e)])) as Record<Entity, Template | undefined>;
  const sheet = useQuery({
    queryKey: ["labels", ids, look, entities.map((e) => as[e] && `${idOf(as[e])} ${as[e].version}`)],
    queryFn: async () => {
      const out = { items: [] as S["Label"][], missing: [] as S["LabelMissing"][] };
      for (const e of entities) {
        for (let i = 0; i < ids[e].length; i += PART) {
          const part = await call(api.GET("/labels", { params: { query: { [e]: ids[e].slice(i, i + PART), template: [idOf(as[e]!)], ...look } } }));
          out.items.push(...part.items);
          out.missing.push(...(part.missing ?? []));
        }
      }
      return out;
    },
    enabled: count > 0 && sized && !!list,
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
    update(Object.fromEntries(entities.map((e) => [e, packed(next[e]) || null])));
    setGone(missing.length);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [missing]);
  const drawn = count > 0 && sized ? (sheet.data?.items ?? []) : [];
  const arrive = useArrive(!!sheet.data);

  // printing puts the labels alone on paper: one a page of its own size, or side by side on A4.
  // They are kept until the printing is over, as the browser draws the pages while its window is
  // open.
  const onPaper = async () => {
    document.querySelector("[data-print]")?.remove();
    const box = document.createElement("div");
    box.dataset.print = "";
    const style = document.createElement("style");
    const a4 = setup.out === "sheet";
    // The labels of racks may have another size than those of devices: each size is a page of its own name.
    const called = (l: S["Label"]) => `l${l.width_mm}x${l.height_mm}`.replaceAll(".", "_");
    const all = [...new Map(drawn.map((l) => [called(l), l])).values()];
    style.textContent = a4
      ? `@page { size: A4; margin: ${MARGIN}mm; } [data-print] .print-labels { display: flex; flex-wrap: wrap; gap: ${APART}mm; } [data-print] .print-labels > div { break-inside: avoid; }`
      : `@page { size: ${all[0]!.width_mm}mm ${all[0]!.height_mm}mm; margin: 0; } [data-print] .print-labels > div { break-after: page; } [data-print] .print-labels > div:last-child { break-after: auto; }`;
    style.textContent += ` [data-print] .print-labels > div { overflow: hidden; } [data-print] .print-labels img { display: block; width: 100%; height: 100%; }`;
    for (const l of all) {
      style.textContent += ` [data-print] .${called(l)} { width: ${l.width_mm}mm; height: ${l.height_mm}mm; }`;
      if (!a4 && all.length > 1) style.textContent += ` @page ${called(l)} { size: ${l.width_mm}mm ${l.height_mm}mm; margin: 0; } [data-print] .${called(l)} { page: ${called(l)}; }`;
    }
    const list = document.createElement("div");
    list.className = "print-labels";
    const pictures = drawn.map((l) => {
      const cell = document.createElement("div");
      cell.className = called(l);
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

  // The label printers of the server. One that is gone since is paper again.
  const printers = useQuery({ queryKey: ["label-printers"], queryFn: () => call(api.GET("/label-printers")), enabled: prints }).data?.items ?? [];
  const printer = printers.find((p) => String(p.id) === setup.out);
  const out = printer || ["roll", "sheet", "file"].includes(setup.out) ? setup.out : "roll";
  const [form, setForm] = useState<S["LabelPrinter"] | "new" | null>(null);
  const copies = Number.isInteger(setup.copies) && setup.copies >= 1 && setup.copies <= 100;
  // They are drawn here in the printer's dots, as the browser has the letters that a printer has not.
  const send = useMutation({
    mutationFn: async () => {
      const dpi = printer?.dpi ?? setup.dpi;
      let zpl = "";
      let batch: S["LabelDots"][] = [];
      let bytes = 0;
      let sent = 0;
      const give = async () => {
        if (printer && batch.length) {
          try {
            await call(api.POST("/label-printers/{id}/print", { params: { path: { id: printer.id } }, body: { dots: batch, copies: setup.copies, lang: locale } }));
          } catch (e) {
            // Of a long run the first may be printed: how many is what to go on from.
            if (sent) toast(t("labels.sent_before", { n: sent * setup.copies, all: drawn.length * setup.copies, name: printer.name }), "bad");
            throw e;
          }
          sent += batch.length;
        }
        batch = [];
        bytes = 0;
      };
      for (const l of drawn) {
        const d = await drawDots(l.svg, l.width_mm, l.height_mm, dpi);
        if (!printer) zpl += zplOf(d, setup.copies);
        else {
          batch.push({ width: d.width, height: d.height, data: inText(d.data) });
          bytes += d.data.length;
          if (bytes > LOAD || batch.length === 200) await give();
        }
      }
      await give();
      if (!printer) save(new Blob([zpl], { type: "application/zpl" }), `labels-${new Date().toLocaleDateString("sv")}.zpl`);
      return drawn.length * setup.copies;
    },
    onSuccess: (n) => printer && toast(t("labels.sent", { n, name: printer.name })),
    onError: (e) => toast(problem(e), "bad"),
  });
  const print = () => (out === "roll" || out === "sheet" ? void onPaper() : send.mutate());

  const things = ids[tab].map((id) => ({ id, name: drawn.find((l) => l.entity === tab && l.id === id)?.name ?? `#${id}` }));
  const left = drawn.filter((l) => l.left_out?.length);
  const tight = drawn.filter((l) => l.tight?.length);
  return (
    <>
      <PageHead
        title={t("labels.title")}
        facts={
          <>
            <Fact of={count ? "labels.chosen" : "labels.chosen_none"} with={{ n: count, labels: drawn.length || "-" }} />
            {out === "sheet" && drawn.length > 0 && <Fact of="labels.sheets" with={{ n: sheetsFor(drawn.map((l) => [l.width_mm, l.height_mm])) }} />}
          </>
        }
        actions={
          <>
            {count > 0 && (
              <button className="btn" onClick={() => (setGone(0), setIds({ cable: [], rack: [], device: [] }), update({ cable: null, rack: null, device: null }))}>
                <X size={14} /> {t("labels.clear")}
              </button>
            )}
            <button className="btn btn-primary" onClick={print} disabled={!drawn.length || sheet.isPlaceholderData || send.isPending || (out !== "roll" && out !== "sheet" && !copies)}>
              {out === "file" ? <Download size={14} /> : <Printer size={14} />} {t(out === "file" ? "labels.save" : "labels.print")}
            </button>
          </>
        }
      />
      {/* What they look like, over what they are for and the labels as they will be. */}
      <section className="panel mb-4 px-4 pt-3 pb-5 sm:px-5" aria-label={t("labels.templates")}>
        <Templates
          entity={tab}
          list={list}
          error={!list && templates.error ? templates.error : undefined}
          retry={() => templates.refetch()}
          value={as[tab]}
          onPick={pick}
          things={things}
          write={write}
          tabs={<Segmented value={tab} onChange={(e) => update({ tab: e, q: null })} label={t("labels.title")} options={entities.map((e) => ({ value: e, label: ids[e].length ? `${t(`labels.tab.${e}`)} ${ids[e].length}` : t(`labels.tab.${e}`) }))} />}
        />
      </section>
      <div className="grid gap-4 lg:grid-cols-2 min-[1100px]:grid-cols-[minmax(0,5fr)_minmax(0,6fr)]">
        <section className="panel min-w-0 overflow-clip lg:self-start">
          {/* Another list starts from all of it, with its own words in the search. */}
          <Chooser key={tab} tab={tab} ids={ids} onChoose={choose} q={params.get("q") ?? ""} onQ={(q) => update({ q })} />
        </section>
        <section className="panel min-w-0" aria-label={t("labels.preview")}>
          {/* In sight beside a long list, where a box ticked is seen at once. */}
          <div ref={within} className="lg:sticky">
            <div className="grid grid-cols-2 gap-x-4 gap-y-4 border-b border-line px-4 pt-[15px] pb-5 sm:px-5">
              <Field label={t("labels.size")} className="max-sm:col-span-2">
                {(id) => (
                  <Combo
                    id={id}
                    value={setup.size}
                    onChange={(size) => change({ size })}
                    options={[{ value: "", label: as[tab] ? t("labels.size.template", { size: `${as[tab].width_mm} x ${as[tab].height_mm} mm` }) : "" }, ...presets.map(([w, h]) => ({ value: `${w}x${h}`, label: `${w} x ${h} mm` })), { value: "other", label: t("labels.size.other") }]}
                  />
                )}
              </Field>
              <Field label={t("labels.out")} className="max-sm:col-span-2">
                {(id) => (
                  <div className="flex gap-2.5">
                    <Combo
                      id={id}
                      className="min-w-0 flex-1"
                      value={out}
                      onChange={(v) => (v === "add" ? setForm("new") : change({ out: v }))}
                      options={[
                        { value: "roll", label: t("labels.out.roll") },
                        { value: "sheet", label: t("labels.out.sheet") },
                        ...printers.map((p, i) => ({ value: String(p.id), label: p.name, hint: `${p.dpi} dpi`, rule: i === 0 })),
                        { value: "file", label: t("labels.out.file"), rule: true },
                        ...(admin ? [{ value: "add", label: t("labels.printer.add") }] : []),
                      ]}
                    />
                    {printer && admin && (
                      <button type="button" className="btn btn-icon" aria-label={t("labels.printer.edit", { name: printer.name })} title={t("labels.printer.edit", { name: printer.name })} onClick={() => setForm(printer)}>
                        <Pencil size={14} />
                      </button>
                    )}
                  </div>
                )}
              </Field>
              {custom && <SizeFields w={setup.w} h={setup.h} onChange={change} />}
              {out === "file" && (
                <Field label={t("labels.printer.dpi")} className="max-sm:col-span-2">
                  {() => <Segmented value={String(setup.dpi)} onChange={(v) => change({ dpi: Number(v) })} label={t("labels.printer.dpi")} options={["203", "300", "600"].map((v) => ({ value: v, label: v }))} />}
                </Field>
              )}
              {out !== "roll" && out !== "sheet" && (
                <Field label={t("labels.copies")} error={copies ? undefined : t("labels.error.copies")} className="max-sm:col-span-2">
                  {(id) => <input id={id} className="field mono" type="number" min={1} max={100} value={Number.isNaN(setup.copies) ? "" : setup.copies} onChange={(e) => change({ copies: e.target.valueAsNumber })} aria-invalid={!copies} />}
                </Field>
              )}
            </div>
            <div className="p-5">
              {gone > 0 && (
                <p className="mb-4 text-ink-2" role="status">
                  {t("labels.gone", { n: gone })}
                </p>
              )}
              {left.length > 0 && (
                <p className="error-text mt-0! mb-4" role="status">
                  {t("labels.left_out", { n: left.length, what: [...new Set(left.flatMap((l) => l.left_out!))].map((x) => t(`labels.part.${x}`)).join(", ") })}
                </p>
              )}
              {tight.length > 0 && (
                <p className="error-text mt-0! mb-4" role="status">
                  {t("labels.tight", { n: tight.length, line: tight[0]!.tight![0]! })}
                </p>
              )}
              {count === 0 ? (
                <Empty of="labels" title={t("labels.empty")} />
              ) : sheet.error && !sheet.data ? (
                <ErrorNote error={sheet.error} retry={() => sheet.refetch()} bare />
              ) : !sheet.data && sized ? (
                <div className="flex flex-wrap gap-3" aria-hidden="true">
                  {Array.from({ length: Math.min(count * 2, 6) }, (_, i) => (
                    <Sk key={i} w={`${w ?? 50}mm`} h={`${h ?? 25}mm`} className="max-w-full" />
                  ))}
                </div>
              ) : (
                <ul className={`flex flex-wrap gap-3 ${arrive} ${sheet.isPlaceholderData ? "opacity-60 transition-opacity" : ""}`} aria-label={t("labels.preview")}>
                  {drawn.map((l) => (
                    <li key={`${l.entity} ${l.id} ${l.side ?? ""}`} className="max-w-full" data-label={`${l.entity} ${l.id}${l.side ? ` ${l.side}` : ""}`}>
                      {/* The label at its size on paper; a phone narrower than it shows it smaller. */}
                      <img src={picture(l.svg)} alt={l.name} className="block h-auto max-w-full border border-line-2" style={{ width: `${l.width_mm}mm` }} />
                    </li>
                  ))}
                </ul>
              )}
            </div>
          </div>
        </section>
      </div>
      {form && <PrinterForm key={form === "new" ? 0 : form.id} of={form === "new" ? undefined : form} onClose={() => setForm(null)} onSaved={(p) => change({ out: String(p.id) })} onDeleted={() => change({ out: "roll" })} />}
    </>
  );
}

type Row = { id: number; name: string; a: string; b: string };

// Chooser is the lists to choose from, one at a time: the cables by their ends, the racks by their
// rooms, the devices by their places.
function Chooser({ tab, ids, onChoose, q, onQ }: { tab: Entity; ids: Record<Entity, number[]>; onChoose: (e: Entity, list: number[]) => void; q: string; onQ: (q: string) => void }) {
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
      const out: number[] = [];
      for (let offset = 0; offset < Math.min(MOST, list.page.total); offset += PAGE) {
        const some = { ...query, limit: PAGE, offset };
        const found = tab === "cable" ? await qc.fetchQuery(ask.labelled.cables(some)) : tab === "rack" ? await qc.fetchQuery(ask.labelled.racks(some)) : await qc.fetchQuery(ask.labelled.devices(some));
        out.push(...found.items.map((x) => x.id));
      }
      return { of: tab, ids: out };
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
      {/* As high as the head of the labels beside it, with the fields of both on one line. */}
      <div className="border-b border-line px-4 pt-[15px] pb-5 sm:px-5">
        <label className="label" htmlFor="label-search">
          {t(`labels.tab.${tab}`)}
        </label>
        <div className="flex items-center gap-3">
          <div className="relative min-w-0 flex-1">
            <Search size={14} className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-ink-3" />
            <input id="label-search" className="field pl-8" placeholder={t(`labels.search.${tab}`)} value={text} onChange={(e) => setText(e.target.value)} aria-label={t(`labels.search.${tab}`)} />
          </div>
          {/* The box at the head is of the page: here all that the search leaves. */}
          {list.page.total > list.page.size && (
            <button className="btn btn-quiet" disabled={everyOne.isPending} onClick={() => everyOne.mutate()}>
              {list.page.total > MOST ? t("labels.first_found", { n: MOST }) : t("labels.all_found", { n: list.page.total })}
            </button>
          )}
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
