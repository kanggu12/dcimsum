// Where to look and how, in one row: the addresses, what to do with each kind of answer, and the
// button that starts the look, or stops the one at work. It starts with what the last look was
// asked, so that looking again is one press. Only an admin has it: a look sends the credential
// picked here to addresses nobody has confirmed.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Radar, Square } from "lucide-react";
import { useLayoutEffect, useState, type FormEvent } from "react";
import { ApiError, api, call, type S } from "../../api/client";
import { useProblemText } from "../../components/Bits";
import { useFieldText } from "../../components/EditSheet";
import { Combo, Field, useDebounced, type Option } from "../../components/Fields";
import { useToast } from "../../components/Layer";
import { useWatchJob } from "../../components/Watch";
import { useT } from "../../i18n";
import { credentialOf, tidy, wayOf, type Way } from "../../lib/found";
import { toLook } from "../../lib/gateway";
import { nearby } from "../../lib/nearby";

type Form = { targets: string; ssh: Way; bmc: Way; path: number | null; port: string };
const blank: Form = { targets: "", ssh: "look", bmc: "look", path: null, port: "22" };
const formOf = (s: S["Scan"]): Form => ({
  targets: tidy(s.targets),
  ssh: wayOf(s.ssh ?? false, s.ssh_credential_id),
  bmc: wayOf(s.bmc ?? false, s.bmc_credential_id),
  path: s.access_path_id ?? null,
  port: String(s.ssh_port ?? 22),
});

export function ScanForm({ scan, ready, running, primary, prefill, path }: { scan: S["Scan"] | null; ready: boolean; running: boolean; primary: boolean; prefill: string; path?: number | null }) {
  const { t } = useT();
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  const watch = useWatchJob();
  const [f, setF] = useState<Form>({ ...blank, targets: tidy(prefill), path: path ?? null });
  // What was asked last is filled in once, when it comes, unless the link here named a network or
  // something was typed meanwhile.
  const [filled, setFilled] = useState(!!prefill || path != null);
  // In the moment of the drawing: after it, what was typed meanwhile would be put back.
  useLayoutEffect(() => {
    if (!ready || filled) return;
    setFilled(true);
    if (scan) setF(formOf(scan));
  }, [ready, filled, scan]);
  const set = <K extends keyof Form>(k: K, v: Form[K]) => {
    setFilled(true);
    setErr(null);
    setF((x) => ({ ...x, [k]: v }));
  };
  const [err, setErr] = useState<ApiError | null>(null);

  const credentials = useQuery({ queryKey: ["credentials"], queryFn: () => call(api.GET("/credentials")) });
  // The networks to look through with one press: those on record, those that the server stands in, and the one it is reached in
  // (lib/nearby.ts).
  const networks = useQuery({ queryKey: ["prefixes"], queryFn: () => call(api.GET("/prefixes")) });
  const mine = useQuery({ queryKey: ["scan-networks"], queryFn: () => call(api.GET("/scan/networks")), staleTime: Infinity });
  const paths = useQuery({ queryKey: ["access-paths"], queryFn: () => call(api.GET("/access-paths")) });
  // From a gateway it is those that this one goes to.
  const begins = paths.data?.items.find((p) => p.id === f.path)?.gateway_id;
  const gateways = useQuery({ queryKey: ["gateways"], queryFn: () => call(api.GET("/gateways")), enabled: !!begins });
  const recorded = networks.data?.items ?? [];
  const near = (begins ? toLook(gateways.data?.items.find((g) => g.id === begins)?.networks ?? [], recorded) : networks.data && mine.data ? nearby(recorded, mine.data.items, location.hostname) : []).slice(0, 8);
  // A credential whose secret was never given, or was emptied, signs in to nothing.
  const usable = (kinds: string[]) => (credentials.data?.items ?? []).filter((c) => kinds.includes(c.kind) && c.has_secret);
  const ways = (kinds: string[]): Option<Way>[] => [
    { value: "look", label: t("find.way.look") },
    ...usable(kinds).map((c) => ({ value: `c${c.id}` as Way, label: t("find.way.credential", { name: c.name }), text: c.name, hint: c.username })),
    { value: "off", label: t("find.way.off") },
  ];
  const sshWays = ways(["ssh_password", "ssh_key"]);
  const bmcWays = ways(["bmc"]);
  // The credential of the last look may be gone, or be without its secret, by the next: then
  // nothing is signed in to, until another is picked.
  const still = (w: Way, among: Option<Way>[]) => (!credentials.data || among.some((o) => o.value === w) ? w : "look");
  const ssh = still(f.ssh, sshWays);
  const bmc = still(f.bmc, bmcWays);

  const body = (dry: boolean): S["ScanStartInputBody"] => ({
    targets: f.targets,
    ssh: ssh !== "off",
    bmc: bmc !== "off",
    ssh_port: Number(f.port) || 22,
    access_path_id: f.path,
    ssh_credential_id: credentialOf(ssh),
    bmc_credential_id: credentialOf(bmc),
    dry_run: dry,
  });
  // How many addresses that is, or what is wrong with the words, while they are typed: the server
  // reads them, and sends nothing anywhere for it.
  const typed = useDebounced(f.targets.trim(), 400);
  const size = useQuery({
    queryKey: ["scan-size", typed, f.path],
    queryFn: () => call(api.POST("/scan", { body: { ...body(true), targets: typed, ssh: true, bmc: true, ssh_credential_id: null, bmc_credential_id: null } })),
    enabled: typed !== "" && !running,
    retry: false,
    staleTime: Infinity,
  });
  const sizeErr = size.error instanceof ApiError && size.error.field("targets") ? size.error : null;
  const { fe, stray } = useFieldText(err ?? sizeErr);

  const start = useMutation({
    mutationFn: () => call(api.POST("/scan", { body: body(false) })),
    onSuccess: (r) => {
      setErr(null);
      void qc.invalidateQueries({ queryKey: ["scan"] });
      void qc.invalidateQueries({ queryKey: ["jobs"] });
      // Its end is told wherever the person is by then.
      if (r.scan) watch({ job: r.scan.job_id, to: "/devices/find", n: 0 });
    },
    onError: (e) => {
      if (e instanceof ApiError && e.problem.fields?.length) setErr(e);
      else toast(problem(e), "bad");
    },
  });
  const stop = useMutation({
    mutationFn: (job: number) => call(api.POST("/jobs/{id}/cancel", { params: { path: { id: job } } })),
    onSuccess: () => {
      toast(t("find.stopping"), "info");
      void qc.invalidateQueries({ queryKey: ["scan"] });
    },
    onError: (e) => toast(problem(e), "bad"),
  });

  const nothing = ssh === "off" && bmc === "off";
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!running && !start.isPending && f.targets.trim() && !nothing) start.mutate();
  };
  const left = err ? stray() : [];
  return (
    <form onSubmit={submit} className="border-b border-line px-4 pt-4 pb-4 sm:px-5">
      <div
        // On a phone the port stands beside the servers it is the port of, and the others take a
        // row each; on a tablet the addresses have a row of their own.
        className={`grid grid-cols-[minmax(0,1fr)_84px] items-start gap-x-4 gap-y-3 ${
          paths.data?.items.length
            ? "sm:grid-cols-[minmax(0,1fr)_84px_repeat(2,minmax(0,1fr))_auto] xl:grid-cols-[minmax(0,2fr)_minmax(0,1fr)_84px_repeat(2,minmax(0,1fr))_auto]"
            : "sm:grid-cols-[minmax(0,1fr)_84px_minmax(0,1fr)_auto] xl:grid-cols-[minmax(0,2fr)_minmax(0,1fr)_84px_minmax(0,1fr)_auto]"
        }`}
      >
        <Field
          label={t("find.targets")}
          className="max-sm:col-span-2 sm:max-xl:col-span-full"
          error={fe("targets")}
          hint={size.data && typed === f.targets.trim() ? t("find.targets.count", { n: size.data.addresses }) : t("find.targets.hint")}
        >
          {(id) => (
            <input
              id={id}
              className="field mono"
              spellCheck={false}
              autoComplete="off"
              placeholder="192.0.2.0/24, 192.0.2.10-40"
              disabled={running}
              value={f.targets}
              onChange={(e) => set("targets", e.target.value)}
              // A list copied from a spreadsheet has new lines, which a field of one line drops,
              // running the addresses together.
              onPaste={(e) => {
                const text = e.clipboardData.getData("text");
                if (!/[\r\n]/.test(text)) return;
                e.preventDefault();
                const at = e.currentTarget;
                set("targets", f.targets.slice(0, at.selectionStart ?? 0) + tidy(text) + f.targets.slice(at.selectionEnd ?? 0));
              }}
              aria-invalid={!!fe("targets")}
            />
          )}
        </Field>
        {/* The networks on record, beside the field they fill: under it where it has a row of its
            own, and under the whole row where it does not. */}
        {near.length > 0 && !running && (
          <div className="col-span-full flex flex-wrap items-center gap-2.5 xl:order-last" role="group" aria-label={t(begins ? "find.networks.gateway" : "find.networks")}>
            <span className="mr-1 text-ink-3 max-sm:w-full">{t(begins ? "find.networks.gateway" : "find.networks")}</span>
            {near.map((p) => (
              <button key={p.cidr} type="button" className="btn btn-sm" aria-pressed={f.targets.trim() === p.cidr} onClick={() => set("targets", p.cidr)}>
                <span className="relative top-px flex items-baseline gap-2">
                  <span className="mono">{p.cidr}</span>
                  {p.name && <span className="max-w-[160px] truncate font-normal text-ink-2">{p.name}</span>}
                </span>
              </button>
            ))}
          </div>
        )}
        <Field label={t("find.ssh")} error={fe("ssh_credential_id")}>
          {(id) => <Combo<Way> id={id} disabled={running} value={ssh} options={sshWays} onChange={(v) => set("ssh", v)} invalid={!!fe("ssh_credential_id")} />}
        </Field>
        <Field label={t("find.port")} error={fe("ssh_port")}>
          {(id) => (
            <input id={id} className="field mono" type="number" min={1} max={65535} disabled={running || ssh === "off"} value={f.port} onChange={(e) => set("port", e.target.value)} aria-invalid={!!fe("ssh_port")} />
          )}
        </Field>
        <Field label={t("find.bmc")} error={fe("bmc_credential_id")} className="max-sm:col-span-2">
          {(id) => <Combo<Way> id={id} disabled={running} value={bmc} options={bmcWays} onChange={(v) => set("bmc", v)} invalid={!!fe("bmc_credential_id")} />}
        </Field>
        {/* Only where there are paths to choose from. */}
        {!!paths.data?.items.length && (
          <Field label={t("device.access_path")} error={fe("access_path_id")} className="max-sm:col-span-2">
            {(id) => (
              <Combo<number | null>
                id={id}
                disabled={running}
                value={f.path}
                options={[{ value: null, label: t("device.direct") }, ...paths.data.items.map((p) => ({ value: p.id, label: p.name }))]}
                onChange={(v) => set("path", v)}
                invalid={!!fe("access_path_id")}
              />
            )}
          </Field>
        )}
        <div className="max-sm:col-span-2">
          {/* The height of the labels beside it, so that the button stands in the line of the fields. */}
          <span className="label invisible max-sm:hidden" aria-hidden="true">
            {t("find.start")}
          </span>
          {/* One button in one place: it starts the look, and stops it while it is at work. */}
          {running && scan ? (
            <button key="stop" type="button" className="btn max-sm:w-full" disabled={stop.isPending} onClick={() => stop.mutate(scan.job_id)}>
              <Square className="size-3!" fill="currentColor" /> {t("job.stop")}
            </button>
          ) : (
            <button key="start" className={`btn ${primary ? "btn-primary" : ""} max-sm:w-full`} disabled={start.isPending || !f.targets.trim() || nothing}>
              <Radar size={14} /> {t("find.start")}
            </button>
          )}
        </div>
      </div>
      {left.length > 0 && <div className="error-text mt-2">{left.map((x) => x.text).join(" ")}</div>}
    </form>
  );
}
