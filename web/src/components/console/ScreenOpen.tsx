// The dialog that opens a device's graphical console: how its BMC serves the KVM, on which port, and
// with which password. dcimsum signs in to the BMC; the page that follows shows what it relays.
import { useState } from "react";
import { useNavigate } from "react-router";
import { api, call, type S } from "../../api/client";
import { useMe } from "../../api/queries";
import { useT } from "../../i18n";
import { vncPort, type Maker } from "../../lib/bmc";
import { keep, recall } from "../../lib/keep";
import { ProblemLine } from "../Bits";
import { Field, PasswordField, Segmented, Toggle } from "../Fields";
import { can } from "../Header";
import { Dialog } from "../Layer";
import { useRefusal } from "./refusal";

type Way = "vnc" | "websocket";

// Kept is how this browser last opened a device's graphical console, without its password: the
// way and port of a BMC do not change from one time to the next. own says that a password was typed,
// which has to be typed again.
type Kept = { way: Way; port: string; own: boolean };
const kept = (id: number): Kept | undefined => {
  try {
    const v = JSON.parse(recall(`screen.${id}`) ?? "null");
    return v && (v.way === "vnc" || v.way === "websocket") ? { way: v.way, port: typeof v.port === "string" ? v.port : "", own: v.own === true } : undefined;
  } catch {
    return undefined;
  }
};

// openScreen asks the server to connect to the BMC and sign in to it, and keeps how: for the next time,
// and for this window's page, which opens it again when it is read again (ScreenWindow).
export async function openScreen(device: number, how: Kept, password?: string): Promise<S["Screen"]> {
  const port = how.port.trim() === "" ? undefined : Number(how.port);
  const s = await call(api.POST("/devices/{id}/kvm", { params: { path: { id: device } }, body: { way: how.way, ...(port !== undefined ? { port } : {}), ...(password !== undefined ? { password } : {}) } }));
  keep(`screen.${device}`, JSON.stringify({ ...how, port: how.port.trim() }));
  return s;
}

// keptScreen is how to open a device's graphical console without asking anything, when that is known.
export const keptScreen = (device: number): Kept | undefined => {
  const was = kept(device);
  return was?.own ? undefined : was;
};

// useScreen opens a device's graphical console: as it was opened the last time, or else the dialog that
// asks how, which also says why it did not open. known says that it opens without a question, and ask
// then opens the dialog all the same, for another way or a password of one's own.
export function useScreen(d: Pick<S["Device"], "id">) {
  const navigate = useNavigate();
  const [asking, setAsking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const open = () => {
    const was = keptScreen(d.id);
    setError(null);
    if (!was) return setAsking(true);
    setBusy(true);
    openScreen(d.id, was)
      .then(
        (s) => navigate(`/screen/${encodeURIComponent(s.id)}`),
        (e) => (setError(e), setAsking(true)),
      )
      .finally(() => setBusy(false));
  };
  return { open, asking, busy, error, known: !!keptScreen(d.id), ask: () => (setError(null), setAsking(true)), close: () => setAsking(false) };
}

export function ScreenOpen({ device: d, vendor, error: before = null, onClose }: { device: Pick<S["Device"], "id" | "name">; vendor?: Maker; error?: unknown; onClose: () => void }) {
  const { t } = useT();
  const navigate = useNavigate();
  const was = kept(d.id);
  // Until one is picked the way is that of the BMC's maker, who can be known only after this has opened:
  // kept as it was at the first drawing, an OpenBMC was asked for VNC.
  const [picked, setWay] = useState(was?.way);
  const way: Way = picked ?? (vendor === "openbmc" ? "websocket" : "vnc");
  const [port, setPort] = useState(was?.port ?? "");
  // The VNC server of an iDRAC has a password of its own.
  const [typing, setOwn] = useState(was?.own);
  const own = typing ?? vendor === "dell";
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(before);
  // VNC on another port than the usual one is for admins, as the server has it: for others there is no port
  // to give, and one kept from before is not sent.
  const admin = can(useMe().data, "admin");
  const portShown = way !== "vnc" || admin;
  const n = !portShown || port.trim() === "" ? undefined : Number(port);
  const portOk = n === undefined || (Number.isInteger(n) && n >= 1 && n <= 65535);
  const ok = portOk && (!own || way !== "vnc" || password !== "") && !busy;
  const go = async () => {
    if (!ok) return;
    setBusy(true);
    setError(null);
    try {
      const typed = own && way === "vnc";
      const s = await openScreen(d.id, { way, port: n === undefined ? "" : String(n), own: typed }, typed ? password : undefined);
      onClose();
      navigate(`/screen/${encodeURIComponent(s.id)}`);
    } catch (e) {
      setError(e);
      setBusy(false);
    }
  };
  return (
    <Dialog
      title={t("screen.open.title", { name: d.name })}
      onClose={onClose}
      actions={
        <>
          <button type="button" className="btn" onClick={onClose}>
            {t("action.cancel")}
          </button>
          <button type="button" className="btn btn-primary" disabled={!ok} onClick={() => void go()}>
            {busy ? t("screen.connecting", { name: d.name }) : t("screen.open")}
          </button>
        </>
      }
    >
      {/* Not a form of the browser's: it would offer to keep a BMC's password as dcimsum's. */}
      <div className="flex flex-col gap-4 pt-2 text-ink" onKeyDown={(e) => e.key === "Enter" && !e.nativeEvent.isComposing && (e.target as HTMLElement).matches("input") && (e.preventDefault(), void go())}>
        <Field label={t("screen.way")} hint={t(`screen.way.hint.${way}`)}>
          {() => (
            <Segmented
              label={t("screen.way")}
              value={way}
              onChange={setWay}
              options={[
                { value: "vnc", label: t("screen.way.vnc") },
                { value: "websocket", label: t("screen.way.websocket") },
              ]}
            />
          )}
        </Field>
        {portShown && (
          <Field label={t("screen.port")} error={portOk ? undefined : t("access.error.port")}>
            {(id) => (
              <input id={id} className="field w-32" inputMode="numeric" autoComplete="off" placeholder={way === "vnc" ? String(vncPort(vendor)) : "443"} value={port} onChange={(e) => (setWay(way), setPort(e.target.value.replace(/[^0-9]/g, "").slice(0, 5)))} />
            )}
          </Field>
        )}
        {way === "vnc" && (
          <>
            <Toggle checked={own} onChange={setOwn} label={t("screen.own")} />
            {own && (
              <Field label={t("screen.password")} hint={t("screen.own.hint")}>
                {(id) => <PasswordField id={id} autoFocus autoComplete="new-password" maxLength={256} value={password} onChange={(e) => setPassword(e.target.value)} />}
              </Field>
            )}
          </>
        )}
        {error !== null && <Refused error={error} idrac={vendor === "dell" && way === "vnc"} />}
      </div>
    </Dialog>
  );
}

// Refused says why the BMC's console did not open, and what the BMC or the jump host answered. An iDRAC
// has nothing at the port until its VNC server is turned on, which is the first thing to look at.
function Refused({ error, idrac }: { error: unknown; idrac: boolean }) {
  const { t } = useT();
  const { text, cls, detail } = useRefusal()(error, "screen");
  if (!cls) return <ProblemLine error={error} />;
  return (
    <div role="alert" className="flex items-start gap-2.5">
      <span className="dot dot-bad mt-1.5" />
      <div className="min-w-0 flex-1">
        <p className="text-ink">{text}</p>
        {idrac && (cls === "unreachable" || cls === "timeout") && <p className="mt-1">{t("screen.idrac")}</p>}
        {detail && <p className="mono mt-1 text-ink-3 [overflow-wrap:anywhere]">{detail}</p>}
      </div>
    </div>
  );
}
