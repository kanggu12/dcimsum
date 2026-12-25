// A device's graphical console, in the whole window: what its BMC's KVM shows, drawn by noVNC,
// which is loaded only here. dcimsum has signed in to the BMC already; the page speaks RFB with the
// server over a WebSocket, and the console ends when the page closes.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import type RFB from "@novnc/novnc";
import { Command, Keyboard, Monitor } from "lucide-react";
import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import { useNavigate, useParams } from "react-router";
import { api, call, type S } from "../api/client";
import { ErrorNote } from "../components/Bits";
import { Keys, usePicked } from "../components/console/Keys";
import { keptScreen, openScreen } from "../components/console/ScreenOpen";
import { Toggle } from "../components/Fields";
import { useT } from "../i18n";
import { at } from "../lib/base";
import type { Named } from "../lib/console";

// loadViewer is noVNC, apart from the rest of the pages.
export const loadViewer = () => import("@novnc/novnc");

const url = (id: string) => `${window.location.protocol === "https:" ? "wss" : "ws"}://${window.location.host}${at(`/api/v1/kvm/${encodeURIComponent(id)}/stream`)}`;

// The reasons a console ends that have words of their own; another is a lost connection.
const whys = new Set(["device", "person", "left", "idle", "off", "stopping", "signed_out", "lost"]);

type State = "connecting" | "on" | "ended";

// The keysyms of the keys typed on a phone's own keyboard that are not letters.
const RETURN = 0xff0d;
const BACKSPACE = 0xff08;
const CONTROL = 0xffe3;
// Those of the keys that have buttons, with the names a browser has for them.
const named: Record<Named, [number, string]> = {
  esc: [0xff1b, "Escape"],
  tab: [0xff09, "Tab"],
  up: [0xff52, "ArrowUp"],
  down: [0xff54, "ArrowDown"],
  left: [0xff51, "ArrowLeft"],
  right: [0xff53, "ArrowRight"],
  ins: [0xff63, "Insert"],
  del: [0xffff, "Delete"],
  home: [0xff50, "Home"],
  end: [0xff57, "End"],
  pgup: [0xff55, "PageUp"],
  pgdn: [0xff56, "PageDown"],
  f1: [0xffbe, "F1"],
  f2: [0xffbf, "F2"],
  f3: [0xffc0, "F3"],
  f4: [0xffc1, "F4"],
  f5: [0xffc2, "F5"],
  f6: [0xffc3, "F6"],
  f7: [0xffc4, "F7"],
  f8: [0xffc5, "F8"],
  f9: [0xffc6, "F9"],
  f10: [0xffc7, "F10"],
  f11: [0xffc8, "F11"],
  f12: [0xffc9, "F12"],
};

// Shown is the console that this window has on, for when its page is read again: the server ends a
// graphical console with its page, and the page then opens another on the same device.
type Shown = { id: string; device: number };
const SHOWN = "dcimsum.screen";
const shownHere = (): Shown | undefined => {
  try {
    const v = JSON.parse(sessionStorage.getItem(SHOWN) ?? "null");
    return v && typeof v.id === "string" && typeof v.device === "number" ? v : undefined;
  } catch {
    return undefined;
  }
};
const showHere = (s: Shown | null) => {
  try {
    if (s) sessionStorage.setItem(SHOWN, JSON.stringify(s));
    else sessionStorage.removeItem(SHOWN);
  } catch {
    // Not kept: a page that is read again says that its console has ended.
  }
};
// keysym is the X11 keysym of a letter: Latin-1 has its own, every other letter is its code point
// with 0x01000000 added (RFC 6143, 7.5.4).
const keysym = (c: string) => {
  const n = c.codePointAt(0)!;
  return (n >= 0x20 && n <= 0x7e) || (n >= 0xa0 && n <= 0xff) ? n : 0x01000000 + n;
};
// What the field for a phone's keyboard holds between two keys: a backspace takes one of these,
// and the field has never been empty for it to take nothing.
const HELD = "  ";

export default function ScreenWindow(_: { me: S["Me"] }) {
  const { t } = useT();
  const { id = "" } = useParams();
  const navigate = useNavigate();
  const qc = useQueryClient();
  const mine = useQuery({ queryKey: ["kvm", id], queryFn: () => call(api.GET("/kvm")), refetchOnWindowFocus: false, staleTime: Infinity });
  const found = mine.data?.items.find((s) => s.id === id);
  // Kept once found: the list no longer has it after it ends, and the page still says what it was.
  const [screen, setScreen] = useState<S["Screen"] | null>(null);
  useEffect(() => {
    if (found) setScreen((was) => was ?? found);
  }, [found]);
  const [state, setState] = useState<State>("connecting");
  const [why, setWhy] = useState("");
  const [keys, setKeys] = usePicked("screen.keys");
  // Ctrl held for the next key.
  const [ctrl, setCtrl] = useState(false);
  const [again, setAgain] = useState<"" | "busy" | "failed">("");
  // The device whose console this window had on, for the way back to it.
  const [last, setLast] = useState<number | null>(null);
  const [fit, setFit] = useState(true);
  const box = useRef<HTMLDivElement>(null);
  const bar = useRef<HTMLDivElement>(null);
  const typing = useRef<HTMLTextAreaElement>(null);
  const composing = useRef(false);
  const rfb = useRef<RFB | null>(null);
  const fitNow = useRef(fit);
  fitNow.current = fit;
  // Whether the screen has the keyboard: every key then goes to the device, Tab too, and the bar
  // says how to take the keyboard back.
  const [held, setHeld] = useState(false);

  // reopen opens another console on the same device, as this browser opened it the last time.
  const reopen = useCallback(
    async (device: number) => {
      const how = keptScreen(device);
      if (!how) return setAgain("failed");
      setAgain("busy");
      try {
        const s = await openScreen(device, how);
        await qc.invalidateQueries({ queryKey: ["kvm"] });
        setScreen(null);
        setState("connecting");
        setAgain("");
        navigate(`/screen/${encodeURIComponent(s.id)}`, { replace: true });
      } catch {
        // Why is said where it is asked for: on the device's page.
        setAgain("failed");
      }
    },
    [navigate, qc],
  );
  // A page that is read again finds its console ended, and goes on with another.
  useEffect(() => {
    if (!mine.data || found || screen || again) return;
    const was = shownHere();
    if (was?.id === id) {
      showHere(null);
      setLast(was.device);
      void reopen(was.device);
    }
  }, [mine.data, found, screen, again, id, reopen]);

  // The tab is named after the console while it is on this page: the pages after it set no name of
  // their own, and it stayed the console's.
  useEffect(() => {
    if (!screen) return;
    const before = document.title;
    document.title = `${screen.device}, ${t("screen.menu")}`;
    return () => void (document.title = before);
  }, [screen, t]);
  // The list of consoles goes with the page: kept, going back to one that was ended found it in the
  // list still, and said that its connection was lost.
  useEffect(() => () => qc.removeQueries({ queryKey: ["kvm"] }), [qc]);

  useEffect(() => {
    if (!screen) return;
    let gone = false;
    let viewer: RFB | null = null;
    showHere({ id: screen.id, device: screen.device_id });
    // Firefox ends the connections of a page as it is left, while it stands there until the next one is answered: that
    // is no end of the console, and what the page has to know when it is read again stays.
    let leaving = false;
    const leave = () => void (leaving = true);
    window.addEventListener("beforeunload", leave);
    const end = (reason: string) => {
      if (gone) return;
      if (!leaving) showHere(null);
      setWhy(whys.has(reason) ? reason : "lost");
      setState("ended");
    };
    loadViewer().then(
      ({ default: Viewer }) => {
        if (gone || !box.current) return;
        // The page's own WebSocket, so that the server's reason for closing it can be read.
        const ws = new WebSocket(url(screen.id), ["binary"]);
        ws.addEventListener("close", (e) => end(e.reason));
        viewer = new Viewer(box.current, ws, { shared: true });
        viewer.scaleViewport = fitNow.current;
        viewer.background = "#000";
        // Reached with Tab from the bar like the rest of the page; noVNC keeps it out of the order.
        const canvas = box.current.querySelector("canvas");
        if (canvas) canvas.tabIndex = 0;
        viewer.addEventListener("connect", () => {
          if (gone) return;
          setState("on");
          viewer?.focus();
        });
        rfb.current = viewer;
      },
      () => end("lost"),
    );
    return () => {
      gone = true;
      window.removeEventListener("beforeunload", leave);
      viewer?.disconnect();
      rfb.current = null;
    };
  }, [screen]);

  useEffect(() => {
    if (rfb.current) rfb.current.scaleViewport = fit;
  }, [fit]);

  // Ctrl and Alt pressed together and let go with no other key gives the keyboard back to the bar:
  // the screen takes Tab and every other key for the device, and Fit, Ctrl+Alt+Del and End were
  // out of reach of a keyboard once it had it. Seen before noVNC sees them (capture), and they
  // still reach the device, which takes a lone Ctrl+Alt for nothing.
  useEffect(() => {
    const el = box.current;
    if (!el || state !== "on") return;
    const down = new Set<string>();
    let armed = false;
    const press = (e: KeyboardEvent) => {
      down.add(e.key);
      // Armed once the two are down and nothing else; any other key makes it a key of the device's.
      if (e.key !== "Control" && e.key !== "Alt") armed = false;
      else if (down.size === 2 && down.has("Control") && down.has("Alt")) armed = true;
    };
    const lift = (e: KeyboardEvent) => {
      down.delete(e.key);
      if (armed && down.size === 0) {
        armed = false;
        // After noVNC has sent the key's release, so that the device is left with no key down. To
        // the first of the bar's buttons that is shown: a phone's Keyboard is not, on a computer.
        setTimeout(() => [...(bar.current?.querySelectorAll<HTMLElement>("button:not(:disabled)") ?? [])].find((b) => b.getClientRects().length > 0)?.focus());
      }
    };
    // A key let go out of the window is never seen: what was down is forgotten.
    const forget = () => {
      down.clear();
      armed = false;
    };
    const shown = () => setHeld(document.activeElement?.tagName === "CANVAS" && el.contains(document.activeElement));
    // Where the keyboard went is known only once it is there.
    const left = () => {
      forget();
      setTimeout(shown);
    };
    el.addEventListener("keydown", press, true);
    el.addEventListener("keyup", lift, true);
    el.addEventListener("focusin", shown);
    el.addEventListener("focusout", left);
    window.addEventListener("blur", forget);
    shown();
    return () => {
      el.removeEventListener("keydown", press, true);
      el.removeEventListener("keyup", lift, true);
      el.removeEventListener("focusin", shown);
      el.removeEventListener("focusout", left);
      window.removeEventListener("blur", forget);
      setHeld(false);
    };
  }, [state]);

  // type sends what was typed on a phone's own keyboard, which gives a page no keys to read but
  // the words its field takes: what came after the field's two spaces is sent as keys, each space
  // taken away as a backspace, and the field holds its two spaces again.
  const type = (e: FormEvent<HTMLTextAreaElement>) => {
    const field = e.currentTarget;
    // The letters of a word being put together (Hangul, kana) are sent once it is whole.
    if (composing.current) return;
    const v = field.value;
    let same = 0;
    while (same < HELD.length && v[same] === HELD[same]) same++;
    const viewer = rfb.current;
    if (viewer) {
      if (v.length > same) letGo();
      for (let i = same; i < HELD.length; i++) viewer.sendKey(BACKSPACE, "Backspace");
      for (const c of v.slice(same)) viewer.sendKey(c === "\n" ? RETURN : keysym(c), c === "\n" ? "Enter" : null);
    }
    field.value = HELD;
    field.setSelectionRange(HELD.length, HELD.length);
  };

  // hold presses Ctrl for the next key, and letGo lets go of it after that.
  const hold = (on: boolean) => {
    rfb.current?.sendKey(CONTROL, "ControlLeft", on);
    setCtrl(on);
    typing.current?.focus();
  };
  const letGo = () => {
    if (!ctrl) return;
    // After the key that comes now has gone.
    setTimeout(() => {
      rfb.current?.sendKey(CONTROL, "ControlLeft", false);
      setCtrl(false);
    });
  };
  const press = (k: Named) => {
    const [sym, code] = named[k];
    rfb.current?.sendKey(sym, code);
    letGo();
  };

  const back = () => navigate(screen ? `/devices/${screen.device_id}/bmc` : "/");
  const finish = () => {
    if (!screen) return back();
    showHere(null);
    // Ended by the request, which writes the audit entry; the page goes back whatever the answer.
    void call(api.DELETE("/kvm/{id}", { params: { path: { id: screen.id } } })).finally(back);
  };

  if (!screen) {
    return (
      <div className="mx-auto max-w-[480px] px-4 pt-24">
        {mine.error ? (
          <ErrorNote error={mine.error} retry={() => mine.refetch()} />
        ) : !mine.data || again === "busy" || shownHere()?.id === id ? (
          // The list of the consoles is on its way: the page said nothing at all while it was.
          <p className="inline-flex items-center gap-2.5 text-ink-2" role="status">
            <span className="dot dot-info dot-wait" />
            {t("loading")}
          </p>
        ) : (
          mine.data && (
            <div className="panel p-5">
              <p>{t("screen.gone")}</p>
              <a className={`btn mt-4 ${last ? "btn-primary" : ""}`} href={at(last ? `/devices/${last}` : "/")}>
                {t(last ? "screen.device" : "console.window.home")}
              </a>
            </div>
          )
        )}
      </div>
    );
  }
  return (
    <main className="dock fixed inset-0 flex flex-col">
      {/* On a phone the name and End are a row, and what is pressed on the machine the next. */}
      <div ref={bar} className="flex min-h-10 flex-none flex-wrap items-center gap-x-3 gap-y-2.5 border-b border-line px-3 py-1.5">
        <span className="flex min-w-0 flex-1 items-center gap-x-3">
          <Monitor size={16} className="flex-none text-ink-2" />
          <h1 className="min-w-0 truncate text-md">{screen.device}</h1>
          <span className="min-w-0 flex-1 truncate text-ink-2">{[t("screen.menu"), screen.account].filter(Boolean).join(", ")}</span>
        </span>
        {/* How to take the keyboard back, while the screen has it; a phone has no Ctrl+Alt. */}
        {held && (
          <span className="text-xs text-ink-3 held:hidden" role="status">
            {t("screen.release")}
          </span>
        )}
        {state !== "ended" && (
          <>
            <span className="flex flex-none items-center gap-x-3 max-sm:order-last max-sm:w-full max-sm:justify-between">
              {/* A phone's own keyboard, which comes up only for a field that takes words. */}
              <button type="button" className="btn btn-sm pointer-fine:hidden" disabled={state !== "on"} onClick={() => typing.current?.focus()}>
                <Keyboard size={14} /> {t("screen.keyboard")}
              </button>
              <button type="button" className="btn btn-sm held:hidden" aria-pressed={keys} disabled={state !== "on"} onClick={() => (setKeys(!keys), rfb.current?.focus())}>
                <Command size={14} /> {t("screen.special")}
              </button>
              <Toggle checked={fit} onChange={setFit} label={t("screen.fit")} />
              <button type="button" className="btn btn-sm" disabled={state !== "on"} aria-label={t("screen.keys.label")} title={t("screen.keys.label")} onClick={() => rfb.current?.sendCtrlAltDel()}>
                {t("screen.keys")}
              </button>
            </span>
            <button type="button" className="btn btn-sm" onClick={finish}>
              {t("screen.end")}
            </button>
          </>
        )}
      </div>
      <div className="relative min-h-0 flex-1 bg-black">
        {/* noVNC draws its canvas into this box and scales it to the box when asked. */}
        <div ref={box} className="absolute inset-0" data-screen={state} />
        {/* The field a phone's keyboard types into, out of sight: what it takes goes to the device
            as keys (type). 16 px, under which a phone zooms the page to a field it focuses. */}
        <textarea
          ref={typing}
          className="pointer-events-none absolute bottom-0 left-0 h-px w-px resize-none opacity-0"
          style={{ fontSize: 16 }}
          aria-label={t("screen.keyboard")}
          autoCapitalize="off"
          autoComplete="off"
          autoCorrect="off"
          spellCheck={false}
          defaultValue={HELD}
          onInput={type}
          onCompositionStart={() => {
            composing.current = true;
          }}
          onCompositionEnd={(e) => {
            composing.current = false;
            type(e);
          }}
        />
        {state === "connecting" && (
          <div className="absolute inset-0 grid place-items-center p-4 text-[#d4d4d4]" role="status">
            <span className="inline-flex items-center gap-2.5">
              <span className="dot dot-info dot-wait" />
              {t("screen.connecting", { name: screen.device })}
            </span>
          </div>
        )}
        {state === "ended" && (
          <div className="absolute inset-0 grid place-items-center p-4">
            <div className="panel max-w-[480px] p-5" role="status">
              <p>{t(`screen.end.${why}`)}</p>
              {again === "failed" && <p className="mt-1.5 text-ink-2">{t("screen.gone")}</p>}
              <div className="mt-4 flex flex-wrap gap-2.5">
                {why !== "signed_out" && why !== "off" && again !== "failed" && keptScreen(screen.device_id) && (
                  <button type="button" className="btn btn-primary" disabled={again === "busy"} onClick={() => void reopen(screen.device_id)}>
                    {t("screen.again")}
                  </button>
                )}
                <button type="button" className="btn" onClick={back}>
                  {t("screen.back")}
                </button>
              </div>
            </div>
          </div>
        )}
      </div>
      {state === "on" && <Keys open={keys} setOpen={setKeys} send={press} ctrl={ctrl} setCtrl={hold} />}
    </main>
  );
}
