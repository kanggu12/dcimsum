// Parts of the chain of power that more than one page shows: the bar of a load against its
// rating, the tree the chain is drawn as, and the lines that name where a rack's, a PDU's or a
// device's power comes from.
import { useQuery } from "@tanstack/react-query";
import { createContext, useContext, useEffect, useRef } from "react";
import { Link, useLocation } from "react-router";
import { api, call, type S } from "../../api/client";
import { ErrorNote, ProblemLine } from "../../components/Bits";
import { SkText } from "../../components/Skeleton";
import { useT } from "../../i18n";
import { kwTenths } from "../../lib/facts";
import { keyOf, type Level, type Node } from "./tree";

// useChain is the chain of one room, or of all when room is 0. Its key is the one the server's
// events name, so a change of a part, a cable or a reading brings it again.
export function useChain(room = 0, rack = 0, enabled = true) {
  return useQuery({
    queryKey: ["power-chain", room, rack],
    enabled,
    queryFn: () => call(api.GET("/power", { params: { query: { room_id: room || undefined, rack_id: rack || undefined } } })),
  });
}

// share is a load in percent of a rating, rounded, or null without a rating.
export const share = (w: number | null | undefined, rated: number | null | undefined) => (rated && w != null ? Math.round((100 * w) / rated) : null);

// tone is the colour of the words of a share: over the rating is bad, past 80 % is a warning.
export const tone = (pct: number | null) => (pct == null ? "" : pct > 100 ? "text-bad" : pct > 80 ? "text-warn" : "");

// Reach is how many times its rating the bars of a table go, 0 outside of one, and reachOf what a list
// needs: a quarter past the rating at least, and no more than twice, where the figures say the rest.
export const Reach = createContext(0);
export const reachOf = (list: { load?: number | null; rated?: number | null; worst?: number | null }[]) =>
  Math.min(2, list.reduce((most, n) => (n.rated ? Math.max(most, (n.load ?? 0) / n.rated, (n.worst ?? 0) / n.rated) : most), 1.25));

// Carry is a load against its rating: the load filled in the colour of power, the part past the
// rating in red, what it would carry if another part failed as a hollow stretch after it, and the
// rating as a tick. The bar is a quarter longer than the rating, or as long as the farthest load of
// its table takes (Reach): the ticks of a column stand in one line, and of two racks past their
// budgets the one that is farther past has the longer bar.
export function Carry({ load, rated, worst }: { load: number; rated: number; worst?: number | null }) {
  const reach = useContext(Reach) || reachOf([{ load, rated, worst }]);
  const x = (w: number) => Math.min(100, (100 * Math.max(0, w)) / (rated * reach));
  const at = (w: number) => `${x(w)}%`;
  const from = (a: number, b: number) => ({ left: at(a), width: `${x(b) - x(a)}%` });
  const over = (w: number) => w > rated;
  return (
    <span data-drawing aria-hidden="true" className="relative block h-2.5 w-full">
      <span className="track absolute inset-0" />
      <span className="absolute inset-y-0 left-0 origin-left [animation:grow_500ms_ease-out]" style={{ width: at(Math.min(load, rated)), background: "var(--watt)" }} />
      {over(load) && <span className="absolute inset-y-0" style={{ ...from(rated, load), background: "var(--bad-dot)" }} />}
      {worst != null && worst > load && (
        <span className="absolute inset-y-0 border border-dashed" style={{ ...from(load, worst), borderColor: over(worst) ? "var(--bad-dot)" : "var(--watt)" }} />
      )}
      <span className="absolute -top-0.5 -bottom-0.5 w-0.5 bg-[var(--ink)]" style={{ left: `calc(${at(rated)} - 1px)` }} />
    </span>
  );
}

// useLoadText is a load in words, so much of its rating, each with one digit after the point.
export function useLoadText() {
  const { t, locale } = useT();
  // Not read, it is a dash: 0.0 said that a part was there and idle, before anything was collected.
  return (load: number | null, rated: number | null | undefined) => {
    const now = load == null ? "-" : kwTenths(locale, load);
    return rated ? t("chain.load", { now, rated: kwTenths(locale, rated) }) : load == null ? now : t("chain.load.alone", { now });
  };
}

// partName is the name of a part, or that it is elsewhere for one that who is signed in does not see.
export const partName = (t: (key: string) => string, p: { name: string }) => p.name || t("teams.elsewhere.part");

// loadOf is what a part carries, or null while nothing says so.
export const loadOf = (n: Node) => (n.known ? n.load_w : null);

// Share is a load's share of its rating in its colour, or nothing without a rating.
export function Share({ load, rated }: { load: number; rated: number | null | undefined }) {
  const pct = share(load, rated);
  return pct == null ? null : <span className={`tabular-nums ${tone(pct) || "text-ink-2"}`}>{pct}%</span>;
}

// LoadWords is a load in words and its share, on one line where no column holds them: under a
// name on a phone, and in the facts of a PDU.
export function LoadWords({ load, rated }: { load: number | null; rated: number | null | undefined }) {
  const text = useLoadText();
  return (
    <span className="flex items-baseline gap-2 whitespace-nowrap tabular-nums">
      <span>{text(load, rated)}</span>
      {load != null && <Share load={load} rated={rated} />}
    </span>
  );
}

// LoadCells are a load in the three cells of a column of loads: the bar, the load against its
// rating and the share, each a cell of its own, the figures at the right, so that the shares of
// every row stand in one column however wide the words before them are. note goes under the load,
// for what a hover would otherwise be the only way to read. With wide the bar takes what the table has to
// spare, where there is little else in a row: from the name to its figures the eye follows the bar.
export function LoadCells({ load, rated, worst, className, title, note, none, wide }: { load: number | null; rated: number | null | undefined; worst?: number | null; className: string; title?: string; note?: string; none?: string; wide?: boolean }) {
  const { t } = useT();
  const text = useLoadText();
  // Each as wide as what it holds (w-[1%]): the room the table has to spare goes to the names, and
  // left a wide gap between the bar and its kilowatts.
  return (
    <>
      <td className={`${className} ${wide ? "" : "w-[1%]"}`} title={title}>
        <span className={wide ? "block" : "block w-[120px] max-lg:w-[108px] xl:w-[clamp(120px,11vw,320px)]"}>{rated ? <Carry load={load ?? 0} rated={rated} worst={worst} /> : <span className="text-xs text-ink-3">{none ?? t("chain.rated.none")}</span>}</span>
      </td>
      <td className={`${className} w-[1%] text-right tabular-nums ${note ? "py-1.5" : ""}`} title={title}>
        {text(load, rated)}
        {note && <span className="block text-xs text-ink-3">{note}</span>}
      </td>
      <td className={`${className} w-[1%] text-right`}>{load != null && <Share load={load} rated={rated} />}</td>
    </>
  );
}

// WorstWords is what a part would carry if another one failed, the part named.
export function WorstWords({ node: n }: { node: Node }) {
  const { t, locale } = useT();
  if (n.worst_w == null || !n.worst_if) return null;
  const pct = share(n.worst_w, n.rated_w);
  return (
    <span className={tone(pct) || "text-ink-2"}>
      {pct != null ? t("chain.worst", { pct, part: partName(t, n.worst_if) }) : t("chain.worst.kw", { kw: kwTenths(locale, n.worst_w), part: partName(t, n.worst_if) })}
    </span>
  );
}

// UPSWords is what the UPS of a source says: on mains or on its battery, and how long that lasts.
export function UPSWords({ ups }: { ups: NonNullable<Node["ups"]> }) {
  const { t } = useT();
  if (!ups.at) {
    return (
      <span className="inline-flex items-center gap-2 text-ink-3">
        <span className="dot" />
        {t("chain.ups.silent")}
      </span>
    );
  }
  const battery = ups.on_battery === true;
  const said = [
    ups.minutes_left != null && t("chain.ups.left", { min: Math.round(ups.minutes_left) }),
    ups.charge_pct != null && t("chain.ups.charge", { pct: Math.round(ups.charge_pct) }),
  ].filter(Boolean);
  return (
    <span className={`inline-flex flex-wrap items-center gap-x-2 ${battery ? "text-warn" : "text-ink-2"}`}>
      <span className={`dot ${battery ? "dot-warn" : "dot-ok"}`} />
      {t(battery ? "chain.ups.battery" : "chain.ups.online")}
      {said.length > 0 && <span className={battery ? "" : "text-ink-3"}>{said.join(", ")}</span>}
    </span>
  );
}

// wayOf is the circuit, panel and source above a PDU, as far as they are recorded.
export function wayOf(nodes: Node[], pdu: Node) {
  const find = (level: Level, id: number | null | undefined) => (id == null ? undefined : nodes.find((n) => n.level === level && n.id === id));
  const circuit = find("circuit", pdu.parent_id);
  const panel = find("panel", circuit?.parent_id);
  const source = find("source", panel?.parent_id);
  return { circuit, panel, source };
}

// WayWords names the circuit, panel and source of a PDU, each a link to it on the power page.
function WayWords({ nodes, pdu }: { nodes: Node[]; pdu: Node }) {
  const { t } = useT();
  const { circuit, panel, source } = wayOf(nodes, pdu);
  if (!circuit) return <span className="text-ink-3">{t("chain.on.none")}</span>;
  const words = [circuit.name, panel?.name, source ? (source.side ? `${source.name} (${source.side})` : source.name) : undefined].filter(Boolean).join(", ");
  return (
    <Link to={`/power?at=${keyOf("pdu", pdu.id)}`} className="hover:text-ink hover:underline">
      {words}
    </Link>
  );
}

// RackFeeds is a fact of a rack's page: the circuit and source each of its PDUs is on.
export function RackFeeds({ rack }: { rack: number }) {
  const { t } = useT();
  const q = useChain(0, rack);
  const pdus = (q.data?.nodes ?? []).filter((n) => n.level === "pdu");
  if (pdus.length === 0) return null;
  const list = pdus
    .map((p) => {
      const { circuit, source } = wayOf(q.data!.nodes, p);
      return circuit ? (source ? `${circuit.name} (${source.name})` : circuit.name) : null;
    })
    .filter((x): x is string => !!x);
  if (list.length === 0) return null;
  return (
    <Link to={`/power?at=${keyOf("pdu", pdus[0]!.id)}`} className="hover:text-ink hover:underline" title={pdus.map((p) => p.name).join(", ")}>
      {t("chain.rack.fed", { list: [...new Set(list)].join(", ") })}
    </Link>
  );
}

// PDUWay is the line of a PDU's page that says which circuit it is plugged into, and through
// which panel and source. onChange picks another, for those who may.
export function PDUWay({ device, onChange }: { device: S["Device"]; onChange?: (circuit: number | null) => void }) {
  const { t } = useT();
  const q = useChain(0, device.rack_id ?? 0);
  const nodes = q.data?.nodes ?? [];
  const me = nodes.find((n) => n.level === "pdu" && n.id === device.id);
  return (
    <>
      <dt className="self-baseline text-ink-3">{t("chain.on.circuit")}</dt>
      {/* A chain that cannot be read says so, where a skeleton would wait for it for ever. */}
      <dd className="flex flex-wrap items-center gap-x-3 gap-y-1 self-baseline">
        {q.error && !q.data ? <ProblemLine error={q.error} /> : !q.data ? <SkText w={160} /> : me ? <WayWords nodes={nodes} pdu={me} /> : <span className="text-ink-3">{t("chain.on.none")}</span>}
        {q.data && onChange && (
          <button className="btn btn-sm" onClick={() => onChange(me?.parent_id ?? null)}>
            {t(me?.parent_id ? "chain.move.short" : "chain.move.pick")}
          </button>
        )}
      </dd>
    </>
  );
}

// Feeds is the pane of a device's hardware that says where each of its power cords comes from,
// and for a PDU or a UPS which circuit it is on. Its faults of power point at it (#feeds).
export function Feeds({ device }: { device: S["Device"] }) {
  const { t } = useT();
  const { hash } = useLocation();
  const box = useRef<HTMLElement>(null);
  const feeder = (["pdu", "ups"] as string[]).includes(device.kind);
  const q = useQuery({ queryKey: ["feeds", device.id], queryFn: () => call(api.GET("/devices/{id}/feeds", { params: { path: { id: device.id } } })) });
  const chain = useChain(0, device.rack_id ?? 0, feeder);
  const ready = !!q.data && (!feeder || !!chain.data);
  // What could not be read of the two, the cords first: either stops the pane.
  const failed = q.error && !q.data ? q : feeder && chain.error && !chain.data ? chain : null;
  useEffect(() => {
    if (ready && hash === "#feeds") box.current?.scrollIntoView({ block: "start" });
  }, [ready, hash]);
  const cords = q.data?.cords ?? [];
  const me = feeder ? chain.data?.nodes.find((n) => n.level === "pdu" && n.id === device.id) : undefined;
  // A device with no cord on record that feeds nothing has no pane, unless a fault points here.
  if (q.data && cords.length === 0 && !feeder && hash !== "#feeds") return null;
  return (
    <section ref={box} id="feeds" className="panel mb-4 scroll-mt-16 overflow-hidden">
      <div className="pane-head">
        <h2>{t("chain.feeds")}</h2>
      </div>
      {failed ? (
        <div className="px-4 pb-4 sm:px-5">
          <ErrorNote error={failed.error} retry={() => failed.refetch()} />
        </div>
      ) : !ready ? (
        <div className="flex flex-col gap-2.5 px-4 pb-4 sm:px-5">
          <SkText w={320} />
          <SkText w={260} />
        </div>
      ) : (
        <>
          {feeder && (
            <dl className="grid grid-cols-[128px_minmax(0,1fr)] gap-x-4 gap-y-2.5 px-4 pb-4 sm:px-5">
              <dt className="text-ink-3">{t("chain.on.circuit")}</dt>
              <dd>{me ? <WayWords nodes={chain.data!.nodes} pdu={me} /> : <span className="text-ink-3">{t("chain.on.none")}</span>}</dd>
              {me && (
                <>
                  <dt className="text-ink-3">{t("chain.col.load")}</dt>
                  <dd className="flex flex-wrap items-center gap-x-3 gap-y-1">
                    {me.rated_w && (
                      <span className="w-40">
                        <Carry load={me.load_w} rated={me.rated_w} worst={me.worst_w} />
                      </span>
                    )}
                    <LoadWords load={loadOf(me)} rated={me.rated_w} />
                    {!me.known && <span className="text-ink-3">{t("chain.racks.unread")}</span>}
                    <WorstWords node={me} />
                  </dd>
                </>
              )}
            </dl>
          )}
          {/* With a dead power supply its other cables go elsewhere, and give nothing: the words say so. */}
          {q.data?.shared && <p className="flex items-center gap-2.5 px-4 pb-3 text-warn sm:px-5"><span className="dot dot-warn" />{t(`chain.feeds.${cords.some((c) => c.supply_out) ? "left" : "shared"}.${q.data.shared.level}`, { name: partName(t, q.data.shared) })}</p>}
          {cords.length > 0 ? (
            <div className="overflow-x-auto border-t border-line">
              <table className="table table-in">
                <thead>
                  <tr>
                    <th>{t("chain.feeds.port")}</th>
                    <th>{t("chain.feeds.pdu")}</th>
                    <th>{t("chain.feeds.way")}</th>
                    <th className="hidden sm:table-cell">{t("chain.col.side")}</th>
                  </tr>
                </thead>
                <tbody>
                  {cords.map((c) => (
                    <tr key={c.cable_id}>
                      <td className={c.supply_out ? "py-1.5" : ""}>
                        <span className="mono">{c.port}</span>
                        {/* The port of a dead power supply: its cable gives the device nothing. */}
                        {c.supply_out && <span className="flex items-center gap-2 text-xs text-warn"><span className="dot dot-warn" />{t("chain.supply_out", { name: c.supply_out })}</span>}
                      </td>
                      <td>
                        {c.pdu ? (
                          <span className="flex items-baseline gap-2">
                            {c.pdu.id ? (
                              <Link to={`/devices/${c.pdu.id}`} className="hover:underline">
                                {c.pdu.name}
                              </Link>
                            ) : (
                              <span className="text-ink-2">{t("teams.elsewhere.device")}</span>
                            )}
                            {c.outlet && <span className="mono text-ink-3">{c.outlet}</span>}
                          </span>
                        ) : (
                          <span className="text-ink-3">{t("chain.feeds.not_pdu")}</span>
                        )}
                      </td>
                      <td>{c.circuit ? [c.circuit.name, c.panel?.name, c.source?.name].filter(Boolean).join(", ") || t("teams.elsewhere") : c.pdu ? <span className="text-ink-3">{t("chain.feeds.no_circuit")}</span> : c.source ? c.source.name : null}</td>
                      <td className="hidden sm:table-cell">{c.side}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          ) : (
            !feeder && <p className="px-4 pb-4 text-ink-3 sm:px-5">{t("chain.feeds.none")}</p>
          )}
        </>
      )}
    </section>
  );
}
