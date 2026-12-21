// The button that opens a console on a device: its shell, its serial port, its BMC, or one of
// those with an account of one's own; and the consoles that are open on it already.
import { KeyRound, Eye, Monitor } from "lucide-react";
import { useState } from "react";
import type { S } from "../../api/client";
import { useT } from "../../i18n";
import type { Kind } from "../../lib/console";
import { hasWay } from "../../lib/ways";
import { Combo, Field, PasswordField } from "../Fields";
import { Dialog } from "../Layer";
import { MoreMenu, type Action } from "../MoreMenu";
import { useConsoles, useOpenOn, type Own } from "./Dock";
import { kindIcon } from "./Pane";
import { loadTerm } from "./Screen";
import { ScreenOpen } from "./ScreenOpen";

// kindsOf are the consoles a device can have: a shell where it has an address, and the two of its
// BMC where it has one.
export const kindsOf = (d: S["Device"]): Kind[] => [...(hasWay(d, "ssh") || d.host_ip ? (["ssh"] as const) : []), ...(hasWay(d, "bmc") ? (["serial", "bmc"] as const) : [])];

export function ConsoleMenu({ device: d, me, bare }: { device: S["Device"]; me: S["Me"]; bare?: "phone" }) {
  const { t } = useT();
  const consoles = useConsoles();
  const [own, setOwn] = useState(false);
  const [screen, setScreen] = useState(false);
  const kinds = kindsOf(d);
  const on = !!consoles && !d.reach_unconfirmed;
  const there = useOpenOn(d.id, on);
  if (!on) return null;
  const actions: Action[] = [
    ...there.filter((c) => c.shared || c.opened_by_id === me.user.id).map((c) => ({ label: t("console.opened", { kind: t(`console.kind.${c.kind}`), who: c.opened_by }), icon: Eye, run: () => consoles.join(c) })),
    ...kinds.map((k, i) => ({ label: t(`console.kind.${k}`), icon: kindIcon[k], rule: i === 0 && there.length > 0, run: () => consoles.open(d, k) })),
    ...(hasWay(d, "bmc") ? [{ label: t("screen.menu"), icon: Monitor, rule: true, run: () => setScreen(true) }] : []),
    { label: t("console.as"), icon: KeyRound, rule: true, run: () => setOwn(true) },
  ];
  return (
    <>
      <MoreMenu label={t("console.menu")} icon={kindIcon.ssh} bare={bare} disabled={kinds.length === 0} title={kinds.length === 0 ? t("console.nothing") : undefined} actions={actions} onOpen={() => void loadTerm().catch(() => {})} />
      {screen && <ScreenOpen device={d} onClose={() => setScreen(false)} />}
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
