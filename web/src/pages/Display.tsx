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
import { Called, Logo } from "../components/Logo";
import { useStay } from "../components/Leave";
import { SignInAgain } from "../components/SignInAgain";
import { useT } from "../i18n";
import { formatNumber } from "../i18n";
import { keyOf } from "../lib/keys";
import { ofIssue } from "../lib/health";
import { useLive } from "../lib/live";
import { useTitle } from "../lib/title";
import { roomNames } from "../lib/rooms";
import { chime, ready as readySound } from "./display/chime";
import { frameOf, letters as sizes, type Letters } from "./display/frame";
import { MonitorScene } from "./display/MonitorScene";
import { RacksScene } from "./display/RacksScene";
import { Situation, type At } from "./display/Situation";
import { PowerScene } from "./display/PowerScene";
import { after, fresh, lookOf, scenes, step, stopsOf, turns, where, type Look, type Scene, type Turn } from "./display/stops";

// How long the controls stay after the pointer has come to rest, how long a new issue is over the page, how long the view is at
// its rack, and how long the page stays with the whole after it, in ms.
const RESTS = 3500;
const NEWS = 14_000;
const LOOKS = 30_000;
const STAYS = 45_000;

export default function Display({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const qc = useQueryClient();
  const nav = useNavigate();
  const [params, setParams] = useSearchParams();
  const every = turns.find((n) => String(n) === params.get("every")) ?? 0;
  const sound = params.get("sound") === "1";
  const size = sizes.find((s) => s === params.get("letters")) ?? "medium";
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
  const read = useQuery({ ...ask.systems({}), refetchInterval: 15_000 });
  const systems = read.data?.items;
  const issues = useQuery(ask.front()).data;

  const stops = useMemo(() => {
    return stopsOf({ racks: !!racks?.length, monitor: !!systems?.some((r) => r.answers), power: !!racks?.some((r) => r.stats?.power_w != null) });
  }, [racks, systems]);
  const asked = scenes.find((s) => s === params.get("show")) ?? "all";
  // The view of the address first, once it is known what there is to show.
  const known = !!rooms && !!racks && (!!systems || !!read.error);
  const [stand, setStand] = useState<Scene>(asked);
  const at = where(stops, stand);
  const now = stops[at]!;

  // What came since the last look.
  const [news, setNews] = useState<{ issue: S["Issue"]; more: number } | null>(null);
  const [held, setHeld] = useState(0);
  // Where the screen stays with one view, it goes back to that.
  const [home, setHome] = useState<Scene | null>(null);
  const seen = useRef<Look | null>(null);
  useEffect(() => {
    if (!issues) return;
    const critical = issues.items.filter((i) => i.level === "critical");
    const come = fresh(seen.current, critical);
    // The worst come first: where the last of them is none, or there is no more, these are all.
    seen.current = lookOf(seen.current, critical, critical.length < issues.items.length || issues.total <= issues.items.length, issues.items.filter((i) => i.level !== "critical"));
    if (!come.length) return;
    setNews({ issue: critical.find((i) => i.id === come[0])!, more: come.length - 1 });
    if (!every && !home && stand !== "all") setHome(stand);
    setStand(stops[0]!);
    setHeld(Date.now() + STAYS);
    if (sound) chime();
    // eslint-disable-next-line react-hooks/exhaustive-deps -- by what came alone
  }, [issues]);
  // A screen that is started by its address hears of the sound there, and a browser that wants a press first has it from any.
  useEffect(() => {
    if (!sound) return;
    readySound();
    window.addEventListener("pointerdown", readySound);
    window.addEventListener("keydown", readySound);
    return () => {
      window.removeEventListener("pointerdown", readySound);
      window.removeEventListener("keydown", readySound);
    };
  }, [sound]);
  // The rack that it is in is looked at for longer than the notice is there.
  const [near, setNear] = useState<S["Issue"] | null>(null);
  useEffect(() => {
    if (news) setNear(news.issue);
  }, [news]);
  useEffect(() => {
    if (!near) return;
    const id = window.setTimeout(() => setNear(null), LOOKS);
    return () => window.clearTimeout(id);
  }, [near]);
  useEffect(() => {
    if (!news) return;
    const id = window.setTimeout(() => setNews(null), NEWS);
    return () => window.clearTimeout(id);
  }, [news]);

  const turn = home && !every ? { next: where(stops, home), in: 0 } : after(stops, at, every);
  // Of the moment that it is asked in: the line at the foot runs for as long, and began anew with all that was drawn.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const wait = useMemo(() => (turn ? Math.max(turn.in * 1000, held - Date.now()) : 0), [now, turn?.next, turn?.in, held]);
  // By its name: while the first answers come in, others take its place among them, and the view to go back to may be away for a
  // while, as the operating systems are while none of them answers.
  const then = home && !every ? home : turn && stops[turn.next]!;
  useEffect(() => {
    if (!then) return;
    const id = window.setTimeout(() => {
      setStand(then);
      setHome(null);
    }, wait);
    return () => window.clearTimeout(id);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- wait is of the moment it is asked in
  }, [now, then, turn?.in, held]);

  // An ended session is signed in to again over the page. What it had stays.
  useStay();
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
    setStand(stops[i]!);
    setHeld(0);
    setHome(null);
    set({ show: stops[i] === "all" ? null : stops[i]! });
  };
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (again || e.metaKey || e.ctrlKey || e.altKey || (e.target as HTMLElement).closest("input, [role=listbox]")) return;
      const k = keyOf(e);
      // The arrows are of what is chosen among there, and the letters of the page.
      if (k.startsWith("Arrow") && (e.target as HTMLElement).closest("[role=radiogroup], .seg")) return;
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
  const frame = frameOf(w, h, size);
  const { by } = frame;
  const tall = frame.kind === "tall";
  const drift = useDrift();
  const d = o.data;
  const names = useMemo(() => roomNames(rooms), [rooms]);
  const limit = (key: string) => {
    const v = settings?.find((s) => s.key === key)?.value;
    return typeof v === "number" ? v : undefined;
  };
  // A new one in a rack that is drawn is looked at where it is, with what it is beside it; any other is over all of it.
  const drawn = (i: S["Issue"]): At | null => (i.rack_id && i.room_id && racks?.some((k) => k.id === i.rack_id) ? { room: i.room_id, rack: i.rack_id } : null);
  const there = now === "all" && near ? drawn(near) : null;
  const aside = !!news && !!there && news.issue.id === near?.id;
  return (
    <div className="fixed inset-0 overflow-hidden" data-display={now} data-frame={frame.kind} style={{ cursor: shown ? undefined : "none" }} onPointerMove={touch} onPointerDown={touch}>
      <Desk />
      <main className="absolute top-0 left-0 origin-top-left" style={{ width: w / by, height: h / by, transform: `scale(${by})`, translate: `${drift[0]}px ${drift[1]}px`, transition: "translate 6s linear" }}>
        <div className="flex h-full flex-col gap-6 p-10">
          <Head title={t(`display.scene.${now}`)} o={d} up={up} since={lost.current} tall={tall} />
          {!d || !known ? (
            o.error && <ErrorNote error={o.error} retry={() => o.refetch()} />
          ) : (
            // Nothing in it is pressed, and what is lit under a pointer is not lit here.
            <div key={now} inert className={`min-h-0 flex-1 [animation:fade-in_500ms_ease-out] ${up ? "" : "opacity-50 transition-opacity"}`}>
              {now === "all" && <Situation o={d} frame={frame} rooms={rooms ?? []} racks={racks ?? []} issues={issues} at={there} card={aside && <News issue={news.issue} more={news.more} aside />} />}
              {now === "racks" && <RacksScene o={d} me={me} rooms={rooms ?? []} racks={racks ?? []} tall={tall} narrow={frame.w < 1060} low={frame.h < 860} />}
              {now === "power" && <PowerScene rooms={rooms ?? []} racks={racks ?? []} tall={tall} />}
              {now === "monitor" && systems && <MonitorScene rows={systems} limits={limit} rooms={names} tall={tall} />}
            </div>
          )}
          {/* Which view this is of how many, and how long it stays. */}
          {stops.length > 1 && (
            <div className="-my-2 flex h-1 flex-none justify-center gap-2" aria-hidden="true">
              {stops.map((s, i) => (
                <span key={s} className="h-1 w-14 overflow-hidden bg-[var(--track)]">
                  {i === at && <span key={`${at} ${turn?.next} ${held}`} className="block h-full origin-left bg-[var(--accent)]" style={turn ? { animation: `display-turn ${wait}ms linear both` } : undefined} />}
                </span>
              ))}
            </div>
          )}
        </div>
        {news && !aside && <News issue={news.issue} more={news.more} />}
      </main>
      <Controls
        by={Math.max(1, by)}
        shown={shown || again}
        scene={now}
        has={stops}
        onScene={(s) => to(stops.indexOf(s))}
        letters={size}
        onLetters={(s) => set({ letters: s === "medium" ? null : s })}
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
      {again && <SignInAgain watching me={me} onOther={() => window.location.assign(window.location.href)} onClose={() => setAgain(false)} />}
    </div>
  );
}

// Head says whose installation it is, what is shown, how it is doing in a word, and the time.
function Head({ title, o, up, since, tall }: { title: string; o?: S["Overview"]; up: boolean; since: number; tall: boolean }) {
  const { t, locale, tz } = useT();
  const name = useInfo().data?.name;
  useTitle(t("display.open"));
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
  const alone = !up && (
    <span className={`flex h-12 flex-none items-center gap-3 border border-[var(--bad-dot)] bg-[color-mix(in_oklab,var(--bad-dot)_16%,transparent)] px-5 text-[20px] font-medium text-bad ${tall ? "justify-center" : ""}`} role="alert">
      {t("display.lost", { time: part(time, since ? new Date(since) : clock) })}
    </span>
  );
  return (
    <>
    <header className="flex h-16 flex-none items-center gap-6">
      <span className="flex-none">
        <Logo size={46} />
      </span>
      <span className="min-w-0 truncate text-[26px] leading-9 font-semibold tracking-tight"><Called name={name} high={16} /></span>
      <span className="h-8 w-px flex-none bg-[var(--line-2)]" aria-hidden="true" />
      <h1 className="min-w-0 truncate text-[26px] leading-9 font-medium text-ink-2">{title}</h1>
      <div className="ml-auto flex flex-none items-center gap-8">
        {!tall && alone}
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
                    <span className={tall ? "sr-only" : "text-ink-2"}>{t(`health.${level}`)}</span>
                    <span className="readout text-[28px] leading-none">{formatNumber(locale, n)}</span>
                  </span>
                ),
            )}
          </span>
        )}
        <span className="flex items-center gap-6">
          <span className="text-[22px] text-ink-2">{part(tall ? { month: "short", day: "numeric", weekday: "short" } : { month: "long", day: "numeric", weekday: "long" })}</span>
          <time className="readout text-[46px] leading-none tabular-nums">{part(time)}</time>
        </span>
      </div>
    </header>
    {/* On a screen that stands upright the head has no room for it. */}
    {tall && alone}
    </>
  );
}

// News is a critical issue that has just come, over all else for a while, or aside, at the foot of the room that the view goes
// up to its rack in.
function News({ issue: i, more, aside }: { issue: S["Issue"]; more: number; aside?: boolean }) {
  const { t } = useT();
  const [name, unit, line] = aside ? ["mt-2 text-[40px] leading-[52px]", "text-[24px]", "mt-1 text-[22px] leading-8"] : ["mt-6 text-[64px] leading-[76px]", "text-[32px]", "mt-3 text-[30px] leading-[42px]"];
  return (
    <div className={`pointer-events-none absolute inset-0 z-30 grid [animation:fade-in_260ms_ease-out] ${aside ? "items-end justify-items-center pb-[92px]" : "place-items-center"}`} role="alert">
      {!aside && <div className="veil absolute inset-0" />}
      <div className={`display-news glass-sheet relative ${aside ? "w-[680px] max-w-full px-9 py-6" : "w-[1120px] max-w-[88%] px-14 py-12"}`}>
        <p className={`flex items-center gap-5 font-medium text-bad ${aside ? "text-[20px]" : "text-[24px]"}`}>
          <span className="display-mark">
            <HealthDot state="critical" />
          </span>
          {t("display.new")}
          {more > 0 && <span className="ml-auto text-ink-2">{t("display.new.more", { n: more })}</span>}
        </p>
        <p className={`flex flex-wrap items-baseline gap-x-6 ${name}`}>
          <span className="font-semibold tracking-tight">{ofIssue(i)}</span>
          {i.device_id > 0 && i.rack_name && (
            <span className={`mono text-ink-2 ${unit}`}>
              {i.rack_name}
              {i.position_u != null && ` U${i.position_u}`}
            </span>
          )}
        </p>
        <div className={`display-fault ${line}`}>
          <FaultLine fault={i} />
        </div>
      </div>
    </div>
  );
}

const part = "relative ml-10 flex items-center before:absolute before:top-1/2 before:-left-5 before:h-5 before:w-px before:-translate-y-1/2 before:bg-[var(--line-2)]";

// Controls are there while the pointer moves.
function Controls({ by, shown, scene, has, onScene, letters, onLetters, every, onEvery, sound, onSound, full, onLeave }: { by: number; shown: boolean; scene: Scene; has: Scene[]; onScene: (s: Scene) => void; letters: Letters; onLetters: (s: Letters) => void; every: Turn; onEvery: (n: Turn) => void; sound: boolean; onSound: () => void; full: ReturnType<typeof useFull>; onLeave: () => void }) {
  const { t } = useT();
  return (
    <div className={`fixed inset-x-0 bottom-5 z-40 flex justify-center px-4 transition-opacity duration-300 has-[:focus-visible]:opacity-100 ${shown ? "" : "pointer-events-none opacity-0"}`}>
      <div role="toolbar" aria-label={t("display.open")} style={{ zoom: by }} className="glass-strong rounded-[2px] px-4 py-2.5">
        {/* A line stands between two of them, and none before the first of a row: that one is cut away. */}
        <div className="-ml-10 flex flex-wrap items-center gap-y-2 [clip-path:inset(-8px_-8px_-8px_34px)]">
          <span className={part}>
            <Segmented<Scene> value={scene} onChange={onScene} label={t("display.scene")} options={has.map((s) => ({ value: s, label: t(`display.scene.${s}`) }))} />
          </span>
          <span className={`${part} gap-3 text-ink-3`}>
            {t("display.turn")}
            <Segmented value={String(every)} onChange={(v) => onEvery(turns.find((n) => String(n) === v) ?? 0)} label={t("display.turn")} options={turns.map((n) => ({ value: String(n), label: n ? t("display.turn.n", { n }) : t("display.turn.off") }))} />
          </span>
          <span className={`${part} gap-3 text-ink-3`}>
            {t("display.letters")}
            <Segmented<Letters> value={letters} onChange={onLetters} label={t("display.letters")} options={sizes.map((s) => ({ value: s, label: t(`display.letters.${s}`) }))} />
          </span>
          <span className={`${part} gap-2`}>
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
