// The meters of a site or a room: the devices, among those that say their power over SNMP, whose power added up is what the
// whole place takes.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { EditSheet, useSave } from "../../components/EditSheet";
import { Combo, Field, Segmented } from "../../components/Fields";
import { can } from "../../components/Header";
import { Several } from "../../components/Several";
import { useToast } from "../../components/Layer";
import { formatTime, useT } from "../../i18n";
import { kwTenths } from "../../lib/facts";
import { choices, keyOf, ofPlace, type Place } from "./words";

type Since = "now" | "always";

export function MetersSheet({ me, places, from, onClose }: { me: S["Me"]; places: Place[]; from?: Place; onClose: () => void }) {
  const ctx = useT();
  const { t, locale } = ctx;
  const toast = useToast();
  const qc = useQueryClient();
  const [key, setKey] = useState(keyOf(from ?? places[0]!));
  const place = places.find((p) => keyOf(p) === key) ?? places[0]!;
  const meters = useQuery({ queryKey: ["energy-meters", key], queryFn: () => call(api.GET("/energy/meters", { params: { query: { site: place.kind === "site" ? place.site_id : undefined, room: place.kind === "room" ? place.room_id : undefined } } })) });
  const devices = useQuery({ queryKey: ["energy-meters", "devices"], queryFn: () => call(api.GET("/energy/meters/devices")) });
  // Those at work, and those there were before them. One that this person does not see has no id: it stays as it is.
  const at = (meters.data?.items ?? []).filter((m) => m.until == null);
  const before = (meters.data?.items ?? []).filter((m) => m.until != null);
  const was = at.flatMap((m) => (m.device_id != null ? [m.device_id] : []));
  const [picked, setPicked] = useState<number[] | null>(null);
  const chosen = picked ?? was;
  // What the choice was made from, so that somebody else's is not undone by it.
  const [base, setBase] = useState<number[]>([]);
  const [since, setSince] = useState<Since>("now");
  const dirty = picked !== null && (picked.length !== was.length || picked.some((id) => !was.includes(id)));
  const state = useSave({
    run: () => call(api.PUT("/energy/meters", { body: { ...ofPlace(place), devices: chosen, since: at.length ? since : "always", was: base } })),
    done: () => {
      toast(t("energy.meters.saved"));
      for (const k of ["energy", "energy-meters"]) qc.invalidateQueries({ queryKey: [k] });
      onClose();
    },
    words: (field, code) => (field.startsWith("devices") && ["no_power", "taken", "nested", "changed", "not_found"].includes(code) ? t(`energy.meters.error.${code}`) : undefined),
  });
  const known = new Map((devices.data?.items ?? []).map((d) => [d.device_id, d]));
  const options = [
    ...(devices.data?.items ?? []).map((d) => ({
      value: d.device_id,
      label: d.name,
      text: `${d.name} ${d.place}`,
      hint: [d.watts != null ? `${kwTenths(locale, d.watts)} kW` : "", d.place].filter(Boolean).join(", "),
    })),
    // One that is chosen and says no power now is still to be seen, and to be taken away.
    ...at.filter((m) => m.device_id != null && !known.has(m.device_id)).map((m) => ({ value: m.device_id!, label: m.name })),
  ];
  // What they say together now, once each of them says something.
  const watts = chosen.map((id) => known.get(id)?.watts ?? null);
  const together = watts.length > 0 && watts.every((w) => w !== null) ? watts.reduce((a, w) => a! + w!, 0) : null;
  const error = ["devices", ...chosen.map((_, i) => `devices[${i}]`)].map((f) => state.fe(f)).find(Boolean);
  const failed = meters.error ?? devices.error;
  return (
    <EditSheet
      title={t("energy.meters")}
      onClose={onClose}
      dirty={dirty}
      state={state}
      canSave={!!meters.data}
      creating={false}
      head={(leave) => (
        <Field label={t("energy.place")} className="mb-4">
          {(id) => (
            <Combo<string>
              id={id}
              value={key}
              options={choices(t, places)}
              onChange={(v) =>
                leave(() => {
                  setKey(v);
                  setPicked(null);
                  setSince("now");
                })
              }
            />
          )}
        </Field>
      )}
    >
      {failed && !(meters.data && devices.data) ? (
        <ErrorNote error={failed} retry={() => (meters.refetch(), devices.refetch())} />
      ) : (
        <div className="flex flex-col gap-4">
          {devices.data && options.length === 0 ? (
            <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-ink-2">
              <span>{t("energy.meters.none")}</span>
              {can(me, "admin") && (
                <Link to="/access" className="btn btn-sm">
                  {t("energy.meters.access")}
                </Link>
              )}
            </div>
          ) : (
            <Field label={t("energy.meters.device")} error={error} hint={together !== null ? t("energy.meters.now", { kw: kwTenths(locale, together) }) : undefined}>
              {() => (
                <Several
                  label={t("energy.meters.device")}
                  placeholder={t("energy.meters.choose")}
                  options={options}
                  value={chosen}
                  onChange={(v) => {
                    if (picked === null) setBase(was);
                    setPicked(v);
                  }}
                />
              )}
            </Field>
          )}
          {/* A meter that was replaced leaves its hours as they were; one picked by mistake does not. */}
          {at.length > 0 && dirty && (
            <Field label={t("energy.meters.since")}>
              {() => (
                <Segmented<Since>
                  label={t("energy.meters.since")}
                  value={since}
                  onChange={setSince}
                  options={[
                    { value: "now", label: t("energy.meters.since.now") },
                    { value: "always", label: t("energy.meters.since.always") },
                  ]}
                />
              )}
            </Field>
          )}
          {before.length > 0 && (
            <div>
              <div className="label">{t("energy.meters.before")}</div>
              <ul className="flex flex-col gap-1.5">
                {before.map((m) => (
                  <li key={m.id} className="flex items-baseline justify-between gap-4">
                    <span className="min-w-0 truncate">{m.name}</span>
                    <span className="flex-none text-ink-3">{t("energy.meters.until", { day: formatTime(ctx, m.until) })}</span>
                  </li>
                ))}
              </ul>
            </div>
          )}
        </div>
      )}
    </EditSheet>
  );
}
