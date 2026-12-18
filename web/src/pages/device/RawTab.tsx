// The raw tab: the last output of each way of collecting, as the device printed it, for when a
// value looks wrong and someone wants to see what it was read from. Operators only: a command's
// output can hold anything.
import { useQuery } from "@tanstack/react-query";
import { Copy, Download } from "lucide-react";
import { useMemo, useState } from "react";
import { ApiError, api, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { Sk, SkButton, SkText, useArrive } from "../../components/Skeleton";
import { Combo, Segmented } from "../../components/Fields";
import { useToast } from "../../components/Layer";
import { useT } from "../../i18n";
import { bytes } from "../../lib/format";
import { Since, useDevice, useRuns } from "./parts";

type Source = "ssh" | "redfish" | "ipmi";
const order: Source[] = ["ssh", "redfish", "ipmi"];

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

// copyText puts text on the clipboard; on a page served over plain HTTP the clipboard API is
// not there, and a selected text area does the same.
async function copyText(text: string) {
  if (navigator.clipboard && window.isSecureContext) {
    await navigator.clipboard.writeText(text);
    return;
  }
  const ta = document.createElement("textarea");
  ta.value = text;
  ta.style.position = "fixed";
  ta.style.opacity = "0";
  document.body.appendChild(ta);
  ta.select();
  document.execCommand("copy");
  ta.remove();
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
  const parts = useMemo(() => (raw.data ? split(raw.data.text) : []), [raw.data]);
  const label = (s: Source) => (s === "ssh" ? "SSH" : s === "redfish" ? "Redfish" : "IPMI");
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
        </div>
        <RawLines />
      </div>
    );
  }
  if (sources.length === 0) {
    return (
      <div className="panel">
        <p className="px-6 py-14 text-center text-ink-2">{t("detail.raw.none")}</p>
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
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-line px-4 py-2.5 sm:px-5">
        {sources.length > 1 ? (
          <Segmented value={source!} onChange={(v) => setPicked(v)} options={sources.map((s) => ({ value: s, label: label(s) }))} />
        ) : (
          <span className="font-medium">{label(source!)}</span>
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
              className="btn btn-sm"
              onClick={() =>
                copyText(raw.data!.text).then(
                  () => toast(t("action.copied")),
                  () => toast(t("detail.raw.copy_failed"), "bad"),
                )
              }
            >
              <Copy size={13} /> {t("action.copy")}
            </button>
            <button className="btn btn-sm" onClick={download}>
              <Download size={13} /> {t("detail.raw.download")}
            </button>
          </>
        )}
      </div>
      {notKept ? (
        <p className="px-6 py-14 text-center text-ink-2">{t("detail.raw.not_kept")}</p>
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

// RawLines is the output's place while it comes: lines of blocks, as uneven as lines of output,
// 18 px apart as the output's own lines are.
function RawLines() {
  return (
    <div className="flex flex-col gap-2.5 px-4 py-3 sm:px-5" aria-hidden="true">
      {[62, 48, 80, 36, 70, 54, 88, 42, 66, 30, 74, 58].map((w, i) => (
        <Sk key={i} w={`${w}%`} h={8} />
      ))}
    </div>
  );
}
