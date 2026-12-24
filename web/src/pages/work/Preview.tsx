// What the steps still to be done will do to each rack, drawn on the rack as it stands now: what
// comes in where it will stand, what goes out faded, and what is in the way of what comes in red.
// Nothing is changed by looking.
import { useQuery } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { Elevation } from "../../components/Elevation";
import { Segmented } from "../../components/Fields";
import { useKept } from "../../components/kept";
import { SkeletonElevation } from "../../components/Skeleton";
import { useT } from "../../i18n";
import { blockers, fitRack, othersIn, type Face } from "../../lib/rackfit";
import { restOf } from "../../lib/reserve";
import { plannedAt, racksOf, type Step } from "../../lib/work";

// The legend's three marks, drawn as the drawing draws them: in the cabinet's tones, which give the
// plate its grey (outside a cabinet there is none, and the marks showed nearly empty).
function Key({ kind, label }: { kind: "comes" | "goes" | "way"; label: string }) {
  const look =
    kind === "comes"
      ? "border-[1.5px] border-[var(--accent)] bg-[color-mix(in_oklab,var(--accent)_22%,var(--face))]"
      : kind === "goes"
        ? // Faded over the bay's black, as the drawing fades it: on the page's own ground a faded
          // plate read as light grey in the light theme.
          "border border-[color-mix(in_oklab,var(--line-2)_40%,var(--bay))] bg-[color-mix(in_oklab,var(--face)_40%,var(--bay))]"
        : "border-[1.5px] border-[var(--bad-dot)] bg-[color-mix(in_oklab,var(--bad-dot)_34%,var(--face))]";
  return (
    <span className="inline-flex items-center gap-1.5">
      <span className={`cabinet inline-block h-3 w-5 rounded-[1px] ${look}`} aria-hidden="true" />
      {label}
    </span>
  );
}

export function Preview({ steps, compact = false, only }: { steps: Step[]; compact?: boolean; only?: number }) {
  const { t } = useT();
  const racks = racksOf(steps).filter((r) => !only || r.id === only);
  const [picked, setPicked] = useState<number>(0);
  const rack = racks.find((r) => r.id === picked) ?? racks[0];
  const [face, setFace] = useState<Face>("front");
  if (!rack) return <p className="text-ink-2">{t("work.preview.none")}</p>;
  return (
    <div>
      <div className="mb-3 flex flex-wrap items-center gap-x-5 gap-y-2">
        {racks.length > 1 && (
          <Segmented<string> label={t("work.col.racks")} value={String(rack.id)} onChange={(v) => setPicked(Number(v))} options={racks.map((r) => ({ value: String(r.id), label: r.name }))} />
        )}
        {/* Two choices, and not one of four. */}
        {racks.length > 1 && <span className="h-5 w-px flex-none bg-line-2" aria-hidden="true" />}
        <Segmented<Face> label={t("work.step.field.face")} value={face} onChange={setFace} options={(["front", "rear"] as const).map((f) => ({ value: f, label: t(`rack.${f}`) }))} />
      </div>
      <div className="mb-3 flex flex-wrap gap-x-4 gap-y-1 text-xs text-ink-2">
        <Key kind="comes" label={t("work.preview.comes")} />
        <Key kind="goes" label={t("work.preview.goes")} />
        <Key kind="way" label={t("work.preview.way")} />
      </div>
      <RackPlan key={rack.id} id={rack.id} name={rack.name} steps={steps} face={face} compact={compact} />
    </div>
  );
}

function RackPlan({ id, name, steps, face, compact }: { id: number; name: string; steps: Step[]; face: Face; compact: boolean }) {
  const rack = useQuery({ queryKey: ["rack", id], queryFn: () => call(api.GET("/racks/{id}", { params: { path: { id } } })) });
  // The same list the device form asks for, so that both are one request.
  const there = useQuery({
    queryKey: ["devices", { rack: id, limit: 5000 }],
    queryFn: () => call(api.GET("/devices", { params: { query: { rack: id, limit: 5000, sort: "name" } } })),
  });
  const devices = useMemo(() => there.data?.items ?? [], [there.data]);
  const planned = useMemo(() => plannedAt(steps, id), [steps, id]);
  const fit = useMemo(() => fitRack(rack.data?.height_u ?? 42, [...devices, ...othersIn(rack.data?.taken)]), [rack.data?.height_u, rack.data?.taken, devices]);
  const byId = useMemo(() => new Map<number, S["Device"]>(devices.map((d) => [d.id, d])), [devices]);
  // What stays, under what comes: those are in the way.
  const bad = useMemo(() => new Set(blockers(devices.filter((d) => !planned.goes.has(d.id)), planned.comes).map((d) => d.id)), [devices, planned]);
  // A rack or its devices that could not be read say so, with the way to try again: the drawing's
  // skeleton stood there for good.
  const reserved = useKept(id).all;
  const kept = useMemo(() => restOf(reserved, planned.comes), [reserved, planned]);
  const failed = rack.error ?? there.error;
  if (failed && (!rack.data || !there.data)) return <ErrorNote error={failed} retry={() => void Promise.all([rack.refetch(), there.refetch()])} />;
  if (!rack.data || !there.data) return <SkeletonElevation height={rack.data?.height_u ?? 42} />;
  return (
    <>
      {!compact && (
        <p className="mb-2">
          <Link to={`/racks/${id}`} className="mono font-medium hover:underline">
            {name}
          </Link>
        </p>
      )}
      <Elevation
        height={rack.data.height_u}
        fit={fit}
        devices={byId}
        face={face}
        uh={compact ? 13 : 15}
        compact
        fold
        moving={{ at: new Map(), bad, away: planned.goes, sent: true }}
        ghosts={planned.comes}
        kept={kept}
      />
    </>
  );
}
