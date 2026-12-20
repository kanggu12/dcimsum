// The dock: the consoles a person has open, along the foot of every page, so that a machine's
// shell stays in sight while its rack, its cables or its power is looked at. Its bar has a tab for
// each console; it can be drawn higher, fill the window, or shrink to the bar. The consoles live on
// the server: a page that is read again finds the ones it had.
import { useQuery } from "@tanstack/react-query";
import { ChevronDown, ChevronUp, Maximize2, Minimize2, X } from "lucide-react";
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useNavigate } from "react-router";
import { api, call, type S } from "../../api/client";
import { useT } from "../../i18n";
import { at } from "../../lib/base";
import type { Kind } from "../../lib/console";
import { keep, recall } from "../../lib/keep";
import { useToast } from "../Layer";
import { useProblemText } from "../Bits";
import { OwnAccount } from "./Open";
import { alone, kindIcon, Pane, tabOf, Tools, useFont, type Tab } from "./Pane";

// Own is an account to sign in with in the place of the device's credential.
export type Own = { username: string; password: string };
type Device = { id: number; name: string };
type Consoles = {
  // open opens a console in the dock, and join shows one that is open.
  open: (d: Device, kind: Kind, own?: Own) => void;
  join: (c: S["Console"]) => void;
};

const Ctx = createContext<Consoles | null>(null);
export const useConsoles = () => useContext(Ctx);

type Mode = "open" | "min" | "max";
const BAR = 40;
const LEAST = 160;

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
  const [mode, setMode] = useState<Mode>("open");
  const now = useRef(tabs);
  now.current = tabs;
  const toast = useToast();
  const problem = useProblemText();

  const patch = useCallback((key: string, p: Partial<Tab>) => setTabs((all) => all.map((x) => (x.key === key ? { ...x, ...p } : x))), []);
  const show = useCallback((key: string) => {
    setActive(key);
    setMode((m) => (m === "min" ? "open" : m));
  }, []);

  const start = useCallback(
    async (key: string, device: Device, kind: Kind, own?: Own, force?: boolean) => {
      patch(key, { problem: undefined, end: undefined, id: undefined, seen: undefined, term: undefined, find: false, found: undefined });
      try {
        const c = await call(
          api.POST("/devices/{id}/consoles", {
            params: { path: { id: device.id } },
            // About as wide as it will stand, so that what a shell prints first is not broken short.
            body: { kind, cols: Math.max(20, Math.min(500, Math.floor((window.innerWidth - 40) / 7.8))), rows: 24, ...(own ?? {}), ...(force ? { force } : {}) },
          }),
        );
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
        patch(key, { id: c.id, opener: c.opened_by_id, account: c.account, fresh: c.watching === 0 && c.opened_by_id === me.user.id && Math.abs(Date.now() - Date.parse(c.opened_at)) < 60_000 });
      } catch (e) {
        patch(key, { problem: e });
      }
    },
    [me.user.id, patch, show],
  );

  const open = useCallback(
    (d: Device, kind: Kind, own?: Own) => {
      const key = `new ${++made}`;
      setTabs((all) => [...all, { key, device: d.id, name: d.name, kind, own: own?.username }]);
      show(key);
      void start(key, d, kind, own);
    },
    [show, start],
  );
  const join = useCallback(
    (c: S["Console"]) => {
      const there = now.current.find((x) => x.id === c.id);
      if (!there) setTabs((all) => [...all, tabOf(c)]);
      show(there?.key ?? c.id);
    },
    [show],
  );

  const drop = useCallback((key: string) => {
    const all = now.current;
    const i = all.findIndex((x) => x.key === key);
    const rest = all.filter((x) => x.key !== key);
    setTabs(rest);
    // The one beside it comes to the front.
    setActive((a) => (a === key ? (rest[Math.min(i, rest.length - 1)]?.key ?? "") : a));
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
  const close = useCallback((tab: Tab) => (alone(tab, me) ? end(tab) : drop(tab.key)), [me, end, drop]);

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
        setTabs((all) => [...found.map(tabOf), ...all]);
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
      {tabs.length > 0 && <Dock me={me} tabs={tabs} active={active} mode={mode} setMode={setMode} show={show} patch={patch} start={start} drop={drop} end={end} close={close} />}
    </Ctx.Provider>
  );
}

type DockProps = {
  me: S["Me"];
  tabs: Tab[];
  active: string;
  mode: Mode;
  setMode: (m: Mode) => void;
  show: (key: string) => void;
  patch: (key: string, p: Partial<Tab>) => void;
  start: (key: string, d: Device, kind: Kind, own?: Own, force?: boolean) => Promise<void>;
  drop: (key: string) => void;
  end: (tab: Tab) => void;
  close: (tab: Tab) => void;
};

function Dock({ me, tabs, active, mode, setMode, show, patch, start, drop, end, close }: DockProps) {
  const { t } = useT();
  const nav = useNavigate();
  const [font, setFont] = useFont();
  const [asking, setAsking] = useState<Tab | null>(null);
  const [height, setHeight] = useState(() => Number(recall("console.height")) || Math.round(window.innerHeight * 0.42));
  const [drawn, setDrawn] = useState(false);
  const room = useRoom();
  const tall = Math.max(LEAST, Math.min(height, room - 96));
  const tab = tabs.find((x) => x.key === active) ?? tabs[0]!;
  // The page ends above the dock, also where it has a bar of its own at its foot.
  const shown = mode === "min" ? BAR : mode === "max" ? 0 : tall;
  useEffect(() => {
    document.documentElement.style.setProperty("--dock", `${shown}px`);
    return () => void document.documentElement.style.removeProperty("--dock");
  }, [shown]);

  const draw = (e: React.PointerEvent<HTMLDivElement>) => {
    e.preventDefault();
    const from = e.clientY;
    const was = tall;
    const el = e.currentTarget;
    el.setPointerCapture(e.pointerId);
    setDrawn(true);
    let h = was;
    const move = (m: PointerEvent) => setHeight((h = Math.max(LEAST, Math.min(room - 96, was + from - m.clientY))));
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
    const h = Math.max(LEAST, Math.min(room - 96, tall + by));
    setHeight(h);
    keep("console.height", String(Math.round(h)));
  };
  const window_ = (x: Tab) => {
    window.open(at(`/console/${encodeURIComponent(x.id!)}`), "_blank", "noopener,noreferrer,popup,width=960,height=620");
    drop(x.key);
  };

  return (
    <section
      aria-label={t("console.title")}
      className={`dock fixed inset-x-0 bottom-0 z-[35] flex flex-col ${mode === "max" ? "top-12" : ""} ${mode === "open" ? "max-sm:top-12 max-sm:!h-auto" : ""} ${drawn ? "select-none" : ""}`}
      style={mode === "max" ? undefined : { height: mode === "min" ? BAR : tall }}
    >
      {mode === "open" && (
        <div
          role="separator"
          aria-orientation="horizontal"
          aria-label={t("console.height")}
          aria-valuenow={tall}
          aria-valuemin={LEAST}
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
      <div className="flex flex-none items-stretch border-b border-line pr-2" style={{ height: BAR }}>
        <div role="tablist" aria-label={t("console.title")} className="dock-tabs flex min-w-0 flex-1 overflow-x-auto">
          {tabs.map((x) => (
            <DockTab key={x.key} tab={x} on={x.key === tab.key && mode !== "min"} title={t(alone(x, me) || x.end || !x.id ? "console.end" : "console.leave")} onPick={() => show(x.key)} onClose={() => close(x)} />
          ))}
        </div>
        <div className="flex flex-none items-center gap-1 pl-3">
          {mode !== "min" && (
            <Tools
              tab={tab}
              me={me}
              font={font}
              setFont={setFont}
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
          {mode !== "min" && (
            <IconButton className="max-sm:hidden" label={t(mode === "max" ? "console.restore" : "console.max")} icon={mode === "max" ? <Minimize2 size={14} /> : <Maximize2 size={14} />} onClick={() => setMode(mode === "max" ? "open" : "max")} />
          )}
          <IconButton label={t(mode === "min" ? "console.show" : "console.min")} icon={mode === "min" ? <ChevronUp size={16} /> : <ChevronDown size={16} />} onClick={() => setMode(mode === "min" ? "open" : "min")} />
        </div>
      </div>
      <div className={`flex min-h-0 flex-1 flex-col ${mode === "min" ? "hidden" : ""}`}>
        {tabs.map((x) => {
          const d = { id: x.device, name: x.name };
          return (
            <Pane
              key={x.key}
              tab={x}
              me={me}
              shown={x.key === tab.key && mode !== "min"}
              font={font}
              patch={(p) => patch(x.key, p)}
              // With an account typed in the password is asked for again: it is not kept.
              again={(force) => (x.own ? setAsking(x) : void start(x.key, d, x.kind, undefined, force))}
              as={() => setAsking(x)}
              onClose={() => drop(x.key)}
            />
          );
        })}
      </div>
      {asking && (
        <OwnAccount
          name={asking.name}
          kind={asking.kind}
          user={asking.own}
          onClose={() => setAsking(null)}
          onOpen={(kind, own) => {
            patch(asking.key, { own: own.username, kind });
            void start(asking.key, { id: asking.device, name: asking.name }, kind, own);
          }}
        />
      )}
    </section>
  );
}

function IconButton({ label, icon, onClick, className = "" }: { label: string; icon: ReactNode; onClick: () => void; className?: string }) {
  return (
    <button type="button" className={`btn btn-quiet btn-sm btn-icon ${className}`} aria-label={label} title={label} onClick={onClick}>
      {icon}
    </button>
  );
}

// DockTab is one console in the bar: what kind it is, the device's name, and a light for one that
// is over, away or in another person's hands.
function DockTab({ tab, on, title, onPick, onClose }: { tab: Tab; on: boolean; title: string; onPick: () => void; onClose: () => void }) {
  const { t } = useT();
  const Icon = kindIcon[tab.kind];
  const el = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (on) el.current?.scrollIntoView({ block: "nearest", inline: "nearest" });
  }, [on]);
  const light = tab.problem ? "dot-bad" : tab.end ? "dot-over" : tab.away ? "dot-warn" : tab.seen && !tab.seen.mine && tab.seen.typing ? "dot-info" : "";
  const kind = t(`console.kind.${tab.kind}`);
  return (
    <div ref={el} className={`dock-tab group relative flex flex-none items-center border-r border-line ${on ? "dock-tab-on" : "text-ink-2 hover:text-ink"}`}>
      <button type="button" role="tab" aria-selected={on} className={`flex h-full items-center gap-2 pr-8 pl-3 ${tab.end ? "text-ink-3" : ""}`} title={tab.account} onClick={onPick} onAuxClick={(e) => e.button === 1 && onClose()}>
        <Icon size={14} className="flex-none sm:hidden" />
        <span className="max-w-[180px] truncate">{tab.name}</span>
        {/* Two consoles of one device are told apart by their kind. */}
        <span className="text-ink-3 max-sm:hidden">{kind}</span>
        {light && <span className={`dot ${light}`} />}
      </button>
      <button type="button" className="absolute right-1.5 grid size-5 place-items-center rounded-[var(--r-sm)] text-ink-3 hover:bg-[var(--hover)] hover:text-ink" aria-label={`${title}: ${tab.name}`} title={title} onClick={onClose}>
        <X size={13} />
      </button>
    </div>
  );
}

// useRoom is the height of the window.
function useRoom() {
  const [h, setH] = useState(() => window.innerHeight);
  useEffect(() => {
    const fit = () => setH(window.innerHeight);
    window.addEventListener("resize", fit);
    return () => window.removeEventListener("resize", fit);
  }, []);
  return h;
}

// useOpenOn are the consoles that are open on a device and that the person may look at.
export function useOpenOn(device: number, enabled: boolean) {
  const q = useQuery({ queryKey: ["consoles", device], queryFn: () => call(api.GET("/consoles", { params: { query: { device_id: device } } })), enabled });
  return q.data?.items ?? [];
}
