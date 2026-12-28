// What can be set on a device's BMC, under its readings: what the machine starts from next, the
// light that tells it from its neighbours, the BMC itself and the way to its own page; and the
// orders it was given last.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ExternalLink } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { Link } from "react-router";
import { By } from "../../components/By";
import { api, call, collectsNothing, type S } from "../../api/client";
import { useProblemText } from "../../components/Bits";
import { NoBmcPage } from "../../components/BmcPage";
import { ListBox } from "../../components/ListBox";
import { ScreenOpen, useScreen } from "../../components/console/ScreenOpen";
import { behindHosts, deviceMaker, makerOf, ofBMC, webPage } from "../../lib/bmc";
import { Combo, Field, Toggle } from "../../components/Fields";
import { Confirm, useToast } from "../../components/Layer";
import { PowerConfirm, useGive, useOpenOrder } from "../../components/Power";
import { hasBMC, OrderEnd, useOrderWords } from "../../components/PowerWords";
import { SkText } from "../../components/Skeleton";
import { formatTime, useT } from "../../i18n";
import { NodeWork } from "./NodeWork";
import { Section, useDevice, useFacts } from "./parts";
import { SerialLog } from "./SerialLog";

type Boot = "none" | "network" | "disk" | "cd" | "bios";

// How many of the last orders the tab shows; the audit log has them all.
const LAST = 5;

// consolePage is the BMC's own page of its graphical console: OpenBMC's web interface has one of
// its own, other BMCs open theirs from their first page.
export const consolePage = (d: S["Device"], said: unknown[]) => webPage(d) + (makerOf(...said) === "openbmc" ? "/#/operations/kvm" : "");

export function BmcControl() {
  const { device: d, me, operator } = useDevice();
  if (!hasBMC(d)) return null;
  return (
    <>
      <Control key={d.id} live={operator && !d.reach_unconfirmed} />
      <NodeWork />
      {/* For whoever may open the console it is read from. */}
      {me.can_console && <SerialLog key={`serial-${d.id}`} />}
      <Last />
    </>
  );
}

// Rows has what can be set in three columns: its name, how it is now, and the buttons. The values stand
// under the values of the lists round it, which are in two columns, or three (Pairs).
const Rows = ({ children }: { children: ReactNode }) => (
  // A button in nearly every row: 10 px between those over each other, as between any two edges.
  <dl className="grid gap-x-3 gap-y-4 pb-1 sm:grid-cols-[minmax(110px,min(32%,180px))_auto_minmax(0,1fr)] md:grid-cols-[minmax(110px,min((50%-16px)*0.32,180px))_auto_minmax(0,1fr)] 2xl:grid-cols-[minmax(110px,min((100%-64px)/3*0.32,180px))_auto_minmax(0,1fr)]">{children}</dl>
);

// Row is one thing that can be set. Its buttons (does) stand under those of the row before: in a column of their own, and
// on a phone at the right edge. A row with only one of the two has it where the values are.
function Row({ label, does, children }: { label: ReactNode; does?: ReactNode; children?: ReactNode }) {
  const buttons = does && <span className="flex flex-wrap gap-2.5 max-sm:ml-auto sm:pl-1">{does}</span>;
  return (
    <div className="grid grid-cols-[minmax(110px,32%)_minmax(0,1fr)] items-baseline gap-x-3 sm:col-span-full sm:grid-cols-subgrid">
      <dt className="text-ink-3">{label}</dt>
      {children && does ? (
        <dd className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-2.5 sm:col-span-2 sm:grid sm:grid-cols-subgrid">
          <span className="min-w-0">{children}</span>
          {buttons}
        </dd>
      ) : (
        <dd className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-2.5 sm:col-span-2">{children || does}</dd>
      )}
    </div>
  );
}

// live asks the BMC itself, as it is open in front of someone who may: what it starts from next is
// in no reading that collection keeps.
function Control({ live }: { live: boolean }) {
  const { t } = useT();
  const { device: d, me } = useDevice();
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  const give = useGive();
  const { what, why } = useOrderWords();
  const [booting, setBooting] = useState(false);
  const [restarting, setRestarting] = useState(false);
  const screen = useScreen(d);
  const facts = useFacts(d.id);
  const fact = (k: string) => facts.data?.facts.find((f) => f.key === k)?.value;
  // The BMC's own console where its Redfish says it has one; dcimsum's for whoever may open consoles.
  const graphical = typeof fact("bmc.graphical_console") === "string";
  const mayScreen = me.can_console && !d.reach_unconfirmed;
  const now = useQuery({
    queryKey: ["bmc-now", d.id],
    queryFn: () => call(api.GET("/devices/{id}/power", { params: { path: { id: d.id } } })),
    enabled: live,
    retry: false,
  });
  const open = useOpenOrder(d.id, live);
  // Asked again when an order on it has ended, and not on every event: each time is a sign-in.
  const was = useRef(false);
  useEffect(() => {
    if (was.current && !open) void qc.invalidateQueries({ queryKey: ["bmc-now", d.id] });
    was.current = !!open;
  }, [open, d.id, qc]);

  const s = now.data && !now.data.error_class ? now.data : undefined;
  const can = (action: string) => me.can_power && !!s?.actions.includes(action);
  const light = (on: boolean) => give([d], { action: on ? "identify_on" : "identify_off" }).catch((e) => toast(problem(e), "bad"));
  const offers = (action: string) => !s || s.actions.includes(action);
  return (
    <Section name="control" title={t("bmcctl.title")} extra={open ? t("power.going", { what: what(open) }) : undefined}>
      <Rows>
        {live &&
          (now.data?.error_class || now.error ? (
            <Row label={t("bmcctl.failed")}>
              <span className="[overflow-wrap:anywhere]">
                {collectsNothing(now.error) ? t("devices.collect.off") : now.error ? problem(now.error) : why(now.data!.error_class)}
              </span>
              <button className="btn btn-sm" disabled={now.isFetching} onClick={() => now.refetch()}>
                {t("action.retry")}
              </button>
            </Row>
          ) : (
            <>
              <Row
                label={t("bmcctl.boot")}
                does={
                  can("boot") && (
                    <button className="btn btn-sm" disabled={!!open} onClick={() => setBooting(true)}>
                      {t("bmcctl.boot.set")}
                    </button>
                  )
                }
              >
                {!s ? (
                  <SkText w={90} />
                ) : !offers("boot") ? (
                  <span className="text-ink-3">{t("bmcctl.cannot")}</span>
                ) : (
                  <span>
                    {s.boot_device ? t(`power.boot.${s.boot_device}`) : <span className="text-ink-3">{t("bmcctl.unknown")}</span>}
                    {s.boot_device && s.boot_device !== "none" && <span className="text-ink-2">, {t(s.boot_always ? "power.boot.always" : "power.boot.once")}</span>}
                  </span>
                )}
              </Row>
              <Row
                label={t("bmcctl.light")}
                // The light does nothing to the machine, so it is switched at once; where the
                // BMC does not say how it is, both ways are offered.
                does={
                  (can("identify_on") || can("identify_off")) && (
                    <>
                      {can("identify_on") && s!.identify !== "on" && (
                        <button className="btn btn-sm" disabled={!!open} onClick={() => light(true)} aria-label={t("power.order.identify_on")}>
                          {t("bmcctl.on")}
                        </button>
                      )}
                      {can("identify_off") && s!.identify !== "off" && (
                        <button className="btn btn-sm" disabled={!!open} onClick={() => light(false)} aria-label={t("power.order.identify_off")}>
                          {t("bmcctl.off")}
                        </button>
                      )}
                    </>
                  )
                }
              >
                {!s ? (
                  <SkText w={60} />
                ) : !offers("identify_on") ? (
                  <span className="text-ink-3">{t("bmcctl.cannot")}</span>
                ) : s.identify === "on" || s.identify === "off" ? (
                  <span className="inline-flex items-center gap-2">
                    <span className={`dot ${s.identify === "on" ? "dot-info" : ""}`} />
                    {t(`bmcctl.light.${s.identify}`)}
                  </span>
                ) : (
                  <span className="text-ink-3">{t("bmcctl.unknown")}</span>
                )}
              </Row>
            </>
          ))}
        <Row
          label={t("bmcctl.bmc")}
          does={
            can("bmc_restart") && (
              <button className="btn btn-sm" disabled={!!open} onClick={() => setRestarting(true)}>
                {t("power.order.bmc_restart")}
              </button>
            )
          }
        >
          {/* The signs of the links keep their size (shrink-0): where the words wrapped on a phone,
              they were pressed to 13 px. */}
          {behindHosts(d) ? (
            <NoBmcPage device={d} />
          ) : (
            <a href={webPage(d)} target="_blank" rel="noopener noreferrer" className="inline-flex items-center gap-1.5 underline decoration-line-2 underline-offset-2 hover:decoration-[var(--ink)]">
              {t("bmcctl.web")} <ExternalLink size={14} className="shrink-0 text-ink-3" />
            </a>
          )}
        </Row>
        {(graphical || mayScreen) && (
          <Row
            label={t("bmcctl.screen")}
            does={
              mayScreen && (
                <>
                  <button className="btn btn-sm" disabled={screen.busy} onClick={screen.open}>
                    {t("bmcctl.screen.here")}
                  </button>
                  {screen.known && (
                    <button className="btn btn-sm" disabled={screen.busy} onClick={screen.ask}>
                      {t("bmcctl.screen.other")}
                    </button>
                  )}
                </>
              )
            }
          >
            {graphical && !behindHosts(d) && (
              <a href={consolePage(d, ofBMC(fact))} target="_blank" rel="noopener noreferrer" className="inline-flex items-center gap-1.5 underline decoration-line-2 underline-offset-2 hover:decoration-[var(--ink)]">
                {t("bmcctl.screen.bmc")} <ExternalLink size={14} className="shrink-0 text-ink-3" />
              </a>
            )}
          </Row>
        )}
      </Rows>
      {screen.asking && <ScreenOpen device={d} vendor={deviceMaker(d, ofBMC(fact))} error={screen.error} onClose={screen.close} />}
      {booting && s && <BootDialog state={s} onClose={() => setBooting(false)} />}
      {restarting && <PowerConfirm devices={[d]} action="bmc_restart" onClose={() => setRestarting(false)} />}
    </Section>
  );
}

// BootDialog picks what the machine starts from, the next time or every time.
function BootDialog({ state, onClose }: { state: S["PowerState"]; onClose: () => void }) {
  const { t } = useT();
  const { device: d } = useDevice();
  const give = useGive();
  const known = state.boot_devices as Boot[];
  const [device, setDevice] = useState<Boot>(known.includes(state.boot_device as Boot) ? (state.boot_device as Boot) : "none");
  const [always, setAlways] = useState(state.boot_always);
  return (
    <Confirm
      title={t("bmcctl.boot.title", { name: d.name })}
      action={t("bmcctl.boot.set")}
      danger={false}
      // Another choice after a refusal may be one the BMC takes.
      again={`${device} ${always}`}
      onClose={onClose}
      onConfirm={() => give([d], { action: "boot", boot_device: device, ...(device !== "none" && always ? { boot_always: true } : {}) })}
      body={
        <div className="flex flex-col gap-3 pt-1">
          <Field label={t("bmcctl.boot.device")}>{(id) => <Combo<Boot> id={id} value={device} onChange={setDevice} options={known.map((b) => ({ value: b, label: t(`power.boot.${b}`) }))} />}</Field>
          {device !== "none" && <Toggle checked={always} onChange={setAlways} label={t("bmcctl.boot.always")} />}
          <p>{t(device === "none" ? "bmcctl.boot.body_none" : always ? "bmcctl.boot.body_always" : "bmcctl.boot.body_once")}</p>
        </div>
      }
    />
  );
}

// Last are the newest orders to this device, with what became of each. Nothing stands here while
// there were none.
function Last() {
  const ctx = useT();
  const { t } = ctx;
  const { device: d } = useDevice();
  const { what } = useOrderWords();
  const list = useQuery({
    queryKey: ["power", "device", d.id],
    queryFn: () => call(api.GET("/power/actions", { params: { query: { device_id: d.id, limit: LAST } } })),
  });
  if (!list.data?.items.length) return null;
  return (
    <Section name="orders" title={t("bmcctl.log")} extra={list.data.total > LAST ? t("bmcctl.log.extra", { n: LAST }) : undefined}>
      <ListBox of="" className="-mx-2.5">
        <table className="table">
          <thead>
            <tr>
              <th>{t("bmcctl.col.when")}</th>
              <th>{t("bmcctl.col.what")}</th>
              <th>{t("bmcctl.col.end")}</th>
              <th className="max-sm:hidden">{t("bmcctl.col.who")}</th>
            </tr>
          </thead>
          <tbody>
            {list.data.items.map((o) => (
              <tr key={o.id}>
                <td className="tabular-nums">
                  {o.job_id ? (
                    <Link to={`/jobs/${o.job_id}`} className="hover:underline">
                      {formatTime(ctx, o.created_at)}
                    </Link>
                  ) : (
                    formatTime(ctx, o.created_at)
                  )}
                </td>
                <td className="py-1.5 max-sm:whitespace-normal">{what(o)}</td>
                <td className="py-1.5 whitespace-normal" title={o.error_detail || undefined}>
                  <OrderEnd o={o} />
                </td>
                <td className="text-ink-2 max-sm:hidden"><By of={o.actor} /></td>
              </tr>
            ))}
          </tbody>
        </table>
      </ListBox>
    </Section>
  );
}
