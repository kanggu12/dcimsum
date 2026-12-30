// The maker and the model of a device, typed freely or picked after a few letters: from the models that
// devices here are of, and then from the library that comes with dcimsum. One that is picked brings along
// what is known of it.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { api, call } from "../api/client";
import { useT } from "../i18n";
import { fromHere, fromLibrary, nameOf, whatText, type Taken } from "../lib/models";
import { useDebounced } from "./Fields";
import { DropPane } from "./DropPane";
import { composing, usePointed } from "./listKeys";
import { useListPlace } from "./listPlace";

// How many are offered at once: the most used here that match, and then those of the library.
const SHOWN = 8;

export type Offer = { key: string; label: string; hint?: ReactNode; rule?: boolean; take: () => void };

// Typed is a field with what it offers under it. The field keeps the keyboard, and Enter is the form's until
// the arrows are on a line.
export function Typed({ id, value, onChange, onLeave, offers, invalid, placeholder, min }: { id: string; value: string; onChange: (v: string) => void; onLeave?: () => void; offers: Offer[]; invalid?: boolean; placeholder?: string; min?: number }) {
  const [open, setOpen] = useState(false);
  // -1 is no line: Enter then is the form's, and what was typed stays.
  const [active, setActive] = useState(-1);
  const pointed = usePointed(setActive);
  const field = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  useEffect(() => setActive(-1), [value]);
  const up = open && offers.length > 0;
  const pos = useListPlace(up, setOpen, field, list);
  const take = (o: Offer) => {
    o.take();
    setOpen(false);
  };
  return (
    <>
      <input
        ref={field}
        id={id}
        className="field"
        placeholder={placeholder}
        value={value}
        role="combobox"
        aria-autocomplete="list"
        aria-expanded={up}
        aria-invalid={invalid || undefined}
        autoComplete="off"
        spellCheck={false}
        onChange={(e) => {
          onChange(e.target.value);
          setOpen(true);
        }}
        onFocus={() => setOpen(true)}
        onBlur={() => {
          setOpen(false);
          onLeave?.();
        }}
        onKeyDown={(e) => {
          if (!up || composing(e)) return;
          if (e.key === "ArrowDown") setActive((a) => Math.min(offers.length - 1, a + 1));
          else if (e.key === "ArrowUp") setActive((a) => Math.max(-1, a - 1));
          else if (e.key === "Enter" && active >= 0) take(offers[active]!);
          else if (e.key === "Escape") setOpen(false);
          else return;
          e.preventDefault();
          e.stopPropagation();
        }}
      />
      {up && (
        // The field keeps the keyboard. A pane keeps the width it opened with, and other rows come as one types:
        // a model with its generation needs more than half a form's width from the start.
        <DropPane ref={list} at={pos} min={min} by={field} role="listbox" lit={active} onMouseDown={(e) => e.preventDefault()}>
          {offers.map((o, i) => (
            <div key={o.key} role="option" aria-selected={i === active} data-active={i === active || undefined} className="drop-row" onMouseMove={pointed(i)} onClick={() => take(o)}>
              <span className="min-w-0 flex-auto truncate">{o.label}</span>
              {/* On a phone what is said of it gives way before its name does. */}
              {o.hint && <span className="drop-hint min-w-0 !flex-initial shrink-[1000] whitespace-nowrap">{o.hint}</span>}
            </div>
          ))}
        </DropPane>
      )}
    </>
  );
}

// useModels is the list of the models in use, which the maker's field and the model's share.
const useModels = () => useQuery({ queryKey: ["device-models"], queryFn: () => call(api.GET("/device-models")) });

const wordsOf = (s: string) => s.trim().toLowerCase().split(/\s+/).filter(Boolean);

export function ModelField({ id, value, maker = "", onChange, onTake, onLeave, invalid }: {
  id: string;
  value: string;
  // maker is what the maker's field has: with one, its models are offered before anything is typed.
  maker?: string;
  onChange: (v: string) => void;
  onTake: (m: Taken) => void;
  onLeave?: () => void;
  invalid?: boolean;
}) {
  const { t, locale } = useT();
  const models = useModels();
  // The library is asked once the typing settles: from two letters on, or with a maker.
  const typed = useDebounced(value.trim(), 150);
  const of = useDebounced(maker.trim(), 150);
  const asks = typed.length > 1 || of !== "";
  const library = useQuery({
    queryKey: ["model-library", of, typed],
    queryFn: () => call(api.GET("/device-models/library", { params: { query: { q: typed, manufacturer: of || undefined, limit: SHOWN * 2 } } })),
    enabled: asks,
    placeholderData: keepPreviousData,
    staleTime: Infinity,
  });
  // With the maker of another model still in its field, what is typed is looked for among all of them.
  const other = useQuery({
    queryKey: ["model-library", "", typed],
    queryFn: () => call(api.GET("/device-models/library", { params: { query: { q: typed, limit: SHOWN * 2 } } })),
    enabled: of !== "" && typed.length > 1 && !library.isPlaceholderData && library.data?.items.length === 0,
    staleTime: Infinity,
  });
  const offers = useMemo(() => {
    const words = wordsOf(value);
    const own = maker.trim().toLowerCase();
    // One's own first: the most used that have every word, those of the maker that was typed before others.
    const here = (models.data?.items ?? [])
      .filter((m) => words.every((w) => nameOf(m).toLowerCase().includes(w)))
      .sort((a, b) => Number(!!own && b.manufacturer.toLowerCase() === own) - Number(!!own && a.manufacturer.toLowerCase() === own))
      .slice(0, SHOWN);
    const seen = new Set(here.flatMap((m) => [nameOf(m).toLowerCase(), m.library && nameOf(m.library).toLowerCase()]));
    const listed = library.data?.items.length ? library.data.items : of ? (other.data?.items ?? []) : [];
    const more = (asks ? listed : []).filter((m) => !seen.has(nameOf(m).toLowerCase())).slice(0, Math.max(4, SHOWN - here.length));
    const list: Offer[] = [
      ...here.map((m) => {
        const what = fromHere(m);
        return { key: `h/${nameOf(m)}`, label: nameOf(m), hint: [m.devices > 0 && t("model.here", { n: m.devices }), whatText(t, locale, { ...what, power_inlets: undefined })].filter(Boolean).join(", "), take: () => onTake(what) };
      }),
      ...more.map((m) => {
        const what = fromLibrary(m);
        return { key: `l/${nameOf(m)}`, label: nameOf(m), hint: [t("model.library"), whatText(t, locale, { ...what, power_inlets: undefined })].filter(Boolean).join(", "), take: () => onTake(what) };
      }),
    ];
    // What is typed is the one there is, whole: there is nothing to offer.
    return here.length + more.length === 1 && (here[0] ?? more[0])!.model === value.trim() ? [] : list;
  }, [models.data, library.data, other.data, value, maker, of, asks, t, locale, onTake]);
  return <Typed id={id} value={value} onChange={onChange} onLeave={onLeave} offers={offers} invalid={invalid} min={440} />;
}

// MakerField is the maker: those of the models here, and then those of the library.
export function MakerField({ id, value, onChange, onLeave, invalid }: { id: string; value: string; onChange: (v: string) => void; onLeave?: () => void; invalid?: boolean }) {
  const { t } = useT();
  const models = useModels();
  const makers = useQuery({ queryKey: ["model-makers"], queryFn: () => call(api.GET("/device-models/makers")), staleTime: Infinity });
  const offers = useMemo(() => {
    const w = value.trim().toLowerCase();
    // How many devices are of each maker here, by its name as it is on record.
    const here = new Map<string, number>();
    for (const m of models.data?.items ?? []) if (m.manufacturer) here.set(m.manufacturer, (here.get(m.manufacturer) ?? 0) + m.devices);
    const fits = (s: string) => !w || s.toLowerCase().includes(w);
    // Those that begin with what is typed come first.
    const first = (a: string, b: string) => Number(b.toLowerCase().startsWith(w)) - Number(a.toLowerCase().startsWith(w));
    const own = [...here].filter(([m]) => fits(m)).sort(([a, x], [b, y]) => first(a, b) || y - x).slice(0, SHOWN);
    const seen = new Set(own.map(([m]) => m.toLowerCase()));
    const more = w ? (makers.data?.items ?? []).filter((m) => fits(m) && !seen.has(m.toLowerCase())).sort(first).slice(0, Math.max(4, SHOWN - own.length)) : [];
    if (own.length + more.length === 1 && (own[0]?.[0] ?? more[0]) === value.trim()) return [];
    return [
      ...own.map(([m, n]): Offer => ({ key: `h/${m}`, label: m, hint: n > 0 ? t("model.here", { n }) : undefined, take: () => onChange(m) })),
      ...more.map((m): Offer => ({ key: `l/${m}`, label: m, hint: t("model.library"), take: () => onChange(m) })),
    ];
  }, [models.data, makers.data, value, t, onChange]);
  return <Typed id={id} value={value} onChange={onChange} onLeave={onLeave} offers={offers} invalid={invalid} />;
}

// LibraryField looks a model up in the library alone, and gives the one that is picked.
export function LibraryField({ id, value, maker, onPick, onClear, invalid }: { id: string; value: string; maker: string; onPick: (maker: string, model: string) => void; onClear: () => void; invalid?: boolean }) {
  const { t, locale } = useT();
  const [text, setText] = useState(value);
  useEffect(() => setText(value), [value]);
  const typed = useDebounced(text.trim(), 150);
  // A search over the picked one's name would offer that one alone.
  const asks = text !== value && typed.length > 1;
  const library = useQuery({
    queryKey: ["model-library", "", typed],
    queryFn: () => call(api.GET("/device-models/library", { params: { query: { q: typed, limit: SHOWN } } })),
    enabled: asks,
    placeholderData: keepPreviousData,
    staleTime: Infinity,
  });
  // Before anything is typed, the models of the same maker that the name may be of.
  const near = useQuery({ queryKey: ["model-library", maker, ""], queryFn: () => call(api.GET("/device-models/library", { params: { query: { manufacturer: maker, limit: SHOWN } } })), enabled: !!maker, staleTime: Infinity });
  const offers = (asks ? (library.data?.items ?? []) : text === "" ? (near.data?.items ?? []) : []).map((m): Offer => ({ key: nameOf(m), label: nameOf(m), hint: whatText(t, locale, { ...fromLibrary(m), power_inlets: undefined }), take: () => onPick(m.manufacturer, m.model) }));
  return (
    <Typed
      id={id}
      value={text}
      onChange={(v) => {
        setText(v);
        if (!v.trim() && value) onClear();
      }}
      // What is no model of the library goes back to the one there was.
      onLeave={() => setText(value)}
      offers={offers}
      invalid={invalid}
      placeholder={t("models.library.find")}
      min={440}
    />
  );
}
