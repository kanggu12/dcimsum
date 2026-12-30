// The file of what a device answered, for a report to others: what was replaced in it, more words to replace, and the
// text itself with the places marked, as it will be in the file.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Copy, Download, ExternalLink } from "lucide-react";
import { useDeferredValue, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { api, call, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { Field, SearchField, Segmented, TagInput } from "../../components/Fields";
import { Sheet, useToast } from "../../components/Layer";
import { Sk } from "../../components/Skeleton";
import { useT } from "../../i18n";
import { copyText } from "../../lib/copy";
import { project } from "../../lib/project";
import { RawLines, useDevice } from "./parts";

type Answer = S["AnswerFile"];
type Change = S["AnswerChange"];

export function AnswerSheet({ hide, setHide, onClose }: { hide: string[]; setHide: (v: string[]) => void; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const { device: d } = useDevice();
  const file = useQuery({
    // Beside the keys of the device, whose readings are asked for anew all the time: what is looked through is what is taken.
    queryKey: ["answer", d.id, hide],
    queryFn: () => call(api.GET("/devices/{id}/answer", { params: { path: { id: d.id }, query: { format: "json", hide } } })) as Promise<Answer>,
    // The text stays while the next one comes, as a word is added.
    placeholderData: keepPreviousData,
    staleTime: Infinity,
    // Megabytes of text are not kept once the sheet is closed.
    gcTime: 0,
    retry: false,
  });
  const got = file.data;
  const waits = file.isPlaceholderData;

  const download = () => {
    if (!got) return;
    const url = URL.createObjectURL(new Blob([got.text], { type: "text/plain" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = got.name;
    a.click();
    URL.revokeObjectURL(url);
  };

  return (
    <Sheet
      title={t("answer.title")}
      subtitle={<span className="mono block truncate">{got?.name ?? "dcimsum-answer.txt"}</span>}
      width={880}
      onClose={onClose}
      footer={
        <>
          <a className="btn btn-quiet mr-auto -ml-2.5" href={project.report} target="_blank" rel="noreferrer">
            <ExternalLink size={14} /> {t("answer.report")}
          </a>
          <button
            className="btn"
            disabled={!got || waits}
            onClick={() => got && void copyText(got.text).then((ok) => (ok ? toast(t("action.copied")) : toast(t("detail.raw.copy_failed"), "bad")))}
          >
            <Copy size={14} /> {t("action.copy")}
          </button>
          <button className="btn btn-primary" disabled={!got || waits} onClick={download}>
            <Download size={14} /> {t("detail.raw.download")}
          </button>
        </>
      }
    >
      {file.error && !got ? (
        <ErrorNote error={file.error} retry={() => file.refetch()} />
      ) : (
        // As tall as the sheet, so that the text has what the rest leaves, and it is the text that scrolls. In a low window
        // what stands over it stands side by side.
        <div className="flex h-full flex-col">
          <div className="flex flex-col gap-4 low:grid low:grid-cols-2 low:gap-6">
            <div>
              <div className="label">{t("answer.replaced")}</div>
              <Replaced counts={got?.counts} />
            </div>
            <Field label={t("answer.hide")}>{(id) => <TagInput id={id} value={hide} onChange={setHide} placeholder={t("answer.hide.example")} whole />}</Field>
          </div>
          {file.error && (
            <div className="mt-3">
              <ErrorNote error={file.error} retry={() => file.refetch()} />
            </div>
          )}
          {got ? (
            <Preview file={got} waits={waits} />
          ) : (
            <div className="-mx-5 mt-5 border-t border-line">
              <RawLines />
            </div>
          )}
        </div>
      )}
    </Sheet>
  );
}

// Replaced says of each kind how many there were.
function Replaced({ counts }: { counts?: S["AnswerCount"][] }) {
  const { t } = useT();
  // Two lines on a phone and one on a screen, as tall as the numbers that come.
  if (!counts) return <Sk w="min(420px, 80%)" h={12} className="my-1" />;
  if (counts.length === 0) return <div className="text-ink-2">{t("answer.nothing")}</div>;
  return (
    <dl className="flex flex-wrap gap-x-5 gap-y-1" data-replaced>
      {counts.map((c) => (
        <div key={c.kind} className="flex items-baseline gap-1.5" data-kind={c.kind}>
          <dt className="text-ink-2">{t(`answer.kind.${c.kind}`)}</dt>
          <dd className="font-medium tabular-nums">{c.values.toLocaleString("en")}</dd>
        </div>
      ))}
    </dl>
  );
}

// Preview is the text, narrowed to the lines that were changed or that have some words, for one who looks whether
// something is left.
function Preview({ file, waits }: { file: Answer; waits: boolean }) {
  const { t } = useT();
  const [view, setView] = useState<"all" | "changed">("all");
  const [find, setFind] = useState("");
  // The field keeps up with the typing while a hundred thousand lines are looked through.
  const words = useDeferredValue(find.trim().toLowerCase());
  const lines = useMemo(() => file.text.replace(/\n$/, "").split("\n"), [file.text]);
  const changes = useMemo(() => {
    const by = new Map<number, Change[]>();
    for (const c of file.changes) {
      const had = by.get(c.line);
      if (had) had.push(c);
      else by.set(c.line, [c]);
    }
    return by;
  }, [file.changes]);
  const shown = useMemo(() => {
    if (view === "all" && !words) return null;
    const out: number[] = [];
    lines.forEach((l, i) => (view === "all" || changes.has(i + 1)) && (!words || l.toLowerCase().includes(words)) && out.push(i));
    return out;
  }, [lines, changes, view, words]);
  return (
    <>
      <div className="mt-5 flex flex-wrap items-center gap-x-5 gap-y-2 pb-3 low:mt-3">
        <Segmented
          label={t("answer.view")}
          value={view}
          onChange={setView}
          options={[
            { value: "all", label: t("answer.view.all") },
            { value: "changed", label: t("answer.view.changed") },
          ]}
        />
        <SearchField label={t("answer.find")} text={find} setText={setFind} className="ml-auto flex-1" />
      </div>
      <Lines key={`${view} ${words}`} lines={lines} changes={changes} shown={shown} waits={waits} />
    </>
  );
}

// A line of the text is so tall, in pixels, and so many more than are in sight are drawn over and under them.
const tall = 18;
const spare = 30;

// Lines draws the lines that are in sight alone: the log of a BMC has hundreds of thousands.
function Lines({ lines, changes, shown, waits }: { lines: string[]; changes: Map<number, Change[]>; shown: number[] | null; waits: boolean }) {
  const { t } = useT();
  const box = useRef<HTMLDivElement>(null);
  const [at, setAt] = useState({ top: 0, height: 600 });
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const look = () => setAt({ top: el.scrollTop, height: el.clientHeight });
    look();
    const seen = new ResizeObserver(look);
    seen.observe(el);
    return () => seen.disconnect();
  }, []);
  const n = shown ? shown.length : lines.length;
  const from = Math.max(0, Math.min(n, Math.floor(at.top / tall)) - spare);
  const to = Math.min(n, Math.ceil((at.top + at.height) / tall) + spare);
  const digits = String(lines.length).length;
  // The box is as wide as its longest line from the start, or the bar under it grew while one scrolled down.
  const widest = useMemo(() => {
    let most = 0;
    if (shown) for (const i of shown) most = Math.max(most, lines[i]!.length);
    else for (const l of lines) most = Math.max(most, l.length);
    return most;
  }, [lines, shown]);
  const rows: ReactNode[] = [];
  for (let k = from; k < to; k++) {
    const i = shown ? shown[k]! : k;
    rows.push(
      <div key={i} className="flex h-[18px]">
        <span aria-hidden="true" className="flex-none pr-4 text-right text-ink-3 select-none" style={{ width: `calc(${digits}ch + 16px)` }}>
          {i + 1}
        </span>
        <span>{marked(lines[i]!, changes.get(i + 1))}</span>
      </div>,
    );
  }
  return (
    // From edge to edge of the sheet, and down to its foot.
    <div
      ref={box}
      tabIndex={0}
      role="region"
      aria-label={t("answer.preview")}
      aria-busy={waits}
      onScroll={(e) => setAt({ top: e.currentTarget.scrollTop, height: e.currentTarget.clientHeight })}
      className={`-mx-5 -mb-5 min-h-[120px] flex-1 overflow-auto border-t border-line px-5 py-3 transition-opacity ${waits ? "opacity-50" : ""}`}
    >
      {n === 0 ? (
        <p className="py-10 text-center text-ink-2">{t("answer.none")}</p>
      ) : (
        <div className="mono text-[12px] leading-[18px] whitespace-pre text-ink-2" style={{ height: n * tall, minWidth: `calc(${widest + digits}ch + 16px)` }}>
          <div style={{ transform: `translateY(${from * tall}px)` }}>{rows}</div>
        </div>
      )}
    </div>
  );
}

// marked is a line with what was replaced in it marked. The server counts letters, and a text here has two places for
// some of them.
export function marked(line: string, changes?: Change[]): ReactNode {
  if (!changes) return line;
  const letters = /[\ud800-\udbff]/.test(line) ? Array.from(line) : null;
  const cut = (from: number, to?: number) => (letters ? letters.slice(from, to).join("") : line.slice(from, to));
  const out: ReactNode[] = [];
  let done = 0;
  for (const c of changes) {
    if (c.from > done) out.push(cut(done, c.from));
    out.push(
      <mark key={c.from} data-kind={c.kind} className="rounded-[2px] bg-[var(--line-2)] text-ink">
        {cut(c.from, c.to)}
      </mark>,
    );
    done = c.to;
  }
  out.push(cut(done));
  return out;
}
