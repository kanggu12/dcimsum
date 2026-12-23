// What the serial port of a machine printed, for one that is set to have it kept: the last of it at the foot
// as in a terminal, with the time of each line beside it, what came before it on request, and a search
// through all that is kept. It says how the keeping goes, and turns it on and off.
import { keepPreviousData, useInfiniteQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { Download } from "lucide-react";
import { useLayoutEffect, useMemo, useRef, useState } from "react";
import { api, call, ifMatch } from "../../api/client";
import { ErrorNote, useProblemText } from "../../components/Bits";
import { inputOf } from "../../components/DeviceForm";
import { SearchField, useDebounced } from "../../components/Fields";
import { useToast } from "../../components/Layer";
import { useOrderWords } from "../../components/PowerWords";
import { SkText } from "../../components/Skeleton";
import { formatTime, useT } from "../../i18n";
import { base } from "../../lib/base";
import { bytes } from "../../lib/format";
import { Section, useDevice } from "./parts";

export function SerialLog() {
  const ctx = useT();
  const { t } = ctx;
  const { device: d, operator } = useDevice();
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  const { why } = useOrderWords();
  const [text, setText] = useState("");
  const find = useDebounced(text.trim());
  const log = useInfiniteQuery({
    queryKey: ["serial-log", d.id, find],
    queryFn: ({ pageParam }) => call(api.GET("/devices/{id}/serial-log", { params: { path: { id: d.id }, query: { q: find || undefined, before: pageParam || undefined } } })),
    initialPageParam: 0,
    getNextPageParam: (last) => last.before || undefined,
    placeholderData: keepPreviousData,
    // What is new comes by itself while the end of it is what is looked at.
    refetchInterval: (q) => (d.serial_log && !find && (q.state.data?.pages.length ?? 1) === 1 ? 5000 : false),
  });
  const keep = useMutation({
    mutationFn: (on: boolean) => call(api.PUT("/devices/{id}", { params: { path: { id: d.id } }, body: { ...inputOf(d), serial_log: on }, headers: ifMatch(d.version) })),
    onSuccess: (v) => {
      qc.setQueryData(["device", d.id], v);
      void qc.invalidateQueries({ queryKey: ["serial-log", d.id] });
    },
    onError: (e) => {
      void qc.invalidateQueries({ queryKey: ["device", d.id] });
      toast(problem(e), "bad");
    },
  });

  const first = log.data?.pages[0];
  // The pages come from the last to the first, each in the order it was printed.
  // A port begins with an empty line or two, which would hold the time of the first words apart from them.
  const lines = useMemo(() => {
    const all = [...(log.data?.pages ?? [])].reverse().flatMap((p) => p.lines);
    return all.slice(Math.max(0, all.findIndex((l) => l.text)));
  }, [log.data]);
  const times = useMemo(() => {
    const out: { from: number; at: string; lines: typeof lines }[] = [];
    for (const [i, l] of lines.entries()) {
      const at = formatTime(ctx, l.at);
      if (out.at(-1)?.at !== at) out.push({ from: i, at, lines: [] });
      out.at(-1)!.lines.push(l);
    }
    return out;
  }, [lines, ctx.locale, ctx.tz]);
  // At the foot it stays there when more is printed; with more put before it what one reads stays where it is.
  const box = useRef<HTMLDivElement>(null);
  const foot = useRef(true);
  const high = useRef(0);
  const pages = log.data?.pages.length ?? 0;
  const had = useRef(pages);
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    if (pages > had.current) el.scrollTop += el.scrollHeight - high.current;
    else if (foot.current) el.scrollTop = el.scrollHeight;
    had.current = pages;
    high.current = el.scrollHeight;
  }, [lines, pages]);

  const record = first?.record;
  const state = !d.serial_log ? t("serial.off") : !record || (!record.on && !record.error_class) ? t("serial.starting") : record.on ? t("serial.on") : why(record.error_class) || record.error;
  const any = !!first?.from;
  return (
    <Section title={t("serial.title")}>
      {/* Without the field its buttons are the highest of the row, and its words stand on the title's line. */}
      <div className={`flex min-h-7 flex-wrap items-center gap-x-4 gap-y-2.5 ${any ? "" : "lg:-mt-[3px]"}`} data-filters={any ? "" : undefined}>
        {any && <SearchField label={t("serial.search")} text={text} setText={setText} className="flex-1 max-sm:basis-full" />}
        <span className="inline-flex items-center gap-2" title={record?.error || undefined}>
          <span className={`dot ${record?.on ? "dot-ok" : d.serial_log && record?.error_class ? "dot-warn" : ""}`} />
          {first ? state : <SkText w={90} />}
        </span>
        {any && <span className="text-ink-3">{t("serial.kept", { size: bytes(first.bytes), from: formatTime(ctx, first.from) })}</span>}
        <span className="flex items-center gap-2.5 sm:ml-auto">
          {any && (
            <a className="btn btn-sm" href={`${base}/api/v1/devices/${d.id}/serial-log/file`} download>
              <Download size={14} /> {t("serial.download")}
            </a>
          )}
          {operator && (
            <button className="btn btn-sm" disabled={keep.isPending} onClick={() => keep.mutate(!d.serial_log)}>
              {t(d.serial_log ? "serial.stop" : "serial.start")}
            </button>
          )}
        </span>
      </div>
      {log.error && !log.data ? (
        <div className="mt-3">
          <ErrorNote error={log.error} retry={() => log.refetch()} />
        </div>
      ) : any ? (
        <div
          ref={box}
          tabIndex={0}
          role="log"
          aria-label={t("serial.title")}
          className={`mt-3 max-h-[420px] overflow-auto border border-line py-3 max-sm:pt-0 ${log.isPlaceholderData ? "opacity-60" : ""}`}
          onScroll={(e) => (foot.current = e.currentTarget.scrollHeight - e.currentTarget.scrollTop - e.currentTarget.clientHeight < 24)}
        >
          {log.hasNextPage && !find && (
            <div className="px-4 pb-2.5 max-sm:pt-3">
              <button className="btn btn-sm" disabled={log.isFetchingNextPage} onClick={() => log.fetchNextPage()}>
                {t("serial.before")}
              </button>
            </div>
          )}
          {lines.length === 0 ? (
            <p className="px-4 text-ink-3">{t("serial.none")}</p>
          ) : (
            <div className="mono px-4 text-[12px] leading-[18px]">
              {times.map((g) => (
                // The time stands once where many lines were printed in one minute, and stays in sight as they go
                // by. On a phone, with no room beside them, it is a band over its lines, as the head of a table is.
                <div key={g.from} className="flex gap-4 max-sm:flex-col max-sm:gap-1 max-sm:not-first:mt-2">
                  <span className="sticky -top-3 z-[1] w-[92px] flex-none self-start whitespace-nowrap text-ink-3 select-none max-sm:top-0 max-sm:-mx-4 max-sm:w-auto max-sm:self-stretch max-sm:bg-[var(--table-head)] max-sm:px-4 max-sm:py-1">{g.at}</span>
                  <div className="min-w-0 flex-1">
                    {g.lines.map((l, i) => (
                      <div key={i} data-line className="whitespace-pre-wrap text-ink [overflow-wrap:anywhere]">
                        {l.text || " "}
                      </div>
                    ))}
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      ) : null}
    </Section>
  );
}
