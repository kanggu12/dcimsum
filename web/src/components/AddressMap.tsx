// The addresses of a network as pictures: a strip that says where in it they lie, for the list of
// networks, and for a small network a map with a cell for every address, to see who has it and to
// take a free one.
import { memo, useEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { createPortal } from "react-dom";
import type { S } from "../api/client";
import { useT } from "../i18n";
import { cellsOf, dhcpPart, type Cell, type CellKind } from "../lib/addressmap";
import { BAR } from "../lib/bar";

// AddressStrip is a network from its first address to its last, in runs: the more of a run is
// taken, the fuller its slat. The line under it is the range the DHCP server hands out.
export function AddressStrip({ prefix: p }: { prefix: S["Prefix"] }) {
  const { t } = useT();
  const runs = p.spread;
  if (!runs.length) return null;
  const each = p.size / runs.length;
  const dhcp = dhcpPart(p);
  return (
    <span className="relative block h-5 w-full" role="img" aria-label={t("ip.strip", { used: p.used, size: p.size.toLocaleString("en-US") })}>
      <span data-drawing className="flex h-[16px] items-end gap-px">
        {runs.map((n, i) => (
          // A run has whole slats only: the sliver of one more at its end stood against the next run's first.
          <span key={i} className="h-full min-w-0 flex-1">
            <span className="track relative block h-full [width:max(min(100%,3px),round(down,100%,var(--slat)))]">
              {n > 0 && <span className="absolute inset-x-0 bottom-0 bg-[var(--load)]" style={{ height: `${Math.max(18, Math.min(100, (100 * n) / each))}%` }} />}
            </span>
          </span>
        ))}
      </span>
      {dhcp && <span data-drawing className="absolute bottom-0 h-[2px] bg-[var(--ink-3)]" style={{ left: `${dhcp.from * 100}%`, right: `${(1 - dhcp.to) * 100}%` }} title={t("ip.dhcp")} />}
    </span>
  );
}

// How each kind of cell is drawn. The kinds differ in form as well as in colour: solid is a
// machine, hatched is set aside, and a line along the foot is the DHCP server's to give, as under
// the strip in the list of networks.
const hatch = (c: string) => `repeating-linear-gradient(135deg, ${c} 0 2px, transparent 2px 5px)`;
const looks: Record<CellKind, CSSProperties> = {
  free: { background: "var(--track)" },
  dhcp: { background: "linear-gradient(var(--ink-3), var(--ink-3)) bottom / 100% 2px no-repeat, var(--track)" },
  // A step darker than the measure of work, whose blue is too light for a number on it.
  host: { background: "color-mix(in oklab, var(--load) 88%, black)", color: "var(--on-mark)" },
  // Steel, and no second blue beside that of a host: the two are told apart at a glance.
  bmc: { background: "var(--cell-bmc)", color: "#fff" },
  // A quarter of it: at 30 a number on it read at 4:1 in the dark, over the brightest of the page behind.
  seen: { background: "color-mix(in oklab, var(--load) 24%, var(--track))", color: "var(--ink)" },
  reserved: { background: `${hatch("color-mix(in oklab, var(--load) 55%, transparent)")}, var(--track)`, boxShadow: "inset 0 0 0 1px var(--load)" },
  gateway: { background: "var(--primary)", color: "var(--on-primary)" },
  conflict: { background: "color-mix(in oklab, var(--bad-dot) 93%, black)", color: "var(--on-mark)" },
  edge: { background: "transparent", boxShadow: "inset 0 0 0 1px var(--line)" },
};
const shown: CellKind[] = ["host", "bmc", "seen", "reserved", "gateway", "dhcp", "free", "conflict"];

type Props = { prefix: S["Prefix"]; used: S["AddressUse"][]; onTake?: (address: string) => void; onOpen: (c: Cell) => void };

export function AddressMap({ prefix, used, onTake, onOpen }: Props) {
  const { t } = useT();
  const cells = useMemo(() => cellsOf(prefix, used), [prefix, used]);
  const [over, setOver] = useState<{ cell: Cell; at: DOMRect } | null>(null);
  // The kind pointed at or pressed in the legend; the others step back.
  const [only, setOnly] = useState<CellKind | null>(null);
  const [focus, setFocus] = useState(-1);
  const grid = useRef<HTMLDivElement>(null);
  // The card goes with its cell as the page is scrolled, and not under the bar.
  const on = over?.cell.address;
  useEffect(() => {
    if (!on) return;
    const follow = () => {
      const at = grid.current?.querySelector(`[data-address="${on}"]`)?.getBoundingClientRect();
      setOver((o) => (o && at && at.bottom > BAR ? { ...o, at } : null));
    };
    window.addEventListener("scroll", follow, { passive: true });
    return () => window.removeEventListener("scroll", follow);
  }, [on]);
  if (!cells) return null;
  const count = new Map<CellKind, number>();
  for (const c of cells) count.set(c.kind, (count.get(c.kind) ?? 0) + 1);
  // One stop for Tab; the arrows go from cell to cell, up and down by the width of a row.
  const start = focus >= 0 ? focus : Math.max(0, cells.findIndex((c) => c.use));
  const onKey = (e: React.KeyboardEvent) => {
    const cols = getComputedStyle(grid.current!).gridTemplateColumns.split(" ").length;
    const by = { ArrowRight: 1, ArrowLeft: -1, ArrowDown: cols, ArrowUp: -cols }[e.key];
    if (!by) return;
    e.preventDefault();
    // From the cell in hand, which a press may have put there as well as a key.
    const to = Math.max(0, [...grid.current!.children].indexOf(document.activeElement!)) + by;
    if (to < 0 || to >= cells.length) return;
    setFocus(to);
    (grid.current!.children[to] as HTMLElement).focus();
  };
  const big = cells.length > 256;
  return (
    <section className="panel mb-4 px-4 pt-3 pb-5 sm:px-5" aria-label={t("ip.map")}>
      <div className="mb-3 flex flex-wrap items-center gap-x-5 gap-y-1">
        <h2 className="leading-7">{t("ip.map")}</h2>
        {/* On a phone under the name, its signs in line with it: each entry is pressed, and has 8 px
            of its own round it. */}
        <div className="-mx-2 flex flex-wrap items-center gap-x-1 gap-y-1">
        {shown
          .filter((k) => count.has(k))
          .map((k) => (
            <button
              key={k}
              className={`flex h-7 items-center gap-2 rounded-xs px-2 text-ink-2 hover:bg-[var(--hover)] hover:text-ink ${only === k ? "bg-[var(--hover)] text-ink" : ""}`}
              aria-pressed={only === k}
              onClick={() => setOnly(only === k ? null : k)}
            >
              <span data-drawing aria-hidden="true" className="h-3 w-3.5 flex-none" style={looks[k]} />
              {t(`ip.map.${k}`)} <span className="tabular-nums text-ink">{count.get(k)}</span>
            </button>
          ))}
        </div>
      </div>
      <div
        ref={grid}
        role="group"
        aria-label={t("ip.map")}
        onKeyDown={onKey}
        onPointerLeave={() => setOver(null)}
        className={`grid gap-[2px] ${big ? "grid-cols-[repeat(32,minmax(0,1fr))] lg:grid-cols-[repeat(64,minmax(0,1fr))]" : "grid-cols-[repeat(16,minmax(0,1fr))] lg:grid-cols-[repeat(32,minmax(0,1fr))]"}`}
      >
        {cells.map((c, i) => (
          <MapCell key={c.address} cell={c} big={big} tab={i === start} dim={!!only && only !== c.kind} can={!!c.use || (!!onTake && c.kind !== "edge")} onOver={setOver} onPress={c.use ? onOpen : onTake ? (x) => onTake(x.address) : undefined} />
        ))}
      </div>
      {over && <Card at={over.at}>{over.cell.use ? <Who use={over.cell.use} /> : <Free cell={over.cell} can={!!onTake} />}</Card>}
    </section>
  );
}

// MapCell is one address: its last number, on what has it.
const MapCell = memo(function MapCell({ cell: c, big, tab, dim, can, onOver, onPress }: { cell: Cell; big: boolean; tab: boolean; dim: boolean; can: boolean; onOver: (o: { cell: Cell; at: DOMRect } | null) => void; onPress?: (c: Cell) => void }) {
  const { t } = useT();
  const names = [...new Set((c.use?.uses ?? []).map((u) => u.device_name || u.name).filter(Boolean))];
  const see = (e: { currentTarget: HTMLElement }) => onOver({ cell: c, at: e.currentTarget.getBoundingClientRect() });
  return (
    <button
      type="button"
      data-address={c.address}
      data-kind={c.kind}
      tabIndex={tab ? 0 : -1}
      aria-disabled={!can}
      aria-label={[c.address, t(`ip.map.${c.kind}`), ...names].join(", ")}
      className={`flex items-center justify-center overflow-hidden text-[11px] leading-none tabular-nums transition-opacity duration-150 hover:outline-2 hover:outline-[var(--ink)] ${big ? "h-3" : "h-[22px] pointer-coarse:h-7"} ${c.use ? "" : "text-ink-2"} ${dim ? "opacity-25" : ""} ${can ? "" : "cursor-default"}`}
      style={looks[c.kind]}
      onPointerEnter={see}
      onFocus={see}
      onBlur={() => onOver(null)}
      onClick={() => can && onPress?.(c)}
    >
      {/* A phone's cells are too narrow for three digits, and pressing one says which it is. The
          number of a reserved address stands on a plate: straight on the hatching its strokes and
          the lines ran into each other. */}
      {!big && c.kind !== "edge" ? <span className={`max-sm:hidden ${c.kind === "reserved" ? "rounded-xs bg-[var(--panel)] px-1 py-[3px]" : ""}`}>{c.last}</span> : null}
    </button>
  );
});

// Card is what a cell says, beside it: over it, and under it near the top of the window.
function Card({ at, children }: { at: DOMRect; children: ReactNode }) {
  const left = Math.max(12, Math.min(window.innerWidth - 292, at.left + at.width / 2 - 140));
  const under = at.top < 160;
  return createPortal(
    <div data-hover-card className="glass-strong pointer-events-none fixed z-50 w-[280px] rounded-[var(--r-md)] px-3 py-2.5" style={{ left, ...(under ? { top: at.bottom + 10 } : { bottom: window.innerHeight - at.top + 10 }) }}>
      {children}
    </div>,
    document.body,
  );
}

function Who({ use }: { use: S["AddressUse"] }) {
  const { t } = useT();
  return (
    <>
      <div className="mono font-medium">{use.address}</div>
      <ul className="mt-1.5 grid gap-1">
        {use.uses.map((u, i) => (
          <li key={i} className="flex items-baseline gap-2">
            <span className="min-w-0 truncate">{u.device_name || u.name || t(u.kind === "elsewhere" ? "teams.elsewhere" : "ip.use.reserved")}</span>
            <span className="ml-auto flex-none text-ink-3">{t(`ip.use.${u.kind}`, { iface: u.interface ?? "" })}</span>
          </li>
        ))}
      </ul>
      {use.conflict && <div className="mt-1.5 text-bad">{t("ip.conflict")}</div>}
    </>
  );
}

function Free({ cell: c, can }: { cell: Cell; can: boolean }) {
  const { t } = useT();
  return (
    <>
      <div className="mono font-medium">{c.address}</div>
      <div className="mt-1 text-ink-2">{t(`ip.map.${c.kind}`)}</div>
      {can && c.kind !== "edge" && <div className="mt-1 text-ink-3">{t("ip.map.take")}</div>}
    </>
  );
}
