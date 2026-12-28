// What a place is looked for: the devices that come, and what a rack must have for them. Every change
// is asked at once, so there is nothing to press.
import { useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../../api/client";
import { Combo, Field, Segmented, Toggle, withGone } from "../../components/Fields";
import { ModelField } from "../../components/ModelField";
import { useT } from "../../i18n";
import type { Face } from "../../lib/rackfit";
import type { Wish } from "../../lib/reserve";
import type { Asked } from "../../lib/space";

// useAskedDevices are the devices on record that a place is looked for, by the ids in the address.
export const useAskedDevices = (ids: number[]) =>
  useQuery({ queryKey: ["devices", { id: ids }], queryFn: () => call(api.GET("/devices", { params: { query: { id: ids, limit: 100 } } })), enabled: ids.length > 0 }).data?.items;

export function WishForm({ asked: f, set, wish, devices, rooms }: { asked: Asked; set: (v: Partial<Asked>) => void; wish?: Wish; devices?: S["Device"][]; rooms?: S["Room"][] }) {
  const { t } = useT();
  const picked = f.devices.length > 0;
  // A number, empty where nothing was said; the server's own is shown in its place, in the tone of what is not typed.
  const number = (key: "count" | "height" | "power" | "weight" | "bays" | "per", more: { max: number; unit?: string; step?: string; hint?: string | number | null }) => (id: string) => {
    const input = (
      <input
        id={id}
        className="field mono"
        type="number"
        inputMode="decimal"
        min={key === "power" || key === "weight" ? 0 : 1}
        max={more.max}
        step={more.step}
        placeholder={more.hint != null ? String(more.hint) : undefined}
        value={f[key] || ""}
        onChange={(e) => {
          const v = Number(e.target.value);
          set({ [key]: e.target.value === "" || !(v > 0) ? (key === "count" ? 0 : undefined) : Math.min(more.max, key === "power" || key === "weight" ? v : Math.floor(v)) });
        }}
      />
    );
    return more.unit ? (
      <div className="with-unit">
        {input}
        <span className="unit">{more.unit}</span>
      </div>
    ) : (
      input
    );
  };
  const from = wish?.power_from;
  const power = from && from.from !== "measured" ? t(`space.power.rated.${from.from}`) : from ? t(from.devices === 1 ? "space.power.from_one" : "space.power.from", { days: from.days, n: from.devices, name: from.device_name }) : !picked && f.model.trim() && wish && wish.model === f.model.trim() && !f.power && wish.power_w == null ? t("space.power.none") : undefined;
  const manySites = new Set((rooms ?? []).map((r) => r.site_id)).size > 1;
  return (
    <form className="flex flex-col gap-6 p-4 sm:p-5" onSubmit={(e) => e.preventDefault()} aria-label={t("space.title")}>
      <Part title={t(!picked ? "space.what" : devices?.some((d) => d.rack_id) ? "space.what.picked" : "space.what.devices")}>
        {picked ? (
          <div className="col-span-2">
            <ul className="flex flex-col gap-1">
              {(devices ?? []).map((d) => (
                <li key={d.id} className="flex items-baseline gap-2">
                  <Link to={`/devices/${d.id}`} className="mono min-w-0 truncate hover:underline">
                    {d.name}
                  </Link>
                  <span className="ml-auto flex-none text-ink-3 tabular-nums">{d.height_u} U</span>
                </li>
              ))}
            </ul>
            <button type="button" className="btn btn-sm mt-3" onClick={() => set({ devices: [] })}>
              {t("space.what.new")}
            </button>
            <p className="hint mt-3">{t("space.what.devices.hint")}</p>
          </div>
        ) : (
          <>
            <Field label={t("device.model")} optional className="col-span-2">
              {(id) => (
                <ModelField
                  id={id}
                  value={f.model}
                  onChange={(v) => set({ model: v, maker: "" })}
                  // Its height, weight and power are the server's to fill in: what was typed for another model goes.
                  onTake={(m) => set({ model: m.model, maker: m.manufacturer, height: undefined, power: undefined, weight: undefined, bays: undefined, shallow: m.full_depth === false })}
                />
              )}
            </Field>
            <Field label={t("space.count")}>{number("count", { max: 500 })}</Field>
            <Field label={t("space.height")}>{number("height", { max: 100, unit: "U", hint: wish?.height_u })}</Field>
          </>
        )}
        <Field label={t("space.power")}>
          {number("power", { max: 1_000_000, unit: "W", step: "any", hint: wish?.power_w != null ? Math.round(wish.power_w) : undefined })}
        </Field>
        <Field label={t("space.weight")}>
          {number("weight", { max: 100_000, unit: "kg", step: "any", hint: wish?.weight_kg })}
        </Field>
        {/* Where the power is from, over the width of both, so that no field changes its place while one is typed in. */}
        {power && <p className="hint col-span-2 -mt-2.5">{power}</p>}
        {!picked && (
          <>
            <Field label={t("space.bays")} hint={(f.bays ?? 1) > 1 ? t("space.bays.hint") : undefined}>
              {number("bays", { max: 24, hint: wish?.bays ?? 1 })}
            </Field>
            <div className="col-span-2 flex flex-col gap-2.5">
              <Toggle checked={f.shallow} onChange={(v) => set({ shallow: v })} label={t("space.shallow")} />
              {f.shallow && (
                <Segmented<Face>
                  columns={88}
                  label={t("device.face")}
                  value={f.face}
                  onChange={(v) => set({ face: v })}
                  options={(["front", "rear"] as const).map((v) => ({ value: v, label: t(`rack.${v}`) }))}
                />
              )}
            </div>
          </>
        )}
      </Part>
      <Part title={t("space.how")}>
        <div className="col-span-2">
          <Segmented<"one" | "racks">
            columns={88}
            label={t("space.how")}
            value={f.spread ? "racks" : "one"}
            onChange={(v) => set({ spread: v === "racks" })}
            options={[
              { value: "one", label: t("space.how.one") },
              { value: "racks", label: t("space.how.spread") },
            ]}
          />
        </div>
        {f.spread && <Field label={t("space.per_rack")}>{number("per", { max: 500 })}</Field>}
        <Field label={t("space.room")} className="col-span-2">
          {(id) => (
            <Combo
              id={id}
              value={f.room}
              onChange={(v) => set({ room: v })}
              options={withGone([{ value: 0, label: t("devices.any_room") }, ...(rooms ?? []).map((r) => ({ value: r.id, label: manySites ? `${r.site_name} / ${r.name}` : r.name }))], f.room, !!rooms, t("views.gone"))}
            />
          )}
        </Field>
        <div className="col-span-2 flex flex-col gap-2.5">
          {f.spread && !f.room && <Toggle checked={f.any} onChange={(v) => set({ any: v })} label={t("space.any_room")} />}
          <Toggle checked={f.two} onChange={(v) => set({ two: v })} label={t("space.two_feeds")} />
          <Toggle checked={f.cool} onChange={(v) => set({ cool: v })} label={t("space.cool")} />
        </div>
      </Part>
    </form>
  );
}

function Part({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section>
      <h3 className="mb-3">{title}</h3>
      <div className="grid grid-cols-2 gap-x-4 gap-y-4">{children}</div>
    </section>
  );
}
