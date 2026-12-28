// The dock: the consoles a person has open, along the foot of every page, so that a machine's
// shell stays in sight while its rack, its cables or its power is looked at. Its bar has a tab for
// each console; it can be drawn higher, fill the window, or shrink to the bar. The consoles live on
// the server: a page that is read again finds the ones it had.
import { useQuery } from "@tanstack/react-query";
import { ChevronDown, ChevronUp, Columns2, Maximize2, Minimize2, X } from "lucide-react";
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useNavigate } from "react-router";
import { api, call, type S } from "../../api/client";
import { useT } from "../../i18n";
import { at as path } from "../../lib/base";
import type { Kind } from "../../lib/console";
import { toFront } from "../../lib/giveway";
import { keep, recall } from "../../lib/keep";
import { useMatch } from "../../lib/match";
import { useToast } from "../Layer";
import { useProblemText } from "../Bits";
import { OwnAccount } from "./Open";
import { alone, ConsoleKeys, kindIcon, Pane, stripsOf, tabOf, Tools, useLook, type Look, type Tab } from "./Pane";

// Own is an account to sign in with in the place of the device's credential.
export type Own = { username: string; password: string };
export type SerialWay = "ipmi" | "ssh";
type Device = { id: number; name: string };
type Consoles = {
  // open opens a console in the dock, and join shows one that is open.
  // way is how a serial port is reached, when a person picked it.
  open: (d: Device, kind: Kind, own?: Own, way?: SerialWay) => void;
  join: (c: S["Console"]) => void;
};

const Ctx = createContext<Consoles | null>(null);
export const useConsoles = () => useContext(Ctx);

type Mode = "open" | "min" | "max";
const BAR = 40;
const LEAST = 160;
// How far it is from the edges of the window (sm:mx-3 and sm:mb-3 on it).
const APART = 12;
// The window from which two consoles stand beside each other, each with room for 80 characters.
const TWO = 1400;
// How long a console whose tab was closed goes on, for who closed it by mistake: as long as the note
// that gives it back.
const UNDO = 10_000;

// openConsole asks the server for a console on a device: about as wide as it will stand, so that what a
// shell prints first is not broken short.
export const openConsole = (device: number, kind: Kind, o: { own?: Own; way?: SerialWay; force?: boolean } = {}) =>
  call(
    api.POST("/devices/{id}/consoles", {
      params: { path: { id: device } },
      body: { kind, cols: Math.max(20, Math.min(500, Math.floor((window.innerWidth - 40) / 7.8))), rows: 24, ...(o.own ?? {}), ...(o.way ? { way: o.way } : {}), ...(o.force ? { force: true } : {}) },
    }),
  );

// What this window had open, for when its page is read again. Another window has its own.
type Kept = { ids: string[]; at?: string; mode: Mode };
const KEPT = "dcimsum.consoles";
const kept = (): Kept | undefined => {
  try {
    const v = JSON.parse(sessionStorage.getItem(KEPT) ?? "null");
    return v && Array.isArray(v.ids) ? v : undefined;
  } catch {
    return undefined;
  }
};
const keepTabs = (k: Kept) => {
  try {
    if (k.ids.length) sessionStorage.setItem(KEPT, JSON.stringify(k));
    else sessionStorage.removeItem(KEPT);
  } catch {
    // Not kept: a page that is read again begins without them.
  }
};

let made = 0;

export function ConsolesProvider({ me, children }: { me: S["Me"]; children: ReactNode }) {
  const [tabs, setTabs] = useState<Tab[]>([]);
  const [active, setActive] = useState("");
  // beside is the console that stands next to the active one, on a window that is wide enough.
  const [beside, setBeside] = useState("");
  const [mode, setMode] = useState<Mode>("open");
  const now = useRef(tabs);
  now.current = tabs;
  const at = useRef({ active, beside });
  at.current = { active, beside };
  const { t } = useT();
  const toast = useToast();
  const problem = useProblemText();
  // Consoles whose tabs were closed and that end in a moment, by their id.
  const ending = useRef(new Map<string, number>());
  const spare = useCallback((id: string) => {
    window.clearTimeout(ending.current.get(id));
    ending.current.delete(id);
  }, []);

  const patch = useCallback((key: string, p: Partial<Tab>) => setTabs((all) => all.map((x) => (x.key === key ? { ...x, ...p } : x))), []);
  const show = useCallback((key: string) => {
    // The two change places, and stay where they stand.
    if (key === at.current.beside) setBeside(at.current.active);
    setActive(key);
    setMode((m) => (m === "min" ? "open" : m));
  }, []);

  const start = useCallback(
    async (key: string, device: Device, kind: Kind, o: { own?: Own; way?: SerialWay; force?: boolean } = {}) => {
      // The terminal stays, with what the console before printed.
      patch(key, { problem: undefined, end: undefined, id: undefined, seen: undefined, away: false, unsent: 0, quiet: false });
      try {
        const c = await openConsole(device.id, kind, o);
        // The port's one console, whose tab was closed a moment ago.
        spare(c.id);
        if (!now.current.some((x) => x.key === key)) {
          // Closed while it opened.
          if (c.opened_by_id === me.user.id && c.watching === 0) void api.DELETE("/consoles/{id}", { params: { path: { id: c.id } } });
          return;
        }
        const there = now.current.find((x) => x.id === c.id && x.key !== key);
        if (there) {
          // A serial port has one console, and it is in the dock already.
          setTabs((all) => all.filter((x) => x.key !== key));
          show(there.key);
          return;
        }
        patch(key, { id: c.id, ever: true, opener: c.opened_by_id, account: c.account });
      } catch (e) {
        patch(key, { problem: e });
      }
    },
    [me.user.id, patch, show, spare],
  );

  const open = useCallback(
    (d: Device, kind: Kind, own?: Own, way?: SerialWay) => {
      toFront();
      // One that is on its way is the one that is meant, and one that did not open is tried again where it says so. Another
      // is opened beside one that is there: pressed twice while it opened, two were, and signed in twice.
      const there = now.current.find((x) => x.device === d.id && x.kind === kind && !x.ever && (x.problem || (x.way === way && x.own === own?.username)));
      if (there) {
        patch(there.key, { asked: (there.asked ?? 0) + 1, ...(there.problem ? { own: own?.username, way } : {}) });
        show(there.key);
        if (there.problem) void start(there.key, d, kind, { own, way });
        return;
      }
      const key = `new ${++made}`;
      setTabs((all) => [...all, { key, device: d.id, name: d.name, kind, own: own?.username, way }]);
      show(key);
      void start(key, d, kind, { own, way });
    },
    [patch, show, start],
  );
  const join = useCallback(
    (c: S["Console"]) => {
      toFront();
      spare(c.id);
      const there = now.current.find((x) => x.id === c.id);
      if (!there) setTabs((all) => [...all, tabOf(c)]);
      show(there?.key ?? c.id);
    },
    [show, spare],
  );

  const drop = useCallback((key: string) => {
    const all = now.current;
    const i = all.findIndex((x) => x.key === key);
    const rest = all.filter((x) => x.key !== key);
    setTabs(rest);
    // The one beside it comes to the front.
    const { active: a, beside: b } = at.current;
    if (a === key) setActive(rest.find((x) => x.key === b)?.key ?? rest[Math.min(i, rest.length - 1)]?.key ?? "");
    if (a === key || b === key) setBeside("");
    if (!rest.length) setMode("open");
  }, []);
  // end ends the console on the server; the others who look are told who did.
  const end = useCallback(
    (tab: Tab) => {
      drop(tab.key);
      if (tab.id && !tab.end) call(api.DELETE("/consoles/{id}", { params: { path: { id: tab.id } } })).catch((e) => e?.status === 404 || toast(problem(e), "bad"));
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [drop, toast],
  );
  // close takes a tab away. A console that nobody else looks at ends with it, but not at once: what
  // runs in it went with one slip of the pointer. A page that is gone before leaves it to the server,
  // which ends what nobody looks at.
  const close = useCallback(
    (tab: Tab) => {
      const i = now.current.findIndex((x) => x.key === tab.key);
      drop(tab.key);
      const id = tab.id;
      if (!id || tab.end || !alone(tab, me)) return;
      ending.current.set(
        id,
        window.setTimeout(() => {
          ending.current.delete(id);
          end(tab);
        }, UNDO),
      );
      const back = () => {
        if (!ending.current.has(id)) return;
        spare(id);
        const { key, device, name, kind, opener, account, own, way } = tab;
        setTabs((all) => all.toSpliced(Math.min(i, all.length), 0, { key, device, name, kind, opener, account, own, way, id, ever: true }));
        show(key);
      };
      toast(t("console.closed", { name: tab.name }), "ok", { action: { label: t("console.undo"), run: back } });
    },
    [me, end, drop, show, spare, toast, t],
  );

  // What the page had before it was read again, if it is still there.
  const [back, setBack] = useState(false);
  useEffect(() => {
    const k = kept();
    if (!k?.ids.length || !me.can_console) return setBack(true);
    let gone = false;
    call(api.GET("/consoles"))
      .then((r) => {
        if (gone) return;
        const found = k.ids.map((id) => r.items.find((c) => c.id === id)).filter((c) => !!c);
        setTabs((all) => [...found.map((c) => ({ ...tabOf(c), restored: true })), ...all]);
        if (found.length) {
          setActive((a) => a || (found.find((c) => c.id === k.at) ?? found[0]!).id);
          setMode(k.mode);
        }
      })
      .catch(() => {})
      .finally(() => !gone && setBack(true));
    return () => {
      gone = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  useEffect(() => {
    if (back) keepTabs({ ids: tabs.filter((x) => x.id && !x.end).map((x) => x.id!), at: tabs.find((x) => x.key === active)?.id, mode });
  }, [back, tabs, active, mode]);

  const value = useMemo(() => (me.can_console ? { open, join } : null), [me.can_console, open, join]);
  return (
    <Ctx.Provider value={value}>
      {children}
      {tabs.length > 0 && <Dock me={me} tabs={tabs} active={active} beside={beside} setBeside={setBeside} mode={mode} setMode={setMode} show={show} patch={patch} start={start} drop={drop} end={end} close={close} />}
    </Ctx.Provider>
  );
}

type DockProps = {
  me: S["Me"];
  tabs: Tab[];
  active: string;
  beside: string;
  setBeside: (key: string) => void;
  mode: Mode;
  setMode: (m: Mode) => void;
  show: (key: string) => void;
  patch: (key: string, p: Partial<Tab>) => void;
  start: (key: string, d: Device, kind: Kind, o?: { own?: Own; way?: SerialWay; force?: boolean }) => Promise<void>;
  drop: (key: string) => void;
  end: (tab: Tab) => void;
  close: (tab: Tab) => void;
};

function Dock({ me, tabs, active, beside, setBeside, mode, setMode, show, patch, start, drop, end, close }: DockProps) {
  const { t } = useT();
  const nav = useNavigate();
  const [look, setLook] = useLook();
  const [asking, setAsking] = useState<Tab | null>(null);
  // The height that it was drawn to, if it ever was.
  const [height, setHeight] = useState(() => Number(recall("console.height")) || 0);
  const [drawn, setDrawn] = useState(false);
  const { high: room, wide } = useRoom();
  const tab = tabs.find((x) => x.key === active) ?? tabs[0]!;
  const two = wide >= TWO && beside !== tab.key ? tabs.find((x) => x.key === beside) : undefined;
  // A serial port stands whole: the dock is as high as it needs, however low it was drawn.
  const least = Math.min(room - 96, Math.max(LEAST, ...[tab, two].map((x) => (x?.need ? BAR + x.need : 0))));
  // Until somebody draws it, it is as high as the letters of a serial port want it, up to three fifths of the window.
  const wish = Math.max(0, ...[tab, two].map((x) => (x?.wish ? BAR + x.wish : 0)));
  const first = Math.round(Math.max(room * 0.42, Math.min(room * 0.6, wish)));
  const tall = Math.max(least, Math.min(height || first, room - 96));
  const strips = two ? Math.max(stripsOf(tab), stripsOf(two)) : 0;
  // The lines of the two stand at one height, too: the letters beside a serial port, which are made
  // smaller there so that all of it shows, are as small.
  const lookOf = (x: Tab): Look => {
    const other = x === tab ? two : tab;
    return two && (x === tab || x === two) && x.kind !== "serial" && other?.kind === "serial" ? { ...look, font: Math.min(look.font, other.px ?? look.font) } : look;
  };
  // The page ends above the dock, also where it has a bar of its own at its foot.
  const shown = mode === "min" ? BAR : mode === "max" ? 0 : tall;
  // It stands clear of the window's edges, but on a phone, which has no room for that.
  const apart = useMatch("(min-width: 640px)") ? APART : 0;
  useEffect(() => {
    document.documentElement.style.setProperty("--dock", `calc(${shown ? shown + apart : 0}px + env(safe-area-inset-bottom, 0px))`);
    document.documentElement.style.setProperty("--sill", "0px");
    return () => {
      document.documentElement.style.removeProperty("--dock");
      document.documentElement.style.removeProperty("--sill");
    };
  }, [shown, apart]);

  const draw = (e: React.PointerEvent<HTMLDivElement>) => {
    e.preventDefault();
    const from = e.clientY;
    const was = tall;
    const el = e.currentTarget;
    el.setPointerCapture(e.pointerId);
    setDrawn(true);
    let h = was;
    const move = (m: PointerEvent) => setHeight((h = Math.max(least, Math.min(room - 96, was + from - m.clientY))));
    const stop = () => {
      el.removeEventListener("pointermove", move);
      el.removeEventListener("lostpointercapture", stop);
      setDrawn(false);
      keep("console.height", String(Math.round(h)));
    };
    el.addEventListener("pointermove", move);
    el.addEventListener("lostpointercapture", stop);
  };
  const step = (by: number) => {
    const h = Math.max(least, Math.min(room - 96, tall + by));
    setHeight(h);
    keep("console.height", String(Math.round(h)));
  };
  // The keyboard goes back into the console after a button of the bar.
  const fill = (m: Mode) => {
    setMode(m);
    tab.term?.focus();
  };
  const window_ = (x: Tab) => {
    window.open(path(`/console/${encodeURIComponent(x.id!)}`), "_blank", "noopener,noreferrer,popup,width=960,height=620");
    drop(x.key);
  };

  return (
    <section
      aria-label={t("console.title")}
      className={`dock fixed inset-x-0 bottom-0 z-[35] px-[env(safe-area-inset-left,0px)] sm:mx-3 sm:mb-3 pb-[env(safe-area-inset-bottom,0px)] flex flex-col ${mode === "max" ? "top-12 sm:mt-3" : ""} ${mode === "open" ? "max-sm:top-12 max-sm:!h-auto" : ""} ${drawn ? "select-none" : ""}`}
      style={mode === "max" ? undefined : { height: `calc(${mode === "min" ? BAR : tall}px + env(safe-area-inset-bottom, 0px))` }}
    >
      {mode === "open" && (
        <div
          role="separator"
          aria-orientation="horizontal"
          aria-label={t("console.height")}
          aria-valuenow={tall}
          aria-valuemin={least}
          aria-valuemax={room - 96}
          tabIndex={0}
          className="absolute inset-x-0 -top-1 z-10 h-2 cursor-ns-resize touch-none outline-none after:absolute after:inset-x-0 after:top-1 after:h-0.5 after:transition-colors hover:after:bg-[var(--accent)] focus-visible:after:bg-[var(--accent)] max-sm:hidden"
          onPointerDown={draw}
          onDoubleClick={() => setMode("max")}
          onKeyDown={(e) => {
            if (e.key === "ArrowUp") step(24);
            else if (e.key === "ArrowDown") step(-24);
            else return;
            e.preventDefault();
          }}
        />
      )}
      {/* The dock's own line at its top is part of the bar's height. */}
      <div className="flex flex-none items-stretch border-b border-line pr-1.5" style={{ height: BAR - 1 }}>
        <div role="tablist" aria-label={t("console.title")} className="dock-tabs flex min-w-0 flex-1 overflow-x-auto">
          {tabs.map((x) => (
            <DockTab key={x.key} tab={x} on={x.key === tab.key && mode !== "min"} second={x === two && mode !== "min"} title={t(alone(x, me) || x.end || !x.id ? "console.end" : "console.leave")} onPick={() => show(x.key)} onClose={() => close(x)} />
          ))}
        </div>
        <div className="flex flex-none items-center gap-1 pl-3">
          {mode !== "min" && (
            <Tools
              tab={tab}
              me={me}
              look={look}
              setLook={setLook}
              onFind={() => patch(tab.key, { find: true })}
              onEnd={() => end(tab)}
              onLeave={() => drop(tab.key)}
              onWindow={() => window_(tab)}
              onDevice={() => {
                nav(`/devices/${tab.device}`);
                if (mode === "max" || window.innerWidth < 640) setMode("min");
              }}
            />
          )}
          {mode !== "min" && wide >= TWO && tabs.length > 1 && (
            <IconButton
              label={t("console.beside")}
              on={!!two}
              icon={<Columns2 size={14} />}
              onClick={() => {
                // Its neighbour, the one after it before the one before it.
                const i = tabs.indexOf(tab);
                setBeside(two ? "" : (tabs[i + 1] ?? tabs[i - 1]!).key);
                tab.term?.focus();
              }}
            />
          )}
          {mode !== "min" && (
            <IconButton className="max-sm:hidden" label={t(mode === "max" ? "console.restore" : "console.max")} icon={mode === "max" ? <Minimize2 size={14} /> : <Maximize2 size={14} />} onClick={() => fill(mode === "max" ? "open" : "max")} />
          )}
          <IconButton label={t(mode === "min" ? "console.show" : "console.min")} icon={mode === "min" ? <ChevronUp size={16} /> : <ChevronDown size={16} />} onClick={() => setMode(mode === "min" ? "open" : "min")} />
        </div>
      </div>
      <div data-pane="" className={`flex min-h-0 flex-1 flex-col bg-[var(--term)] ${mode === "min" ? "hidden" : ""}`}>
        <div className="flex min-h-0 flex-1 divide-x divide-line">
          {tabs.map((x) => {
            const d = { id: x.device, name: x.name };
            return (
              <Pane
                key={x.key}
                tab={x}
                me={me}
                shown={(x === tab || x === two) && mode !== "min"}
                on={!!two && x === tab}
                onPick={() => two && x !== tab && show(x.key)}
                strips={x === tab || x === two ? strips : 0}
                look={lookOf(x)}
                patch={(p) => patch(x.key, p)}
                // With an account typed in the password is asked for again: it is not kept.
                again={(force) => (x.own ? setAsking(x) : void start(x.key, d, x.kind, { way: x.way, force }))}
                as={() => setAsking(x)}
                onClose={() => drop(x.key)}
              />
            );
          })}
        </div>
        {/* One row for both, under them: a row in each was folded in two as each is half as wide. */}
        <ConsoleKeys tab={tab} shown={two ? [tab, two] : [tab]} look={look} setLook={setLook} />
      </div>
      {asking && (
        <OwnAccount
          name={asking.name}
          kind={asking.kind}
          user={asking.own}
          onClose={() => setAsking(null)}
          onOpen={(kind, own) => {
            patch(asking.key, { own: own.username, kind });
            void start(asking.key, { id: asking.device, name: asking.name }, kind, { own, way: asking.way });
          }}
        />
      )}
    </section>
  );
}

function IconButton({ label, icon, onClick, on, className = "" }: { label: string; icon: ReactNode; onClick: () => void; on?: boolean; className?: string }) {
  return (
    <button type="button" className={`btn btn-quiet btn-sm btn-icon ${className}`} aria-label={label} aria-pressed={on} title={label} onClick={onClick}>
      {icon}
    </button>
  );
}

// DockTab is one console in the bar: what kind it is, the device's name, and a light for one that
// is over, away or in another person's hands. second is the one that stands beside the one that is on.
function DockTab({ tab, on, second, title, onPick, onClose }: { tab: Tab; on: boolean; second: boolean; title: string; onPick: () => void; onClose: () => void }) {
  const { t } = useT();
  const Icon = kindIcon[tab.kind];
  const el = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (on) el.current?.scrollIntoView({ block: "nearest", inline: "nearest" });
  }, [on]);
  const light = tab.problem ? "dot-bad" : tab.end ? "dot-over" : tab.away || tab.seen?.waiting ? "dot-warn" : tab.seen && !tab.seen.mine && tab.seen.typing ? "dot-info" : "";
  const kind = t(`console.kind.${tab.kind}`);
  return (
    <div ref={el} className={`dock-tab group relative flex flex-none items-center border-r border-line ${on ? "dock-tab-on" : second ? "bg-[var(--term)] text-ink" : "text-ink-2 hover:text-ink"}`}>
      <button type="button" role="tab" aria-selected={on} className={`flex h-full items-center gap-2 pr-8 pl-3 ${tab.end ? "text-ink-3" : ""}`} title={tab.account} onClick={onPick} onAuxClick={(e) => e.button === 1 && onClose()}>
        <Icon size={14} className="flex-none sm:hidden" />
        <span className="max-w-[180px] truncate">{tab.name}</span>
        {/* Two consoles of one device are told apart by their kind. */}
        <span className="text-ink-3 max-sm:hidden">{kind}</span>
        {light && <span className={`dot ${light}`} />}
      </button>
      <button type="button" className="absolute right-1.5 grid size-5 place-items-center rounded-[var(--r-sm)] text-ink-3 hover:bg-[var(--hover)] hover:text-ink" aria-label={`${title}: ${tab.name}`} title={title} onClick={onClose}>
        <X size={14} />
      </button>
    </div>
  );
}

// useRoom is how large the window is.
function useRoom() {
  const [size, setSize] = useState(() => ({ high: window.innerHeight, wide: window.innerWidth }));
  useEffect(() => {
    const fit = () => setSize({ high: window.innerHeight, wide: window.innerWidth });
    window.addEventListener("resize", fit);
    return () => window.removeEventListener("resize", fit);
  }, []);
  return size;
}

// useOpenOn are the consoles that are open on a device and that the person may look at.
export function useOpenOn(device: number, enabled: boolean) {
  const q = useQuery({ queryKey: ["consoles", device], queryFn: () => call(api.GET("/consoles", { params: { query: { device_id: device } } })), enabled });
  return q.data?.items ?? [];
}
