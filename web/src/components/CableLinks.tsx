// From what LLDP and the MAC tables of switches see to the cables on record: the form for the cable
// at one port, and the sheet that records many links at once. Opened from the list of cables, the
// differences and a device's ports.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Cable, Search } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { api, call, type S } from "../api/client";
import { useT } from "../i18n";
import { cableStart } from "../lib/ports";
import { ErrorNote, useProblemText } from "./Bits";
import { CableForm, WireKind, cableKinds, refetchCables, type CableKind } from "./CableForm";
import { EditSheet, useSave } from "./EditSheet";
import { Combo, Field } from "./Fields";
import { useToast } from "./Layer";

// As many links as one request records.
const MOST = 1000;

// PortCable is the cable form of one port, for a page that knows only the port's name: what is on
// record there and what LLDP sees is read first.
export function PortCable({ device, port, onClose }: { device: { id: number; name: string }; port: string; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const problem = useProblemText();
  const found = useQuery({
    queryKey: ["device", device.id, "ports", port],
    queryFn: () => call(api.GET("/devices/{id}/ports", { params: { path: { id: device.id }, query: { port } } })),
    // Read when the form opens, whatever was read before: the form is filled from it once.
    staleTime: 0,
    gcTime: 0,
  });
  // The first answer fills the form; a later one, after a save elsewhere, does not refill it.
  const [start, setStart] = useState<ReturnType<typeof cableStart> | null>(null);
  useEffect(() => {
    if (start) return;
    if (found.error) {
      toast(problem(found.error), "bad");
      onClose();
    } else if (found.data) {
      const p = found.data.items[0];
      if (p) setStart(cableStart(device, p));
      else {
        toast(t("links.gone"), "bad");
        onClose();
      }
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [found.data, found.error]);
  return start && <CableForm {...start} onClose={onClose} />;
}

// LinksButton opens the sheet of links that have no cable on record, and is there only when there
// are some. With a device, its links only.
export function LinksButton({ device, small }: { device?: number; small?: boolean }) {
  const { t } = useT();
  const [open, setOpen] = useState(false);
  const count = useQuery({
    queryKey: ["links", "count", device ?? 0],
    queryFn: () => call(api.GET("/cables/links", { params: { query: { device_id: device, limit: 1 } } })),
  });
  const n = count.data?.total ?? 0;
  // The sheet stays while it is open, also when the last link has just been recorded elsewhere.
  if (!n && !open) return null;
  return (
    <>
      <button className={`btn ${small ? "btn-sm" : ""}`} onClick={() => setOpen(true)}>
        <Cable size={small ? 13 : 15} /> {t("links.open", { n })}
      </button>
      {open && <LinksSheet device={device} onClose={() => setOpen(false)} />}
    </>
  );
}

const keyOf = (l: S["CableLink"]) => `${l.a.device_id}|${l.a.port}|${l.b.device_id}|${l.b.port}`;

// A link over InfiniBand is recorded as a cable of that kind, whatever is picked for the others.
const overIB = (l: S["CableLink"]) => l.medium === "infiniband";

function LinksSheet({ device, onClose }: { device?: number; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const [kind, setKind] = useState<CableKind>("copper");
  const [text, setText] = useState("");
  // A link LLDP sees starts ticked. One that only a MAC address tells of does not: the device is
  // somewhere behind that port, and not always at the end of its cable. What was changed by hand
  // is remembered, so one seen meanwhile comes as the others did.
  const [turned, setTurned] = useState<Set<string>>(new Set());
  const ticked = (l: S["CableLink"]) => (l.by !== "mac") !== turned.has(keyOf(l));
  const list = useQuery({
    queryKey: ["links", "all", device ?? 0],
    queryFn: () => call(api.GET("/cables/links", { params: { query: { device_id: device, limit: MOST } } })),
  });
  const total = list.data?.total ?? 0;
  const onlyIB = total > 0 && !!list.data?.items.every(overIB);
  const words = text.toLowerCase().split(/\s+/).filter(Boolean);
  const shown = useMemo(
    () =>
      (list.data?.items ?? []).filter((l) => {
        const s = `${l.a.device_name} ${l.a.port} ${l.b.device_name} ${l.b.port}`.toLowerCase();
        return words.every((w) => s.includes(w));
      }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [list.data, text],
  );
  // What is recorded is what is in sight and ticked: after a search, only of what it found.
  const picked = shown.filter(ticked);
  const all = shown.length > 0 && picked.length === shown.length;
  const tick = (links: S["CableLink"][], on: boolean) =>
    setTurned((cur) => {
      const n = new Set(cur);
      for (const l of links) {
        if (on === (l.by !== "mac")) n.delete(keyOf(l));
        else n.add(keyOf(l));
      }
      return n;
    });
  const bare = (e: S["CableEnd"]) => ({ device_id: e.device_id, port: e.port });
  const state = useSave({
    run: () => call(api.POST("/cables/connect", { body: { kind, status: "connected", links: picked.map((l) => ({ a: bare(l.a), b: bare(l.b), ...(overIB(l) ? { kind: "infiniband" as const } : {}) })) } })),
    done: (r) => {
      toast(t("links.recorded", { n: r.created + r.completed }));
      refetchCables(qc);
      onClose();
    },
    words: (_, code) => (code === "taken" ? t("cables.error.port_taken") : undefined),
  });

  return (
    <EditSheet
      title={t("links.title")}
      onClose={onClose}
      dirty={false}
      state={state}
      canSave={picked.length > 0}
      saveLabel={t("links.record", { n: picked.length })}
      width={640}
    >
      <div className="mb-4 grid grid-cols-1 gap-x-4 gap-y-3 sm:grid-cols-2">
        {!onlyIB && <Field label={t("links.kind")}>{(id) => <Combo id={id} value={kind} onChange={setKind} options={cableKinds.map((k) => ({ value: k, label: <WireKind kind={k} />, text: t(`cables.kind.${k}`) }))} />}</Field>}
        <Field label={t("links.search")}>
          {(id) => (
            <div className="relative">
              <Search size={14} className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-ink-3" />
              <input id={id} data-find="" className="field pl-8" value={text} placeholder={t("links.search.placeholder")} onChange={(e) => setText(e.target.value)} />
            </div>
          )}
        </Field>
      </div>
      {list.error && !list.data ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : (
        <div className="overflow-x-auto border border-line">
          <table className="table">
            <thead>
              <tr>
                <th className="w-[36px] !pr-0">
                  <input
                    type="checkbox"
                    className="check"
                    ref={(el) => {
                      if (el) el.indeterminate = picked.length > 0 && !all;
                    }}
                    checked={all}
                    disabled={shown.length === 0}
                    onChange={() => tick(shown, !all)}
                    aria-label={t("links.select_all")}
                  />
                </th>
                <th>{t("cables.col.a")}</th>
                <th>{t("cables.col.b")}</th>
                <th className="hidden sm:table-cell" />
              </tr>
            </thead>
            <tbody>
              {shown.map((l) => {
                const k = keyOf(l);
                const on = ticked(l);
                return (
                  <tr key={k} onClick={() => tick([l], !on)} className="cursor-default">
                    <td className="!pr-0">
                      <input type="checkbox" className="check" checked={on} onChange={() => tick([l], !on)} onClick={(e) => e.stopPropagation()} aria-label={`${l.a.device_name} ${l.a.port}`} />
                    </td>
                    <td>
                      <End end={l.a} />
                    </td>
                    <td>
                      <End end={l.b} />
                      {l.by === "mac" && <span className="block pb-1.5 text-xs text-ink-3 sm:hidden">{t("links.by_mac")}</span>}
                    </td>
                    {/* Only what sets a link apart: one that gives a cable on record its other end,
                        one that LLDP does not see, and one over InfiniBand among others. */}
                    <td className="hidden text-right text-ink-3 sm:table-cell">{[overIB(l) && t("cables.kind.infiniband"), l.by === "mac" && t("links.by_mac"), l.cable_id && t("links.completes")].filter(Boolean).join(", ")}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
          {list.data && shown.length === 0 && <p className="px-3 py-6 text-center text-ink-2">{t(words.length ? "links.none_match" : "links.none")}</p>}
        </div>
      )}
      {/* More than one request records: the rest is there the next time the sheet opens. */}
      {total > MOST && <p className="mt-3 text-ink-2">{t("links.more", { n: total - MOST })}</p>}
    </EditSheet>
  );
}

// End is a device and its port; on a phone the port goes under the name.
function End({ end }: { end: S["CableEnd"] }) {
  return (
    <span className="flex items-baseline gap-x-2 max-sm:flex-col max-sm:py-1.5">
      <span className="font-medium">{end.device_name}</span>
      <span className="mono text-ink-2">{end.port}</span>
    </span>
  );
}
