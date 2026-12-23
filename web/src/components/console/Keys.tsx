// The keys that a console has buttons for: those a phone's keyboard has not, and those a browser or
// the computer keeps for itself. On a phone the first few always stand under the console, and the
// rest over them when asked for; with a mouse there is one row, when asked for.
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp } from "lucide-react";
import { useState, type ReactNode } from "react";
import { useT } from "../../i18n";
import type { Named } from "../../lib/console";
import { keep, recall } from "../../lib/keep";

const functions = ["f1", "f2", "f3", "f4", "f5", "f6", "f7", "f8", "f9", "f10", "f11", "f12"] as const satisfies readonly Named[];
const named: { key: Named; label: string }[] = [
  { key: "ins", label: "Ins" },
  { key: "del", label: "Del" },
  { key: "home", label: "Home" },
  { key: "end", label: "End" },
  { key: "pgup", label: "PgUp" },
  { key: "pgdn", label: "PgDn" },
];
const arrows: { key: Named; label: string; icon: ReactNode }[] = [
  { key: "left", label: "Left", icon: <ArrowLeft size={14} /> },
  { key: "down", label: "Down", icon: <ArrowDown size={14} /> },
  { key: "up", label: "Up", icon: <ArrowUp size={14} /> },
  { key: "right", label: "Right", icon: <ArrowRight size={14} /> },
];

// usePicked is something a person turned on for every console, kept by the browser.
export function usePicked(name: string): [boolean, (on: boolean) => void] {
  const [on, setOn] = useState(() => recall(name) === "1");
  return [on, (v) => (setOn(v), keep(name, v ? "1" : ""))];
}

type KeysProps = {
  // open shows all of them; setOpen is for the button of a phone's row that does it.
  open: boolean;
  setOpen: (on: boolean) => void;
  send: (k: Named) => void;
  // ctrl is Ctrl held for the next key.
  ctrl: boolean;
  setCtrl: (on: boolean) => void;
  // esc is how a serial port is sent its function keys, and setEsc changes it; without them there is
  // one way only.
  esc?: boolean;
  setEsc?: (on: boolean) => void;
  // off is a row whose console takes no keys now, and which stays so that nothing over it moves.
  off?: boolean;
};

export function Keys({ open, setOpen, send, ctrl, setCtrl, esc, setEsc, off }: KeysProps) {
  const { t } = useT();
  // The keyboard stays where it is: a phone's would go down, and a terminal lose its place. The keys of
  // a group share the lines between them, as on a keyboard: each draws its right side, and the first of
  // a row its left one too, also when it is pressed.
  const key = (label: ReactNode, run: () => void, o: { name?: string; on?: boolean; title?: string; wide?: string } = {}) => (
    <button
      type="button"
      key={o.name ?? String(label)}
      className={`btn btn-sm justify-center rounded-none border-l-0 border-line-2! first:border-l focus-visible:z-10 held:min-w-0 ${o.wide ?? "min-w-9"}`}
      disabled={off}
      aria-label={o.name}
      aria-pressed={o.on}
      title={o.title}
      // The press of the mouse alone, which a finger's tap ends with too: where the pointer's was taken,
      // WebKit made no click of a tap.
      onMouseDown={(e) => e.preventDefault()}
      onClick={run}
    >
      {label}
    </button>
  );
  // Six to a row where it is narrow.
  const six = "flex held:grid held:w-full held:grid-cols-6 held:gap-y-2.5";
  const rowed = "held:nth-[6n+1]:border-l";
  return (
    <div role="group" aria-label={t("console.keys")} className={`flex-none border-t border-line px-3 py-2.5 ${open ? "" : "hidden held:block"}`}>
      {open && (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2.5 held:mb-2.5">
          <span className="flex held:hidden">
            {key("Esc", () => send("esc"))}
            {key("Tab", () => send("tab"))}
          </span>
          <span className={six}>{functions.map((k) => key(k.toUpperCase(), () => send(k), { wide: `min-w-9 ${rowed}` }))}</span>
          {/* End is also the word of a button that ends a console: a screen reader is told that this is the key. */}
          <span className={six}>{named.map((k) => key(k.label, () => send(k.key), { name: k.key === "end" ? t("console.keys.end") : undefined, wide: `min-w-11 ${rowed}` }))}</span>
          {setEsc && <span className="flex held:w-full">{key(t("console.keys.esc"), () => setEsc(!esc), { on: !!esc, title: t("console.keys.esc.hint"), wide: "held:flex-1" })}</span>}
        </div>
      )}
      <div className="hidden held:grid held:grid-cols-8">
        {key("Esc", () => send("esc"))}
        {key("Tab", () => send("tab"))}
        {key("Ctrl", () => setCtrl(!ctrl), { on: ctrl })}
        {arrows.map((k) => key(k.icon, () => send(k.key), { name: k.label, wide: "px-0" }))}
        {key("Fn", () => setOpen(!open), { name: t("console.keys.more"), on: open })}
      </div>
    </div>
  );
}
