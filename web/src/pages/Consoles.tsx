// The consoles that are open: who has which on what, since when, and who types into it. From here one
// is looked at, or ended when somebody left it on a serial port that another program waits for.
import { useQuery } from "@tanstack/react-query";
import { Eye, Monitor, Square } from "lucide-react";
import { useMemo, useRef, useState } from "react";
import { Link } from "react-router";
import { By } from "../components/By";
import { ask } from "../api/ask";
import { api, call, type S } from "../api/client";
import { Ago } from "../components/Ago";
import { Empty, ErrorNote, PageHead } from "../components/Bits";
import { useConsoles } from "../components/console/Dock";
import { kindIcon } from "../components/console/Pane";
import { Fact } from "../components/Emphasis";
import { Confirm } from "../components/Layer";
import { SkText, SkeletonRows, useArrive } from "../components/Skeleton";
import { ListBox } from "../components/ListBox";
import { formatTime, useT } from "../i18n";
import { useAlive } from "../lib/alive";
import type { Kind } from "../lib/console";

// Open is one of either sort, as a row shows it.
type Open = { id: string; device: string; deviceID: number; kind: Kind | "screen"; way?: "ipmi" | "ssh"; account: string; by: string; at: string; active?: string; watching?: number; typing?: string; waiting?: boolean; console?: S["Console"] };

export default function Consoles({ me }: { me: S["Me"] }) {
  const ctx = useT();
  const { t } = ctx;
  const dock = useConsoles();
  const [ending, setEnding] = useState<Open | null>(null);
  const texts = useQuery(ask.consoles());
  const screens = useQuery(ask.screens());
  const come = !!texts.data && !!screens.data;
  const error = (!texts.data && texts.error) || (!screens.data && screens.error);
  const items: Open[] = [
    ...(texts.data?.items ?? []).map((c): Open => ({ id: c.id, device: c.device, deviceID: c.device_id, kind: c.kind as Kind, way: c.way, account: c.account, by: c.opened_by, at: c.opened_at, active: c.active_at, watching: c.watching, typing: c.typing, waiting: c.waiting, console: c })),
    ...(screens.data?.items ?? []).map((s): Open => ({ id: s.id, device: s.device, deviceID: s.device_id, kind: "screen", account: s.account, by: s.opened_by, at: s.opened_at, watching: s.shown ? 1 : 0 })),
  ].sort((a, b) => a.at.localeCompare(b.at));
  const arrive = useArrive(come);
  const rows = useRef<HTMLTableSectionElement>(null);
  const known = useMemo(() => (texts.data && screens.data ? [texts.data, screens.data] : undefined), [texts.data, screens.data]);
  useAlive(rows, known, "");
  const kind = (o: Open) => (o.kind === "screen" ? t("screen.menu") : o.kind === "serial" ? t(o.way === "ssh" ? "console.menu.serial.ssh" : "console.menu.serial") : t(`console.menu.${o.kind}`));
  // One that somebody opened with an account of their own is theirs alone: an admin may end it.
  const mayLook = (o: Open) => !!dock && !!o.console && (o.console.shared || o.console.opened_by_id === me.user.id);
  const state = (o: Open) => (o.waiting ? t("consoles.waiting") : o.typing ? o.typing : "");
  return (
    <>
      <PageHead title={t("consoles.title")} facts={!come ? !error && <SkText w={100} /> : items.length > 0 && <Fact of="consoles.count" with={{ n: items.length }} />} />
      {error ? (
        <ErrorNote error={error} retry={() => (void texts.refetch(), void screens.refetch())} />
      ) : (
        <div className="panel overflow-clip">
          {(items.length > 0 || !come) && (
            <ListBox>
              <table className="table">
                <thead>
                  <tr>
                    <th>{t("consoles.col.device")}</th>
                    <th className="hidden sm:table-cell">{t("consoles.col.kind")}</th>
                    <th className="hidden xl:table-cell">{t("consoles.col.account")}</th>
                    <th className="hidden md:table-cell">{t("consoles.col.by")}</th>
                    <th className="hidden lg:table-cell">{t("consoles.col.since")}</th>
                    <th className="hidden lg:table-cell">{t("consoles.col.active")}</th>
                    <th className="num hidden md:table-cell">{t("consoles.col.watching")}</th>
                    <th className="hidden xl:table-cell">{t("consoles.col.typing")}</th>
                    <th className="w-[88px] sm:w-[160px]" />
                  </tr>
                </thead>
                <tbody ref={rows} className={arrive}>
                  {!come && <SkeletonRows rows={4} cols={["", "hidden sm:table-cell", "hidden xl:table-cell", "hidden md:table-cell", "hidden lg:table-cell", "hidden lg:table-cell", "num hidden md:table-cell", "hidden xl:table-cell", { cls: "", w: 0 }]} />}
                  {items.map((o) => {
                    const Icon = o.kind === "screen" ? Monitor : kindIcon[o.kind];
                    return (
                      <tr key={o.id} data-row={o.id}>
                        <td className="max-sm:py-2.5">
                          <Link to={`/devices/${o.deviceID}`} className="font-medium hover:underline">
                            {o.device}
                          </Link>
                          <span className="block text-ink-3 sm:hidden">{[kind(o), o.by].join(", ")}</span>
                        </td>
                        <td className="hidden sm:table-cell">
                          <span className="flex items-center gap-2">
                            <Icon size={14} className="flex-none text-ink-3" /> {kind(o)}
                          </span>
                        </td>
                        <td className="mono hidden xl:table-cell">{o.account}</td>
                        <td className="hidden text-ink-2 md:table-cell"><By of={o.by} /></td>
                        <td className="hidden tabular-nums lg:table-cell">{formatTime(ctx, o.at)}</td>
                        <td className="hidden tabular-nums text-ink-2 lg:table-cell">{o.active ? <Ago at={o.active} /> : ""}</td>
                        <td className="num hidden tabular-nums md:table-cell">{o.watching}</td>
                        <td className={`hidden xl:table-cell ${o.waiting ? "text-warn" : "text-ink-2"}`}>{state(o)}</td>
                        <td>
                          {/* The words end as far from the table's side as those of the first column begin. */}
                          <span className="-mr-1.5 flex justify-end sm:-mr-2 max-sm:pointer-coarse:-mr-3">
                            {mayLook(o) && (
                              <button className="btn btn-quiet btn-sm btn-icon-phone" aria-label={t("consoles.look")} onClick={() => dock!.join(o.console!)}>
                                <Eye size={14} /> <span className="hidden sm:inline">{t("consoles.look")}</span>
                              </button>
                            )}
                            <button className="btn btn-quiet btn-sm btn-icon-phone" aria-label={t("consoles.end")} onClick={() => setEnding(o)}>
                              <Square className="size-3!" fill="currentColor" /> <span className="hidden sm:inline">{t("consoles.end")}</span>
                            </button>
                          </span>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </ListBox>
          )}
          {come && items.length === 0 && (
            <Empty
              of="console"
              title={t("consoles.none")}
              action={
                <Link to="/devices" className="btn">
                  {t("jobs.to_devices")}
                </Link>
              }
            />
          )}
        </div>
      )}
      {ending && (
        <Confirm
          title={t("consoles.end.title", { name: ending.device, kind: kind(ending) })}
          body={(ending.watching ?? 0) > 0 ? t("consoles.end.body", { n: ending.watching! }) : undefined}
          action={t("consoles.end")}
          onClose={() => setEnding(null)}
          onConfirm={() => call(ending.console ? api.DELETE("/consoles/{id}", { params: { path: { id: ending.id } } }) : api.DELETE("/kvm/{id}", { params: { path: { id: ending.id } } }))}
        />
      )}
    </>
  );
}
