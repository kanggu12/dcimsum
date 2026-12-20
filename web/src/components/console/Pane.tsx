// One console as it stands in the dock or in a window of its own: the terminal, what is said over
// it (who types, that the stream is away, how it ended), and the buttons for it.
import { useQuery } from "@tanstack/react-query";
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp, ChevronDown, ChevronUp, CircleStop, CircuitBoard, Copy, Download, Ellipsis, ExternalLink, EyeOff, HdmiPort, Search, Server, SquareTerminal, X, ZoomIn, ZoomOut, Zap, type LucideIcon } from "lucide-react";
import { useState, type ReactNode } from "react";
import { ApiError, api, call, type S } from "../../api/client";
import { useT } from "../../i18n";
import { logName, type End, type Kind, type Seen } from "../../lib/console";
import { copyText } from "../../lib/copy";
import { save } from "../../lib/file";
import { keep, recall } from "../../lib/keep";
import { useErrorText } from "../../pages/device/parts";
import { useProblemText } from "../Bits";
import { can } from "../Header";
import { useToast } from "../Layer";
import { MoreMenu, type Action } from "../MoreMenu";
import { PowerMenu } from "../Power";
import { hasBMC } from "../PowerWords";
import { Screen } from "./Screen";
import type { TermHandle } from "./term";

export const kindIcon: Record<Kind, LucideIcon> = { ssh: SquareTerminal, serial: HdmiPort, bmc: CircuitBoard };

// Tab is one console, from the moment it is asked for.
export type Tab = {
  key: string;
  device: number;
  name: string;
  kind: Kind;
  // id is the console on the server, once it is open.
  id?: string;
  fresh?: boolean;
  // opener is who opened it, and account what it signed in to the device with.
  opener?: number;
  account?: string;
  // own is the account the person signed in with themselves. The password is not kept.
  own?: string;
  problem?: unknown;
  seen?: Seen;
  away?: boolean;
  end?: End;
  term?: TermHandle;
  find?: boolean;
  found?: { at: number; of: number };
};

// tabOf is a console that is open on the server.
export const tabOf = (c: S["Console"]): Tab => ({ key: c.id, id: c.id, device: c.device_id, name: c.device, kind: c.kind as Kind, opener: c.opened_by_id, account: c.account });

// alone is whether closing the tab ends the console: it is the person's own, and nobody else looks.
export const alone = (tab: Tab, me: S["Me"]) => tab.opener === me.user.id && (tab.seen?.watching ?? 1) <= 1;

// useEnding is why a console is over, in words.
export function useEnding() {
  const { t } = useT();
  return (e: End, me: S["Me"]) => {
    if (e.why === "person") return e.detail && e.detail !== me.user.username ? t("console.end.person", { who: e.detail }) : t("console.end.gone");
    const key = `console.end.${e.why}`;
    const words = t(key);
    return words === key ? t("console.end.gone") : words;
  };
}

const FONT = { least: 9, most: 24 };

type PaneProps = {
  tab: Tab;
  me: S["Me"];
  shown: boolean;
  font: number;
  patch: (p: Partial<Tab>) => void;
  // again opens it anew, with force by ending the session another program has.
  again?: (force?: boolean) => void;
  // as asks for another account to sign in with.
  as?: () => void;
  onClose: () => void;
};

export function Pane({ tab, me, shown, font, patch, again, as, onClose }: PaneProps) {
  const { t } = useT();
  const toast = useToast();
  const ending = useEnding();
  const [nudge, setNudge] = useState(0);
  const { seen, end } = tab;
  const other = !!seen && !seen.mine && seen.typing !== "";
  return (
    <div className={`dock-pane flex min-h-0 flex-1 flex-col ${shown ? "" : "hidden"}`}>
      {tab.find && <Find tab={tab} patch={patch} />}
      {/* One line at a time, the one that matters most. */}
      {tab.id && end ? (
        <Line tone={end.why === "lost" ? "dot-bad" : ""} text={ending(end, me)}>
          {again && end.why !== "signed_out" && (
            <button className="btn btn-sm" onClick={() => again()}>
              {t("console.again")}
            </button>
          )}
          <button className="btn btn-sm" onClick={onClose}>
            {t("console.close")}
          </button>
        </Line>
      ) : tab.away ? (
        <Line tone="dot-warn" text={t("console.away")}>
          <button className="btn btn-sm" onClick={() => tab.term?.again()}>
            {t("console.reconnect")}
          </button>
        </Line>
      ) : (
        other && (
          <Line key={nudge} tone="dot-info" nudged={nudge > 0} text={seen.typing === me.user.username ? t("console.typing.you") : t("console.typing", { who: seen.typing })}>
            <button className="btn btn-sm" onClick={() => tab.term?.take()}>
              {t("console.take")}
            </button>
          </Line>
        )
      )}
      {tab.id ? (
        <Screen
          id={tab.id}
          label={`${tab.name}, ${t(`console.kind.${tab.kind}`)}`}
          shown={shown}
          fresh={!!tab.fresh}
          font={font}
          onTerm={(term) => patch({ term })}
          onSeen={(s) => patch({ seen: s })}
          onEnd={(e) => patch({ end: e, away: false })}
          onAway={(away) => patch({ away })}
          onTold={(what, detail) => toast(what === "missed" ? t("console.missed") : detail, what === "missed" ? "warn" : "bad")}
          onRefused={() => setNudge((n) => n + 1)}
          onFind={() => patch({ find: true })}
          onFound={(at, of) => patch({ found: { at, of } })}
        />
      ) : tab.problem ? (
        <Failed tab={tab} again={again} as={as} onClose={onClose} />
      ) : (
        <div className="grid flex-1 place-items-center p-4 text-ink-2" role="status">
          <span className="inline-flex items-center gap-2.5">
            <span className="dot dot-info dot-wait" />
            {t("console.opening", { name: tab.name })}
          </span>
        </div>
      )}
      {tab.id && !end && <TouchKeys term={tab.term} />}
    </div>
  );
}

// Line is said over the terminal, across its width, so that it hides none of it.
function Line({ tone, text, nudged, children }: { tone: string; text: ReactNode; nudged?: boolean; children?: ReactNode }) {
  return (
    <div role="status" className={`flex min-h-9 flex-none flex-wrap items-center gap-x-3 gap-y-1.5 border-b border-line px-3 py-1 ${nudged ? "[animation:nudge_420ms_var(--glide)]" : ""}`}>
      <span className={`dot ${tone}`} />
      <span className="min-w-0 flex-1">{text}</span>
      <span className="flex gap-2">{children}</span>
    </div>
  );
}

// Failed is why a console did not open, and what can be done about it.
function Failed({ tab, again, as, onClose }: { tab: Tab; again?: (force?: boolean) => void; as?: () => void; onClose: () => void }) {
  const { t } = useT();
  const problem = useProblemText();
  const errorText = useErrorText();
  const e = tab.problem;
  const code = e instanceof ApiError ? e.code : "";
  const cls = e instanceof ApiError ? (e.problem as { class?: string }).class : undefined;
  // The server's own sentence says what the device answered; the words say what kind of failure it is.
  const detail = code === "console_failed" && e instanceof ApiError ? e.problem.detail : "";
  return (
    <div className="grid flex-1 place-items-center overflow-auto p-4">
      <div className="max-w-[520px]" role="alert">
        <h3>{t("console.failed")}</h3>
        <p className="mt-1.5 text-ink-2">{cls ? errorText(cls) : problem(e)}</p>
        {detail && <p className="mono mt-1.5 text-ink-3 [overflow-wrap:anywhere]">{detail}</p>}
        <div className="mt-4 flex flex-wrap gap-2">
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
          {as && code !== "consoles_off" && code !== "forbidden" && code !== "console_busy" && (
            <button className={`btn ${tab.own ? "btn-primary" : ""}`} onClick={as}>
              {t("console.as")}
            </button>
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
    <div role="search" className="flex h-10 flex-none items-center gap-2 border-b border-line px-3">
      <Search size={14} className="flex-none text-ink-3" />
      <input
        autoFocus
        className="field h-7 min-w-0 max-w-[280px] flex-1"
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
      <span className="w-[76px] flex-none text-ink-3 tabular-nums">{text && found ? (found.of ? `${found.at} / ${found.of}` : t("console.find.none")) : ""}</span>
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

// TouchKeys are the keys a phone's keyboard has not. They show where there is no mouse.
function TouchKeys({ term }: { term?: TermHandle }) {
  const { t } = useT();
  const [ctrl, setCtrl] = useState(false);
  const key = (label: ReactNode, run: () => void, name?: string, on?: boolean) => (
    <button type="button" className="btn btn-sm min-w-10 flex-1 justify-center px-1" aria-label={name} aria-pressed={on} onPointerDown={(e) => e.preventDefault()} onClick={run}>
      {label}
    </button>
  );
  return (
    <div className="hidden flex-none gap-1.5 border-t border-line p-1.5 pointer-coarse:flex" role="group" aria-label={t("console.keys")}>
      {key("Esc", () => term?.key("esc"))}
      {key("Tab", () => term?.key("tab"))}
      {key("Ctrl", () => (setCtrl(!ctrl), term?.ctrl(!ctrl, () => setCtrl(false))), undefined, ctrl)}
      {key(<ArrowLeft size={14} />, () => term?.key("left"), "Left")}
      {key(<ArrowDown size={14} />, () => term?.key("down"), "Down")}
      {key(<ArrowUp size={14} />, () => term?.key("up"), "Up")}
      {key(<ArrowRight size={14} />, () => term?.key("right"), "Right")}
    </div>
  );
}

// Tools are the buttons for a console, at the right end of the bar over it. window opens it in a
// window of its own; go leads to the device.
export function Tools({ tab, me, font, setFont, onFind, onEnd, onLeave, onWindow, onDevice }: { tab: Tab; me: S["Me"]; font: number; setFont: (px: number) => void; onFind: () => void; onEnd: () => void; onLeave?: () => void; onWindow?: () => void; onDevice?: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const { term, seen } = tab;
  const device = useQuery({ queryKey: ["device", tab.device], queryFn: () => call(api.GET("/devices/{id}", { params: { path: { id: tab.device } } })) });
  const d = device.data;
  const live = !!tab.id && !tab.end;
  const others = (seen?.watching ?? 1) - 1;
  const actions: Action[] = [];
  if (live && tab.kind === "serial") actions.push({ label: t("console.break"), hint: t("console.break.hint"), icon: Zap, run: () => term?.brk() });
  if (tab.id) {
    actions.push(
      { label: t("console.copy"), icon: Copy, run: () => term && void copyText(term.text()).then((ok) => ok && toast(t("console.copied"))) },
      { label: t("console.save"), icon: Download, run: () => term && save(new Blob([term.text()], { type: "text/plain;charset=utf-8" }), logName(tab.name, tab.kind, new Date())) },
    );
  }
  actions.push(
    { label: t("console.bigger"), icon: ZoomIn, rule: actions.length > 0, run: () => setFont(Math.min(FONT.most, font + 1)) },
    { label: t("console.smaller"), icon: ZoomOut, run: () => setFont(Math.max(FONT.least, font - 1)) },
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
      {live && d && me.can_power && can(me, "operator") && hasBMC(d) && !d.reach_unconfirmed && <PowerMenu devices={[d]} className="btn-quiet btn-sm max-md:hidden" />}
      {tab.id && (
        <button className="btn btn-quiet btn-sm btn-icon" onClick={() => onFind()} aria-label={t("console.find")} title={`${t("console.find")} (Ctrl+Shift+F)`}>
          <Search size={14} />
        </button>
      )}
      <MoreMenu label={t("console.more")} bare icon={Ellipsis} className="btn-quiet btn-sm btn-icon" actions={actions} />
    </div>
  );
}

// useFont is the size of the letters, kept by the browser.
export function useFont(): [number, (px: number) => void] {
  const [font, setFont] = useState(() => {
    const n = Number(recall("console.font"));
    return n >= FONT.least && n <= FONT.most ? n : 13;
  });
  return [font, (px) => (setFont(px), keep("console.font", String(px)))];
}
