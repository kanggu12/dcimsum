// Parts the tabs of a device page share: what the page knows about the device, the queries of
// what collection saw, the sections of a tab, and what a tab says when there is nothing to show.
import { useQuery } from "@tanstack/react-query";
import { ChevronDown } from "lucide-react";
import { createContext, useContext, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../../api/client";
import { Ago } from "../../components/Ago";
import { withCode } from "../../components/Code";
import { can } from "../../components/Header";
import type { Album } from "../../components/photos/album";
import { formatTime, useT } from "../../i18n";
import { Sk } from "../../components/Skeleton";
import { hasWay, lastTry, systemWay, wayOf, ways, type Way } from "../../lib/ways";
import { kindsFor } from "../../lib/creds";

// What every tab of the page may need: the device, who is looking, and the page's actions.
export type DeviceCtx = {
  device: S["Device"];
  me: S["Me"];
  operator: boolean;
  // collect starts a collection of this device; collecting is true while one runs.
  collect: () => void;
  collecting: boolean;
  // collectOff is set when the server said it does not collect at all.
  collectOff: boolean;
  // edit opens its form, at a field of it.
  edit: (at?: "host_ip") => void;
  // enableCollect turns collection of this device on, for a device that has it off.
  enableCollect: () => void;
  // Its photos, which the head of the page counts and its first tab shows.
  album: Album;
};
const Ctx = createContext<DeviceCtx | null>(null);
export const DeviceProvider = Ctx.Provider;
export function useDevice(): DeviceCtx {
  const c = useContext(Ctx);
  if (!c) throw new Error("useDevice outside a device page");
  return c;
}

// The queries of a device. Their keys start with "device", so an event about the device fetches
// them again with the device itself.
export function useFacts(id: number, enabled = true) {
  return useQuery({ queryKey: ["device", id, "facts"], queryFn: () => call(api.GET("/devices/{id}/facts", { params: { path: { id } } })), enabled });
}
// useRuns is the last finished run of each way. The BMC is read every few minutes, so the newest
// hundred runs reach back only hours: an SSH that had stopped was not among them any more, and
// why it had stopped was gone from the page.
export function useRuns(id: number) {
  return useQuery({ queryKey: ["device", id, "runs"], queryFn: () => call(api.GET("/devices/{id}/runs", { params: { path: { id }, query: { last: true } } })) });
}

// Section is one part of a tab: its title on the left on a wide screen (side in app.css), above on a narrower one.
// Sections follow each other in one panel, a hairline between them. One that ends in a table
// (in its scroller, or in a fact table's frame around that) ends on the table's last rule, so it
// has 20 px under it: the title's capitals stand about as far from the top, and the words of any
// other last line as far from the foot.
// name is what the address calls it where it is the part that is looked at (components/Jump.tsx).
// unlisted is one that is short and first, which the line of the page's parts need not lead to.
export function Section({ title, extra, children, id, name, unlisted }: { title: ReactNode; extra?: ReactNode; children: ReactNode; id?: string; name?: string; unlisted?: boolean }) {
  return (
    <section
      id={id}
      data-called={name}
      className="group/section border-t border-line px-4 pt-4 pb-4 first:border-t-0 has-[>div:last-child>div:last-child>div:last-child>table:last-child]:pb-5 has-[>div:last-child>div:last-child>table:last-child]:pb-5 sm:px-5 side:grid side:grid-cols-[200px_minmax(0,1fr)] side:gap-6"
    >
      <div className="mb-3 side:mb-0 side:group-has-[[data-filters]]/section:mt-2">
        <h2 data-part={unlisted ? "" : undefined}>{title}</h2>
        {extra && <div className="mt-0.5 text-ink-3">{extra}</div>}
      </div>
      {/* What is first stands on the title's line: a line of words, 2 px lower than a title is, 1 px
          down. A table that comes first starts 20 px down, as far as its last rule is from the foot: its
          head is a band one can see, not only words. So do fields over one, and the title goes down to
          their line. */}
      <div className="min-w-0 side:mt-px side:has-[>[data-filters]:first-child]:mt-1 side:has-[>div:first-child>div:first-child>table]:mt-1 side:has-[>div:first-child>table]:mt-1">{children}</div>
    </section>
  );
}

// Pairs is a list of names and values, in as many columns as the width allows.
export function Pairs({ items, wide }: { items: { key: string; label: ReactNode; value: ReactNode; title?: string }[]; wide?: boolean }) {
  return (
    <dl className={`grid gap-x-8 gap-y-2.5 ${wide ? "md:grid-cols-2 2xl:grid-cols-3" : ""}`}>
      {items.map((it) => (
        // The names' column stops at 180 px: in one wide column a third of it left the value far
        // from its name.
        <div key={it.key} className="grid grid-cols-[minmax(110px,min(32%,180px))_minmax(0,1fr)] items-baseline gap-3">
          {/* A mark beside a name stands at the end of the names' column, under the one of the row before. */}
          <dt className="flex flex-wrap items-baseline justify-between text-ink-3">{it.label}</dt>
          <dd className="min-w-0 break-words" title={it.title}>
            {it.value}
          </dd>
        </div>
      ))}
    </dl>
  );
}

// Outcome is the result of a run as a light and a word. A run refused because the device's
// connection waits for an admin is amber and says so: dcimsum held back on purpose, nothing is
// broken, and what is left to do is to confirm, not to fix.
export function Outcome({ outcome, cls, className = "" }: { outcome: string | null | undefined; cls?: string | null; className?: string }) {
  const { t } = useT();
  const o = outcome === "failed" && cls === "reach_unconfirmed" ? "held" : outcome || "running";
  const dot = o === "ok" ? "dot-ok" : o === "partial" || o === "held" ? "dot-warn" : o === "failed" ? "dot-bad" : "dot-info";
  return (
    <span className={`inline-flex items-center gap-2 ${className}`}>
      <span className={`dot ${dot}`} />
      {t(`collect.outcome.${o}`)}
    </span>
  );
}

// errorText is a failure's class in words; a class without words shows as it is.
export function useErrorText() {
  const { t } = useT();
  return (cls: string) => {
    if (!cls) return "";
    const k = `collect.error.${cls}`;
    const v = t(k);
    return v === k ? cls : v;
  };
}

// The classes of failure that a person fixes on the access pages, not on the device.
const accessClasses = new Set(["auth", "paused", "not_configured", "permission", "host_key_changed", "tls_pin_changed"]);

// useFixLink is where a failure of a way of collecting is put right, as a link, for the people
// who can do it there: a missing credential opens the new rule already aimed at this device (or
// the new credential, when there is none of the kind yet), a changed key the page of keys, a
// refused sign-in the credentials. Only an admin changes those pages; an operator reads them,
// and was sent there to put right what they cannot.
export function useFixLink(cls: string, source: Way, device: number, admin: boolean) {
  const { t } = useT();
  const creds = useQuery({ queryKey: ["credentials"], queryFn: () => call(api.GET("/credentials")), enabled: admin && cls === "not_configured" });
  if (!admin || !accessClasses.has(cls)) return null;
  if (cls === "not_configured") {
    if (!creds.data) return null;
    const any = creds.data.items.some((c) => kindsFor[source].includes(c.kind));
    return any
      ? { to: `/access/rules?new=1&device=${device}&purpose=${source}`, label: t("access.add.rules") }
      : { to: "/access/credentials?new=1", label: t("access.add.credentials") };
  }
  if (cls === "host_key_changed" || cls === "tls_pin_changed") return { to: "/access/keys", label: t("detail.fix.keys") };
  return { to: "/access/credentials", label: t("detail.state.access") };
}

// FixLink is that link after a sentence, or nothing.
export function FixLink(p: { cls: string; source: Way; device: number; admin: boolean }) {
  const fix = useFixLink(p.cls, p.source, p.device, p.admin);
  if (!fix) return null;
  return (
    <>
      {" "}
      <Link to={fix.to} className="whitespace-nowrap text-ink underline decoration-line-2 underline-offset-2 hover:decoration-[var(--ink)]">
        {fix.label}
      </Link>
    </>
  );
}

// Why says why a way of collecting failed, in the page's language, and links to where it is put
// right. The server's own sentence (English, with names in it) is kept under it folded to one
// quiet line, for when the words are not enough. A refusal for a connection that waits for an
// admin says no more than the note over the tabs.
export function Why({ cls, detail, source }: { cls: string; detail?: string | null; source: Way }) {
  const { t } = useT();
  const { device: d, me, operator } = useDevice();
  // A credential given since the try that had none (a rule made after it): the try is told in
  // the past, with when it is tried again, and no new rule is offered. Said as it was, the
  // sentence stood beside the panel's line naming the credential that applies, and the rule it
  // offered lost to the one that already did. The API tells operators which credential applies.
  const creds = useQuery({
    queryKey: ["device-credentials", d.id],
    queryFn: () => call(api.GET("/devices/{id}/credentials", { params: { path: { id: d.id } } })),
    enabled: operator && cls === "not_configured",
  });
  // The one that applies is there and has nothing to sign in with, as after a file was imported, which has no passwords in it.
  const empty = cls === "not_configured" ? /^credential (.+) has no (?:secret|privacy password)$/.exec(detail ?? "")?.[1] : undefined;
  const since = !empty && cls === "not_configured" && !!creds.data?.items.some((c) => c.purpose === source && c.name);
  if (!cls || cls === "reach_unconfirmed") return null;
  if (empty)
    return (
      <span className="text-ink-2">
        {t("collect.why.empty", { name: empty })}
        {can(me, "admin") && (
          <>
            {" "}
            <Link to="/access/credentials" className="whitespace-nowrap text-ink underline decoration-line-2 underline-offset-2 hover:decoration-[var(--ink)]">
              {t("detail.state.access")}
            </Link>
          </>
        )}
      </span>
    );
  const own = t(since ? `collect.why.not_configured.since.${source}` : `collect.why.${cls}.${source}`);
  const sentence = own !== `collect.why.${cls}.${source}` ? own : t(`collect.why.${cls}`);
  const known = sentence !== `collect.why.${cls}`;
  return (
    <span className="flex min-w-0 flex-col gap-0.5">
      {known && (
        <span className="text-ink-2">
          {withCode(sentence)}
          {!since && <FixLink cls={cls} source={source} device={d.id} admin={can(me, "admin")} />}
        </span>
      )}
      {detail && !toldInWords(cls, detail) && <RawLine text={detail} />}
    </span>
  );
}

// toldInWords is whether a failure's detail is dcimsum's own English sentence for what the page
// says in its own words already: the missing credential. A device's own words are always kept.
export const toldInWords = (cls: string, detail: string) => cls === "not_configured" && / has no (SSH|BMC|SNMP) credential:/.test(detail);

// RawLine is a server's sentence folded to two quiet lines, with a sign that it unfolds when there is
// more of it. On one line the reason, which comes last in such a sentence, was the part cut off.
export function RawLine({ text }: { text: string }) {
  const { t } = useT();
  const [open, setOpen] = useState(false);
  const line = useRef<HTMLSpanElement>(null);
  const [cut, setCut] = useState(false);
  useLayoutEffect(() => {
    const el = line.current;
    if (!el || open) return;
    const read = () => setCut(el.scrollHeight > el.clientHeight + 1);
    read();
    const ro = new ResizeObserver(read);
    ro.observe(el);
    // The page's own letters come a moment after the first ones and can run a line longer; folded
    // at two lines, the box keeps its size then, and the mark that opens it never came.
    let here = true;
    void document.fonts?.ready.then(() => here && read());
    return () => {
      here = false;
      ro.disconnect();
    };
  }, [text, open]);
  const words = (
    <span ref={line} className={`min-w-0 [overflow-wrap:anywhere] ${open ? "" : "line-clamp-2"}`}>
      {t("detail.raw")} <span className="mono">{text}</span>
    </span>
  );
  const look = "flex max-w-full items-end gap-1 text-left text-[12px] text-ink-3";
  if (!cut && !open) return <span className={look}>{words}</span>;
  return (
    <button type="button" aria-expanded={open} onClick={() => setOpen(!open)} className={`${look} cursor-pointer hover:text-ink-2`}>
      {words}
      <ChevronDown size={14} className={`mb-[3px] flex-none ${open ? "rotate-180" : ""}`} aria-hidden="true" />
    </button>
  );
}

// Since is a time as "3 h ago", with the clock time on hover.
export function Since({ at, className = "" }: { at: string | null | undefined; className?: string }) {
  const ctx = useT();
  if (!at) return null;
  return (
    <time dateTime={at} title={formatTime(ctx, at, "long")} className={className}>
      <Ago at={at} />
    </time>
  );
}

// lastRun is the newest finished run of a way of collecting.
export function lastRun(runs: S["Run"][] | undefined, source: Way) {
  return runs?.find((r) => wayOf(r.source) === source && r.finished_at);
}

// The state of collection of one source of a device, as the empty state of a tab tells it.
// held is a device whose connection waits for an admin: nothing is sent to it until one confirms.
export type CollectStateKind = "off" | "no_address" | "no_bmc" | "no_snmp" | "held" | "never" | "failed" | "ok";

// noWay is a device with nothing to reach it by, of which nothing was read before either.
export const noWay = (d: S["Device"]) => !ways.some((w) => hasWay(d, w) || lastTry(d.observed, w).at);

export function collectState(d: S["Device"], source: Way | "any"): CollectStateKind {
  // With nothing to reach it by, that comes first: off the schedule too, it was told that
  // collecting by hand would work, under a button that was off for want of an address.
  if (source !== "any" ? !hasWay(d, source) : noWay(d)) return source === "bmc" ? "no_bmc" : source === "snmp" ? "no_snmp" : "no_address";
  if (!d.collect_enabled) return "off";
  if (d.reach_unconfirmed) return "held";
  if (source !== "any") {
    const last = lastTry(d.observed, source);
    if (!last.at) return "never";
    return last.outcome === "failed" ? "failed" : "ok";
  }
  // The operating system, or a switch's own SNMP agent, gives most of what a tab of everything
  // shows: its failure is the reason the tab is empty even when the BMC answered.
  const main = lastTry(d.observed, systemWay(d));
  const bmc = lastTry(d.observed, "bmc");
  if (!main.at && !bmc.at) return "never";
  return (main.at ? main : bmc).outcome === "failed" ? "failed" : "ok";
}

// CollectState is what a tab shows when collection has nothing for it: never collected, not
// collected on the schedule, nothing to reach the device by, waiting for an admin, or the last
// try failed and why. Each says what to do next. Compact is the line over the table of the
// overview, beside the panel of collection that says why each way failed: it gives the state and
// the button, and the panel the reasons.
export function CollectState({ source, runs, compact }: { source: Way | "any"; runs?: S["Run"][]; compact?: boolean }) {
  const { t } = useT();
  const { device: d, me, operator, collectOff, edit, enableCollect } = useDevice();
  const errorText = useErrorText();
  const state = collectState(d, source);
  // Of everything, the way that gives the most, and the BMC when that was never tried.
  const way: Way = source !== "any" ? source : lastTry(d.observed, systemWay(d)).at ? systemWay(d) : lastTry(d.observed, "bmc").at ? "bmc" : systemWay(d);
  const run = lastRun(runs, way);
  const cls = run?.error_class || lastTry(d.observed, way).error;

  let title: ReactNode;
  let body: ReactNode = null;
  let tone = "dot-info";
  const actions: ReactNode[] = [];
  // The button to collect is the one at the page's head, in sight from here: a second one with
  // the same words a hand's width under it made people wonder which was which.
  // The access pages are an admin's to change (useFixLink).
  const accessLink = can(me, "admin") && (
    <Link key="access" to="/access" className="btn">
      {t("detail.state.access")}
    </Link>
  );
  switch (state) {
    case "off":
      // Off is the schedule only: collecting now still works, as the words say.
      title = t("detail.state.off");
      tone = "";
      if (operator)
        actions.push(
          <button key="on" className="btn" onClick={enableCollect}>
            {t("detail.state.turn_on")}
          </button>,
        );
      break;
    case "held":
      // The note over the tabs says who changed the connection and has the button to confirm
      // it; collecting is refused until then, so it is not offered.
      title = t("detail.state.held");
      tone = "dot-warn";
      break;
    case "no_address":
    case "no_bmc":
    case "no_snmp":
      title = t(`detail.state.${state}${source === "any" ? "_any" : ""}`);
      tone = "";
      if (operator)
        actions.push(
          <button key="edit" className="btn" onClick={() => edit("host_ip")}>
            {t("action.edit")}
          </button>,
        );
      break;
    case "never":
      title = t("detail.state.never");
      body = t(`detail.state.never.${source}`);
      actions.push(accessLink);
      break;
    case "failed":
      title = t("detail.state.failed", { reason: errorText(cls) });
      tone = "dot-bad";
      body = run && !compact && (
        <>
          <Why cls={cls} detail={run.error_detail} source={way} />
          <Since at={run.finished_at} className="text-ink-3" />
        </>
      );
      // The reason and the link to put it right are in the words above, or, beside the table,
      // in the panel of collection.
      break;
    default:
      title = t("detail.state.nothing");
  }
  // A server that does not collect at all says so, about itself: the device has nothing wrong,
  // and nothing on the access pages helps.
  if (collectOff && (state === "never" || state === "failed")) {
    title = t("detail.state.server_off");
    body = null;
    tone = "";
    actions.length = 0;
  }
  // Compact is the state inside a section of a tab that has other sections: it lines up with
  // them instead of standing in the middle. In the middle, the capitals stand as far from the
  // top as the buttons (or the last words' baseline) from the foot: 5 px less over the words.
  const acts = actions.some(Boolean);
  return (
    <div className={compact ? `flex flex-col items-start gap-3 ${acts ? "pb-1" : ""}` : `flex flex-col items-center gap-3 px-6 pt-[51px] text-center ${acts ? "pb-14" : "pb-[51px]"}`}>
      {/* As wide as the words, up to a line of 60 characters and never wider than the pane: a
          folded line of the server's words inside is cut at the pane's edge. */}
      <div className="flex max-w-[min(60ch,100%)] items-start gap-2.5 text-left">
        {tone && <span className={`dot ${tone} mt-1.5`} />}
        <div className="min-w-0">
          <div className="font-medium">{title}</div>
          {body && <div className="mt-1 text-ink-2">{body}</div>}
        </div>
      </div>
      {/* Under the words, not under their dot: 8 px of dot and the 10 px gap. */}
      {acts && <div className={`flex flex-wrap gap-2 ${compact ? (tone ? "ml-[18px]" : "") : "justify-center"}`}>{actions}</div>}
    </div>
  );
}

// StaleNote is the line above values that are older than the last try: the newest run failed,
// so what is shown is what an earlier run saw.
export function StaleNote({ source, runs }: { source: Way; runs?: S["Run"][] }) {
  const { t } = useT();
  const errorText = useErrorText();
  const { device: d } = useDevice();
  const last = lastTry(d.observed, source);
  if (last.outcome !== "failed") return null;
  const run = lastRun(runs, source);
  const cls = run?.error_class || last.error;
  return (
    <div className="flex items-start gap-2.5 border-b border-line px-4 py-2.5 sm:px-5">
      <span className={`dot mt-1.5 ${cls === "reach_unconfirmed" ? "dot-warn" : "dot-bad"}`} />
      <span className="min-w-0 flex-1 text-ink-2">
        {t(`detail.stale.${source}`, { reason: errorText(cls) })} <Since at={run?.finished_at ?? last.at} className="text-ink-3" />
      </span>
    </div>
  );
}

export { Dash } from "../../components/Bits";

// RawLines is the output's place while it comes: lines of blocks, as uneven as lines of output,
// 18 px apart as the output's own lines are.
export function RawLines() {
  return (
    <div className="flex flex-col gap-2.5 px-4 py-3 sm:px-5" aria-hidden="true">
      {[62, 48, 80, 36, 70, 54, 88, 42, 66, 30, 74, 58].map((w, i) => (
        <Sk key={i} w={`${w}%`} h={8} />
      ))}
    </div>
  );
}
