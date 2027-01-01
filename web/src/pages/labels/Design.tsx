// What stands on a label, in a sheet: its lines, its codes and its logo on one side, and on the other the label itself, drawn
// anew with every letter, at the size it says.
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowDown, ArrowUp, Bold, ImagePlus, Plus, Trash2, X } from "lucide-react";
import { useRef, useState } from "react";
import { api, ApiError, call, ifMatch, type S } from "../../api/client";
import { useProblemText } from "../../components/Bits";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Combo, Field, Segmented, Toggle, useDebounced } from "../../components/Fields";
import { useToast } from "../../components/Layer";
import { MoreMenu } from "../../components/MoreMenu";
import { useT } from "../../i18n";
import { at } from "../../lib/base";
import { base64, pictureTypes } from "../../lib/file";
import { shrink } from "../../lib/shrink";
import { picture } from "../../lib/zpl";
import { fits, presets, SizeFields } from "./Size";
import { useFieldName, Words } from "./Words";

export type Template = S["LabelTemplate"];
export type Entity = "cable" | "rack" | "device";
type Line = { key: number; text: string; size: NonNullable<S["LabelLine"]["size"]>; bold: boolean };
type Form = Omit<S["LabelTemplateInput"], "lines"> & { lines: Line[] };

const sizes = ["small", "normal", "large", "huge"] as const;
// The codes that most labels have; anything else is typed.
const codes: Record<"qr" | "barcode", Record<Entity, string[]>> = {
  qr: { device: ["page", "asset_tag", "serial", "name"], rack: ["page", "name"], cable: ["page", "name"] },
  barcode: { device: ["asset_tag", "serial", "name"], rack: ["name"], cable: ["name"] },
};

let keys = 0;
const shape = (x: S["LabelTemplateInput"]): Form => ({
  name: x.name,
  entity: x.entity,
  width_mm: x.width_mm,
  height_mm: x.height_mm,
  qr: x.qr ?? "",
  qr_side: x.qr_side,
  barcode: x.barcode ?? "",
  logo: x.logo ?? "",
  logo_side: x.logo_side,
  align: x.align,
  font: x.font,
  border: !!x.border,
  repeat: x.repeat,
  standard: !!x.standard,
  lines: x.lines.map((l) => ({ key: ++keys, text: l.text, size: l.size ?? "normal", bold: !!l.bold })),
});
const inputOf = (f: Form): S["LabelTemplateInput"] => ({ ...f, name: f.name.trim(), lines: f.lines.filter((l) => l.text.trim()).map(({ text, size, bold }) => ({ text, size, bold })) });
// What is compared is what would be sent: the lines' own numbers are the form's alone.
const same = (a: Form, b: Form) => JSON.stringify(inputOf(a)) === JSON.stringify(inputOf(b));

// Thing is one that is chosen on the page, to see the design with.
export type Thing = { id: number; name: string };

export function Design({ of, from, things, onClose, onSaved, onDelete }: { of?: Template; from: S["LabelTemplateInput"]; things: Thing[]; onClose: () => void; onSaved: (x: Template) => void; onDelete?: () => void }) {
  const { t, locale } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const problem = useProblemText();
  const called = useFieldName();
  const [start] = useState(() => shape(from));
  const [f, setF] = useState(start);
  const [size, setSize] = useState(presets.some(([w, h]) => w === start.width_mm && h === start.height_mm) ? "" : "other");
  const [other, setOther] = useState<Partial<Record<"qr" | "barcode", boolean>>>({});
  const set = (v: Partial<Form>) => setF((x) => ({ ...x, ...v }));
  const entity = f.entity;
  const all = useQuery({ queryKey: ["label-fields", locale], queryFn: () => call(api.GET("/label-fields", { params: { query: { lang: locale } } })) });
  const fields = (all.data?.items ?? []).filter((x) => x.entity === entity);
  const line = (key: number, v: Partial<Line>) => setF((x) => ({ ...x, lines: x.lines.map((l) => (l.key === key ? { ...l, ...v } : l)) }));
  const move = (i: number, by: number) =>
    setF((x) => {
      const lines = [...x.lines];
      [lines[i], lines[i + by]] = [lines[i + by]!, lines[i]!];
      return { ...x, lines };
    });
  const state = useSave({
    version: of?.version,
    form: { start, value: f, set: setF, from: (x: Template) => shape(x) },
    run: (version, f) => {
      const body = inputOf(f);
      return of ? call(api.PUT("/label-templates/{id}", { params: { path: { id: of.id } }, body, headers: ifMatch(version) })) : call(api.POST("/label-templates", { body }));
    },
    done: (x) => {
      toast(t(of ? "labels.template.saved" : "labels.template.made", { name: x.name }));
      qc.invalidateQueries({ queryKey: ["label-templates"] });
      qc.invalidateQueries({ queryKey: ["labels"] });
      onClose();
      onSaved(x);
    },
    words: (field, code) => (field === "name" && code === "taken" ? t("labels.template.taken") : undefined),
  });

  // The label as it is now: of something that is made up, or of one that is chosen on the page.
  const [thing, setThing] = useState(0);
  const sized = fits(f.width_mm ?? NaN) && fits(f.height_mm ?? NaN);
  const drawn = useDrawn(inputOf(f), thing, sized);
  // What is wrong with a line is said at it: by the save, and before that by the drawing.
  const said = (field: string) => state.fe(field) ?? (drawn.error instanceof ApiError && drawn.error.field(`design.${field}`) ? t("labels.error.field") : undefined);

  const file = useRef<HTMLInputElement>(null);
  const [sending, setSending] = useState(false);
  const logo = async (x?: File) => {
    if (!x) return;
    setSending(true);
    try {
      const small = await shrink(x).catch(() => null);
      if (!small) toast(t("photos.unreadable", { name: x.name }), "bad");
      else set({ logo: (await call(api.POST("/pictures", { body: { file: await base64(small) } }))).src });
    } catch (e) {
      toast(t("photos.failed", { name: x.name, why: problem(e) }), "bad");
    }
    setSending(false);
  };
  const side = (k: "qr_side" | "logo_side") => (
    <Segmented
      value={f[k] ?? "left"}
      onChange={(v) => set({ [k]: v })}
      label={t("labels.side")}
      options={[
        { value: "left", label: t("labels.side.left") },
        { value: "right", label: t("labels.side.right") },
      ]}
    />
  );
  const code = (k: "qr" | "barcode") => {
    const offered = codes[k][entity].map((x) => `{${x}}`);
    const typed = other[k] || (f[k] !== "" && !offered.includes(f[k]!));
    return (
      <>
        <Field label={t(`labels.${k}`)} className={f[k] && k === "qr" ? "max-sm:col-span-2" : "col-span-2"}>
          {(id) => (
            <Combo
              id={id}
              value={typed ? "other" : (f[k] ?? "")}
              onChange={(v) => {
                setOther((o) => ({ ...o, [k]: v === "other" }));
                if (v !== "other") set({ [k]: v });
                else if (!f[k]) set({ [k]: offered[0] });
              }}
              options={[{ value: "", label: t("labels.code.none") }, ...offered.map((v) => ({ value: v, label: v === "{page}" ? t("labels.code.page") : called({ entity, field: v.slice(1, -1) }) })), { value: "other", label: t("labels.code.other"), rule: true }]}
            />
          )}
        </Field>
        {k === "qr" && f.qr && (
          <Field label={t("labels.side")} className="max-sm:col-span-2">
            {() => side("qr_side")}
          </Field>
        )}
        {typed && (
          <Field label={t("labels.code.text")} error={said(k)} className="col-span-2">
            {(id) => <Words id={id} value={f[k] ?? ""} onChange={(v) => set({ [k]: v })} fields={fields} invalid={!!said(k)} />}
          </Field>
        )}
      </>
    );
  };
  return (
    <EditSheet
      title={of ? of.name : t(`labels.template.new.${entity}`)}
      onClose={onClose}
      dirty={!same(f, start)}
      state={state}
      canSave={f.name.trim() !== "" && sized}
      creating={!of}
      width={940}
      footerStart={
        onDelete && (
          <button className="btn btn-quiet btn-danger" onClick={onDelete}>
            <Trash2 size={14} /> {t("action.delete")}
          </button>
        )
      }
    >
      <div className="label-design">
        <div className="min-w-0">
          <FormSection>
            <Field label={t("labels.template.name")} error={state.fe("name")} className="max-sm:col-span-2">
              {(id) => <input id={id} className="field" autoFocus={!of} autoComplete="off" maxLength={100} value={f.name} onChange={(e) => set({ name: e.target.value })} aria-invalid={!!state.fe("name")} />}
            </Field>
            <Field label={t("labels.size")} error={state.fe("width_mm")} className="max-sm:col-span-2">
              {(id) => (
                <Combo
                  id={id}
                  value={size || `${f.width_mm}x${f.height_mm}`}
                  onChange={(v) => {
                    if (v === "other") return setSize("other");
                    const [w, h] = v.split("x").map(Number) as [number, number];
                    setSize("");
                    set({ width_mm: w, height_mm: h });
                  }}
                  options={[...presets.map(([w, h]) => ({ value: `${w}x${h}`, label: `${w} x ${h} mm` })), { value: "other", label: t("labels.size.other") }]}
                />
              )}
            </Field>
            {size === "other" && <SizeFields w={f.width_mm ?? NaN} h={f.height_mm ?? NaN} onChange={(v) => set({ ...(v.w !== undefined && { width_mm: v.w }), ...(v.h !== undefined && { height_mm: v.h }) })} />}
          </FormSection>
          <FormSection title={t("labels.lines")}>
            <ul className="col-span-2 flex flex-col gap-2.5">
              {f.lines.map((l, i) => {
                // The lines that are empty are not sent: the server counts without them.
                const nr = f.lines.slice(0, i).filter((x) => x.text.trim()).length;
                const wrong = l.text.trim() ? said(`lines[${nr}].text`) : undefined;
                return (
                  <li key={l.key}>
                    <div className="label-line">
                      <Words value={l.text} onChange={(text) => line(l.key, { text })} fields={fields} label={t("labels.line", { n: i + 1 })} invalid={!!wrong} autoFocus={l.key === keys && i > 0 && !l.text} />
                      <Combo value={l.size} onChange={(v) => line(l.key, { size: v })} label={t("labels.line.size")} options={sizes.map((v) => ({ value: v, label: t(`labels.line.size.${v}`) }))} />
                      <button type="button" className="btn btn-pick btn-icon" aria-pressed={l.bold} aria-label={t("labels.line.bold")} title={t("labels.line.bold")} onClick={() => line(l.key, { bold: !l.bold })}>
                        <Bold size={14} />
                      </button>
                      <MoreMenu
                        label={t("labels.line.more", { n: i + 1 })}
                        bare
                        className="btn-icon"
                        actions={[
                          { label: t("labels.line.up"), icon: ArrowUp, run: () => move(i, -1), disabled: i === 0 },
                          { label: t("labels.line.down"), icon: ArrowDown, run: () => move(i, 1), disabled: i === f.lines.length - 1 },
                          { label: t("action.delete"), icon: Trash2, run: () => set({ lines: f.lines.filter((x) => x.key !== l.key) }), rule: true },
                        ]}
                      />
                    </div>
                    {wrong && <div className="error-text">{wrong}</div>}
                  </li>
                );
              })}
              {f.lines.length < 12 && (
                <li>
                  <button type="button" className="btn btn-sm" onClick={() => set({ lines: [...f.lines, { key: ++keys, text: "", size: "normal", bold: false }] })}>
                    <Plus size={14} /> {t("labels.line.add")}
                  </button>
                </li>
              )}
            </ul>
          </FormSection>
          <FormSection title={t("labels.marks")}>
            {code("qr")}
            {code("barcode")}
            <Field label={t("labels.logo")} className={f.logo ? "max-sm:col-span-2" : "col-span-2"}>
              {(id) => (
                <div className="flex items-center gap-2.5">
                  {f.logo && <img src={at(`/api/v1${f.logo}?small=true`)} alt="" className="label-logo" />}
                  <button id={id} type="button" className="btn" disabled={sending} onClick={() => file.current?.click()}>
                    <ImagePlus size={14} /> {t(f.logo ? "labels.logo.change" : "labels.logo.add")}
                  </button>
                  {f.logo && (
                    <button type="button" className="btn btn-quiet btn-icon" aria-label={t("labels.logo.remove")} title={t("labels.logo.remove")} onClick={() => set({ logo: "" })}>
                      <X size={14} />
                    </button>
                  )}
                  <input ref={file} type="file" hidden accept={pictureTypes.join(",")} onChange={(e) => (logo(e.target.files?.[0]), (e.target.value = ""))} />
                </div>
              )}
            </Field>
            {f.logo && (
              <Field label={t("labels.side")} className="max-sm:col-span-2">
                {() => side("logo_side")}
              </Field>
            )}
          </FormSection>
          <FormSection title={t("labels.look")}>
            <Field label={t("labels.align")} className="max-sm:col-span-2">
              {() => (
                <Segmented
                  columns={96}
                  value={f.align ?? "left"}
                  onChange={(v) => set({ align: v })}
                  label={t("labels.align")}
                  options={[
                    { value: "left", label: t("labels.align.left") },
                    { value: "center", label: t("labels.align.center") },
                  ]}
                />
              )}
            </Field>
            <Field label={t("labels.font")} className="max-sm:col-span-2">
              {() => (
                <Segmented
                  columns={96}
                  value={f.font ?? "sans"}
                  onChange={(v) => set({ font: v })}
                  label={t("labels.font")}
                  options={[
                    { value: "sans", label: t("labels.font.sans") },
                    { value: "mono", label: <span className="mono">{t("labels.font.mono")}</span> },
                  ]}
                />
              )}
            </Field>
            {entity === "cable" && (
              <Field label={t("labels.repeat")} className="col-span-2">
                {() => <Segmented value={String(f.repeat ?? 1)} onChange={(v) => set({ repeat: Number(v) })} label={t("labels.repeat")} options={[1, 2, 3, 4, 5, 6].map((n) => ({ value: String(n), label: t(n === 1 ? "labels.repeat.once" : "labels.repeat.times", { n }) }))} />}
              </Field>
            )}
            <div className="col-span-2 flex flex-wrap gap-x-8 gap-y-3">
              <Toggle checked={!!f.border} onChange={(v) => set({ border: v })} label={t("labels.border")} />
              <Toggle checked={!!f.standard} onChange={(v) => set({ standard: v })} label={t("labels.standard.use")} />
            </div>
          </FormSection>
        </div>
        <div className="label-seen">
          <Seen label={drawn.data?.items[0]} w={f.width_mm ?? 50} h={f.height_mm ?? 25} waiting={drawn.isPlaceholderData} />
          {things.length > 0 && (
            <Field label={t("labels.seen_with")}>
              {(id) => <Combo id={id} value={thing} onChange={setThing} options={[{ value: 0, label: t("labels.seen_with.sample") }, ...things.slice(0, 50).map((x) => ({ value: x.id, label: x.name }))]} />}
            </Field>
          )}
        </div>
      </div>
    </EditSheet>
  );
}

// useDrawn draws a design that is not kept, a moment after the last change of it.
function useDrawn(design: S["LabelTemplateInput"], thing: number, enabled: boolean) {
  const { locale } = useT();
  const { name: _name, standard: _standard, ...now } = design;
  const asked = useDebounced(JSON.stringify(now), 120);
  return useQuery({
    queryKey: ["labels", "try", asked, thing, locale],
    queryFn: () => call(api.POST("/labels/try", { body: { design: JSON.parse(asked), ids: thing ? [thing] : undefined, base: window.location.origin + at(""), lang: locale } })),
    enabled,
    placeholderData: keepPreviousData,
    retry: false,
    gcTime: 10_000,
  });
}

// Seen is the label as it will be, with its width and its height beside it, as a drawing has them.
function Seen({ label, w, h, waiting }: { label?: S["Label"]; w: number; h: number; waiting: boolean }) {
  const { t } = useT();
  const left = [...(label?.left_out ?? []).map((x) => t(`labels.left_out.${x}`)), ...(label?.tight ?? []).slice(0, 1).map((line) => t("labels.tight.design", { line }))];
  return (
    <div>
      <figure className="label-drawn" style={{ "--ratio": w / h } as React.CSSProperties} aria-label={t("labels.preview")}>
        <span className="label-dim label-dim-h">
          <span>{h} mm</span>
        </span>
        {label ? <img src={picture(label.svg)} alt={label.lines.join(", ")} data-waiting={waiting || undefined} /> : <span className="label-blank" />}
        <span className="label-dim label-dim-w">
          <span>{w} mm</span>
        </span>
      </figure>
      {/* A part that there is no room for is not on the label, and nobody would look for it. */}
      {left.length > 0 && (
        <p className="error-text mt-3" role="status">
          {left.join(" ")}
        </p>
      )}
    </div>
  );
}
