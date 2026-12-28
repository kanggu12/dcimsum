// One console as it stands in the dock or in a window of its own: the terminal, what is said over
// it (who types, that the stream is away, how it ended), and the buttons for it.
import { useQuery } from "@tanstack/react-query";
import { ChevronDown, ChevronUp, CircleStop, CircuitBoard, Copy, Download, Ellipsis, ExternalLink, EyeOff, HdmiPort, Keyboard, Proportions, Search, Server, SquareTerminal, X, ZoomIn, ZoomOut, Zap, type LucideIcon } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { Link } from "react-router";
import { ApiError, api, call, type S } from "../../api/client";
import { formatTime, useT } from "../../i18n";
import { grids, logName, type End, type Grid, type Kind, type Seen } from "../../lib/console";
import { copyText } from "../../lib/copy";
import { withCode } from "../Code";
import { save } from "../../lib/file";
import { keep, recall } from "../../lib/keep";
import { useFixLink } from "../../pages/device/parts";
import { can } from "../Header";
import { useToast } from "../Layer";
import { MoreMenu, type Action } from "../MoreMenu";
import { PowerMenu } from "../Power";
import { hasBMC } from "../PowerWords";
import { Keys } from "./Keys";
import { OtherWays } from "./OtherWays";
import { useRefusal } from "./refusal";
import { Screen } from "./Screen";
import type { TermHandle } from "./term";

export const kindIcon: Record<Kind, LucideIcon> = { ssh: SquareTerminal, serial: HdmiPort, bmc: CircuitBoard };

// Tab is one console, from the moment it is asked for.
export type Tab = {
  key: string;
  device: number;
  name: string;
  kind: Kind;
  // id is the console on the server, once it is open. ever says that one was open in this tab: what
  // it printed stays, also while the next one is opened.
  id?: string;
  ever?: boolean;
  // restored is one that was there before the page was read again.
  restored?: boolean;
  // asked is how often it was asked for again before it opened: the keyboard comes back to it each time.
  asked?: number;
  // opener is who opened it, and account what it signed in to the device with.
  opener?: number;
  account?: string;
  // shared is one that was opened with the device's credential, and can be opened again without a
  // password being asked for.
  shared?: boolean;
  // own is the account the person signed in with themselves. The password is not kept.
  own?: string;
  // way is how a serial port was asked for.
  way?: "ipmi" | "ssh";
  problem?: unknown;
  seen?: Seen;
  away?: boolean;
  // unsent is how many keys did not reach the server, quiet a console on which nothing was printed
  // yet, and need how high the pane has to be for the whole terminal to show.
  unsent?: number;
  quiet?: boolean;
  need?: number;
  // wish is the same with its letters as large as they were asked for.
  wish?: number;
  // px is the size its letters have now.
  px?: number;
  end?: End;
  term?: TermHandle;
  find?: boolean;
  found?: { at: number; of: number };
};

// tabOf is a console that is open on the server.
export const tabOf = (c: S["Console"]): Tab => ({ key: c.id, id: c.id, ever: true, device: c.device_id, name: c.device, kind: c.kind as Kind, opener: c.opened_by_id, account: c.account, shared: c.shared, way: c.way });

// alone is whether closing the tab ends the console: it is the person's own, and nobody else looks.
export const alone = (tab: Tab, me: S["Me"]) => tab.opener === me.user.id && (tab.seen?.watching ?? 1) <= 1;

// useEnding is why a console is over, in words.
export function useEnding() {
  const { t } = useT();
  return (e: End, me: S["Me"]) => {
    if (e.why === "person") return e.detail && e.detail !== me.user.username ? t("console.end.person", { who: e.detail }) : t("console.end.gone");
    if (e.why === "taken" && e.detail) return t("console.end.taken.by", { who: e.detail });
    const key = `console.end.${e.why}`;
    const words = t(key);
    return words === key ? t("console.end.gone") : words;
  };
}

// The letters of every terminal, as a person picks them.
const FONT = { least: 9, most: 24 };

// Look is how the consoles of this browser are shown: the size of the letters, the size a serial port
// stands in, whether the row of keys is there, and how a serial port is sent its function keys.
export type Look = { font: number; grid: Grid; keys: boolean; esc: boolean };

// useLook is that, kept by the browser.
export function useLook(): [Look, (p: Partial<Look>) => void] {
  const [look, setLook] = useState<Look>(() => {
    const n = Number(recall("console.font"));
    const g = recall("console.grid") as Grid;
    return { font: n >= FONT.least && n <= FONT.most ? n : 13, grid: grids.includes(g) ? g : "80x25", keys: recall("console.keys") === "1", esc: recall("console.esc") === "1" };
  });
  const set = (p: Partial<Look>) => {
    setLook((was) => ({ ...was, ...p }));
    for (const [k, v] of Object.entries(p)) keep(`console.${k}`, typeof v === "boolean" ? (v ? "1" : "") : String(v));
  };
  return [look, set];
}

type PaneProps = {
  tab: Tab;
  me: S["Me"];
  shown: boolean;
  // on marks the one of two that has the keyboard, and onPick is a press into this one. strips is how
  // many lines stand over the terminals of both: the one with fewer to say has its name there, so that
  // the two begin at one height.
  on?: boolean;
  onPick?: () => void;
  strips?: number;
  look: Look;
  patch: (p: Partial<Tab>) => void;
  // again opens it anew, with force by ending the session another program has.
  again?: (force?: boolean) => void;
  // as asks for another account to sign in with.
  as?: () => void;
  onClose: () => void;
};

// speaks tells whether there is something to say over the terminal of a console, and stripsOf how many
// lines stand there.
const speaks = ({ ever, problem, id, end, away, unsent, quiet, kind, seen }: Tab) => !!ever && (!!problem || !id || !!end || !!away || !!seen?.waiting || !!unsent || (!!seen && !seen.mine && seen.typing !== "") || (!!quiet && kind === "serial"));
export const stripsOf = (tab: Tab) => (tab.find ? 1 : 0) + (speaks(tab) ? 1 : 0);

export function Pane({ tab, me, shown, on, onPick, strips = 0, look, patch, again, as, onClose }: PaneProps) {
  const ctx = useT();
  const { t } = ctx;
  const toast = useToast();
  const [nudge, setNudge] = useState(0);
  const said = useSaid({ tab, me, again, onClose });
  // When the console now shown was opened, for the line between it and the one before.
  const [since] = useState(() => new Map<string, string>());
  if (tab.id && !since.has(tab.id)) since.set(tab.id, formatTime(ctx, new Date().toISOString()));
  return (
    <div onPointerDownCapture={onPick} className={`dock-pane relative flex min-h-0 min-w-0 flex-1 flex-col ${shown ? "" : "hidden"} ${on ? "dock-pane-on" : ""}`}>
      {tab.find && <Find tab={tab} patch={patch} />}
      {/* Shaken when something was typed that goes nowhere: a new one each time, as it is shaken once. */}
      {said && <Strip key={said.shakes ? nudge : "said"} said={said} name={strips > 0 ? tab : undefined} nudged={!!said.shakes && nudge > 0} one={strips > 0} />}
      {Array.from({ length: strips - stripsOf(tab) }, (_, i) => (
        <Strip key={`name ${i}`} name={i === 0 ? tab : undefined} one />
      ))}
      {tab.ever ? (
        <Screen
          id={tab.id}
          label={`${tab.name}, ${t(`console.kind.${tab.kind}`)}`}
          shown={shown}
          restored={tab.restored}
          line={t("console.reopened", { at: since.get(tab.id ?? "") ?? "" })}
          font={look.font}
          serial={tab.kind === "serial"}
          grid={look.grid}
          esc={look.esc}
          onTerm={(term) => patch({ term })}
          onSeen={(s) => patch({ seen: s })}
          onNeed={(need, wish) => (need !== tab.need || wish !== tab.wish) && patch({ need, wish })}
          onFont={(px) => px !== tab.px && patch({ px })}
          onQuiet={(quiet) => patch({ quiet })}
          onUnsent={(unsent) => patch({ unsent })}
          onEnd={(e) => patch({ end: e, away: false })}
          onAway={(away) => patch({ away })}
          onTold={(what, detail) => toast(what === "missed" ? t("console.missed") : detail, what === "missed" ? "warn" : "bad")}
          onRefused={() => setNudge((n) => n + 1)}
          onFind={() => patch({ find: true })}
          onFound={(at, of) => patch({ found: { at, of } })}
        />
      ) : (
        <Before asked={tab.asked} shown={shown} label={`${tab.name}, ${t(`console.kind.${tab.kind}`)}`} failed={!!tab.problem}>
          {tab.problem ? (
            <Failed tab={tab} me={me} again={again} as={as} onClose={onClose} />
          ) : (
            <div className="grid flex-1 place-items-center p-4 text-ink-2" role="status">
              <span className="inline-flex items-center gap-2.5">
                <span className="dot dot-info dot-wait" />
                {t("console.opening", { name: tab.name })}
              </span>
            </div>
          )}
        </Before>
      )}
    </div>
  );
}

// Before is a pane until its console is open, and one that did not open. The keyboard is in it from the press that asked
// for the console: left on that button, the space and the Enter of the first command pressed it again, and three refused
// sign-ins put the credential of the device out of use. It is in the pane and not on a button of it, for the same reason.
function Before({ asked, shown, label, failed, children }: { asked?: number; shown: boolean; label: string; failed: boolean; children: ReactNode }) {
  const el = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (shown) el.current?.focus({ preventScroll: true });
  }, [asked, shown]);
  // The button that tried again went with the words it stood under.
  useEffect(() => {
    if (shown && document.activeElement === document.body) el.current?.focus({ preventScroll: true });
  }, [failed, shown]);
  return (
    <div ref={el} tabIndex={-1} role="region" aria-label={label} data-opening={failed ? undefined : ""} className="flex min-h-0 flex-1 flex-col outline-none">
      {children}
    </div>
  );
}

// ConsoleKeys is the row of keys at the foot, for the console that has the keyboard. shown are those
// that stand over it: it is there as long as one of them takes keys, so that neither changes its
// height when the other one is picked.
export function ConsoleKeys({ tab, shown = [tab], look, setLook }: { tab: Tab; shown?: Tab[]; look: Look; setLook: (p: Partial<Look>) => void }) {
  const [ctrl, setCtrl] = useState(false);
  const takes = (x: Tab) => !!x.id && !x.end;
  if (!shown.some(takes)) return null;
  return (
    <Keys
      off={!takes(tab)}
      open={look.keys}
      setOpen={(keys) => setLook({ keys })}
      send={(k) => tab.term?.key(k)}
      ctrl={ctrl}
      setCtrl={(held) => (setCtrl(held), tab.term?.ctrl(held, () => setCtrl(false)))}
      {...(tab.kind === "serial" ? { esc: look.esc, setEsc: (esc: boolean) => setLook({ esc }) } : {})}
    />
  );
}

// Said is what is said over a terminal: a light, the words, and what can be done. shakes is for what is
// said once more when somebody types against it.
type Said = { tone: string; text: string; buttons?: ReactNode; shakes?: boolean };

// useSaid is, of all there is to say of a console, what matters most.
function useSaid({ tab, me, again, onClose }: { tab: Tab; me: S["Me"]; again?: (force?: boolean) => void; onClose: () => void }): Said | null {
  const { t } = useT();
  const ending = useEnding();
  const refusal = useRefusal();
  const { seen, end } = tab;
  if (!speaks(tab)) return null;
  const button = (label: string, run: () => void) => (
    <button key={label} className="btn btn-sm" onClick={run}>
      {label}
    </button>
  );
  const close = button(t("console.close"), onClose);
  const open = (label: string, force?: boolean) => again && button(label, () => again(force));
  if (tab.problem) {
    const busy = tab.problem instanceof ApiError && tab.problem.code === "console_busy";
    return { tone: "dot-bad", text: `${t("console.failed")}. ${refusal(tab.problem, tab.kind).text}`, buttons: [busy ? open(t("console.force"), true) : open(t("action.retry")), close] };
  }
  if (!tab.id) return { tone: "dot-info dot-wait", text: t("console.opening", { name: tab.name }) };
  if (end)
    return {
      tone: end.why === "lost" || end.why === "refused" ? "dot-bad" : end.why === "taken" ? "dot-warn" : "",
      text: ending(end, me),
      // A port that somebody took is theirs: taking it back ends what they do, and is asked for as that.
      buttons: [end.why === "taken" ? open(t("console.force"), true) : end.why !== "signed_out" && open(t("console.again")), close],
    };
  const unsent = tab.unsent ? t("console.unsent", { n: tab.unsent }) : "";
  if (tab.away) return { tone: "dot-warn", text: [t("console.away"), unsent].filter(Boolean).join(" "), buttons: button(t("console.reconnect"), () => tab.term?.again()) };
  if (seen?.waiting) return { tone: "dot-warn dot-wait", text: t("console.waiting"), shakes: true };
  if (unsent) return { tone: "dot-warn", text: unsent, buttons: button(t("console.close"), () => (tab.term?.forget(), tab.term?.focus())) };
  if (seen && !seen.mine && seen.typing !== "")
    return { tone: "dot-info", text: seen.typing === me.user.username ? t("console.typing.you") : t("console.typing", { who: seen.typing }), buttons: button(t("console.take"), () => tab.term?.take()), shakes: true };
  // A serial port at rest shows nothing: nobody can tell it from one that does not work.
  return { tone: "dot-ok", text: t("console.quiet") };
}

// Strip is a line over the terminal, across its width, so that it hides none of it. Of two beside each
// other each has its name there, also the one that has nothing to say, and with one it stays one line.
// It is as high as the bar of the search: both are higher on a phone, for its larger buttons.
function Strip({ said, name, nudged, one }: { said?: Said; name?: Tab; nudged?: boolean; one?: boolean }) {
  const { t } = useT();
  return (
    <div className={`flex min-h-10 flex-none items-center gap-x-3 border-b border-line px-3 pointer-coarse:min-h-12 ${one ? "h-10" : "py-[5px]"} ${nudged ? "[animation:nudge_420ms_var(--glide)]" : ""}`}>
      {name && (
        <span className={`truncate text-ink-2 ${said ? "max-w-[40%] flex-none" : "min-w-0"}`}>
          {name.name} <span className="ml-1 text-ink-3">{t(`console.kind.${name.kind}`)}</span>
        </span>
      )}
      {said && (
        <span role="status" className="flex min-w-0 flex-1 items-center gap-x-3" title={one ? said.text.replaceAll("`", "") : undefined}>
          <span className={`dot ${said.tone}`} />
          <span className={`min-w-0 flex-1 ${one ? "truncate" : ""}`}>{withCode(said.text)}</span>
        </span>
      )}
      {said?.buttons && <span className="flex flex-none gap-2.5">{said.buttons}</span>}
    </div>
  );
}

// Failed is why a console did not open, and what can be done about it.
function Failed({ tab, me, again, as, onClose }: { tab: Tab; me: S["Me"]; again?: (force?: boolean) => void; as?: () => void; onClose: () => void }) {
  const { t } = useT();
  const { text, cls, detail } = useRefusal()(tab.problem, tab.kind);
  const code = tab.problem instanceof ApiError ? tab.problem.code : "";
  const away = cls === "unreachable" || cls === "timeout";
  // Where a credential or a key is put right, for who can do it there.
  const fix = useFixLink(tab.own ? "" : cls, tab.kind === "ssh" ? "ssh" : "bmc", tab.device, can(me, "admin"));
  return (
    <div className="grid flex-1 place-items-center overflow-auto p-4">
      <div className="max-w-[520px]" role="alert">
        <h3>{t("console.failed")}</h3>
        <p className="mt-1.5 text-ink-2">{text}</p>
        {detail && <p className="mono mt-1.5 text-ink-3 [overflow-wrap:anywhere]">{detail}</p>}
        <div className="mt-4 flex flex-wrap gap-2.5">
          {again && code === "console_busy" && (
            <button className="btn btn-primary" onClick={() => again(true)}>
              {t("console.force")}
            </button>
          )}
          {again && !tab.own && (
            <button className={`btn ${code === "console_busy" ? "" : "btn-primary"}`} onClick={() => again()}>
              {t("action.retry")}
            </button>
          )}
          {/* It did not answer at all: another account would get no further. */}
          {tab.kind === "ssh" && away && <OtherWays device={tab.device} />}
          {as && !away && code !== "consoles_off" && code !== "forbidden" && code !== "other_place" && code !== "console_busy" && (
            <button className={`btn ${tab.own ? "btn-primary" : ""}`} onClick={as}>
              {t("console.as")}
            </button>
          )}
          {fix && (
            <Link className="btn" to={fix.to}>
              {fix.label}
            </Link>
          )}
          <button className="btn" onClick={onClose}>
            {t("console.close")}
          </button>
        </div>
      </div>
    </div>
  );
}

// Find is the search in what the terminal holds.
function Find({ tab, patch }: { tab: Tab; patch: (p: Partial<Tab>) => void }) {
  const { t } = useT();
  const [text, setText] = useState("");
  const { term, found } = tab;
  const close = () => {
    term?.findEnd();
    patch({ find: false, found: undefined });
  };
  return (
    <div role="search" className="flex h-10 flex-none items-center gap-2.5 border-b border-line pr-1.5 pl-3 pointer-coarse:h-12">
      <Search size={14} className="flex-none text-ink-3" />
      {/* What was found is said in the field: beside it, its place was a gap until something was. */}
      <span className="relative min-w-0 max-w-[320px] flex-1">
        <input
          autoFocus
          className="field block h-[26px] w-full pr-20 pointer-coarse:h-9"
          aria-label={t("console.find")}
          placeholder={t("console.find")}
          value={text}
          data-find=""
          onChange={(e) => {
            setText(e.target.value);
            term?.find(e.target.value, false, true);
            if (!e.target.value) patch({ found: undefined });
          }}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing) return;
            if (e.key === "Enter") term?.find(text, e.shiftKey);
            if (e.key !== "Escape") return;
            e.stopPropagation();
            close();
          }}
        />
        <span className="pointer-events-none absolute inset-y-0 right-2.5 flex items-center text-ink-3 tabular-nums">{text && found ? (found.of ? `${found.at} / ${found.of}` : t("console.find.none")) : ""}</span>
      </span>
      <button className="btn btn-quiet btn-sm btn-icon" onClick={() => term?.find(text, true)} aria-label={t("console.find.prev")} title={t("console.find.prev")}>
        <ChevronUp size={14} />
      </button>
      <button className="btn btn-quiet btn-sm btn-icon" onClick={() => term?.find(text)} aria-label={t("console.find.next")} title={t("console.find.next")}>
        <ChevronDown size={14} />
      </button>
      <button className="btn btn-quiet btn-sm btn-icon" onClick={close} aria-label={t("console.close")} title={t("console.close")}>
        <X size={14} />
      </button>
    </div>
  );
}

// Tools are the buttons for a console, at the right end of the bar over it. window opens it in a
// window of its own; go leads to the device. The keyboard goes back into the console after each.
export function Tools({ tab, me, look, setLook, onFind, onEnd, onLeave, onWindow, onDevice }: { tab: Tab; me: S["Me"]; look: Look; setLook: (p: Partial<Look>) => void; onFind: () => void; onEnd: () => void; onLeave?: () => void; onWindow?: () => void; onDevice?: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const { term, seen } = tab;
  const device = useQuery({ queryKey: ["device", tab.device], queryFn: () => call(api.GET("/devices/{id}", { params: { path: { id: tab.device } } })) });
  const d = device.data;
  const live = !!tab.id && !tab.end;
  const serial = tab.kind === "serial";
  const others = (seen?.watching ?? 1) - 1;
  const home = () => term?.focus();
  // The letters of a serial port are made smaller by themselves so that all of it shows: larger and
  // smaller are from what is seen, and for this one alone.
  const zoom = (by: number) => (serial ? term?.zoom(by) : setLook({ font: Math.max(FONT.least, Math.min(FONT.most, look.font + by)) }));
  const actions: Action[] = [];
  if (live && serial) actions.push({ label: t("console.break"), hint: t("console.break.hint"), icon: Zap, run: () => term?.brk() });
  if (tab.ever) {
    actions.push(
      { label: t("console.copy"), icon: Copy, run: () => term && void copyText(term.text()).then((ok) => ok && toast(t("console.copied"))) },
      { label: t("console.save"), icon: Download, run: () => term && save(new Blob([term.text()], { type: "text/plain;charset=utf-8" }), logName(tab.name, tab.kind, new Date())) },
    );
  }
  if (serial) actions.push(...grids.map((g, i) => ({ label: t(`console.grid.${g}`), icon: Proportions, rule: i === 0 && actions.length > 0, on: look.grid === g, run: () => (setLook({ grid: g }), term?.grid(g)) })));
  actions.push(
    { label: t("console.bigger"), icon: ZoomIn, rule: actions.length > 0, run: () => zoom(1) },
    { label: t("console.smaller"), icon: ZoomOut, run: () => zoom(-1) },
  );
  if (live && onWindow) actions.push({ label: t("console.window"), icon: ExternalLink, rule: true, run: onWindow });
  if (onDevice) actions.push({ label: t("console.device"), icon: Server, rule: !(live && onWindow), run: onDevice });
  if (live && onLeave && !alone(tab, me)) actions.push({ label: t("console.leave"), icon: EyeOff, rule: true, run: onLeave });
  if (live) actions.push({ label: t("console.end"), icon: CircleStop, rule: !(onLeave && !alone(tab, me)), run: onEnd });
  return (
    <div className="flex flex-none items-center gap-1">
      {live && others > 0 && (
        <span className="mr-1.5 whitespace-nowrap text-ink-2 max-md:hidden">{t("console.looking", { n: others + 1 })}</span>
      )}
      {live && d && me.can_power && can(me, "operator") && hasBMC(d) && !d.reach_unconfirmed && <PowerMenu devices={[d]} className="btn-quiet btn-sm max-md:hidden" home={home} />}
      {live && (
        // A phone, and a window as narrow, has it in the row under the console.
        <button className="btn btn-quiet btn-sm btn-icon held:hidden" aria-pressed={look.keys} onClick={() => (setLook({ keys: !look.keys }), home())} aria-label={t("console.keys")} title={t("console.keys")}>
          <Keyboard size={14} />
        </button>
      )}
      {tab.ever && (
        <button className="btn btn-quiet btn-sm btn-icon" onClick={() => onFind()} aria-label={t("console.find")} title={`${t("console.find")} (Ctrl+Shift+F)`}>
          <Search size={14} />
        </button>
      )}
      <MoreMenu label={t("console.more")} bare icon={Ellipsis} className="btn-quiet btn-sm btn-icon" actions={actions} home={home} />
    </div>
  );
}
