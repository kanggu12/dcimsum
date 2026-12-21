// The dialog that opens a device's graphical console: how its BMC serves the KVM, on which port, and
// with which password. dcimsum signs in to the BMC; the page that follows shows what it relays.
import { useState } from "react";
import { useNavigate } from "react-router";
import { api, ApiError, call, type S } from "../../api/client";
import { useMe } from "../../api/queries";
import { useT } from "../../i18n";
import { keep, recall } from "../../lib/keep";
import { useErrorText } from "../../pages/device/parts";
import { ProblemLine } from "../Bits";
import { Field, PasswordField, Segmented, Toggle } from "../Fields";
import { can } from "../Header";
import { Dialog } from "../Layer";

type Way = "vnc" | "websocket";

// Kept is how this browser last opened a device's graphical console, without its password: the
// way and port of a BMC do not change from one time to the next.
type Kept = { way: Way; port: string };
const kept = (id: number): Kept | undefined => {
  try {
    const v = JSON.parse(recall(`screen.${id}`) ?? "null");
    return v && (v.way === "vnc" || v.way === "websocket") ? { way: v.way, port: typeof v.port === "string" ? v.port : "" } : undefined;
  } catch {
    return undefined;
  }
};

// openbmc tells from the BMC's own word whether its KVM is OpenBMC's websocket.
export const openbmc = (vendor: unknown) => typeof vendor === "string" && /openbmc/i.test(vendor);

export function ScreenOpen({ device: d, vendor, onClose }: { device: Pick<S["Device"], "id" | "name">; vendor?: unknown; onClose: () => void }) {
  const { t } = useT();
  const navigate = useNavigate();
  const was = kept(d.id);
  const [way, setWay] = useState<Way>(was?.way ?? (openbmc(vendor) ? "websocket" : "vnc"));
  const [port, setPort] = useState(was?.port ?? "");
  const [own, setOwn] = useState(false);
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  // VNC on another port than 5900 is for admins, as the server has it: for others there is no port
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
      const s = await call(
        api.POST("/devices/{id}/kvm", {
          params: { path: { id: d.id } },
          body: { way, ...(n !== undefined ? { port: n } : {}), ...(own && way === "vnc" ? { password } : {}) },
        }),
      );
      keep(`screen.${d.id}`, JSON.stringify({ way, port: port.trim() }));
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
              <input id={id} className="field w-32" inputMode="numeric" autoComplete="off" placeholder={way === "vnc" ? "5900" : "443"} value={port} onChange={(e) => setPort(e.target.value.replace(/[^0-9]/g, "").slice(0, 5))} />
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
        {error !== null && <Refused error={error} />}
      </div>
    </Dialog>
  );
}

// Refused says why the BMC's console did not open: for a sign-in or a connection that failed, the
// kind of failure in the words of a collection run, and what the BMC or the jump host answered.
function Refused({ error }: { error: unknown }) {
  const errorText = useErrorText();
  const cls = error instanceof ApiError && error.code === "console_failed" ? (error.problem as { class?: string }).class : undefined;
  if (!cls || !(error instanceof ApiError)) return <ProblemLine error={error} />;
  return (
    <div role="alert" className="flex items-start gap-2.5">
      <span className="dot dot-bad mt-1.5" />
      <div className="min-w-0 flex-1">
        <p className="text-ink">{errorText(cls)}</p>
        {error.problem.detail && <p className="mono mt-1 text-ink-3 [overflow-wrap:anywhere]">{error.problem.detail}</p>}
      </div>
    </div>
  );
}
