// The search of the header, opened with "/" or Ctrl+K from any page. Before anything is typed it
// offers what was looked at last, what can be added, and every page. Typed into, it finds devices by
// name, address, serial or MAC, racks and rooms by name, what else is written on something (a cable's
// label, a circuit or a panel, a work order, a spare part), and pages by their names; Enter opens the
// first. With a floor plan open, a rack and what stands in one are shown on it: Enter goes there, and
// Ctrl+Enter to their own page.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Activity, ArrowLeftRight, Bell, Bookmark, Boxes, Cable, CalendarClock, ClipboardList, Columns3, GitCompare, Images, KeyRound, LayoutDashboard, ListChecks, type LucideIcon, Map as MapIcon, MapPinned, Network, Package, Plus, Ruler, ScrollText, Search, Server, Settings, SquareTerminal, Tag, TextCursorInput, TriangleAlert, Users, UsersRound, X, Zap } from "lucide-react";
import { Fragment, useEffect, useId, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useLocation } from "react-router";
import { api, call, type S } from "../api/client";
import { useManyRooms } from "../api/queries";
import { useT } from "../i18n";
import { recent, type Seen } from "../lib/recent";
import { useDebounced } from "./Fields";
import { can, main, mayGo, more } from "./Header";
import { HealthDot } from "./Health";
import { useEscape } from "./Layer";
import { Railed } from "./Railed";
import { composing, usePointed } from "./listKeys";
import { viewPath } from "../lib/views";
import { useViews } from "./Views";

type Hit = S["Hit"];
type Found = { rack: S["Rack"]; device?: undefined } | { device: S["Device"]; rack?: undefined };

// One row of the list: something found, something seen before, or a place to go.
// plan is where on the floor plan it is, while one is open.
type Entry = { to: string; plan?: string; group?: string } & ({ found: Found } | { hit: Hit } | { seen: Seen } | { page: string; icon: LucideIcon; of?: string });

// planPath is a rack on its room's plan, and with a device that one marked in it.
export const planPath = (room: number, rack: number, device?: number) => `/plan/${room}?rack=${rack}${device ? `&device=${device}` : ""}`;
const planOf = (f: Found) => (f.rack ? planPath(f.rack.room_id, f.rack.id) : f.device.room_id && f.device.rack_id ? planPath(f.device.room_id, f.device.rack_id, f.device.id) : undefined);

const pathOf = (f: Found) => (f.rack ? `/racks/${f.rack.id}` : `/devices/${f.device.id}`);
const seenPath = (s: Seen) => `/${{ room: "plan", rack: "racks", device: "devices" }[s.kind]}/${s.id}`;
const seenIcon = { device: Server, rack: Columns3, room: MapIcon } as const;

// The sign of each page, by its address. Every page of the menu has one: a page without one
// left the palette with nothing to draw, and it took the whole screen down.
export const icons: Record<string, LucideIcon> = {
  "/": LayoutDashboard,
  "/plan": MapIcon,
  "/racks": Columns3,
  "/racks/find": MapPinned,
  "/racks/reserved": CalendarClock,
  "/power": Zap,
  "/photos": Images,
  "/devices": Server,
  "/monitor": Activity,
  "/issues": TriangleAlert,
  "/cables": Cable,
  "/ip": Network,
  "/drift": GitCompare,
  "/jobs": ListChecks,
  "/consoles": SquareTerminal,
  "/work": ClipboardList,
  "/clusters": Boxes,
  "/teams": UsersRound,
  "/models": Ruler,
  "/spares": Package,
  "/labels": Tag,
  "/access": KeyRound,
  "/audit": ScrollText,
  "/import": ArrowLeftRight,
  "/alerts": Bell,
  "/fields": TextCursorInput,
  "/users": Users,
  "/settings": Settings,
};

// What can be added from anywhere: each list opens its own form when asked so (lib/adding.ts).
const adds = [
  { to: "/devices?add=1", key: "devices.add" },
  { to: "/racks?add=1", key: "racks.add" },
  { to: "/cables?add=1", key: "cables.add" },
  { to: "/ip?add=1", key: "ip.add" },
  { to: "/work?add=1", key: "work.new" },
  { to: "/models?add=1", key: "models.add" },
];

// What the search finds besides devices and racks, which have searches of their own over all their
// fields: how many of each, and the sign and the address of one. A part of the power chain is pointed
// at on the page of it, a cable is alone in its list.
const others: Hit["entity"][] = ["room", "team", "cable", "power_source", "power_panel", "power_circuit", "work_order", "spare", "rack_reservation"];
const OF_EACH = 4;
export const hitPath = (h: Pick<Hit, "entity" | "id">): string => {
  switch (h.entity) {
    case "room":
      return `/plan/${h.id}`;
    case "team":
      return `/teams/${h.id}`;
    case "rack":
      return `/racks/${h.id}`;
    case "device":
      return `/devices/${h.id}`;
    case "cable":
      return `/cables?cable=${h.id}`;
    case "work_order":
      return `/work/${h.id}`;
    case "spare":
      return `/spares?part=${h.id}`;
    case "rack_reservation":
      return `/racks/reserved?reservation=${h.id}`;
    // power_source, power_panel, power_circuit
    default:
      return `/power?at=${h.entity.replace("power_", "")}:${h.id}`;
  }
};
const hitIcon: Record<string, LucideIcon> = { room: MapIcon, team: UsersRound, cable: Cable, power_source: Zap, power_panel: Zap, power_circuit: Zap, work_order: ClipboardList, spare: Package, rack_reservation: CalendarClock };
// The lists that take the same words, for the kinds of which there are more than are shown.
const listOf: Partial<Record<string, (q: string) => string>> = {
  cable: (q) => `/cables?q=${encodeURIComponent(q)}`,
  work_order: (q) => `/work?show=all&q=${encodeURIComponent(q)}`,
  spare: (q) => `/spares?q=${encodeURIComponent(q)}`,
  rack_reservation: (q) => `/racks/reserved?q=${encodeURIComponent(q)}`,
};

// foundOf puts racks and devices in one list: a rack named as the text starts comes first, as
// "A01" means the rack and not the devices whose notes speak of it; the other racks come last.
export function foundOf(q: string, racks: S["Rack"][], devices: S["Device"][]): Found[] {
  const named = racks.filter((r) => r.name.toLowerCase().startsWith(q.toLowerCase()));
  const rest = racks.filter((r) => !named.includes(r));
  return [...named.map((rack) => ({ rack })), ...devices.map((device) => ({ device })), ...rest.map((rack) => ({ rack }))];
}

// hitsOf parts what is named just as typed from the rest: a circuit read off its breaker comes before
// the devices whose names hold the same letters, and what only holds them after those.
export function hitsOf<H extends { name: string }>(q: string, hits: H[]): { exact: H[]; rest: H[] } {
  const low = q.toLowerCase();
  return { exact: hits.filter((h) => h.name.toLowerCase() === low), rest: hits.filter((h) => h.name.toLowerCase() !== low) };
}

// pagesOf are the pages whose name holds what is typed, the one named exactly so apart: it comes
// before everything found, as a whole page name typed out means the page.
export function pagesOf<P extends { page: string }>(q: string, pages: P[]): { exact: P[]; rest: P[] } {
  const low = q.toLowerCase();
  const held = pages.filter((p) => p.page.toLowerCase().includes(low));
  return { exact: held.filter((p) => p.page.toLowerCase() === low), rest: held.filter((p) => p.page.toLowerCase() !== low) };
}

// whyOf is what a device was found by when that is not its name or its address, which stand in its
// row anyway: the BMC's address or the serial that was typed, so that one sees it is the right one.
// key is the name of that field in the words of the device form, or nothing for a tag.
export function whyOf(q: string, d: S["Device"]): { key?: string; value: string } | undefined {
  const word = q.toLowerCase().split(/\s+/).find((w) => w && !d.name.toLowerCase().includes(w) && !(d.host_ip ?? "").includes(w));
  if (!word) return undefined;
  const o = d.observed;
  const fields: [string | undefined, string | null | undefined][] = [
    ["device.bmc_address", d.bmc_address],
    ["device.snmp_address", d.snmp_address],
    ["device.serial", d.recorded_serial],
    ["device.serial", o.serial],
    ["device.hostname", d.recorded_hostname],
    ["device.hostname", o.hostname],
    ["device.asset_tag", d.asset_tag],
    ["device.model", d.recorded_model],
    ["device.model", o.model],
    ...d.nodes.flatMap((n): [string, string][] => [["clusters.col.node", n.node], ["clusters.col.cluster", n.cluster]]),
    ...(d.tags ?? []).map((t): [undefined, string] => [undefined, t]),
  ];
  const hit = fields.find(([, v]) => v?.toLowerCase().includes(word));
  return hit && { key: hit[0], value: hit[1]! };
}

export function SearchPalette({ me, onClose, onPick }: { me: S["Me"]; onClose: () => void; onPick: (path: string, onPlan: boolean) => void }) {
  const { t } = useT();
  const [q, setQ] = useState("");
  const [active, setActive] = useState(0);
  const manyRooms = useManyRooms();
  const pointed = usePointed(setActive);
  const dq = useDebounced(q.trim(), 150);
  const res = useQuery({
    queryKey: ["devices", "search", dq],
    queryFn: () => call(api.GET("/devices", { params: { query: { q: dq, limit: 12 } } })),
    enabled: dq.length > 0,
    placeholderData: (prev) => prev,
  });
  const rackRes = useQuery({
    queryKey: ["racks", "search", dq],
    queryFn: () => call(api.GET("/racks", { params: { query: { q: dq, limit: 5 } } })),
    enabled: dq.length > 0,
    placeholderData: (prev) => prev,
  });
  // What is written on the rest. It goes with none of the lists' keys, as it is of many kinds; it is
  // asked for with each text and kept a moment.
  const hitRes = useQuery({
    queryKey: ["search", dq],
    queryFn: () => call(api.GET("/search", { params: { query: { q: dq, kind: others, limit: OF_EACH } } })),
    enabled: dq.length > 0,
    placeholderData: (prev) => prev,
    staleTime: 5000,
  });
  // What was seen last, as it was when the search opened.
  const [last] = useState(recent);
  const here = `${useLocation().pathname}/`;
  const qc = useQueryClient();
  const room = Number(/^\/plan\/(\d+)\//.exec(here)?.[1] ?? 0);
  const places = useMemo(() => {
    const go = (list: typeof main) => list.filter((i) => mayGo(me, i)).map((i) => ({ to: i.to, page: t(i.key), icon: icons[i.to]! }));
    const add = can(me, "operator") ? adds.map((a) => ({ to: a.to, page: t(a.key), icon: Plus })) : [];
    // The photos have no place in the menu: they are found here and on the list of racks.
    const all = [...main, ...more];
    all.splice(all.findIndex((i) => i.to === "/devices") + 1, 0, { to: "/photos", key: "photos.title" });
    // Nor have the search for a place and the reservations, which are parts of the racks.
    all.splice(all.findIndex((i) => i.to === "/racks") + 1, 0, { to: "/racks/find", key: "space.title" }, { to: "/racks/reserved", key: "reserved.title" });
    return { add, go: go(all) };
  }, [me, t]);
  // The saved views, each with the list it is of.
  const saved = useViews();
  const views = useMemo(() => {
    const open = new Map(places.go.map((p) => [p.to, p.page]));
    return (saved.data?.items ?? []).filter((v) => open.has(`/${v.page}`)).map((v) => ({ to: viewPath(v), page: v.name, icon: Bookmark, of: open.get(`/${v.page}`) }));
  }, [saved.data, places]);
  const items = useMemo((): Entry[] => {
    // What was looked at before is known by its number alone: it is on the plan where the plan has it.
    const seenOn = (seen: Seen) => {
      if (!room || seen.kind === "room") return undefined;
      if (seen.kind === "rack") return qc.getQueryData<{ items: S["Rack"][] }>(["racks", { room }])?.items.some((r) => r.id === seen.id) ? planPath(room, seen.id) : undefined;
      const d = qc.getQueryData<{ items: S["Device"][] }>(["devices", { room, all: true }])?.items.find((x) => x.id === seen.id);
      return d?.rack_id ? planPath(room, d.rack_id, d.id) : undefined;
    };
    if (!dq)
      return [
        // Not the page one is on: that is no place to go.
        ...last.filter((seen) => !here.startsWith(`${seenPath(seen)}/`)).slice(0, 6).map((seen) => ({ to: seenPath(seen), plan: seenOn(seen), seen, group: t("nav.search.recent") })),
        ...views.slice(0, 5).map((v) => ({ ...v, group: t("views.title") })),
        ...places.add.map((p) => ({ ...p, group: t("nav.search.do") })),
        ...places.go.map((p) => ({ ...p, group: t("nav.search.go") })),
      ];
    const devices = res.data?.items ?? [];
    const { exact, rest } = pagesOf<{ to: string; page: string; icon: LucideIcon; of?: string }>(dq, [...views, ...places.go, ...places.add]);
    const hits = hitsOf(dq, hitRes.data?.items ?? []);
    const hitOf = (hit: Hit) => ({ to: hitPath(hit), hit });
    return [
      ...exact,
      ...hits.exact.map(hitOf),
      ...foundOf(dq, rackRes.data?.items ?? [], devices).map((found) => ({ to: pathOf(found), plan: room ? planOf(found) : undefined, found })),
      ...hits.rest.map(hitOf),
      ...rest,
      ...(hitRes.data?.more ?? []).flatMap((k) => (listOf[k] ? [{ to: listOf[k](dq), page: t("nav.search.more_of", { kind: t(`nav.search.kind.${k}`), q: dq }), icon: Search }] : [])),
      // More than are shown here: the list has them all, with its filters.
      ...((res.data?.total ?? 0) > devices.length ? [{ to: `/devices?q=${encodeURIComponent(dq)}`, page: t("nav.search.all", { q: dq, n: res.data!.total }), icon: Search }] : []),
    ];
  }, [dq, rackRes.data, res.data, hitRes.data, last, here, places, views, t, room, qc]);
  // open goes to a row: on the plan where one is open and it is on it, or with page to its page.
  const open = (e: Entry, page = false) => (e.plan && !page ? onPick(e.plan, true) : onPick(e.to, false));
  useEffect(() => setActive(0), [dq]);
  // The list is of what is typed now only once the typing has settled and its answer is in; until
  // then it still shows what the text before found. Enter pressed before that waits for it, and
  // then opens the first device the whole text finds: "web-0" then "2" and Enter opened web-01.
  const settled = q.trim() === dq && (!dq || [res, rackRes, hitRes].every((r) => r.isError || (r.data !== undefined && !r.isPlaceholderData)));
  const [waiting, setWaiting] = useState<"plan" | "page" | null>(null);
  useEffect(() => {
    if (!waiting || !settled) return;
    setWaiting(null);
    if (items[0]) open(items[0], waiting === "page");
    // eslint-disable-next-line react-hooks/exhaustive-deps -- open is made of onPick alone
  }, [waiting, settled, items, onPick]);
  // The row the arrows went to is brought into sight; the pointer's is already.
  const box = useRef<HTMLUListElement>(null);
  const id = useId();
  const go = (n: number) => {
    const at = Math.max(0, Math.min(items.length - 1, n));
    setActive(at);
    box.current?.querySelectorAll('[role="option"]')[at]?.scrollIntoView({ block: "nearest" });
    // The first row's heading too: without it the list looked as if it began in its middle.
    if (at === 0) box.current?.scrollTo({ top: 0 });
  };
  // Escape closes the search only: it is the top layer, over any sheet it was opened on. A key
  // listener of its own closed the sheet under it too.
  useEscape(onClose);
  const onKey = (e: React.KeyboardEvent) => {
    if (composing(e)) return;
    if (e.key === "ArrowDown") go(active + 1);
    else if (e.key === "ArrowUp") go(active - 1);
    else if (e.key === "Enter" && !settled) setWaiting(e.ctrlKey || e.metaKey ? "page" : "plan");
    else if (e.key === "Enter" && items[active]) open(items[active], e.ctrlKey || e.metaKey);
    // The field is the one stop of the search, so Tab stays on it: it went on to the page under
    // the shade, where the next keys typed went.
    else if (e.key !== "Tab") return;
    e.preventDefault();
  };
  return createPortal(
    <div className="fixed inset-0 z-[60] veil px-4 pt-[12vh] [animation:fade-in_120ms]" onMouseDown={onClose}>
      <div className="glass-sheet mx-auto w-full max-w-[600px] overflow-hidden rounded-[var(--r-xl)] [animation:pop-in_380ms_var(--spring)]" onMouseDown={(e) => e.stopPropagation()}>
        <div className="flex items-center gap-3 px-4">
          <Search size={16} className="flex-none text-ink-3" />
          <input
            autoFocus
            className="h-12 min-w-0 flex-1 bg-transparent text-[15px] outline-none placeholder:text-ink-3"
            placeholder={t("nav.search.hint")}
            value={q}
            onChange={(e) => setQ(e.target.value)}
            onKeyDown={onKey}
            aria-label={t("nav.search")}
            aria-controls={items.length ? id : undefined}
            aria-activedescendant={items[active] ? `${id}${active}` : undefined}
          />
          <kbd className="max-sm:hidden!">Esc</kbd>
          {/* A phone has no Escape key. */}
          <button className="btn btn-quiet btn-icon -mr-2 pointer-coarse:-mr-3 sm:hidden" onClick={onClose} aria-label={t("action.close")}>
            <X size={16} />
          </button>
        </div>
        {items.length > 0 && (
          // The first row begins at the rule, and the last ends at the foot: lit a few px from either,
          // it drew two lines close together.
          <Railed>
            <ul ref={box} id={id} className="max-h-[min(70vh,560px)] scroll-py-2 overflow-y-auto border-t border-line" role="listbox" aria-label={t("nav.search")}>
              {items.map((e, i) => (
                <Fragment key={e.to}>
                  {e.group && e.group !== items[i - 1]?.group && (
                    <li role="presentation" className={`px-4 pb-1 text-ink-3 ${i ? "mt-2 border-t border-line pt-3" : "pt-3"}`}>
                      {e.group}
                    </li>
                  )}
                  <li
                    id={`${id}${i}`}
                    data-found={"found" in e ? (e.found.rack ? "rack" : "device") : "hit" in e ? e.hit.entity : "seen" in e ? "seen" : "page"}
                    role="option"
                    aria-selected={i === active}
                    // One line on a wide window; on a phone the name has a line of its own, over the
                    // address and the rack: beside them it was cut to its first letter.
                    className={`flex min-h-9 cursor-pointer flex-wrap items-center gap-x-3 px-4 py-1.5 max-sm:last:pb-2.5 sm:flex-nowrap sm:py-0 ${i === active ? "bg-[var(--hover)]" : ""}`}
                    onMouseMove={pointed(i)}
                    onClick={(p) => open(e, p.ctrlKey || p.metaKey)}
                  >
                    {"found" in e ? <FoundRow found={e.found} rooms={manyRooms} q={dq} /> : "hit" in e ? <HitRow hit={e.hit} /> : "seen" in e ? <SeenRow seen={e.seen} /> : <PageRow name={e.page} icon={e.icon} of={e.of} />}
                  </li>
                </Fragment>
              ))}
            </ul>
          </Railed>
        )}
        {items.some((e) => e.plan) && (
          // Two ways to one thing: which key goes where. A finger goes to the plan, whose panel opens
          // the page.
          <div className="flex h-9 items-center gap-5 border-t border-line px-4 text-xs text-ink-2 max-sm:hidden" data-ways="">
            <span className="flex items-center gap-1.5">
              <kbd>Enter</kbd> {t("nav.search.on_plan")}
            </span>
            <span className="flex items-center gap-1.5">
              <kbd>Ctrl+Enter</kbd> {t("nav.search.its_page")}
            </span>
          </div>
        )}
        {dq && settled && items.length === 0 && <div className="border-t border-line px-4 py-6 text-center text-ink-3">{t("nav.search.none")}</div>}
      </div>
    </div>,
    document.body,
  );
}

// The sign at the head of a row, under the glass of the field and as wide with its margins, so that the
// names start where what is typed does. A status mark has the same middle.
const sign = "mx-px flex-none text-ink-2";

// FoundRow is a device or a rack found: its name, its address, and where it stands.
function FoundRow({ found: f, rooms, q }: { found: Found; rooms: boolean; q: string }) {
  const { t } = useT();
  if (f.rack)
    return (
      <>
        <Columns3 size={14} className={sign} aria-label={t("plan.tool.rack")} />
        <span className="mono min-w-0 flex-1 truncate font-medium max-sm:basis-[calc(100%-40px)]">{f.rack.name}</span>
        <span className="truncate text-ink-3 max-sm:ml-7 max-sm:flex-1">{t("plan.racks.devices", { n: f.rack.devices })}</span>
        <span className="max-w-[60%] flex-none truncate text-right text-ink-2 sm:w-[200px]">{f.rack.room_name}</span>
      </>
    );
  const d = f.device;
  const why = whyOf(q, d);
  return (
    <>
      {/* How it is doing, as the list of devices has it. */}
      <span className="mx-1 flex flex-none">
        <HealthDot state={d.health} />
      </span>
      <span className="min-w-0 flex-1 truncate font-medium max-sm:basis-[calc(100%-40px)]">{d.name}</span>
      <span className="truncate text-ink-3 max-sm:ml-7 max-sm:flex-1">
        {why?.key && <span className="mr-1.5">{t(why.key)}</span>}
        <span className={`mono ${why ? "text-ink-2" : ""}`}>{why ? why.value : d.host_ip}</span>
      </span>
      {/* The rack as the device list writes it: its name, the unit dimmer after it. */}
      <span className="mono max-w-[60%] flex-none truncate text-right text-ink-2 sm:w-[200px]">
        {rooms && d.room_name && <span className={`font-sans text-ink-3 ${d.rack_name ? "mr-1.5" : ""}`}>{d.room_name}</span>}
        {d.rack_name}
        {d.rack_name && d.position_u ? <span className="text-ink-3"> U{d.position_u}</span> : null}
      </span>
    </>
  );
}

// HitRow is one of the other things: its name, what tells it from another of that name, and at the
// right what it is and where, as the sign alone does not say which of the power's parts it is.
function HitRow({ hit: h }: { hit: Hit }) {
  const { t } = useT();
  const Icon = hitIcon[h.entity] ?? Search;
  return (
    <>
      <Icon size={14} className={sign} />
      <span className="min-w-0 flex-1 truncate font-medium max-sm:basis-[calc(100%-40px)]">{h.name}</span>
      {h.detail && <span className="min-w-0 truncate text-ink-3 max-sm:ml-7 max-sm:flex-1">{h.detail}</span>}
      <span className={`max-w-[60%] flex-none truncate text-ink-2 sm:w-[200px] sm:text-right ${h.detail ? "text-right" : "max-sm:ml-7"}`}>
        <span className={h.where || h.state ? "mr-1.5 text-ink-3" : "text-ink-3"}>{t(`nav.search.kind.${h.entity}`)}</span>
        {h.state ? t(`work.state.${h.state}`) : h.where}
      </span>
    </>
  );
}

// SeenRow is something looked at before: its sign, its name, and where it was then.
function SeenRow({ seen }: { seen: Seen }) {
  const Icon = seenIcon[seen.kind];
  return (
    <>
      <Icon size={14} className={sign} />
      <span className="min-w-0 flex-1 truncate font-medium">{seen.name}</span>
      {seen.where && <span className="max-w-[45%] truncate text-right text-ink-3">{seen.where}</span>}
    </>
  );
}

// PageRow is a page to go to, a saved view of one, or a thing to add.
function PageRow({ name, icon: Icon, of }: { name: string; icon: LucideIcon; of?: string }) {
  return (
    <>
      <Icon size={14} className={sign} />
      <span className="min-w-0 flex-1 truncate">{name}</span>
      {of && <span className="flex-none text-ink-3">{of}</span>}
    </>
  );
}
