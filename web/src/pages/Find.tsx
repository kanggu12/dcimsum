// Finding machines on the network: where to look and how, in a row at the top of one pane, and
// under it what answered, from which the new ones are added and the moved ones put right. The
// look runs on the server as a job: the page can be left and come back to, and what was found
// stays until the next look.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ChevronRight, MapPinned, Plus, X } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router";
import { api, call, type S } from "../api/client";
import { Empty, ErrorNote, PageHead, Pager } from "../components/Bits";
import { Segmented, Toggle } from "../components/Fields";
import { FootBar } from "../components/FootBar";
import { can } from "../components/Header";
import { Confirm, useToast } from "../components/Layer";
import { ListBox } from "../components/ListBox";
import { SkText, SkeletonRows, useArrive } from "../components/Skeleton";
import { ago, useT } from "../i18n";
import { canPick, counts, idOfMachine, shows, type Machine, type Show } from "../lib/found";
import { AddFound } from "./find/AddFound";
import { FoundTable, foundCols } from "./find/FoundTable";
import { MachineSheet } from "./find/MachineSheet";
import { ScanForm } from "./find/ScanForm";
import { useErrorText } from "./device/parts";

// PAGE is how many machines the list shows at once: a look may find a few thousand.
const PAGE = 100;

export default function Find({ me }: { me: S["Me"] }) {
  const ctx = useT();
  const { t } = ctx;
  const qc = useQueryClient();
  const toast = useToast();
  const admin = can(me, "admin");
  const [params, setParams] = useSearchParams();
  const show = (shows as readonly string[]).includes(params.get("show") ?? "") ? (params.get("show") as Show) : "";
  const [offset, setOffset] = useState(0);
  const [picked, setPicked] = useState<Set<number>>(new Set());
  const [look, setLook] = useState<Machine | null>(null);
  const [adding, setAdding] = useState<Machine[] | null>(null);
  const [fixing, setFixing] = useState<Machine[] | null>(null);
  // Whether machines that showed another key than the trusted one are updated too.
  const [otherKeys, setOtherKeys] = useState(false);

  const res = useQuery({
    queryKey: ["scan"],
    queryFn: () => call(api.GET("/scan")),
    // Events tell of every step; asking now and then as well covers a connection that lost some.
    refetchInterval: (q) => (working(q.state.data?.scan) ? 3000 : false),
  });
  const scan = res.data?.scan ?? null;
  const running = working(scan);
  const machines = useMemo(() => res.data?.machines ?? [], [res.data]);
  const n = counts(machines);
  const list = show ? machines.filter((m) => m.state === show) : machines;
  // Fewer machines than before (the next look, a filter) leave the page past the end: the first.
  const from = offset < list.length ? offset : 0;
  const page = list.slice(from, from + PAGE);
  const arrive = useArrive(!!res.data);
  // Why there is no machine to list.
  const none =
    machines.length > 0
      ? t("find.show.none")
      : running
        ? t("find.none.so_far")
        : scan?.state === "done"
          ? t("find.none", { n: scan.addresses })
          : scan
            ? t(scan.state === "failed" ? "find.none.failed" : "find.none.before")
            : t(admin ? "find.first" : "find.nobody");

  // A tick goes with its machine: added, or folded into another once its BMC was told.
  useEffect(() => {
    const there = new Set(machines.filter(canPick).map(idOfMachine));
    setPicked((s) => ([...s].every((id) => there.has(id)) ? s : new Set([...s].filter((id) => there.has(id)))));
  }, [machines]);
  const chosen = machines.filter((m) => picked.has(idOfMachine(m)));
  const fresh = chosen.filter((m) => m.state === "new");
  const moved = chosen.filter((m) => m.state === "moved");
  const pickable = list.filter(canPick);
  const all = pickable.length > 0 && pickable.every((m) => picked.has(idOfMachine(m)));
  const toggle = (id: number) =>
    setPicked((s) => {
      const next = new Set(s);
      if (!next.delete(id)) next.add(id);
      return next;
    });

  const fix = useMutation({
    mutationFn: (list: Machine[]) => {
      // Without the switch, those that showed another key stay out. When there are no others the
      // server says why nothing was changed.
      const same = list.filter((m) => !m.trusted);
      const some = otherKeys || same.length === 0 ? list : same;
      return call(api.POST("/scan/addresses", { body: { device_ids: some.flatMap((m) => (m.device ? [m.device.id] : [])), other_keys: otherKeys } }));
    },
    onSuccess: (r) => {
      const wait = r.items.some((d) => d.reach_unconfirmed);
      toast(`${t("find.fix.done", { n: r.items.length })}${wait ? ` ${t("find.wait")}` : ""}`, wait ? "warn" : "ok");
      for (const k of ["scan", "devices", "device", "prefixes", "addresses", "drift"]) void qc.invalidateQueries({ queryKey: [k] });
    },
  });

  return (
    <>
      <PageHead
        title={
          <span className="flex min-w-0 flex-wrap items-center gap-x-2">
            <Link to="/devices" className="font-normal text-ink-3 hover:text-ink">
              {t("devices.title")}
            </Link>
            <ChevronRight size={16} className="text-ink-3" />
            {t("find.title")}
          </span>
        }
        facts={
          scan ? (
            <>
              <span className="mono max-w-[60ch] truncate">{scan.targets}</span>
              <span>{scan.actor}</span>
              <span>{ago(ctx, scan.created_at)}</span>
            </>
          ) : (
            !res.data && !res.error && <SkText w={240} />
          )
        }
      />
      {res.error && !res.data ? (
        <ErrorNote error={res.error} retry={() => res.refetch()} />
      ) : (
        <div className={`panel overflow-hidden ${page.length > 0 ? "lg:-mb-14" : ""}`}>
          {admin && <ScanForm scan={scan} ready={!!res.data} running={running} primary={chosen.length === 0} prefill={params.get("targets") ?? ""} path={Number(params.get("path")) || null} />}
          {scan && <Progress scan={scan} found={machines.length} waiting={res.data?.waiting ?? 0} />}
          {machines.length > 0 && (
            <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 border-b border-line px-4 py-2 sm:px-5">
              <Segmented<Show>
                label={t("find.show")}
                value={show}
                onChange={(v) => {
                  const next = new URLSearchParams(params);
                  if (v) next.set("show", v);
                  else next.delete("show");
                  setParams(next, { replace: true });
                  setOffset(0);
                }}
                options={(["", ...shows] as Show[]).map((s) => ({
                  value: s,
                  label: (
                    <>
                      {t(`find.show.${s || "all"}`)} <span className="text-ink-3 tabular-nums">{s ? n[s] : machines.length}</span>
                    </>
                  ),
                }))}
              />
              <Pager offset={from} limit={PAGE} total={list.length} onChange={setOffset} />
            </div>
          )}
          {!res.data || page.length > 0 ? (
            <ListBox>
              {!res.data ? (
                <table className="table">
                  <tbody>
                    <SkeletonRows rows={8} cols={foundCols} />
                  </tbody>
                </table>
              ) : (
                <FoundTable
                  machines={page}
                  arrive={arrive}
                  signed={!!(scan?.ssh_credential_id || scan?.bmc_credential_id || scan?.ssh_credential_name || scan?.bmc_credential_name)}
                  picked={picked}
                  all={all}
                  some={pickable.some((m) => picked.has(idOfMachine(m)))}
                  anyPick={pickable.length > 0}
                  onAll={() => setPicked(all ? new Set() : new Set(pickable.map(idOfMachine)))}
                  onToggle={toggle}
                  onOpen={setLook}
                />
              )}
            </ListBox>
          ) : admin || scan ? (
            // Under the form a line says it: the pane is the form's, with room for what is found.
            <p className="px-4 py-4 text-ink-2 sm:px-5">{none}</p>
          ) : (
            <Empty title={none} />
          )}
        </div>
      )}

      {/* What can be done with the machines ticked, across the foot of the window as on the list of
          devices. */}
      {chosen.length > 0 && (
        <FootBar>
          <div className="mx-auto flex max-w-[1680px] flex-wrap items-center gap-2.5 px-4 py-3 sm:h-14 sm:flex-nowrap sm:py-0 lg:px-6">
            <span className="mr-2 font-medium whitespace-nowrap">{t("devices.selected", { n: chosen.length })}</span>
            <div className="order-2 grid w-full grid-cols-2 gap-2.5 sm:order-1 sm:flex sm:w-auto [&>:last-child:nth-child(odd)]:col-span-2">
              {fresh.length > 0 && (
                <button className="btn btn-primary" onClick={() => setAdding(fresh)}>
                  <Plus size={14} /> {t("find.add", { n: fresh.length })}
                </button>
              )}
              {moved.length > 0 && (
                <button className={`btn ${fresh.length > 0 ? "" : "btn-primary"}`} onClick={() => (setOtherKeys(false), setFixing(moved))}>
                  <MapPinned size={14} /> {t("find.fix", { n: moved.length })}
                </button>
              )}
            </div>
            <button className="btn btn-quiet btn-icon order-1 ml-auto sm:order-2" onClick={() => setPicked(new Set())} aria-label={t("action.clear")} title={t("action.clear")}>
              <X size={16} />
            </button>
          </div>
        </FootBar>
      )}

      {look && <MachineSheet machine={look} onClose={() => setLook(null)} />}
      {adding && scan && <AddFound machines={adding} scan={scan} admin={admin} onClose={() => setAdding(null)} />}
      {fixing && (
        <Confirm
          danger={false}
          title={t("find.fix.title", { n: fixing.length })}
          body={<Fixes machines={fixing} wait={!admin} otherKeys={otherKeys} onOtherKeys={setOtherKeys} />}
          action={t("find.fix.do")}
          again={otherKeys}
          onConfirm={() => fix.mutateAsync(fixing)}
          onClose={() => setFixing(null)}
        />
      )}
    </>
  );
}

const working = (s: S["Scan"] | null | undefined) => s?.state === "running" || s?.state === "queued";

// Progress is how far a look is, as a bar with the numbers beside it; once it is over, only what
// did not go as asked is said.
function Progress({ scan, found, waiting }: { scan: S["Scan"]; found: number; waiting: number }) {
  const { t } = useT();
  const errorText = useErrorText();
  const lines: { dot: string; text: string; why?: string; detail?: string }[] = [];
  // In words where there are some for the class of it, and else as the server has it.
  const why = scan.error_class && errorText(scan.error_class) !== scan.error_class ? errorText(scan.error_class) : "";
  if (scan.state === "failed") lines.push({ dot: "dot-bad", text: t("find.failed"), why, detail: why ? undefined : scan.error });
  if (scan.state === "canceled" || scan.state === "interrupted") lines.push({ dot: "dot-warn", text: t(`find.${scan.state}`, { done: scan.done, total: scan.addresses }) });
  if (scan.unresolved.length > 0) lines.push({ dot: "dot-warn", text: t("find.unresolved", { names: scan.unresolved.join(", ") }) });
  if (!working(scan) && lines.length === 0) return null;
  return (
    <div className="flex flex-col gap-1.5 border-b border-line px-4 py-3 sm:px-5" role="status">
      {working(scan) && (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5">
          <span data-drawing className="h-2 flex-[1_1_200px] overflow-hidden rounded-xs bg-[var(--hover)]" role="progressbar" aria-valuemin={0} aria-valuemax={scan.addresses} aria-valuenow={scan.done}>
            <span className="block h-full bg-[var(--data)] transition-[width] duration-500 ease-out" style={{ width: `${(100 * scan.done) / Math.max(1, scan.addresses)}%` }} />
          </span>
          <span className="text-ink-2 tabular-nums">{t("find.progress", { done: scan.done, total: scan.addresses })}</span>
          <span className="text-ink-2 tabular-nums">{t("find.found", { n: found })}</span>
          {waiting > 0 && scan.done >= scan.addresses && <span className="text-ink-2 tabular-nums">{t("find.signing", { n: waiting })}</span>}
        </div>
      )}
      {lines.map((l) => (
        <div key={l.text} className="flex items-start gap-2.5">
          <span className={`dot ${l.dot} mt-1.5`} />
          <span className="min-w-0 [overflow-wrap:anywhere]">
            {l.text} {l.why && <span className="text-ink-2">{l.why}</span>}
            {l.detail && <span className="mono text-[12px] text-ink-3">{l.detail}</span>}
          </span>
        </div>
      ))}
    </div>
  );
}

// Fixes lists what each device's record will say, a line each.
function Fixes({ machines, wait, otherKeys, onOtherKeys }: { machines: Machine[]; wait: boolean; otherKeys: boolean; onOtherKeys: (v: boolean) => void }) {
  const { t } = useT();
  const shown = machines.slice(0, 8);
  const other = machines.filter((m) => m.trusted);
  return (
    <>
      <ul className="flex flex-col gap-1">
        {shown.map((m) => (
          <li key={idOfMachine(m)} className="flex flex-wrap gap-x-2">
            <span className="text-ink">{m.device?.name}</span>
            {m.changes.map((c) => (
              <span key={c.field}>
                {t(c.from ? "find.fix.line" : "find.fix.line.new", { from: c.from, to: c.to })}
              </span>
            ))}
          </li>
        ))}
        {machines.length > shown.length && <li>{t("find.fix.more", { n: machines.length - shown.length })}</li>}
      </ul>
      {other.length > 0 && (
        <div className="mt-3 flex flex-col gap-2 border-t border-line pt-3">
          <p>{t("find.fix.other", { n: other.length, names: other.slice(0, 8).map((m) => m.device?.name).join(", ") })}</p>
          <Toggle checked={otherKeys} onChange={onOtherKeys} label={t("find.fix.other.take")} />
        </div>
      )}
      {wait && <p className="mt-3">{t("find.wait")}</p>}
    </>
  );
}
