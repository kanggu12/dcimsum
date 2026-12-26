// The button that opens a console on a device: at one press the kind that was opened last, and beside
// it the menu of all of them: its shell, its serial port, its BMC, its screen, one of those with an
// account of one's own, and the consoles that are open on it already.
import { ChevronDown, Eye, KeyRound, Monitor, MonitorCog } from "lucide-react";
import { useState } from "react";
import type { S } from "../../api/client";
import { useT } from "../../i18n";
import { deviceMaker, ofBMC } from "../../lib/bmc";
import type { Kind } from "../../lib/console";
import { keep, recall } from "../../lib/keep";
import { hasWay } from "../../lib/ways";
import { useFacts } from "../../pages/device/parts";
import { Combo, Field, PasswordField } from "../Fields";
import { Dialog } from "../Layer";
import { MoreMenu, type Action } from "../MoreMenu";
import { useConsoles, useOpenOn, type Own } from "./Dock";
import { useBy } from "../By";
import { kindIcon } from "./Pane";
import { loadTerm } from "./Screen";
import { ScreenOpen, useScreen } from "./ScreenOpen";

// kindsOf are the consoles a device can have: a shell where it has an address, and the two of its
// BMC where it has one.
export const kindsOf = (d: S["Device"]): Kind[] => [...(hasWay(d, "ssh") || d.host_ip ? (["ssh"] as const) : []), ...(hasWay(d, "bmc") ? (["serial", "bmc"] as const) : [])];

// Go is what the button opens: a console, or the graphical one.
type Go = Kind | "screen";
const LAST = "console.last";

export function ConsoleMenu({ device: d, me, bare }: { device: S["Device"]; me: S["Me"]; bare?: "phone" }) {
  const { t } = useT();
  const by = useBy();
  const consoles = useConsoles();
  const [own, setOwn] = useState(false);
  const [asked, setAsked] = useState(false);
  const [last, setLast] = useState(() => recall(LAST));
  const screen = useScreen(d);
  const on = !!consoles && !d.reach_unconfirmed;
  const there = useOpenOn(d.id, on);
  // Who made the BMC says whether its serial port can be opened over SSH, and how it shows its screen. Read
  // as the menu or the question about the screen opens, where it matters.
  const facts = useFacts(d.id, (asked || screen.asking) && hasWay(d, "bmc"));
  if (!on) return null;
  const maker = deviceMaker(
    d,
    ofBMC((key) => facts.data?.facts.find((f) => f.key === key)?.value),
  );
  const kinds = kindsOf(d);
  const behind = d.bmc_behind_hosts;
  // Behind a jump host, of a maker whose way is not known. Not said before anything is known of the maker.
  const shut = behind && !maker && !!(facts.data || d.observed.manufacturer || d.recorded_manufacturer);
  const can: Go[] = [...kinds.filter((k) => k !== "serial" || !shut), ...(hasWay(d, "bmc") ? (["screen"] as const) : [])];
  const first = can.find((k) => k === last) ?? can[0];
  const go = (k: Go, way?: "ipmi" | "ssh") => {
    keep(LAST, k);
    setLast(k);
    if (k === "screen") screen.open();
    else consoles.open(d, k, undefined, way);
  };
  // A port over IPMI, and over the BMC's SSH where its maker is known to have that. Behind a jump host
  // there is the second only: IPMI goes through none.
  const serial: Action[] = [
    ...(behind ? [] : [{ label: t("console.menu.serial"), icon: kindIcon.serial, run: () => go("serial", "ipmi") }]),
    ...(maker || behind ? [{ label: t("console.menu.serial.ssh"), hint: shut ? t("console.menu.serial.unknown") : undefined, disabled: shut, icon: kindIcon.serial, run: () => go("serial", "ssh") }] : []),
  ];
  const actions: Action[] = [
    ...there.filter((c) => c.shared || c.opened_by_id === me.user.id).map((c) => ({ label: c.opened_by_id ? t("console.opened", { kind: t(`console.kind.${c.kind}`), who: by(c.opened_by) }) : `${t(`console.kind.${c.kind}`)}, ${t("serial.on")}`, icon: Eye, run: () => consoles.join(c) })),
    ...kinds.flatMap((k): Action[] => (k === "serial" ? serial : [{ label: t(`console.menu.${k}`), icon: kindIcon[k], run: () => go(k) }])).map((a, i) => ({ ...a, rule: i === 0 && there.length > 0 })),
    ...(hasWay(d, "bmc") ? [{ label: t("screen.menu"), icon: Monitor, rule: true, run: () => go("screen") }] : []),
    ...(hasWay(d, "bmc") && screen.known ? [{ label: t("screen.menu.other"), icon: MonitorCog, run: screen.ask }] : []),
    { label: t("console.as"), icon: KeyRound, rule: true, run: () => setOwn(true) },
  ];
  const Icon = first === "screen" ? Monitor : kindIcon[first ?? "ssh"];
  const label = first ? t(`console.go.${first}`) : t("console.menu");
  return (
    <>
      <span className="inline-flex flex-none">
        <button
          type="button"
          className={`btn rounded-r-none ${bare === "phone" ? "btn-icon-phone" : ""}`}
          disabled={!first || screen.busy}
          title={first ? undefined : t("console.nothing")}
          aria-label={label}
          onPointerEnter={() => void loadTerm().catch(() => {})}
          onClick={() => first && go(first)}
        >
          <Icon size={14} /> {bare === "phone" ? <span className="hidden sm:inline">{label}</span> : label}
        </button>
        <MoreMenu
          label={t("console.menu")}
          icon={ChevronDown}
          iconClass="size-3.5"
          bare
          className="w-7 justify-center rounded-l-none border-l-0 px-0"
          disabled={kinds.length === 0}
          actions={actions}
          onOpen={() => {
            setAsked(true);
            void loadTerm().catch(() => {});
          }}
        />
      </span>
      {screen.asking && <ScreenOpen device={d} vendor={maker} error={screen.error} onClose={screen.close} />}
      {own && <OwnAccount name={d.name} kind={kinds[0]!} kinds={kinds} onClose={() => setOwn(false)} onOpen={(k, account) => consoles.open(d, k, account)} />}
    </>
  );
}

// OwnAccount asks for an account to sign in to the device with, for this once.
export function OwnAccount({ name, kind, kinds, user = "", onOpen, onClose }: { name: string; kind: Kind; kinds?: Kind[]; user?: string; onOpen: (kind: Kind, own: Own) => void; onClose: () => void }) {
  const { t } = useT();
  const [which, setWhich] = useState(kind);
  const [username, setUser] = useState(user);
  const [password, setPassword] = useState("");
  const ok = username.trim() !== "";
  const go = () => {
    if (!ok) return;
    onClose();
    onOpen(which, { username: username.trim(), password });
  };
  return (
    <Dialog
      title={t("console.own.title", { name })}
      onClose={onClose}
      actions={
        <>
          <button type="button" className="btn" onClick={onClose}>
            {t("action.cancel")}
          </button>
          <button type="button" className="btn btn-primary" disabled={!ok} onClick={go}>
            {t("console.own.open")}
          </button>
        </>
      }
    >
      {/* Not a form of the browser's: it would offer to keep a device's password as dcimsum's. */}
      <div className="flex flex-col gap-4 pt-2 text-ink" onKeyDown={(e) => e.key === "Enter" && !e.nativeEvent.isComposing && (e.target as HTMLElement).matches("input") && (e.preventDefault(), go())}>
        {kinds && kinds.length > 1 && (
          <Field label={t("console.own.kind")}>{(id) => <Combo id={id} value={which} options={kinds.map((k) => ({ value: k, label: t(`console.kind.${k}`) }))} onChange={setWhich} />}</Field>
        )}
        <Field label={t("console.own.user")}>{(id) => <input id={id} className="field" autoFocus={!user} autoComplete="off" autoCapitalize="off" spellCheck={false} maxLength={256} value={username} onChange={(e) => setUser(e.target.value)} />}</Field>
        <Field label={t("console.own.password")} hint={t("console.own.hint")}>
          {(id) => <PasswordField id={id} autoFocus={!!user} autoComplete="new-password" maxLength={1024} value={password} onChange={(e) => setPassword(e.target.value)} />}
        </Field>
      </div>
    </Dialog>
  );
}
