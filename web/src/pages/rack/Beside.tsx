// Racks of any rows side by side on a rack's page: which ones, kept in the address, and the dialog
// that chooses them. The plan and the list of racks lead there with what is picked on them.
import { useQuery } from "@tanstack/react-query";
import { Search } from "lucide-react";
import { useMemo, useState } from "react";
import { api, call, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { RackDot } from "../../components/Health";
import { Dialog } from "../../components/Layer";
import { useT } from "../../i18n";
import { inOrder } from "../../lib/text";
import { rackTrouble } from "../plan/paint";

// The most that stand beside each other: more are the row's or the list's to show.
export const MOST = 20;

// besideOf is the racks an address asks for beside its own.
export const besideOf = (with_: string | null, own: number): number[] =>
  [...new Set((with_ ?? "").split(",").map(Number))].filter((n) => Number.isInteger(n) && n > 0 && n !== own).slice(0, MOST - 1);

// besidePath is the page of the first of some racks with the others beside it.
export const besidePath = (ids: number[]): string => `/racks/${ids[0]}?row=front&with=${ids.slice(1, MOST).join(",")}`;

// useAllRacks is every rack there is, under the key every page asks for them with.
export const useAllRacks = (on: boolean) => useQuery({ queryKey: ["racks"], queryFn: () => call(api.GET("/racks")), enabled: on });

export function BesideDialog({ rack, beside, onPick, onClose }: { rack: S["Rack"]; beside: number[]; onPick: (ids: number[]) => void; onClose: () => void }) {
  const { t } = useT();
  const all = useAllRacks(true);
  const [text, setText] = useState("");
  const [chosen, setChosen] = useState(beside);
  const q = text.trim().toLowerCase();
  const racks = useMemo(() => {
    const others = (all.data?.items ?? []).filter((r) => r.id !== rack.id);
    // Those that stand there now first, to be taken away again, then those of its own room, as they
    // are the ones one stands among.
    const there = (r: S["Rack"]) => Number(beside.includes(r.id));
    return others.sort((a, b) => there(b) - there(a) || Number(b.room_id === rack.room_id) - Number(a.room_id === rack.room_id) || inOrder(a.room_name, b.room_name) || inOrder(a.name, b.name));
  }, [all.data, rack, beside]);
  const shown = racks.filter((r) => !q || `${r.name} ${r.room_name}`.toLowerCase().includes(q));
  const toggle = (id: number) => setChosen((c) => (c.includes(id) ? c.filter((x) => x !== id) : [...c, id]));
  return (
    <Dialog
      title={t("rack.beside.title", { name: rack.name })}
      onClose={onClose}
      actions={
        <>
          <button className="btn" onClick={onClose}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" disabled={!chosen.length} onClick={() => onPick(chosen)}>
            {t("rack.beside.go", { n: chosen.length + 1 })}
          </button>
        </>
      }
    >
      <div className="relative mt-3">
        <Search size={14} className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-ink-3" />
        <input className="field pl-8" autoFocus placeholder={t("rack.beside.find")} aria-label={t("rack.beside.find")} value={text} onChange={(e) => setText(e.target.value)} />
      </div>
      {all.error && !all.data && <ErrorNote error={all.error} retry={() => all.refetch()} />}
      {/* As high as eight of them while it is typed in, so that the dialog does not jump. */}
      <ul className="mt-2 h-[288px] overflow-y-auto">
        {shown.slice(0, 200).map((r) => (
          <li key={r.id}>
            <label className="flex h-9 cursor-pointer items-center gap-2.5 border-b border-line-soft px-1 hover:bg-[var(--hover)]">
              <input type="checkbox" className="check" checked={chosen.includes(r.id)} disabled={!chosen.includes(r.id) && chosen.length >= MOST - 1} onChange={() => toggle(r.id)} />
              <RackDot trouble={rackTrouble(r)} rack={r} />
              <span className="mono min-w-0 flex-1 truncate text-ink">{r.name}</span>
              <span className="max-w-[45%] truncate text-ink-3">{r.room_name}</span>
              <span className="w-16 flex-none text-right text-ink-2 tabular-nums">{t("rack.units", { used: r.used_u, total: r.height_u })}</span>
            </label>
          </li>
        ))}
        {all.data && shown.length === 0 && <li className="px-1 py-4 text-ink-3">{t("racks.none_match")}</li>}
      </ul>
    </Dialog>
  );
}
