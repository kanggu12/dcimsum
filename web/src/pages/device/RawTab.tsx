// The raw tab: the last output of each way of collecting, as the device printed it, for when a
// value looks wrong and someone wants to see what it was read from. Operators only: a command's
// output can hold anything.
import { useQuery } from "@tanstack/react-query";
import { Copy, Download, EyeOff } from "lucide-react";
import { useMemo, useState } from "react";
import { ApiError, api, type S } from "../../api/client";
import { Empty, ErrorNote } from "../../components/Bits";
import { SkButton, SkText, useArrive } from "../../components/Skeleton";
import { Combo, Segmented } from "../../components/Fields";
import { useToast } from "../../components/Layer";
import { useT } from "../../i18n";
import { copyText } from "../../lib/copy";
import { bytes } from "../../lib/format";
import { sourceNames, wayOf } from "../../lib/ways";
import { AnswerSheet } from "./AnswerSheet";
import { CollectState, collectState, RawLines, Since, useDevice, useRuns } from "./parts";

type Source = S["Run"]["source"];
const order: Source[] = ["ssh", "redfish", "ipmi", "snmp"];

// The probe starts each part of its output with "@@dcimsum <name> <code> <nonce>@@". The code
// is the command's exit code, or absent, noroot or cut; the nonce is a word of that run, so a
// line of output that only looks like a header is not taken for one.
const header = /^@@dcimsum (\S+) (\S+) (\S+)@@\r?$/;

export type Part = { name: string; code: string; text: string };

// split cuts the output into the parts the probe marked; output without marks (a BMC's) is one
// part. The probe's closing "end" part is not shown.
export function split(raw: string): Part[] {
  const out: Part[] = [];
  let nonce = "";
  let cur: Part = { name: "", code: "", text: "" };
  const lines: string[] = [];
  const flush = () => {
    cur.text = lines.join("\n").replace(/\n+$/, "");
    if (cur.name ? cur.name !== "end" : cur.text.trim()) out.push(cur);
    lines.length = 0;
  };
  for (const line of raw.split("\n")) {
    const m = header.exec(line);
    if (m && (nonce === "" || m[3] === nonce)) {
      nonce = m[3] ?? "";
      flush();
      cur = { name: m[1] ?? "", code: m[2] ?? "", text: "" };
    } else lines.push(line);
  }
  flush();
  return out;
}

// codeWord says how a part ended when it did not end well: a non-zero exit, a command that is
// not installed, one that needed root, or output cut at its limit.
function useCodeWord() {
  const { t } = useT();
  return (code: string): string => {
    if (code === "" || code === "0") return "";
    if (code === "absent") return t("missing.not_installed");
    if (code === "noroot") return t("missing.needs_root");
    if (code === "cut") return t("detail.raw.cut");
    return t("detail.raw.exit", { code });
  };
}

async function fetchRaw(id: number, source: Source) {
  const r = await api.GET("/devices/{id}/raw/{source}", { params: { path: { id, source } }, parseAs: "text" });
  if (!r.response.ok) {
    let problem: S["Problem"];
    try {
      problem = JSON.parse(String(r.error ?? ""));
    } catch {
      problem = { status: r.response.status, title: "", detail: String(r.error ?? ""), code: "internal" };
    }
    throw new ApiError(r.response.status, problem);
  }
  return { text: String(r.data ?? ""), at: r.response.headers.get("Last-Modified") };
}

export function RawTab() {
  const { t } = useT();
  const codeWord = useCodeWord();
  const toast = useToast();
  const { device: d } = useDevice();
  const runs = useRuns(d.id);
  // The ways that have run on this device; the raw output of the others cannot exist.
  const sources = order.filter((s) => runs.data?.items.some((r) => r.source === s && r.finished_at));
  const [picked, setPicked] = useState<Source | "">("");
  const source = picked && sources.includes(picked) ? picked : sources[0];
  const raw = useQuery({
    queryKey: ["device", d.id, "raw", source],
    queryFn: () => fetchRaw(d.id, source!),
    enabled: !!source,
    retry: false,
  });
  // The sheet with the file for others, and the words it leaves out: they stay for as long as the tab is open.
  const [masks, setMasks] = useState(false);
  const [hide, setHide] = useState<string[]>([]);
  const parts = useMemo(() => (raw.data ? split(raw.data.text) : []), [raw.data]);
  // The output fades in where its lines of blocks stood, when it had to wait for it.
  const arrive = useArrive(!!raw.data);

  if (runs.error && !runs.data) return <ErrorNote error={runs.error} retry={() => runs.refetch()} />;
  // Waiting for the runs: the bar with its choice and buttons as blocks, then lines of output.
  if (!runs.data) {
    return (
      <div className="panel">
        {/* As tall as the bar: its small buttons and 10 px over and under them. */}
        <div className="flex items-center gap-x-4 border-b border-line px-4 py-2.5 sm:px-5">
          <SkButton w={64} small />
          <SkText w={160} className="max-sm:hidden" />
          <span className="flex-1" />
          <SkButton w={72} small />
          <SkButton w={100} small />
          <span className="max-sm:hidden">
            <SkButton w={116} small />
          </span>
        </div>
        <RawLines />
      </div>
    );
  }
  if (sources.length === 0) {
    return (
      <div className="panel">
        <CollectState source="any" runs={runs.data.items} />
      </div>
    );
  }
  const notKept = raw.error instanceof ApiError && raw.error.status === 404;
  const named = parts.filter((p) => p.name);

  const download = () => {
    if (!raw.data) return;
    const url = URL.createObjectURL(new Blob([raw.data.text], { type: "text/plain" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = `${d.name}-${source}.txt`;
    a.click();
    URL.revokeObjectURL(url);
  };

  return (
    <div className="panel">
      <div className="pane-head flex-wrap gap-x-4 gap-y-2 border-b border-line py-2.5">
        {sources.length > 1 ? (
          <Segmented value={source!} onChange={(v) => setPicked(v)} options={sources.map((s) => ({ value: s, label: sourceNames[s] }))} />
        ) : (
          <span className="font-medium">{sourceNames[source!]}</span>
        )}
        {raw.data && (
          <span className="text-ink-3">
            {t("detail.raw.taken")} <Since at={raw.data.at ? new Date(raw.data.at).toISOString() : null} />, {bytes(new Blob([raw.data.text]).size)}
          </span>
        )}
        <span className="flex-1" />
        {named.length > 1 && (
          <div className="w-[200px]">
            <Combo<string>
              value=""
              placeholder={t("detail.raw.jump")}
              onChange={(v) => document.getElementById(`raw-${v}`)?.scrollIntoView({ block: "start", behavior: "smooth" })}
              options={named.map((p) => ({ value: p.name, label: <span className="mono">{p.name}</span>, text: p.name }))}
            />
          </div>
        )}
        {raw.data && (
          <>
            <button
              className="btn"
              onClick={() =>
                void copyText(raw.data!.text).then((ok) => (ok ? toast(t("action.copied")) : toast(t("detail.raw.copy_failed"), "bad")))
              }
            >
              <Copy size={14} /> {t("action.copy")}
            </button>
            <button className="btn" onClick={download}>
              <Download size={14} /> {t("detail.raw.download")}
            </button>
          </>
        )}
        {/* Also of a device that did not answer: how each read ended is in the file too. */}
        <button className="btn" onClick={() => setMasks(true)}>
          <EyeOff size={14} /> {t("answer.open")}
        </button>
      </div>
      {masks && <AnswerSheet hide={hide} setHide={setHide} onClose={() => setMasks(false)} />}
      {notKept ? (
        source === "ipmi" ? (
          <Empty of="readings" title={t("answer.ipmi")} />
        ) : collectState(d, wayOf(source!)) === "failed" ? (
          <CollectState source={wayOf(source!)} runs={runs.data.items} />
        ) : (
          <Empty of="readings" title={t("detail.raw.not_kept")} />
        )
      ) : raw.error && !raw.data ? (
        <div className="p-4">
          <ErrorNote error={raw.error} retry={() => raw.refetch()} />
        </div>
      ) : (
        // In a box of their own, so that the first part's line is not a second one under the
        // bar's. While the output comes, lines of blocks stand where it will be.
        <div className={arrive}>
        {!raw.data && <RawLines />}
        {parts.map((p, i) => (
          <div key={`${p.name}-${i}`} id={p.name ? `raw-${p.name}` : undefined} className="scroll-mt-14 border-t border-line first:border-t-0">
            {p.name && (
              <div className="flex items-center gap-3 bg-panel-2 px-4 py-1.5 sm:px-5">
                <span className="mono font-medium">{p.name}</span>
                {codeWord(p.code) && <span className={p.code === "absent" || p.code === "noroot" ? "text-ink-3" : "text-bad"}>{codeWord(p.code)}</span>}
              </div>
            )}
            <pre className="mono overflow-x-auto px-4 py-2.5 text-[12px] leading-[18px] whitespace-pre text-ink-2 sm:px-5">{p.text || " "}</pre>
          </div>
        ))}
        </div>
      )}
    </div>
  );
}
