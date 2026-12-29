// The devices of the first run: a range to look through, what answered as it comes in, and all of it recorded and collected
// from with one press. The accounts given a step before sign in while it looks, so that the names and the models are there and
// a wrong password is seen at once. The page of devices found does the same and more later (pages/Find.tsx).
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, Plus, Radar, Square } from "lucide-react";
import { useCallback, useEffect, useMemo, useState, type FormEvent } from "react";
import { ApiError, api, call, type S } from "../../api/client";
import { useProblemText } from "../../components/Bits";
import { useFieldText } from "../../components/EditSheet";
import { Field, Toggle } from "../../components/Fields";
import { useToast } from "../../components/Layer";
import { Pager } from "../../components/Pager";
import { useT } from "../../i18n";
import { canPick, halves, idOfMachine, itemOf, shutOut, tidy, type Machine } from "../../lib/found";
import { nearby } from "../../lib/nearby";
import { Progress, working } from "../find/Progress";
import { SignWord } from "../find/SignWord";
import { Foot, Unread } from "./Foot";
import { useMade } from "./made";

// How many rows the window has room for, between five and twelve: the card stays in one view.
const rowsNow = () => Math.max(5, Math.min(12, Math.floor((window.innerHeight - 500) / 37)));

// The machines ticked and unticked by hand, of the scan they were found by: kept while another step is open.
let byHand: { job: number; of: ReadonlyMap<number, boolean> } = { job: 0, of: new Map() };

const NONE: ReadonlyMap<number, boolean> = new Map();

const wordsOf = (targets: string) => tidy(targets).split(", ").filter(Boolean);

type Ways = { next: () => void; over: () => void; back: () => void };
type Typed = { typed: string | null; setTyped: (v: string) => void };

export function FindStep(ways: Ways) {
  const made = useMade();
  // The range as it is typed, null until something is. It stays when the accounts have to be asked for again.
  const [typed, setTyped] = useState<string | null>(null);
  // Without the accounts it would look for devices and sign in to none.
  return made.keys.unread ? <Unread of={made.keys.unread} back={ways.back} over={ways.over} /> : <Search made={made} typed={typed} setTyped={setTyped} {...ways} />;
}

function Search({ made, typed, setTyped, next, over, back }: Ways & Typed & { made: ReturnType<typeof useMade> }) {
  const { t } = useT();
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  const [ssh, bmc] = [made.account("ssh"), made.account("bmc")];
  const res = useQuery({ queryKey: ["scan"], queryFn: () => call(api.GET("/scan")), refetchInterval: (q) => (working(q.state.data?.scan) ? 1500 : false) });
  const scan = res.data?.scan ?? null;
  const running = working(scan);
  // Those that let nobody in stand first once the look is over: they are what is still to be seen to.
  const machines = useMemo(() => {
    const all = res.data?.machines ?? [];
    const first = (m: Machine) => m.state === "new" && shutOut(m);
    return running ? all : [...all.filter(first), ...all.filter((m) => !first(m))];
  }, [res.data, running]);

  const prefixes = useQuery({ queryKey: ["prefixes"], queryFn: () => call(api.GET("/prefixes")) });
  const mine = useQuery({ queryKey: ["scan-networks"], queryFn: () => call(api.GET("/scan/networks")), staleTime: Infinity });
  const near = useMemo(() => (prefixes.data && mine.data ? nearby(prefixes.data.items, mine.data.items, location.hostname).slice(0, 6) : []), [prefixes.data, mine.data]);
  // Until something is typed, what was looked through last, or the first network there is to offer.
  const targets = typed ?? (scan ? tidy(scan.targets) : (near[0]?.cidr ?? ""));
  const [sign, setSign] = useState(true);
  // Once some were added and others wait for an answer, the keyboard goes on to the way on, unless it is somewhere already.
  const [added, setAdded] = useState(false);
  const onward = useCallback((el: HTMLButtonElement | null) => {
    if (document.activeElement === document.body) el?.focus();
  }, []);
  const [err, setErr] = useState<ApiError | null>(null);
  const { fe, stray } = useFieldText(err);

  const start = useMutation({
    mutationFn: () => call(api.POST("/scan", { body: { targets, ssh: true, bmc: true, ssh_port: 22, access_path_id: null, ssh_credential_id: (sign && ssh?.id) || null, bmc_credential_id: (sign && bmc?.id) || null, dry_run: false } })),
    onSuccess: () => {
      setErr(null);
      setWhy(new Map());
      setAdded(false);
      // Not over before the look is seen at work: a second Enter would ask for another.
      return qc.invalidateQueries({ queryKey: ["scan"] });
    },
    onError: (e) => (e instanceof ApiError && e.problem.fields?.length ? setErr(e) : toast(problem(e), "bad")),
  });
  const stop = useMutation({
    mutationFn: (job: number) => call(api.POST("/jobs/{id}/cancel", { params: { path: { id: job } } })),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["scan"] }),
    onError: (e) => toast(problem(e), "bad"),
  });

  // What is new comes in ticked: whoever looks for devices here wants them. Not so what may be the other side of a machine
  // that is on the list as well (halves). hand are those ticked or unticked by hand, and why is what kept one from being
  // recorded.
  const [hand, setHand] = useState(byHand);
  const turned = hand.job === scan?.job_id ? hand.of : NONE;
  const [why, setWhy] = useState<ReadonlyMap<number, string>>(new Map());
  const able = machines.filter((m) => m.state === "new" && canPick(m));
  const doubtful = useMemo(() => halves(res.data?.machines ?? []), [res.data]);
  const ticked = (m: Machine) => turned.get(idOfMachine(m)) ?? !doubtful.has(m);
  const picked = able.filter(ticked);
  const put = (ids: number[], on: boolean) => {
    byHand = { job: scan?.job_id ?? 0, of: new Map([...turned, ...ids.map((id) => [id, on] as const)]) };
    setHand(byHand);
  };
  const collects = !!(ssh || bmc);
  const add = useMutation({
    mutationFn: (list: Machine[]) =>
      call(api.POST("/scan/add", { body: { items: list.map(itemOf), naming: { from: "hostname", prefix: "", start: null, digits: 2 }, kind: "server", status: "active", rules_only: true, collect: collects } })),
    onSuccess: async (r, list) => {
      const left = list.flatMap((m, i) => (r.items[i]?.device_id ? [] : [[idOfMachine(m), (r.items[i]?.problems ?? []).map(said).join(" ")] as const]));
      setWhy(new Map(left));
      put(left.map(([id]) => id), false);
      await Promise.all(["scan", "overview", "devices"].map((k) => qc.invalidateQueries({ queryKey: [k] })));
      // On to the last step, where the collection is seen at work, unless something here waits for an answer.
      if (!left.length && !machines.some((m) => m.state === "new" && shutOut(m) && !list.includes(m))) next();
      else setAdded(true);
    },
    onError: (e) => toast(problem(e), "bad"),
  });
  const said = (p: S["AddProblem"]) => (p.code === "failed" ? p.message : t(`find.problem.${p.code}`, { name: p.device?.name ?? "" }));

  const [size, setSize] = useState(rowsNow);
  useEffect(() => {
    const fit = () => setSize(rowsNow());
    window.addEventListener("resize", fit);
    return () => window.removeEventListener("resize", fit);
  }, []);
  const [offset, setOffset] = useState(0);
  const from = offset < machines.length ? offset : 0;
  const all = able.length > 0 && picked.length === able.length;
  const chosen = wordsOf(targets);
  // Each network is put into the range and taken out of it: the servers and their BMCs are most often in two.
  const toggle = (cidr: string) => {
    setErr(null);
    setTyped((chosen.includes(cidr) ? chosen.filter((c) => c !== cidr) : [...chosen, cidr]).join(", "));
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (made.keys.ready && !running && !start.isPending && targets.trim()) start.mutate();
  };
  const refused = machines.some((m) => !m.device && [m.ssh?.sign_in, m.bmc?.sign_in].includes("refused"));
  return (
    <div className="flex flex-col gap-4">
      <form onSubmit={submit} className="flex flex-col gap-3">
        <div className="flex flex-wrap items-start gap-x-4 gap-y-3">
          <Field label={t("find.targets")} className="min-w-0 flex-[1_1_280px]" error={fe("targets") ?? (stray().map((x) => x.text).join(" ") || undefined)} hint={t("find.targets.hint")}>
            {(id) => (
              <input
                id={id}
                className={`field mono ${running ? "bg-transparent text-ink-3" : ""}`}
                autoFocus
                spellCheck={false}
                autoComplete="off"
                placeholder="192.0.2.0/24, 192.0.2.10-40"
                // Not disabled while it looks, which would take the keyboard out of it.
                readOnly={running}
                value={targets}
                onChange={(e) => (setErr(null), setTyped(e.target.value))}
                // A list copied from a spreadsheet has new lines, which a field of one line drops.
                onPaste={(e) => {
                  const text = e.clipboardData.getData("text");
                  if (!/[\r\n]/.test(text)) return;
                  e.preventDefault();
                  const at = e.currentTarget;
                  setTyped(targets.slice(0, at.selectionStart ?? 0) + tidy(text) + targets.slice(at.selectionEnd ?? 0));
                }}
                aria-invalid={!!fe("targets")}
              />
            )}
          </Field>
          <div className="max-sm:w-full">
            <span className="label invisible max-sm:hidden" aria-hidden="true">
              {t("find.start")}
            </span>
            {/* One button in one place: it starts the look, and stops it while it is at work. */}
            {running && scan ? (
              <button key="stop" type="button" className="btn max-sm:w-full" disabled={stop.isPending} onClick={() => stop.mutate(scan.job_id)}>
                <Square className="size-3!" fill="currentColor" /> {t("job.stop")}
              </button>
            ) : (
              <button key="start" className={`btn ${picked.length || made.devices ? "" : "btn-primary"} max-sm:w-full`} disabled={!made.keys.ready || start.isPending || !targets.trim()}>
                <Radar size={14} /> {t(scan ? "setup.find.again" : "find.start")}
              </button>
            )}
          </div>
        </div>
        {(near.length > 0 || collects) && !running && (
          <div className="flex flex-wrap items-center gap-x-6 gap-y-3">
            {near.length > 0 && (
              <div className="flex flex-wrap items-center gap-2.5" role="group" aria-label={t("setup.find.near")}>
                {near.map((n) => (
                  <button key={n.cidr} type="button" className="btn btn-sm" aria-pressed={chosen.includes(n.cidr)} onClick={() => toggle(n.cidr)}>
                    <span className="mono">{n.cidr}</span>
                    {n.name && <span className="max-w-[140px] truncate font-normal text-ink-2">{n.name}</span>}
                  </button>
                ))}
              </div>
            )}
            {collects && <Toggle checked={sign} onChange={setSign} label={t("setup.find.sign", { accounts: made.accounts })} />}
          </div>
        )}
      </form>
      <div className="-mx-6 border-y border-line">
        {scan && <Progress scan={scan} found={machines.length} waiting={res.data?.waiting ?? 0} className="border-b border-line-soft px-6 py-3 last:border-b-0" />}
        {machines.length > 0 ? (
          <>
            <div className="overflow-x-auto [&_td:first-child]:!pl-6 [&_td:last-child]:!pr-6 [&_th:first-child]:!pl-6 [&_th:last-child]:!pr-6">
              <table className="table">
                <thead>
                  <tr>
                    <th className="w-[1%] !pr-2.5">
                      <input
                        type="checkbox"
                        className="check"
                        disabled={!able.length}
                        ref={(el) => {
                          if (el) el.indeterminate = picked.length > 0 && !all;
                        }}
                        checked={all}
                        onChange={() => put(able.map(idOfMachine), !all)}
                        aria-label={t("find.select_all")}
                      />
                    </th>
                    <th>{t("find.col.machine")}</th>
                    <th className="hidden @min-[620px]:table-cell">{t("find.col.host")}</th>
                    <th className="hidden @min-[620px]:table-cell">{t("find.col.bmc")}</th>
                    <th className="hidden @min-[760px]:table-cell">{t("device.model")}</th>
                    <th>{t(scan?.ssh_credential_id || scan?.bmc_credential_id ? "find.col.sign" : "find.col.record")}</th>
                  </tr>
                </thead>
                <tbody>
                  {machines.slice(from, from + size).map((m) => {
                    const id = idOfMachine(m);
                    return (
                      <tr key={id}>
                        <td className="!pr-2.5">
                          {m.state === "new" && canPick(m) && <input type="checkbox" className="check" checked={ticked(m)} onChange={(e) => put([id], e.target.checked)} aria-label={t("find.select", { name: m.name })} />}
                          {m.device && <Check size={14} className="text-[var(--accent)]" aria-label={t("find.show.recorded")} />}
                        </td>
                        <td className="!py-2 @min-[620px]:!py-0">
                          <span className="block max-w-[220px] truncate font-medium">{m.device?.name ?? m.name}</span>
                          <span className="mono block text-[12px] text-ink-3 @min-[620px]:hidden">{[m.ssh?.address, m.bmc?.address].filter(Boolean).join(", ")}</span>
                        </td>
                        <td className="mono hidden @min-[620px]:table-cell">{m.ssh?.address ?? <Dash />}</td>
                        <td className="mono hidden @min-[620px]:table-cell">{m.bmc?.address ?? <Dash />}</td>
                        <td className="hidden max-w-[220px] truncate text-ink-2 @min-[760px]:table-cell">{[m.manufacturer, m.model].filter(Boolean).join(" ") || <Dash />}</td>
                        <td className="whitespace-normal">
                          {m.device ? <span className="text-ink-2">{t("find.show.recorded")}</span> : why.get(id) ? <span className="text-warn">{why.get(id)}</span> : m.ssh?.sign_in || m.bmc?.sign_in || m.pending ? <SignWord m={m} /> : <span className="tag">{t("find.record.new")}</span>}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
            {machines.length > size && (
              <div className="border-t border-line px-6 py-2">
                <Pager offset={from} limit={size} total={machines.length} onChange={setOffset} />
              </div>
            )}
          </>
        ) : (
          <p className="px-6 py-10 text-center text-ink-3">{!scan ? t("find.first") : running ? t("find.none.so_far") : scan.state === "done" ? t("find.none", { n: scan.addresses }) : t(scan.state === "failed" ? "find.none.failed" : "find.none.before")}</p>
        )}
      </div>
      <Foot back={back} busy={add.isPending}>
        {/* A password that was refused is put right where it was given. */}
        {refused && !running && (
          <button type="button" className={`btn ${picked.length || made.devices ? "" : "btn-primary"}`} onClick={back}>
            {t("setup.find.accounts")}
          </button>
        )}
        {picked.length > 0 ? (
          <>
            <button type="button" className="btn btn-quiet max-sm:-mr-[13px]" disabled={add.isPending} onClick={made.devices ? next : over}>
              {t(made.devices ? "action.next" : "setup.skip")}
            </button>
            <button type="button" className="btn btn-primary max-sm:w-full" disabled={add.isPending} onClick={() => add.mutate(picked)}>
              <Plus size={14} /> {t(collects ? "setup.find.add" : "find.add", { n: picked.length })}
            </button>
          </>
        ) : made.devices > 0 ? (
          <button type="button" className="btn btn-primary" onClick={next} ref={added ? onward : undefined}>
            {t("action.next")}
          </button>
        ) : (
          // Alone at its end of the foot it has an edge, under that of the button that looks.
          <button type="button" className="btn" onClick={over}>
            {t("setup.skip")}
          </button>
        )}
      </Foot>
    </div>
  );
}

const Dash = () => <span className="text-ink-3">-</span>;
