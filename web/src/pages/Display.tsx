// The dashboard on a large screen that nobody sits at: all of the window, as large as is read from the other end of the room,
// one view after the other or the one that was picked. A critical issue that comes in is shown over all of it, with a sound if
// that was asked for. What it shows is in its address, so that the machine at a screen can be begun with it.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Maximize2, Minimize2, Volume2, VolumeX, X } from "lucide-react";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useNavigate, useSearchParams } from "react-router";
import { ask } from "../api/ask";
import { signedOut, type S } from "../api/client";
import { useInfo } from "../api/queries";
import { ErrorNote } from "../components/Bits";
import { Desk } from "../components/Desk";
import { Segmented } from "../components/Fields";
import { FaultLine, HealthDot } from "../components/Health";
import { useEscape } from "../components/Layer";
import { Logo } from "../components/Logo";
import { SignInAgain } from "../components/SignInAgain";
import { useT } from "../i18n";
import { formatNumber } from "../i18n";
import { keyOf } from "../lib/keys";
import { ofIssue } from "../lib/health";
import { useLive } from "../lib/live";
import { roomNames } from "../lib/rooms";
import { chime, ready as readySound } from "./display/chime";
import { Big } from "./display/Big";
import { Overall } from "./display/Overall";
import { PowerScene } from "./display/PowerScene";
import { RoomScene } from "./display/RoomScene";
import { after, fresh, scenes, step, stopsOf, turns, type Scene, type Turn } from "./display/stops";
import { Systems } from "./monitor/Systems";

// It is laid out for a screen of this size and drawn as much larger or smaller as the window is.
const WIDE = 1920;
const HIGH = 1080;
// How long the controls stay after the pointer has come to rest, how long a new issue is over the page, and how long the
// page stays with the whole after it, in ms.
const RESTS = 3500;
const NEWS = 14_000;
const STAYS = 45_000;

export default function Display({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const qc = useQueryClient();
  const nav = useNavigate();
  const [params, setParams] = useSearchParams();
  const every = turns.find((n) => String(n) === params.get("every")) ?? 0;
  const sound = params.get("sound") === "1";
  const set = (changes: Record<string, string | null>) =>
    setParams(
      (p) => {
        const n = new URLSearchParams(p);
        for (const [k, v] of Object.entries(changes)) if (v) n.set(k, v);
        else n.delete(k);
        return n;
      },
      { replace: true },
    );

  const [up, setUp] = useState(true);
  const lost = useRef(0);
  const onConnection = useCallback((is: boolean) => {
    if (!is) lost.current ||= Date.now();
    else lost.current = 0;
    setUp(is);
  }, []);
  useLive(qc, true, onConnection);
  useAwake();
  const full = useFull();

  const o = useQuery(ask.overview());
  const rooms = useQuery(ask.rooms()).data?.items;
  const racks = useQuery(ask.racksCounted()).data?.items;
  const settings = useQuery(ask.settings()).data?.items;
  const systems = useQuery({ ...ask.systems({}), refetchInterval: 15_000 }).data?.items;
  const issues = useQuery(ask.front()).data;

  const stops = useMemo(() => {
    const drawn = (rooms ?? []).filter((r) => racks?.some((k) => k.room_id === r.id)).map((r) => r.id);
    return stopsOf({ rooms: drawn, monitor: !!systems?.some((r) => r.answers), power: !!racks?.some((r) => r.stats?.power_w != null) });
  }, [rooms, racks, systems]);
  const asked = scenes.find((s) => s === params.get("show")) ?? "all";
  const [at, setAt] = useState(0);
  // The view of the address, once what there is to show is known.
  const known = !!rooms && !!racks && !!systems;
  const begun = useRef(false);
  useLayoutEffect(() => {
    if (!known || begun.current) return;
    begun.current = true;
    setAt(Math.max(0, stops.findIndex((s) => s.scene === asked)));
  }, [known, stops, asked]);
  const now = stops[Math.min(at, stops.length - 1)]!;

  // What came since the last look.
  const [news, setNews] = useState<S["Issue"] | null>(null);
  const [held, setHeld] = useState(0);
  const seen = useRef<ReadonlySet<number> | null>(null);
  useEffect(() => {
    if (!issues) return;
    const critical = issues.items.filter((i) => i.level === "critical");
    const come = fresh(seen.current, critical);
    seen.current = new Set([...(seen.current ?? []), ...critical.map((i) => i.id)]);
    if (!come.length) return;
    setNews(critical.find((i) => i.id === come[0]) ?? null);
    setAt(0);
    setHeld(Date.now() + STAYS);
    if (sound) chime();
    // eslint-disable-next-line react-hooks/exhaustive-deps -- by what came alone
  }, [issues]);
  useEffect(() => {
    if (!news) return;
    const id = window.setTimeout(() => setNews(null), NEWS);
    return () => window.clearTimeout(id);
  }, [news]);

  const turn = after(stops, Math.min(at, stops.length - 1), every);
  const wait = turn ? Math.max(turn.in * 1000, held - Date.now()) : 0;
  useEffect(() => {
    if (!turn) return;
    const id = window.setTimeout(() => setAt(turn.next), wait);
    return () => window.clearTimeout(id);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- wait is of the moment it is asked in
  }, [turn?.next, turn?.in, held]);

  // An ended session is signed in to again over the page. What it had stays.
  const [again, setAgain] = useState(false);
  useEffect(() => {
    const told = () => setAgain(true);
    window.addEventListener(signedOut, told);
    return () => window.removeEventListener(signedOut, told);
  }, []);

  const [shown, touch] = useTouched();
  const leave = () => {
    if (document.fullscreenElement) void document.exitFullscreen().catch(() => {});
    void nav("/");
  };
  useEscape(leave, !again && !full.on);
  const to = (i: number) => {
    setAt(i);
    setHeld(0);
    const scene = stops[i]!.scene;
    set({ show: scene === "all" ? null : scene });
  };
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (again || e.metaKey || e.ctrlKey || e.altKey || (e.target as HTMLElement).closest("input, [role=listbox], [role=radiogroup], .seg")) return;
      const k = keyOf(e);
      if (k === "ArrowRight") to(step(stops, at, 1));
      else if (k === "ArrowLeft") to(step(stops, at, -1));
      else if (k === "f") full.toggle();
      else return;
      e.preventDefault();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  });

  const { w, h } = useWindowSize();
  const tall = h > w;
  const by = tall ? Math.min(w / HIGH, h / WIDE) : Math.min(w / WIDE, h / HIGH);
  const drift = useDrift();
  const d = o.data;
  const names = useMemo(() => roomNames(rooms), [rooms]);
  const limit = (key: string) => {
    const v = settings?.find((s) => s.key === key)?.value;
    return typeof v === "number" ? v : undefined;
  };
  const title = now.scene === "rooms" ? names.of(now.room!, rooms?.find((r) => r.id === now.room)?.name ?? "") : t(`display.scene.${now.scene}`);
  return (
    <div className="fixed inset-0 overflow-hidden" data-display={now.scene} style={{ cursor: shown ? undefined : "none" }} onPointerMove={touch} onPointerDown={touch}>
      <Desk />
      <main className="absolute top-0 left-0 origin-top-left" style={{ width: w / by, height: h / by, transform: `scale(${by}) translate(${drift[0]}px, ${drift[1]}px)`, transition: "transform 6s linear" }}>
        <div className="flex h-full flex-col gap-6 p-10">
          <Head title={title} o={d} up={up} since={lost.current} />
          {!d ? (
            o.error && <ErrorNote error={o.error} retry={() => o.refetch()} />
          ) : (
            // Nothing in it is pressed, and what is lit under a pointer is not lit here.
            <div key={`${now.scene} ${now.room ?? ""}`} inert className={`min-h-0 flex-1 [animation:fade-in_500ms_ease-out] ${up ? "" : "opacity-50 transition-opacity"}`}>
              {now.scene === "all" && <Overall o={d} me={me} rooms={rooms ?? []} racks={racks ?? []} issues={issues ?? { items: [], total: 0 }} tall={tall} />}
              {now.scene === "rooms" && <RoomScene id={now.room!} tall={tall} />}
              {now.scene === "power" && <PowerScene rooms={rooms ?? []} racks={racks ?? []} />}
              {now.scene === "monitor" && systems && (
                <Big by={1.42} className="h-full">
                  {({ h }) => <Systems rows={systems} limits={limit} room={0} rooms={names} high={h} />}
                </Big>
              )}
            </div>
          )}
          {/* Which view this is of how many, and how long it stays. */}
          {stops.length > 1 && (
            <div className="-my-2 flex h-1 flex-none justify-center gap-2" aria-hidden="true">
              {stops.map((s, i) => (
                <span key={`${s.scene} ${s.room ?? ""}`} className="h-1 w-14 overflow-hidden bg-[var(--track)]">
                  {i === at && <span key={`${at} ${wait}`} className="block h-full origin-left bg-[var(--accent)]" style={turn ? { animation: `display-turn ${wait}ms linear both` } : undefined} />}
                </span>
              ))}
            </div>
          )}
        </div>
        {news && <News issue={news} />}
      </main>
      <Controls
        shown={shown || again}
        scene={now.scene}
        has={scenes.filter((s) => stops.some((x) => x.scene === s))}
        onScene={(s) => to(stops.findIndex((x) => x.scene === s))}
        every={every}
        onEvery={(n) => set({ every: n ? String(n) : null })}
        sound={sound}
        onSound={() => {
          readySound();
          if (!sound) window.setTimeout(chime, 60);
          set({ sound: sound ? null : "1" });
        }}
        full={full}
        onLeave={leave}
      />
      {again && <SignInAgain me={me} onOther={() => window.location.assign(window.location.href)} onClose={() => setAgain(false)} />}
    </div>
  );
}

// Head says whose installation it is, what is shown, how it is doing in a word, and the time.
function Head({ title, o, up, since }: { title: string; o?: S["Overview"]; up: boolean; since: number }) {
  const { t, locale, tz } = useT();
  const name = useInfo().data?.name || "dcimsum";
  const clock = useClock();
  const part = (of: Intl.DateTimeFormatOptions, at = clock) => {
    try {
      return new Intl.DateTimeFormat(locale === "ko" ? "ko-KR" : "en-GB", { timeZone: tz, ...of }).format(at);
    } catch {
      return new Intl.DateTimeFormat(locale === "ko" ? "ko-KR" : "en-GB", of).format(at);
    }
  };
  const time = { hour: "2-digit", minute: "2-digit", hour12: false } as const;
  const [critical, warning] = [o?.health.critical ?? 0, o?.health.warning ?? 0];
  return (
    <header className="flex h-16 flex-none items-center gap-6">
      <span className="flex-none">
        <Logo size={46} />
      </span>
      <span className="min-w-0 truncate text-[26px] font-semibold tracking-tight">{name}</span>
      <span className="h-8 w-px flex-none bg-[var(--line-2)]" aria-hidden="true" />
      <h1 className="min-w-0 truncate text-[26px] leading-9 font-medium text-ink-2">{title}</h1>
      <div className="ml-auto flex flex-none items-center gap-8">
        {!up && (
          <span className="flex h-12 items-center gap-3 border border-[var(--bad-dot)] bg-[color-mix(in_oklab,var(--bad-dot)_16%,transparent)] px-5 text-[20px] font-medium text-bad" role="alert">
            {t("display.lost", { time: part(time, since ? new Date(since) : clock) })}
          </span>
        )}
        {o && (
          <span className="flex items-center gap-7 text-[22px]">
            {critical + warning === 0 && o.collected > 0 && (
              <span className="flex items-center gap-3.5">
                <span className="display-mark">
                  <span className="dot dot-ok" />
                </span>
                {t("health.ok")}
              </span>
            )}
            {([["critical", critical], ["warning", warning]] as const).map(
              ([level, n]) =>
                n > 0 && (
                  <span key={level} className="flex items-center gap-3.5">
                    <span className="display-mark">
                      <HealthDot state={level} />
                    </span>
                    <span className="text-ink-2">{t(`health.${level}`)}</span>
                    <span className="readout text-[28px] leading-none">{formatNumber(locale, n)}</span>
                  </span>
                ),
            )}
          </span>
        )}
        <span className="flex items-center gap-6">
          <span className="text-[22px] text-ink-2">{part({ month: "long", day: "numeric", weekday: "long" })}</span>
          <time className="readout text-[46px] leading-none tabular-nums">{part(time)}</time>
        </span>
      </div>
    </header>
  );
}

// News is a critical issue that has just come, over all else for a while.
function News({ issue: i }: { issue: S["Issue"] }) {
  const { t } = useT();
  return (
    <div className="pointer-events-none absolute inset-0 z-30 grid place-items-center [animation:fade-in_260ms_ease-out]" role="alert">
      <div className="veil absolute inset-0" />
      <div className="display-news glass-sheet relative w-[1120px] max-w-[88%] px-14 py-12">
        <p className="flex items-center gap-5 text-[24px] font-medium text-bad">
          <span className="display-mark">
            <HealthDot state="critical" />
          </span>
          {t("display.new")}
        </p>
        <p className="mt-6 flex flex-wrap items-baseline gap-x-6">
          <span className="text-[64px] leading-[76px] font-semibold tracking-tight">{ofIssue(i)}</span>
          {i.device_id > 0 && i.rack_name && (
            <span className="mono text-[32px] text-ink-2">
              {i.rack_name}
              {i.position_u != null && ` U${i.position_u}`}
            </span>
          )}
        </p>
        <div className="display-fault mt-3 text-[30px] leading-[42px]">
          <FaultLine fault={i} />
        </div>
      </div>
    </div>
  );
}

// Controls are there while the pointer moves.
function Controls({ shown, scene, has, onScene, every, onEvery, sound, onSound, full, onLeave }: { shown: boolean; scene: Scene; has: Scene[]; onScene: (s: Scene) => void; every: Turn; onEvery: (n: Turn) => void; sound: boolean; onSound: () => void; full: ReturnType<typeof useFull>; onLeave: () => void }) {
  const { t } = useT();
  return (
    <div className={`fixed inset-x-0 bottom-5 z-40 flex justify-center px-4 transition-opacity duration-300 focus-within:opacity-100 ${shown ? "" : "pointer-events-none opacity-0"}`}>
      <div role="toolbar" aria-label={t("display.open")} className="glass-strong flex flex-wrap items-center gap-x-5 gap-y-2 rounded-[2px] px-4 py-2.5">
        <Segmented<Scene> value={scene} onChange={onScene} label={t("display.scene")} options={has.map((s) => ({ value: s, label: t(`display.scene.${s}`) }))} />
        <span className="h-5 w-px bg-[var(--line-2)]" aria-hidden="true" />
        <span className="flex items-center gap-3 text-ink-3">
          {t("display.turn")}
          <Segmented value={String(every)} onChange={(v) => onEvery(turns.find((n) => String(n) === v) ?? 0)} label={t("display.turn")} options={turns.map((n) => ({ value: String(n), label: n ? t("display.turn.n", { n }) : t("display.turn.off") }))} />
        </span>
        <span className="h-5 w-px bg-[var(--line-2)]" aria-hidden="true" />
        <span className="flex items-center gap-2">
          <button className="btn" aria-pressed={sound} onClick={onSound}>
            {sound ? <Volume2 size={14} /> : <VolumeX size={14} />} {t("display.sound")}
          </button>
          {full.can && (
            <button className="btn" onClick={full.toggle}>
              {full.on ? <Minimize2 size={14} /> : <Maximize2 size={14} />} {t(full.on ? "display.full.off" : "display.full")}
            </button>
          )}
          <button className="btn" onClick={onLeave}>
            <X size={14} /> {t("display.leave")}
          </button>
        </span>
      </div>
    </div>
  );
}

// useTouched is whether somebody is at the screen: for a while after the pointer or a key.
function useTouched(): [boolean, () => void] {
  const [shown, setShown] = useState(true);
  const timer = useRef(0);
  const touch = useCallback(() => {
    setShown(true);
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setShown(false), RESTS);
  }, []);
  useEffect(() => {
    touch();
    window.addEventListener("keydown", touch);
    return () => (window.removeEventListener("keydown", touch), window.clearTimeout(timer.current));
  }, [touch]);
  return [shown, touch];
}

function useWindowSize() {
  const [size, setSize] = useState({ w: window.innerWidth, h: window.innerHeight });
  useLayoutEffect(() => {
    const read = () => setSize({ w: window.innerWidth, h: window.innerHeight });
    window.addEventListener("resize", read);
    return () => window.removeEventListener("resize", read);
  }, []);
  return size;
}

// useFull is whether the page has all of the screen, and the way there and back. A browser that began with it, as one of a
// screen on a wall does, says that it cannot be asked for or has it already.
function useFull() {
  const [on, setOn] = useState(!!document.fullscreenElement);
  useEffect(() => {
    const read = () => setOn(!!document.fullscreenElement);
    document.addEventListener("fullscreenchange", read);
    return () => document.removeEventListener("fullscreenchange", read);
  }, []);
  const toggle = () => void (document.fullscreenElement ? document.exitFullscreen() : document.documentElement.requestFullscreen()).catch(() => {});
  return { on, can: document.fullscreenEnabled, toggle };
}

// useAwake keeps the screen from going dark while this is on it, where the browser can: over https, or on the machine itself.
function useAwake() {
  useEffect(() => {
    let lock: WakeLockSentinel | undefined;
    let gone = false;
    const hold = () => {
      if (document.visibilityState !== "visible" || !("wakeLock" in navigator)) return;
      navigator.wakeLock.request("screen").then(
        (l) => (gone ? void l.release() : (lock = l)),
        () => {},
      );
    };
    hold();
    document.addEventListener("visibilitychange", hold);
    return () => {
      gone = true;
      document.removeEventListener("visibilitychange", hold);
      void lock?.release().catch(() => {});
    };
  }, []);
}

// useClock is the time, told as the minute changes.
function useClock(): Date {
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const id = window.setTimeout(() => setNow(new Date()), 60_050 - (Date.now() % 60_000));
    return () => window.clearTimeout(id);
  }, [now]);
  return now;
}

// useDrift moves all of it by a few pixels every few minutes: lines that stand in one place for months stay on some screens.
const WAYS = [[0, 0], [5, 3], [2, -4], [-5, -2], [-3, 4]] as const;
function useDrift(): readonly [number, number] {
  const [n, setN] = useState(0);
  useEffect(() => {
    const id = window.setInterval(() => setN((x) => (x + 1) % WAYS.length), 4 * 60_000);
    return () => window.clearInterval(id);
  }, []);
  return WAYS[n]!;
}
