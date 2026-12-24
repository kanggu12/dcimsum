// The racks that have a place for one device, the best first, to choose one from: opened from the place
// in the device's form, which goes on with the rack and the unit that were chosen.
import { useQuery } from "@tanstack/react-query";
import { ChevronRight } from "lucide-react";
import { api, call, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { Dialog } from "../../components/Layer";
import { SkText } from "../../components/Skeleton";
import { useT } from "../../i18n";
import { spanOf } from "../../lib/reserve";
import { tightText } from "../../lib/space";

export type Place = { rack_id: number; position_u: number; bay: number };

export function PickPlace({ device: d, onPick, onClose }: { device: S["DeviceInput"]; onPick: (p: Place) => void; onClose: () => void }) {
  const { t } = useT();
  const query = {
    count: 1,
    height_u: d.height_u || 1,
    weight_kg: d.weight_kg || undefined,
    model: d.recorded_model || undefined,
    manufacturer: (d.recorded_model && d.recorded_manufacturer) || undefined,
    bays: d.bays,
    face: d.face,
    shallow: d.full_depth === false || undefined,
    cool: true,
    limit: 8,
  };
  const q = useQuery({ queryKey: ["space", query], queryFn: () => call(api.GET("/space", { params: { query } })) });
  return (
    <Dialog
      title={t("space.pick.title")}
      onClose={onClose}
      width={520}
      actions={
        <button className="btn" onClick={onClose}>
          {t("action.cancel")}
        </button>
      }
    >
      {q.error && !q.data ? (
        <ErrorNote error={q.error} retry={() => q.refetch()} />
      ) : q.data && q.data.racks.length === 0 ? (
        <p>{t("space.pick.none")}</p>
      ) : (
        <ul>
          {!q.data &&
            [0, 1, 2, 3].map((i) => (
              <li key={i} className="flex h-9 items-center border-b border-line last:border-b-0">
                <SkText w={280} />
              </li>
            ))}
          {q.data?.racks.map((r) => (
            <li key={r.rack_id} className="border-b border-line last:border-b-0">
              {/* The whole line chooses it. */}
              <button type="button" className="group flex min-h-9 w-full items-center gap-3 py-1.5 text-left" onClick={() => onPick({ rack_id: r.rack_id, position_u: r.places[0]!.position_u, bay: r.places[0]!.bay })}>
                <span className="mono w-[64px] flex-none truncate font-medium text-ink group-hover:underline">{r.rack_name}</span>
                <span className="mono w-[56px] flex-none text-ink">{spanOf(r.runs[0]!)}</span>
                <span className="min-w-0 flex-1 truncate max-sm:hidden">{r.room_name}</span>
                {/* Of no width by itself on a phone: its words, which do not break, made the dialog wider than the window. */}
                <span className="min-w-0 truncate text-right text-ink-3 max-sm:w-0 max-sm:flex-1">{tightText(t, r)}</span>
                <ChevronRight size={14} className="flex-none text-ink-3 group-hover:text-ink" />
              </button>
            </li>
          ))}
        </ul>
      )}
    </Dialog>
  );
}
