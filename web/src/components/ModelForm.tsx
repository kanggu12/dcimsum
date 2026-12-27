// What a model is like, entered once for all its devices: how high, how deep and how heavy one is, what it
// draws, until when it is sold and supported, and its ports. Beside each field stands what the library and
// the devices of the model have, which goes for it while the field is empty.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Trash2 } from "lucide-react";
import { useMemo, useState, type ReactNode } from "react";
import { Link, useNavigate } from "react-router";
import { api, call, ifMatch, type S } from "../api/client";
import { useT } from "../i18n";
import { numberText } from "../lib/facts";
import { kinds } from "../lib/kinds";
import { nameOf, toFill, type ModelRow } from "../lib/models";
import { kgText } from "../lib/weight";
import { withCode } from "./Code";
import { ErrorNote } from "./Bits";
import { EditSheet, FormSection, useSave } from "./EditSheet";
import { DateField } from "./Calendar";
import { Combo, Field, Segmented, useDebounced } from "./Fields";
import { KindIcon } from "./KindIcon";
import { Confirm, Sheet, useToast } from "./Layer";
import { LibraryField, MakerField, ModelField } from "./ModelField";
import { PortList, PortsEditor, type Line } from "./ModelPorts";
import { SkText } from "./Skeleton";
import { ModelFace } from "./ModelFace";

const airs = ["front-to-rear", "rear-to-front", "left-to-right", "right-to-left", "side-to-rear", "rear-to-side", "bottom-to-top", "top-to-bottom", "passive", "mixed"] as const;

// What a page that shows models or their dates reads again once one changes.
export const modelKeys = ["device-models", "model-facts", "devices", "device", "issues", "overview", "warranties"];

// sameModel finds a model of the list by its maker and its name, in any case, as the server does.
export const sameModel = (list: readonly ModelRow[] | undefined, maker: string, model: string) =>
  list?.find((m) => m.model.toLowerCase() === model.toLowerCase() && m.manufacturer.toLowerCase() === maker.toLowerCase());

// fillPath is the list of models with the devices of one offered what they lack.
export const fillPath = (m: { manufacturer: string; model: string }) => `/models?${new URLSearchParams({ q: m.model, fill: `${m.manufacturer}\n${m.model}` })}`;

type In = {
  manufacturer: string;
  model: string;
  kind: string;
  part_number: string;
  height_u: number | null;
  full_depth: boolean | null;
  weight_kg: number | null;
  max_watts: number | null;
  power_inlets: number | null;
  airflow: string;
  ports: Line[];
  library_manufacturer: string;
  library_model: string;
  end_of_sale: string;
  end_of_support: string;
};

const shapeOf = (own: Partial<S["ModelSpec"]> | undefined, m: { manufacturer?: string; model?: string; end_of_sale?: string | null; end_of_support?: string | null }): In => ({
  manufacturer: m.manufacturer ?? "",
  model: m.model ?? "",
  kind: own?.kind ?? "",
  part_number: own?.part_number ?? "",
  height_u: own?.height_u ?? null,
  full_depth: own?.full_depth ?? null,
  weight_kg: own?.weight_kg ?? null,
  max_watts: own?.max_watts ?? null,
  power_inlets: own?.power_inlets ?? null,
  airflow: own?.airflow ?? "",
  ports: own?.ports ?? [],
  library_manufacturer: own?.library_manufacturer ?? "",
  library_model: own?.library_model ?? "",
  end_of_sale: m.end_of_sale ?? "",
  end_of_support: m.end_of_support ?? "",
});

// bodyOf is the form as the server takes it: what was left empty is not entered.
const bodyOf = (f: In): S["DeviceModelInput"] => ({
  manufacturer: f.manufacturer.trim(),
  model: f.model.trim(),
  kind: (f.kind || undefined) as S["DeviceModelInput"]["kind"],
  part_number: f.part_number.trim() || undefined,
  height_u: f.height_u,
  full_depth: f.full_depth,
  weight_kg: f.weight_kg || null,
  max_watts: f.max_watts || null,
  power_inlets: f.power_inlets || null,
  airflow: (f.airflow || undefined) as S["DeviceModelInput"]["airflow"],
  ports: f.ports.filter((p) => p.names.trim()),
  library_manufacturer: f.library_manufacturer || undefined,
  library_model: f.library_model || undefined,
  end_of_sale: f.end_of_sale || null,
  end_of_support: f.end_of_support || null,
});
const says = (b: S["DeviceModelInput"]) => Object.entries(b).some(([k, v]) => k !== "manufacturer" && k !== "model" && v != null && (!Array.isArray(v) || v.length > 0));

// ModelSheet is a model by its maker and its name, or a new one without them. A viewer reads it.
export function ModelSheet({ maker = "", model = "", operator, onClose }: { maker?: string; model?: string; operator: boolean; onClose: () => void }) {
  const list = useQuery({ queryKey: ["device-models"], queryFn: () => call(api.GET("/device-models")) });
  const row = sameModel(list.data?.items, maker, model);
  // The form starts from what is entered, and so waits for it.
  if (model && !list.data) {
    return (
      <Sheet title={nameOf({ manufacturer: maker, model })} onClose={onClose} width={600}>
        {list.error ? <ErrorNote error={list.error} retry={() => list.refetch()} /> : <SkText w={240} />}
      </Sheet>
    );
  }
  return operator ? <Form row={row} maker={maker} model={model} list={list.data?.items} onClose={onClose} /> : <Read maker={maker} model={model} row={row} onClose={onClose} />;
}

// useKnown is what is known of the model as it stands typed.
function useKnown(maker: string, model: string) {
  const of = useDebounced(maker.trim(), 250);
  const name = useDebounced(model.trim(), 250);
  return useQuery({ queryKey: ["model-facts", of, name], queryFn: () => call(api.GET("/device-models/facts", { params: { query: { manufacturer: of || undefined, model: name } } })), enabled: name !== "" }).data;
}

// OfDevices says how many devices are of a model, with the way to them.
function OfDevices({ n, model }: { n: number; model: string }) {
  const { t } = useT();
  if (!n) return <>{t("models.edit.for_none")}</>;
  return (
    <Link to={`/devices?${new URLSearchParams({ q: model })}`} className="hover:text-ink hover:underline">
      {t("models.edit.for", { n })}
    </Link>
  );
}

function Form({ row, maker, model, list, onClose }: { row?: ModelRow; maker: string; model: string; list?: readonly ModelRow[]; onClose: () => void }) {
  const { t, locale } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  // The word after a save leads on when it is pressed, by when the sheet is gone.
  const nav = useNavigate();
  const adding = !model;
  const [start, setStart] = useState<In>(() => shapeOf(row?.own, row ?? { manufacturer: maker, model }));
  const [f, setF] = useState<In>(start);
  const [deleting, setDeleting] = useState(false);
  const set = <K extends keyof In>(k: K, v: In[K]) => setF((x) => ({ ...x, [k]: v }));
  const known = useKnown(f.manufacturer, f.model);
  // The model of the library that was picked in the form goes before the one that is stored.
  const picked = useQuery({
    queryKey: ["model-facts", f.library_manufacturer, f.library_model],
    queryFn: () => call(api.GET("/device-models/facts", { params: { query: { manufacturer: f.library_manufacturer, model: f.library_model } } })),
    enabled: f.library_model !== "",
  }).data;
  const found = f.library_model ? picked : known;
  const lib = found?.library;
  const libPorts = found && found.from.ports !== "own" ? found.ports : [];
  // One that is in the list already is changed there, not added again.
  const twice = adding && !!sameModel(list, f.manufacturer.trim(), f.model.trim())?.id;
  const state = useSave({
    version: row?.version || undefined,
    form: { start, value: f, set: setF, from: ((c: S["StoredModel"]) => shapeOf(c, c)) as (p: never) => In, of: [["library_manufacturer", "library_model"]] },
    run: async (version, f) => {
      const body = bodyOf(f);
      const id = row?.id ?? sameModel(list, body.manufacturer, body.model)?.id ?? 0;
      if (!id) return void (await call(api.POST("/device-models", { body })));
      // With all of it taken away there is nothing to keep of the model.
      if (!says(body)) return void (await call(api.DELETE("/device-models/{id}", { params: { path: { id } }, headers: ifMatch(version) })));
      return void (await call(api.PUT("/device-models/{id}", { params: { path: { id } }, body, headers: ifMatch(version) })));
    },
    done: async () => {
      const name = nameOf({ manufacturer: f.manufacturer.trim(), model: f.model.trim() });
      setStart(f);
      onClose();
      for (const k of modelKeys) void qc.invalidateQueries({ queryKey: [k] });
      // What its devices lack of it now is offered, and looked at before anything goes in.
      const now = sameModel((await qc.fetchQuery({ queryKey: ["device-models"], queryFn: () => call(api.GET("/device-models")) }).catch(() => undefined))?.items, f.manufacturer.trim(), f.model.trim());
      const n = now ? toFill(now) : 0;
      toast(t(adding ? "models.created" : "models.saved", { model: name }), "ok", now && n > 0 ? { action: { label: t("models.saved.fill", { n: Math.min(n, now.devices || n) }), run: () => void nav(fillPath(now)) } } : undefined);
    },
    words: (field, code) => {
      if ((field === "model" || field === "manufacturer") && code === "taken") return t("models.error.taken");
      if (field.startsWith("ports[")) return t(code === "taken" ? "models.error.ports_twice" : "models.error.ports");
      if (field === "library_model") return t("models.error.library");
      if (field === "end_of_sale" || field === "end_of_support") return t("life.error.day");
      if (field === "height_u") return t("field.range", { min: 0, max: 100 });
      if (field === "weight_kg") return t("device.error.weight");
      if (field === "max_watts") return t("models.error.watts");
      if (field === "power_inlets") return t("models.error.inlets");
      return undefined;
    },
  });
  const fe = state.fe;
  const num = (k: "height_u" | "weight_kg" | "max_watts" | "power_inlets") => (e: React.ChangeEvent<HTMLInputElement>) => set(k, e.target.value === "" ? null : Number(e.target.value));
  // What stands under a field while it is empty: what the library has, or else the devices of the model.
  const hint = (own: unknown, library: ReactNode, field: string, devices?: ReactNode) => {
    if (own !== null && own !== "") return undefined;
    if (known?.from[field] === "devices" && devices) return t("models.from.devices", { value: String(devices) });
    return library ? t("models.from.library", { value: String(library) }) : undefined;
  };
  const n0 = (v: number | null | undefined, unit: string) => (v == null ? undefined : `${numberText(locale, v, 0)} ${unit}`.trim());
  const kg = (v: number | null | undefined) => (v == null ? undefined : `${kgText(locale, v, 2)} kg`);
  const watts = [hint(f.max_watts, n0(lib?.max_watts, "W"), "max_watts"), known?.seen_watts != null && t("models.seen", { value: n0(known.seen_watts, "W")! })].filter(Boolean).join(", ");
  const dirty = JSON.stringify(f) !== JSON.stringify(start);
  const name = nameOf(f);
  const errorsAt = useMemo(() => (i: number) => fe(`ports[${i}].names`), [fe]);
  return (
    <EditSheet
      title={adding ? t("models.add") : name}
      subtitle={adding ? undefined : <OfDevices n={row?.devices ?? 0} model={model} />}
      width={600}
      onClose={onClose}
      dirty={dirty}
      state={state}
      creating={adding}
      canSave={f.model.trim() !== "" && !twice && dirty && (says(bodyOf(f)) || !!row?.id)}
      footerStart={
        !!row?.id && (
          <button className="btn btn-quiet btn-danger" onClick={() => setDeleting(true)}>
            <Trash2 size={14} /> {t("models.delete")}
          </button>
        )
      }
    >
      {adding && (
        <FormSection>
          <Field label={t("device.manufacturer")} error={fe("manufacturer")}>
            {(id) => <MakerField id={id} value={f.manufacturer} onChange={(v) => set("manufacturer", v)} invalid={!!fe("manufacturer")} />}
          </Field>
          <Field label={t("device.model")} error={twice ? t("models.error.taken") : fe("model")}>
            {(id) => <ModelField id={id} maker={f.manufacturer} value={f.model} onChange={(v) => set("model", v)} onTake={(m) => setF((x) => ({ ...x, manufacturer: m.manufacturer, model: m.model }))} invalid={twice || !!fe("model")} />}
          </Field>
        </FormSection>
      )}
      <FormSection title={t("models.section.what")}>
        {/* What it looks like in a rack, as it is typed. */}
        <div className="col-span-2 empty:hidden">
          <ModelFace kind={f.kind || lib?.kind || known?.kind || row?.kind || "server"} u={f.height_u ?? lib?.height_u ?? known?.height_u} />
        </div>
        <Field label={t("device.kind")} hint={hint(f.kind, lib && t(`kind.${lib.kind}`), "kind", known?.kind && t(`kind.${known.kind}`))}>
          {(id) => (
            <Combo id={id} value={f.kind} onChange={(v) => set("kind", v)} options={[{ value: "", label: t("models.field.kind.auto") }, ...kinds.map((k) => ({ value: k as string, label: t(`kind.${k}`), icon: <KindIcon kind={k} plain className="text-ink-3" /> }))]} />
          )}
        </Field>
        <Field label={t("models.field.part")} hint={hint(f.part_number, lib?.part_number, "part_number")} error={fe("part_number")}>
          {(id) => <input id={id} className="field mono" spellCheck={false} value={f.part_number} onChange={(e) => set("part_number", e.target.value)} aria-invalid={!!fe("part_number")} />}
        </Field>
        <Field label={t("device.height")} hint={hint(f.height_u, lib?.height_u != null && `${lib.height_u}U`, "height_u", known?.height_u != null && `${known.height_u}U`)} error={fe("height_u")}>
          {(id) => (
            <div className="with-unit">
              <input id={id} className="field mono" type="number" min={0} max={100} value={f.height_u ?? ""} onChange={num("height_u")} aria-invalid={!!fe("height_u")} />
              <span className="unit">U</span>
            </div>
          )}
        </Field>
        <Field label={t("transfer.field.full_depth")} hint={hint(f.full_depth, lib && t(lib.full_depth ? "models.depth.full" : "models.depth.half"), "full_depth")}>
          {() => (
            <Segmented
              value={f.full_depth === null ? "none" : f.full_depth ? "full" : "half"}
              onChange={(v) => set("full_depth", v === "none" ? null : v === "full")}
              options={(["none", "full", "half"] as const).map((v) => ({ value: v, label: t(`models.depth.${v}`) }))}
            />
          )}
        </Field>
        <Field label={t("device.weight")} hint={hint(f.weight_kg, kg(lib?.weight_kg), "weight_kg", kg(known?.weight_kg))} error={fe("weight_kg")}>
          {(id) => (
            <div className="with-unit">
              <input id={id} className="field mono" type="number" min={0} step="any" value={f.weight_kg ?? ""} onChange={num("weight_kg")} aria-invalid={!!fe("weight_kg")} />
              <span className="unit">kg</span>
            </div>
          )}
        </Field>
        <Field label={t("models.field.watts")} hint={watts || undefined} error={fe("max_watts")}>
          {(id) => (
            <div className="with-unit">
              <input id={id} className="field mono" type="number" min={1} max={1000000} value={f.max_watts ?? ""} onChange={num("max_watts")} aria-invalid={!!fe("max_watts")} />
              <span className="unit">W</span>
            </div>
          )}
        </Field>
        <Field label={t("device.power_inlets")} hint={hint(f.power_inlets, n0(lib?.power_inlets, ""), "power_inlets", n0(known?.power_inlets, ""))} error={fe("power_inlets")}>
          {(id) => <input id={id} className="field mono" type="number" min={1} max={32} value={f.power_inlets ?? ""} onChange={num("power_inlets")} aria-invalid={!!fe("power_inlets")} />}
        </Field>
        <Field label={t("models.field.airflow")} hint={hint(f.airflow, lib?.airflow && t(`models.air.${lib.airflow}`), "airflow")}>
          {(id) => <Combo id={id} value={f.airflow} onChange={(v) => set("airflow", v)} options={[{ value: "", label: t("models.field.airflow.none") }, ...airs.map((a) => ({ value: a as string, label: t(`models.air.${a}`) }))]} />}
        </Field>
      </FormSection>
      <FormSection title={t("models.section.life")}>
        <Field label={t("life.end_of_sale")} error={fe("end_of_sale")}>
          {(id) => <DateField id={id} value={f.end_of_sale} onChange={(v) => set("end_of_sale", v.trim())} invalid={!!fe("end_of_sale")} />}
        </Field>
        <Field label={t("life.end_of_support")} hint={t("life.end_of_support.hint")} error={fe("end_of_support")}>
          {(id) => <DateField id={id} value={f.end_of_support} onChange={(v) => set("end_of_support", v.trim())} invalid={!!fe("end_of_support")} />}
        </Field>
      </FormSection>
      <FormSection title={t("models.section.ports")}>
        <div className="col-span-2">
          {f.ports.length > 0 ? (
            <>
              <p className="mb-3 text-ink-2">{withCode(t("models.port.names.hint"))}</p>
              <PortsEditor value={f.ports} onChange={(v) => set("ports", v)} error={errorsAt} />
            </>
          ) : (
            <>
              {libPorts.length > 0 ? <PortList ports={libPorts} /> : <p className="text-ink-2">{t("models.port.none")}</p>}
              <button type="button" className="btn mt-4" onClick={() => set("ports", libPorts.length > 0 ? libPorts.map((p) => ({ ...p })) : [{ group: "network", names: "" }])}>
                {t(libPorts.length > 0 ? "models.port.own" : "models.port.enter")}
              </button>
            </>
          )}
        </div>
      </FormSection>
      <FormSection title={t("models.section.library")}>
        <div className="col-span-2">
          {lib ? <p>{nameOf(lib)}</p> : <p className="text-ink-2">{t("models.library.none")}</p>}
          {lib && <p className="mt-1 text-ink-3">{t("models.library.about")}</p>}
          {!lib && (known?.likely?.length ?? 0) > 0 && (
            <>
              <p className="mt-3 mb-2 text-ink-2">{t("models.library.likely")}</p>
              <div className="flex flex-wrap gap-2.5">
                {known!.likely!.slice(0, 4).map((m) => (
                  <button key={nameOf(m)} type="button" className="btn" onClick={() => setF((x) => ({ ...x, library_manufacturer: m.manufacturer, library_model: m.model }))}>
                    {nameOf(m)}
                  </button>
                ))}
              </div>
            </>
          )}
        </div>
        {/* One that its own names lead to needs no pick; that it is another can still be said. */}
        {(!lib || f.library_model !== "") && (
          <Field label={t("models.library.pick")} hint={t("models.library.pick.hint")} error={fe("library_model")} className="col-span-2">
            {(id) => (
              <LibraryField
                id={id}
                maker={f.manufacturer}
                value={f.library_model && nameOf({ manufacturer: f.library_manufacturer, model: f.library_model })}
                onPick={(m, n) => setF((x) => ({ ...x, library_manufacturer: m, library_model: n }))}
                onClear={() => setF((x) => ({ ...x, library_manufacturer: "", library_model: "" }))}
                invalid={!!fe("library_model")}
              />
            )}
          </Field>
        )}
      </FormSection>
      {deleting && row && (
        <Confirm
          title={t("models.delete.title", { model: name })}
          body={t("models.delete.body")}
          action={t("action.delete")}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await call(api.DELETE("/device-models/{id}", { params: { path: { id: row.id } }, headers: ifMatch(row.version) }));
            toast(t("models.deleted", { model: name }));
            for (const k of modelKeys) void qc.invalidateQueries({ queryKey: [k] });
            onClose();
          }}
        />
      )}
    </EditSheet>
  );
}

// Read is a model for who may not change it: what is known, each value on a line of its own.
function Read({ maker, model, row, onClose }: { maker: string; model: string; row?: ModelRow; onClose: () => void }) {
  const { t, locale } = useT();
  const facts = useQuery({ queryKey: ["model-facts", maker, model], queryFn: () => call(api.GET("/device-models/facts", { params: { query: { manufacturer: maker || undefined, model } } })) });
  const f = facts.data;
  const line = (label: string, v: ReactNode) =>
    v ? (
      <>
        <dt className="text-ink-3">{label}</dt>
        <dd className="break-words">{v}</dd>
      </>
    ) : null;
  const w = (v: number | null | undefined) => v != null && `${numberText(locale, v, 0)} W`;
  return (
    <Sheet title={nameOf({ manufacturer: maker, model })} subtitle={<OfDevices n={row?.devices ?? 0} model={model} />} onClose={onClose} width={600}>
      {facts.error && !f ? (
        <ErrorNote error={facts.error} retry={() => facts.refetch()} />
      ) : !f ? (
        <SkText w={240} />
      ) : (
        <>
          <FormSection title={t("models.section.what")}>
            <div className="col-span-2 empty:hidden">
              <ModelFace kind={f.kind || row?.kind || "server"} u={f.height_u} />
            </div>
            <dl className="col-span-2 grid grid-cols-[140px_minmax(0,1fr)] gap-x-4 gap-y-2">
              {line(t("device.kind"), f.kind && t(`kind.${f.kind}`))}
              {line(t("models.field.part"), f.part_number && <span className="mono">{f.part_number}</span>)}
              {line(t("device.height"), f.height_u != null && `${f.height_u}U`)}
              {line(t("transfer.field.full_depth"), f.full_depth != null && t(f.full_depth ? "models.depth.full" : "models.depth.half"))}
              {line(t("device.weight"), f.weight_kg != null && `${kgText(locale, f.weight_kg, 2)} kg`)}
              {line(t("models.field.watts"), w(f.max_watts))}
              {line(t("models.col.watts"), w(f.seen_watts))}
              {line(t("device.power_inlets"), f.power_inlets)}
              {line(t("models.field.airflow"), f.airflow && t(`models.air.${f.airflow}`))}
              {line(t("life.end_of_sale"), f.end_of_sale && <span className="mono">{f.end_of_sale}</span>)}
              {line(t("life.end_of_support"), f.end_of_support && <span className="mono">{f.end_of_support}</span>)}
            </dl>
          </FormSection>
          {f.ports.length > 0 && (
            <FormSection title={t("models.section.ports")}>
              <div className="col-span-2">
                <PortList ports={f.ports} />
              </div>
            </FormSection>
          )}
        </>
      )}
    </Sheet>
  );
}
