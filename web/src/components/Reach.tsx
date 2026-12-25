// A device whose connection (addresses, ports, jump hosts, BMC way) someone who is not an admin
// changed. Collection sends a device's credentials, passwords included, to the addresses it
// names, so it sends such a device nothing until an admin confirms: otherwise an operator could
// point a device at a machine of their own and read an admin's password off the wire. Here are
// the mark a list row shows, the note on the device's page, and the admin's confirmation.
import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { Router, ShieldAlert } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router";
import { ApiError, api, call, type S } from "../api/client";
import { ago, useT } from "../i18n";
import { everywhere } from "../lib/where";
import { ProblemLine } from "./Bits";
import { Dialog, useToast } from "./Layer";

// ReachMark is the mark of a waiting device in a list: the shield and the word, in the colour of
// a warning, so that it is read without the colour too. iconOnly is for a column too narrow
// for the word; the word is then its name and its hover text.
export function ReachMark({ iconOnly = false, className = "" }: { iconOnly?: boolean; className?: string }) {
  const { t } = useT();
  if (iconOnly) {
    return (
      <span className={`inline-flex flex-none text-warn ${className}`} role="img" aria-label={t("reach.mark")} title={t("reach.mark.title")}>
        <ShieldAlert size={14} aria-hidden />
      </span>
    );
  }
  return (
    <span className={`inline-flex items-center gap-1.5 text-warn ${className}`} title={t("reach.mark.title")}>
      <ShieldAlert size={14} className="flex-none" aria-hidden />
      {t("reach.mark")}
    </span>
  );
}

// awayOf are the gateways on the way to a device that are not connected. None where people had its collection turned off:
// nothing would come in anyway.
const awayOf = (d: S["Device"]) => (d.collect_enabled ? d.gateways.filter((g) => !g.linked) : []);

// GatewayMark is the sign of one in a list, where the device looks as it did when it was last read.
export function GatewayMark({ device: d, className = "" }: { device: S["Device"]; className?: string }) {
  const { t } = useT();
  const away = awayOf(d);
  if (!away.length) return null;
  const said = away.map((g) => t("gateway.mark", { name: g.name })).join(", ");
  return (
    <span className={`inline-flex flex-none text-bad ${className}`} role="img" aria-label={said} title={said}>
      <Router size={14} aria-hidden />
    </span>
  );
}

// GatewayNote says that nothing comes in of a device because the gateway on the way to it is not connected, in place of
// readings that only get older. What the gateway itself reads meanwhile comes once it is back.
export function GatewayNote({ device: d, me }: { device: S["Device"]; me: S["Me"] }) {
  const ctx = useT();
  const { t } = ctx;
  const away = awayOf(d);
  if (!away.length) return null;
  return (
    <div className="panel mb-4 flex flex-wrap items-center gap-x-4 gap-y-3 p-4 sm:px-5 sm:py-[18px]" role="status">
      <div className="-my-[3px] flex min-w-0 flex-[1_1_auto] flex-col gap-1">
        {away.map((g) => (
          <p key={g.id} className="flex items-start gap-2.5">
            <Router size={14} className="mt-[3px] flex-none text-bad" aria-hidden />
            <span className="min-w-0">{g.lost_at ? t("gateway.note.lost", { name: g.name, at: ago(ctx, g.lost_at) }) : t("gateway.note.never", { name: g.name })}</span>
          </p>
        ))}
      </div>
      {everywhere(me, "operator") && (
        <Link className="btn" to="/access/gateways">
          {t("gateway.note.open")}
        </Link>
      )}
    </div>
  );
}

// ReachNote is said on the page of a waiting device, over its tabs so that every tab has it:
// who changed what, and what that stops. An admin gets the button that confirms; anyone else
// reads only. One colour, the warning's, on the shield; the words are the page's own ink.
export function ReachNote({ device: d, admin }: { device: S["Device"]; admin: boolean }) {
  const { t } = useT();
  const [confirming, setConfirming] = useState(false);
  // The dialog stays while it is open, also when the device stops waiting under it (another
  // admin confirmed it): it then says there is nothing left to confirm.
  if (!d.reach_unconfirmed && !confirming) return null;
  return (
    <>
      {/* A pane of its own, not a box inside another. Its sides are those of the panes under
          it (16 px on a phone, 20 px wider), and its top and foot about the same: 18 px, as the
          button or the shield is then the full height between them. The words take their whole
          width first (flex-basis auto), so the button sits on their line only when they fit on
          one beside it, and goes under them otherwise: beside two lines of words it would stand
          off the middle. The words' line is 3 px taller than the shield on either side, which
          the negative margin takes back, so that the shield and the button set the padding. */}
      {d.reach_unconfirmed && (
        <div className="panel mb-4 flex flex-wrap items-center gap-x-4 gap-y-3 p-4 sm:px-5 sm:py-[18px]">
          <p className="-my-[3px] flex min-w-0 flex-[1_1_auto] items-start gap-2.5">
            <ShieldAlert size={14} className="mt-[3px] flex-none text-warn" aria-hidden />
            <span className="min-w-0">{d.reach_changed_by ? t("reach.note", { who: d.reach_changed_by }) : t("reach.note.someone")}</span>
          </p>
          {admin && (
            <button className="btn" onClick={() => setConfirming(true)}>
              {t("reach.confirm")}
            </button>
          )}
        </div>
      )}
      {confirming && <ConfirmReach devices={[d]} onClose={() => setConfirming(false)} />}
    </>
  );
}

// putDevices writes devices as the server sent them into every query that holds them: the
// device's own and every list it is in. The page then shows the answer at once, before the
// event about it comes and the lists are read again.
function putDevices(qc: QueryClient, devices: S["Device"][]) {
  const by = new Map(devices.map((d) => [d.id, d]));
  for (const d of devices) qc.setQueryData(["device", d.id], d);
  qc.setQueriesData({ queryKey: ["devices"] }, (old: unknown) => {
    const o = old as { items?: S["Device"][] } | undefined;
    if (!o || !Array.isArray(o.items)) return old;
    return { ...o, items: o.items.map((x) => by.get(x.id) ?? x) };
  });
}

// ConfirmReach asks an admin to confirm how devices are reached, showing each one's addresses
// as they are now, since those are what credentials go to next. It sends the versions shown:
// the server confirms all of them or none, and refuses when any changed since. The ones that
// changed are then shown as they are now, marked, for another look.
export function ConfirmReach({ devices, onClose, onDone }: { devices: S["Device"][]; onClose: () => void; onDone?: () => void }) {
  const { t } = useT();
  const qc = useQueryClient();
  const toast = useToast();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [changed, setChanged] = useState<number[]>([]);
  // Only the ones that wait: a device an admin changed in the meantime has nothing to confirm.
  const waiting = devices.filter((d) => d.reach_unconfirmed);
  const one = devices.length === 1 ? devices[0] : undefined;

  // Who changed them: one name for one device, else each name with how many it changed.
  const counts = new Map<string, number>();
  for (const d of waiting) counts.set(d.reach_changed_by, (counts.get(d.reach_changed_by) ?? 0) + 1);
  const name = (who: string) => who || t("reach.confirm.someone");
  const by = [...counts].map(([who, n]) => (waiting.length === 1 ? name(who) : t("reach.confirm.by.count", { who: name(who), n }))).join(", ");

  const go = async () => {
    setBusy(true);
    setError(null);
    try {
      const r = await call(api.POST("/devices/reach/confirm", { body: { items: waiting.map((d) => ({ id: d.id, version: d.version })) } }));
      putDevices(qc, r.items);
      // The lists filtered to waiting devices lose these rows, and the front page its count.
      qc.invalidateQueries({ queryKey: ["devices"] });
      qc.invalidateQueries({ queryKey: ["overview"] });
      toast(t("reach.confirm.done", { n: r.items.length }));
      onDone?.();
      onClose();
    } catch (e) {
      const current = e instanceof ApiError && e.code === "version_conflict" && Array.isArray(e.problem.current) ? (e.problem.current as { id: number; current: S["Device"] }[]) : null;
      if (current) {
        // The refusal carries each changed device as it is now: shown in place of what was
        // looked at, so that the next press sends the versions on the screen.
        putDevices(
          qc,
          current.map((c) => c.current),
        );
        setChanged(current.map((c) => c.id));
        qc.invalidateQueries({ queryKey: ["overview"] });
      } else setError(e);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog
      title={one ? t("reach.confirm.title.device", { name: one.name }) : t("reach.confirm.title", { n: waiting.length })}
      onClose={onClose}
      actions={
        <>
          <button className="btn" onClick={onClose}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" disabled={busy || waiting.length === 0} onClick={go} autoFocus>
            {t("reach.confirm")}
          </button>
        </>
      }
    >
      {waiting.length === 0 ? (
        <p>{t("reach.confirm.gone")}</p>
      ) : (
        <>
          <p>{t("reach.confirm.body", { n: waiting.length })}</p>
          <p className="mt-2">{t("reach.confirm.by", { who: by })}</p>
          {/* The addresses, one device to a row; a long list scrolls inside the dialog. */}
          <ul className="mt-3 max-h-[232px] overflow-y-auto border-y border-line">
            {waiting.map((d) => (
              <li key={d.id} className="border-t border-line py-2 first:border-t-0">
                <div className="flex items-center gap-2">
                  <span className="font-medium text-ink">{d.name}</span>
                  {changed.includes(d.id) && <span className="tag tag-warn">{t("reach.confirm.changed")}</span>}
                </div>
                <Addresses device={d} />
              </li>
            ))}
          </ul>
          {changed.length > 0 && (
            <div role="alert" className="mt-3 flex items-start gap-2.5">
              <span className="dot dot-bad mt-1.5" />
              <span className="min-w-0 flex-1 text-ink">{one ? t("reach.confirm.conflict.device") : t("reach.confirm.conflict", { n: changed.length })}</span>
            </div>
          )}
        </>
      )}
      {error != null && (
        <div className="mt-3">
          <ProblemLine error={error} />
        </div>
      )}
    </Dialog>
  );
}

// Addresses are where collection would go: the host address and port, the BMC address and where
// SNMP is asked, each with the way to it. SNMP goes the way of the host address: the same private address is another
// machine behind another gateway, and the community goes there.
function Addresses({ device: d }: { device: S["Device"] }) {
  const { t } = useT();
  const bmc = d.bmc_protocol !== "none" && d.bmc_address;
  const snmp = d.snmp_enabled && (d.snmp_address || d.host_ip);
  if (!d.host_ip && !bmc && !snmp) return <div className="text-ink-3">{t("reach.confirm.none")}</div>;
  const via = (path: string) => (path ? <span className="text-ink-3"> {t("reach.confirm.via", { path })}</span> : null);
  return (
    <dl className="mt-0.5 grid grid-cols-[40px_minmax(0,1fr)] gap-x-2">
      {d.host_ip && (
        <>
          <dt className="text-ink-3">SSH</dt>
          <dd className="[overflow-wrap:anywhere]">
            <span className="mono">
              {d.host_ip}:{d.ssh_port}
            </span>
            {via(d.access_path_name)}
          </dd>
        </>
      )}
      {bmc && (
        <>
          <dt className="text-ink-3">BMC</dt>
          <dd className="[overflow-wrap:anywhere]">
            <span className="mono">{d.bmc_address}</span>
            {via(d.bmc_access_path_name)}
          </dd>
        </>
      )}
      {snmp && (
        <>
          <dt className="text-ink-3">SNMP</dt>
          <dd className="[overflow-wrap:anywhere]">
            <span className="mono">{snmp}</span>
            {via(d.access_path_name)}
          </dd>
        </>
      )}
    </dl>
  );
}
