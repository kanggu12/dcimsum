// The custom fields of a device or a rack on the pages: how a value stands in a list or a pane, and what it is typed in
// with. Where no field is defined nothing of this is drawn anywhere.
import { useQuery } from "@tanstack/react-query";
import { ExternalLink } from "lucide-react";
import { Fragment, useRef, type ReactNode } from "react";
import { ask } from "../api/ask";
import { useT } from "../i18n";
import { isLink, ofTarget, sayValue, shortLink, type CustomField, type Target, type Values } from "../lib/custom";
import { plain } from "../lib/markdown";
import { DateField } from "./Calendar";
import { Combo, Field } from "./Fields";
import { NumberIn } from "./NumberIn";
import { Write } from "./Write";
import { Prose } from "./Prose";

// useCustomFields are the fields that devices, or racks, have, in their order. known is whether that was read yet.
export function useCustomFields(target: Target): { fields: CustomField[]; known: boolean } {
  const all = useQuery(ask.fields());
  return { fields: ofTarget(all.data?.items, target), known: !!all.data };
}

// useFieldNames gives the name of a custom field by its key, for what names one with something before it, as fields.KEY of
// a refusal and field.KEY of a sheet's column. Nothing for a field that is not there, and for what is no custom one.
export function useFieldNames(): (name: string) => string | undefined {
  const of = useFieldOf();
  return (name) => of(name)?.name;
}

// useFieldOf is the same for the field itself.
export function useFieldOf(): (name: string) => CustomField | undefined {
  const all = useQuery(ask.fields()).data?.items;
  return (name) => {
    const key = name.match(/^(?:record\.)?fields?\.(.+)$/)?.[1];
    return key ? all?.find((f) => f.key === key) : undefined;
  };
}

// CustomValue is a value as it stands on a page: an address is a way to it, everything else is what it says.
export function CustomValue({ f, v, short }: { f: CustomField; v: unknown; short?: boolean }): ReactNode {
  const { t, locale } = useT();
  const text = sayValue(t, locale, f, v);
  if (!text) return null;
  if (f.kind === "link" && isLink(text))
    return (
      <a href={text} target="_blank" rel="noreferrer noopener" title={text} className="inline-flex max-w-full items-baseline gap-1 text-accent hover:underline" onClick={(e) => e.stopPropagation()}>
        <span className="truncate">{shortLink(text)}</span>
        <ExternalLink size={12} className="flex-none self-center" />
      </a>
    );
  if (f.kind === "date" || f.kind === "number") return <span className={f.kind === "date" ? "mono" : "tabular-nums"}>{text}</span>;
  // Its lines as they were typed, where there is room for them.
  const rich = f.kind === "text" && (text.length > 60 || text.includes("\n"));
  if (rich && !short) return <Prose text={text} />;
  const line = rich ? plain(text) : text;
  return <span className={short ? "" : "break-words whitespace-pre-line"} title={short && line.length > 24 ? line : undefined}>{line}</span>;
}

// CustomControl is what a value is typed or picked in, by the kind of its field. lines is for a text of several.
export function CustomControl({ id, f, value, onChange, invalid, lines }: { id?: string; f: CustomField; value: unknown; onChange: (v: string | number | boolean | null) => void; invalid?: boolean; lines?: boolean }) {
  const { t } = useT();
  const none = { value: "", label: t("custom.none") };
  switch (f.kind) {
    case "number":
      return <NumberIn id={id} unit={f.unit} step="any" value={typeof value === "number" ? value : null} onChange={onChange} invalid={invalid} />;
    case "date":
      return <DateField id={id} value={typeof value === "string" ? value : ""} onChange={(v) => onChange(v || null)} invalid={invalid} />;
    case "choice":
      return <Combo id={id} value={typeof value === "string" ? value : ""} onChange={(v) => onChange(v || null)} options={[none, ...(f.choices ?? []).map((c) => ({ value: c, label: c }))]} invalid={invalid} />;
    case "boolean":
      return <Combo id={id} value={typeof value === "boolean" ? String(value) : ""} onChange={(v) => onChange(v === "" ? null : v === "true")} options={[none, { value: "true", label: t("yes") }, { value: "false", label: t("no") }]} invalid={invalid} />;
  }
  const text = typeof value === "string" ? value : "";
  if (lines) return <Write id={id} max={2000} value={text} onChange={(v) => onChange(v || null)} invalid={invalid} />;
  return <input id={id} className={`field ${f.kind === "link" ? "mono" : ""}`} maxLength={2000} spellCheck={f.kind === "link" ? false : undefined} placeholder={f.kind === "link" ? "https://" : undefined} value={text} onChange={(e) => onChange(e.target.value || null)} aria-invalid={invalid} />;
}

// customWords are the words for a value that the server refused, by the name it has for the field.
export function customWords(t: (k: string) => string, fields: CustomField[], field: string, code: string): string | undefined {
  if (!field.startsWith("fields.")) return undefined;
  if (code === "not_found") return t("custom.error.gone");
  const f = fields.find((x) => `fields.${x.key}` === field);
  return f && t({ number: "custom.error.number", date: "life.error.day", choice: "custom.error.choice", link: "custom.error.link" }[f.kind as string] ?? "custom.error.text");
}

// CustomInputs are the fields of a form, each as it is filled in: two beside each other, and one with much text in it
// from side to side. fe gives the words for one that the server refused.
export function CustomInputs({ fields, values, onChange, fe }: { fields: CustomField[]; values: Values; onChange: (v: Values) => void; fe: (field: string) => string | undefined }) {
  // Which are wide is settled by what the form opened with: a field that grew while somebody typed in it would move
  // everything under it.
  const start = useRef(values).current;
  const long = (f: CustomField, n: number) => {
    const v = start[f.key];
    return typeof v === "string" && (v.length > n || v.includes("\n"));
  };
  return fields.map((f) => {
    const v = values[f.key];
    // A day or an address that is half typed is said once its field is left, by the browser's own focus.
    const wrong = fe(`fields.${f.key}`);
    const wide = long(f, 28);
    return (
      <Field key={f.key} label={f.name} hint={f.description || undefined} error={wrong} className={wide ? "col-span-2" : "min-w-0"}>
        {(id) => <CustomControl id={id} f={f} value={v} lines={f.kind === "text" && long(f, 60)} invalid={!!wrong || undefined} onChange={(x) => onChange({ ...values, [f.key]: x })} />}
      </Field>
    );
  });
}

// CustomRows are the values of a thing as names and values of a pane, those that are filled in.
function CustomRows({ target, values }: { target: Target; values?: Values }) {
  const { fields } = useCustomFields(target);
  return fields
    .filter((f) => values?.[f.key] !== null && values?.[f.key] !== undefined)
    .map((f) => (
      <Fragment key={f.key}>
        <dt className="break-words text-ink-3">{f.name}</dt>
        <dd className="min-w-0 break-words">
          <CustomValue f={f} v={values![f.key]} />
        </dd>
      </Fragment>
    ));
}

// CustomMore are those rows as a part of their own under what a pane has already, with the line between them that className
// brings: twenty of them among the facts that every device has would hide those.
export function CustomMore({ target, values, className }: { target: Target; values?: Values; className: string }) {
  const { fields } = useCustomFields(target);
  if (!fields.some((f) => values?.[f.key] !== null && values?.[f.key] !== undefined)) return null;
  return (
    <dl className={className}>
      <CustomRows target={target} values={values} />
    </dl>
  );
}

// CustomPane is the same as a pane of its own, where a page has none that says what is on record; nothing while nothing
// is filled in.
export function CustomPane({ target, values, className = "" }: { target: Target; values?: Values; className?: string }) {
  const { t } = useT();
  const { fields } = useCustomFields(target);
  if (!fields.some((f) => values?.[f.key] !== null && values?.[f.key] !== undefined)) return null;
  return (
    <section className={`panel @container ${className}`}>
      <div className="pane-head">
        <h2>{t("custom.section")}</h2>
      </div>
      <CustomMore target={target} values={values} className="grid grid-cols-[136px_minmax(0,1fr)] items-baseline gap-x-4 gap-y-2.5 border-t border-line px-4 py-4 sm:px-5 @min-[640px]:grid-cols-[repeat(2,136px_minmax(0,1fr))] @min-[1100px]:grid-cols-[repeat(3,136px_minmax(0,1fr))]" />
    </section>
  );
}
