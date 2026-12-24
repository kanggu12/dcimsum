// What is known of a model put into its devices: which values, and under them each device that would
// change with what it has now. Nothing changes before the list was looked at, and what a person entered is
// changed only when asked for.
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../api/client";
import { useT } from "../i18n";
import { nameOf, type ModelRow } from "../lib/models";
import { kgText } from "../lib/weight";
import { ErrorNote } from "./Bits";
import { Sheet, useToast } from "./Layer";
import { modelKeys } from "./ModelForm";
import { SkeletonRows } from "./Skeleton";

const fields = ["weight", "other_weight", "height", "inlets", "model"] as const;
type Field = (typeof fields)[number];

export function ModelFill({ row, onClose }: { row: ModelRow; onClose: () => void }) {
  const { t, locale } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  // What goes into them is what was entered for the model, or the library's: not what most of them have.
  const known = useQuery({ queryKey: ["model-facts", row.manufacturer, row.model], queryFn: () => call(api.GET("/device-models/facts", { params: { query: { manufacturer: row.manufacturer || undefined, model: row.model } } })) }).data;
  const lib = row.library;
  const kg = row.own.weight_kg ?? lib?.weight_kg;
  const weight = (v: number | null | undefined) => (v == null ? "" : `${kgText(locale, v, 2)} kg`);
  const choices: { field: Field; n: number; value: string }[] = [
    { field: "weight", n: row.from.weight_kg ? row.unweighed : 0, value: weight(kg ?? row.weight_kg) },
    { field: "other_weight", n: row.other_weight, value: weight(kg) },
    { field: "height", n: row.other_height, value: `${row.own.height_u ?? lib?.height_u ?? row.height_u}U` },
    { field: "inlets", n: row.no_inlets, value: String(row.own.power_inlets ?? lib?.power_inlets ?? known?.power_inlets ?? "") },
    { field: "model", n: row.unrecorded, value: nameOf(row) },
  ];
  const there = choices.filter((c) => c.n > 0);
  // What is missing is chosen; what somebody entered is not.
  const [on, setOn] = useState<ReadonlySet<Field>>(() => new Set(there.filter((c) => c.field === "weight" || c.field === "inlets" || c.field === "model").map((c) => c.field)));
  const asked = fields.filter((f) => on.has(f));
  const body = { manufacturer: row.manufacturer || undefined, model: row.model, fields: asked };
  const look = useQuery({
    queryKey: ["device-models", "fill", body],
    queryFn: () => call(api.POST("/device-models/fill", { body: { ...body, dry_run: true } })),
    enabled: asked.length > 0,
    placeholderData: keepPreviousData,
    retry: false,
  });
  const items = asked.length ? (look.data?.items ?? []) : [];
  const left = asked.length ? (look.data?.left ?? []) : [];
  const [off, setOff] = useState<ReadonlySet<number>>(new Set());
  // Other values are another list of devices.
  useEffect(() => setOff(new Set()), [on]);
  const chosen = items.filter((d) => !off.has(d.id));
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const save = async () => {
    setBusy(true);
    setErr(null);
    try {
      // The devices that were shown, as they were then: one that changed since stops all of it.
      const r = await call(api.POST("/device-models/fill", { body: { ...body, items: chosen.map((d) => ({ id: d.id, version: d.version })) } }));
      toast(t("models.fill.done", { n: r.items.length }));
      for (const k of [...modelKeys, "racks", "rack"]) void qc.invalidateQueries({ queryKey: [k] });
      onClose();
    } catch (e) {
      setErr(e);
      setBusy(false);
      void look.refetch();
    }
  };
  const words = useMemo(() => {
    const value = (c: S["ModelChange"], v: string) => (!v ? t("compare.none") : c.field === "weight_kg" ? weight(Number(v)) : c.field === "height_u" ? `${v}U` : v);
    const label: Record<string, string> = { weight_kg: t("device.weight"), height_u: t("device.height"), power_inlets: t("device.power_inlets"), recorded_manufacturer: t("device.manufacturer"), recorded_model: t("device.model") };
    return (c: S["ModelChange"]) => ({ label: label[c.field] ?? c.field, change: t("models.fill.change", { from: value(c, c.from), to: value(c, c.to) }), to: value(c, c.to) });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [t, locale]);
  const place = (d: S["ModelFilledDevice"]) => (d.rack_name ? `${d.rack_name}${d.position_u ? ` U${d.position_u}` : ""}` : "");
  return (
    <Sheet
      title={t("models.fill.title")}
      subtitle={nameOf(row)}
      onClose={onClose}
      hold={() => busy}
      width={720}
      footer={
        <>
          <span className="flex-1" />
          <button className="btn" onClick={onClose} disabled={busy}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" onClick={save} disabled={busy || chosen.length === 0 || look.isPlaceholderData || look.isFetching}>
            {t("models.fill.go", { n: chosen.length })}
          </button>
        </>
      }
    >
      {(err != null || (look.error && !look.data)) && (
        <div className="mb-4">
          <ErrorNote error={err ?? look.error} />
        </div>
      )}
      <ul className="border border-line">
        {there.map((c) => (
          <li key={c.field} className="border-b border-line last:border-b-0">
            <label className="flex min-h-11 items-center gap-3 px-4 py-2">
              <input
                type="checkbox"
                className="check"
                checked={on.has(c.field)}
                onChange={() =>
                  setOn((s) => {
                    const n = new Set(s);
                    if (!n.delete(c.field)) n.add(c.field);
                    return n;
                  })
                }
              />
              <span className="min-w-0 flex-1 break-words">{t(`models.fill.${c.field}`, { value: c.value })}</span>
              <span className="text-right text-ink-2">{t(`models.fill.${c.field}.who`, { n: c.n })}</span>
            </label>
          </li>
        ))}
      </ul>
      <div className="mt-5">
        {asked.length === 0 ? (
          <p className="text-ink-2">{t("models.fill.choose")}</p>
        ) : look.data && items.length + left.length === 0 ? (
          <p className="text-ink-2">{t("models.fill.nothing")}</p>
        ) : (
          <div className="-mx-5 overflow-x-auto border-y border-line px-2.5">
            <table className="table">
              <thead>
                <tr>
                  <th className="w-[1%] !pr-2.5">
                    <input
                      type="checkbox"
                      className="check"
                      ref={(el) => {
                        if (el) el.indeterminate = chosen.length > 0 && chosen.length < items.length;
                      }}
                      checked={items.length > 0 && chosen.length === items.length}
                      onChange={() => setOff(chosen.length ? new Set(items.map((d) => d.id)) : new Set())}
                      aria-label={t("models.fill.select_all")}
                    />
                  </th>
                  <th>{t("devices.col.name")}</th>
                  <th className="hidden sm:table-cell">{t("devices.col.place")}</th>
                  <th>{t("models.fill.col.change")}</th>
                </tr>
              </thead>
              <tbody className={look.isPlaceholderData ? "opacity-60 transition-opacity" : ""}>
                {!look.data && <SkeletonRows rows={5} cols={["!pr-2.5", "", "hidden sm:table-cell", ""]} />}
                {items.map((d) => (
                  <tr key={d.id}>
                    <td className="!pr-2.5">
                      <input
                        type="checkbox"
                        className="check"
                        checked={!off.has(d.id)}
                        onChange={() =>
                          setOff((s) => {
                            const n = new Set(s);
                            if (!n.delete(d.id)) n.add(d.id);
                            return n;
                          })
                        }
                        aria-label={d.name}
                      />
                    </td>
                    <td>
                      <Link to={`/devices/${d.id}`} className="font-medium break-words hover:underline">
                        {d.name}
                      </Link>
                    </td>
                    <td className="mono hidden text-ink-2 sm:table-cell">{place(d)}</td>
                    <td className="py-2 whitespace-normal">
                      {d.changes.map((c) => (
                        <span key={c.field} className="block">
                          <span className="text-ink-3">{words(c).label}</span> {words(c).change}
                        </span>
                      ))}
                    </td>
                  </tr>
                ))}
                {left.map((d) => (
                  // One whose new height does not fit stays as it is, with what is over it.
                  <tr key={`left/${d.id}`}>
                    <td className="!pr-2.5" />
                    <td>
                      <Link to={`/devices/${d.id}`} className="font-medium break-words hover:underline">
                        {d.name}
                      </Link>
                    </td>
                    <td className="mono hidden text-ink-2 sm:table-cell">{place(d)}</td>
                    <td className="py-2 whitespace-normal text-ink-2">{t("models.fill.no_room", { to: words(d.changes.find((c) => c.field === "height_u")!).to, why: d.why ?? "" })}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </Sheet>
  );
}
