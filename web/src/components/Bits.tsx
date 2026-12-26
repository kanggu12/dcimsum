// Small parts shared by the pages: status lights, the page head, the pager, error notes.
import { withCode } from "./Code";
import { Logo } from "./Logo";
import { ChevronLeft, ChevronRight, Power } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState, type MouseEvent, type ReactNode, type RefObject } from "react";
import { Link } from "react-router";
import { ApiError } from "../api/client";
import { formatTime, useT } from "../i18n";
import { useTitled } from "../lib/title";
import { Sk } from "./Skeleton";

// The light each device status shows, like the LED on a front panel.
export function StatusDot({ status }: { status: string }) {
  const { t } = useT();
  return <span className={`dot led-${status}`} title={t(`status.${status}`)} role="img" aria-label={t(`status.${status}`)} />;
}

export function Status({ status }: { status: string }) {
  const { t } = useT();
  return (
    <span className="inline-flex items-center gap-2">
      <StatusDot status={status} />
      {t(`status.${status}`)}
    </span>
  );
}

// PowerMark is whether a machine is on: the sign on its button in green, or the word when it is off,
// which is the one to be noticed. A dot, as it was, looked the same as the light of its health beside
// it. What is not known, or was said by a BMC that has stopped answering, leaves the place empty.
// Beside words that say it already (sign), it is the sign alone, grey when off, and silent to a
// screen reader, which reads the words; size is for words larger than a list's.
export function PowerMark({ state, stale, sign, size = 12 }: { state?: string; stale?: boolean; sign?: boolean; size?: number }) {
  const { t } = useT();
  const on = state === "on";
  if (state === "off" && !stale && !sign) return <span className="flex-none text-[11px] leading-4 font-normal text-ink-2">{t("power.off")}</span>;
  if ((on || state === "off") && !stale)
    return (
      <span
        className={`inline-flex min-w-3 flex-none justify-center ${on ? "text-[var(--ok-dot)]" : "text-ink-3"}`}
        {...(sign ? { "aria-hidden": true } : { role: "img", "aria-label": t(`power.${state}`), title: t(`power.${state}`) })}
      >
        <Power size={size} strokeWidth={2.25} aria-hidden="true" />
      </span>
    );
  return <span className="w-3 flex-none" />;
}

// PageHead is a page's title, a line of facts, and the page's actions on the right.
// live is what goes on by itself (Pulse.tsx), beside the title where there is room for it.
export function PageHead({ title, facts, actions, live }: { title: ReactNode; facts?: ReactNode; actions?: ReactNode; live?: ReactNode }) {
  const row = useRef<HTMLDivElement>(null);
  const under = useUnder(row, !!actions);
  const head = useTitled<HTMLHeadingElement>();
  return (
    <div className="pt-[21px] pb-4">
      {/* 21 px over the row: the title's capitals then stand as far under the bar as the first
          pane stands under their foot (26 px each). */}
      {/* The title and the actions on one row, their middles on one line; the title takes the
          room left by the actions, but never less than 240 px. The facts under both; on a narrow
          screen, or where the actions take the title's room, they follow the title, which they belong to, and the
          actions come last. */}
      <div ref={row} className="flex flex-wrap items-center gap-x-6">
        <h1 ref={head} className="min-h-[30px] min-w-0 flex-[1_1_240px] content-center">{title}</h1>
        {live && <div className="hidden flex-none md:block">{live}</div>}
        {actions && <div data-actions className={`order-3 mt-3 flex basis-full flex-wrap items-center gap-3 ${under ? "" : "md:order-none md:mt-0 md:basis-auto"}`}>{actions}</div>}
        {facts && <div className="order-2 mt-1 flex basis-full flex-wrap items-center gap-x-4 gap-y-1 text-ink-2">{facts}</div>}
      </div>
    </div>
  );
}

// useUnder is whether the actions of a head have to stand under its facts: beside the title they would leave it too little
// to be read in. Put where they broke by themselves, they stood between the title and the facts.
function useUnder(row: RefObject<HTMLElement | null>, some: boolean): boolean {
  const [under, setUnder] = useState(false);
  useLayoutEffect(() => {
    const box = row.current;
    const actions = box?.querySelector<HTMLElement>(":scope > [data-actions]");
    const h1 = box?.querySelector("h1");
    if (!box || !actions || !h1) return;
    const read = () => {
      const buttons = [...actions.children].map((c) => c.getBoundingClientRect().width).filter((w) => w > 0);
      const wide = buttons.reduce((a, w) => a + w + 12, -12);
      // The title as long as it is, of which a name that is cut says only a part.
      // Of its words and signs, and not of the boxes around them, which are as wide as their line.
      const [from, to] = [h1.getBoundingClientRect().left, inkEnd(h1)];
      const cut = [...h1.querySelectorAll<HTMLElement>("*")].reduce((a, e) => Math.max(a, getComputedStyle(e).textOverflow === "ellipsis" ? e.scrollWidth - e.clientWidth : 0), 0);
      const title = Math.min(MOST_TITLE, Math.max(240, to - from + cut));
      setUnder(box.clientWidth < wide + 24 + title);
    };
    read();
    const ro = new ResizeObserver(read);
    // Words that come later make either of them wider.
    [box, h1, actions].forEach((e) => ro.observe(e));
    return () => ro.disconnect();
  }, [row, some]);
  return under;
}
// inkEnd is where the last word or sign of a heading ends at the right.
function inkEnd(head: Element): number {
  let end = 0;
  const words = document.createRange();
  const walk = (at: Node) => {
    if (at.nodeType === Node.TEXT_NODE) words.selectNodeContents(at);
    else if (at instanceof Element && !at.childNodes.length) words.selectNode(at);
    else return at.childNodes.forEach(walk);
    end = Math.max(end, words.getBoundingClientRect().right);
  };
  walk(head);
  return end;
}
// A longer name than this is cut beside the actions too.
const MOST_TITLE = 420;

// Moment is a time in a cell that may break its lines: between the day and the hour, and nowhere else.
export function Moment({ at, long }: { at: string; long?: boolean }) {
  const said = formatTime(useT(), at, long ? "long" : "short");
  const cut = said.lastIndexOf(" ");
  return (
    <>
      <span className="whitespace-nowrap">{said.slice(0, cut)}</span> <span className="whitespace-nowrap">{said.slice(cut + 1)}</span>
    </>
  );
}

// Under is the title of a page that stands under another: the way back to that one, then what this one is of; while that is
// on its way (waiting) a block stands in its place, and where there is none the way back stands alone.
export function Under({ to, of, waiting, children }: { to: string; of: string; waiting?: boolean; children?: ReactNode }) {
  return (
    <span className="[overflow-wrap:anywhere]">
      <Link to={to} data-up="" className="font-normal text-ink-3 hover:text-ink">
        {of}
      </Link>
      {/* Not a slash: a network's own name ends in one ("/24"). */}
      {(waiting || children) && <ChevronRight size={16} className="relative -top-px mx-2 inline-block align-middle text-ink-3" aria-hidden="true" />}
      {waiting ? <Sk w={160} h={20} className="inline-block! align-middle" /> : children}
    </span>
  );
}

// Name is what a row of a list is of: whole while the table has the room, and cut before it pushes the columns beside it
// out of the pane, with all of it in its title. On a phone it goes on once under itself. beside is what stands by it and is
// never cut, as its tags.
export function Name({ children, title, beside, className = "" }: { children: ReactNode; title?: string; beside?: ReactNode; className?: string }) {
  return (
    <span className="name">
      <span className={`name-of ${className}`} title={title}>
        {children}
      </span>
      {beside && <span className="name-by">{beside}</span>}
    </span>
  );
}

// Pager is "13-24 of 181" and the previous and next buttons around "2 / 16", in one group.
export function Pager({ offset, limit, total, onChange }: { offset: number; limit: number; total: number; onChange: (offset: number) => void }) {
  const { t } = useT();
  const page = Math.floor(offset / limit) + 1;
  const pages = Math.ceil(total / limit);
  const buttons = useRef<HTMLDivElement>(null);
  // At the first and the last page the button that led there is off, and a button that is off lets go of the keyboard: the
  // other one has it then, and the next key was one of the whole page.
  const held = useRef(false);
  const turn = (e: MouseEvent<HTMLButtonElement>, to: number) => {
    held.current = document.activeElement === e.currentTarget;
    onChange(to);
  };
  useLayoutEffect(() => {
    if (!held.current) return;
    held.current = false;
    const [prev, next] = [...(buttons.current?.querySelectorAll("button") ?? [])];
    const gone = document.activeElement;
    if (gone === document.body || gone === prev || gone === next) (next?.disabled ? prev : prev?.disabled ? next : undefined)?.focus({ preventScroll: true });
  }, [page]);
  if (total <= limit) return null;
  return (
    <div className="flex items-center gap-3 text-ink-2">
      <span>{t("pager.range", { from: offset + 1, to: Math.min(total, offset + limit), total })}</span>
      <div ref={buttons} className="flex items-center">
        <button className="btn btn-sm btn-icon" disabled={page <= 1} onClick={(e) => turn(e, offset - limit)} aria-label={t("pager.prev")} title={t("pager.prev")}>
          <ChevronLeft size={14} />
        </button>
        <span className="mono px-2" title={t("pager.page", { page, pages })}>
          {page} / {pages}
        </span>
        <button className="btn btn-sm btn-icon" disabled={page >= pages} onClick={(e) => turn(e, offset + limit)} aria-label={t("pager.next")} title={t("pager.next")}>
          <ChevronRight size={14} />
        </button>
      </div>
    </div>
  );
}

// useInSight is the ref of an answer that comes under what asked for it, which may be past the edge of what scrolls:
// it is brought into sight once, when it comes.
export function useInSight<T extends HTMLElement>(answer: unknown) {
  const ref = useRef<T>(null);
  useEffect(() => {
    if (answer) ref.current?.scrollIntoView({ block: "nearest" });
  }, [answer]);
  return ref;
}

// problemText is what to tell a person about an error: the page's own words for its code,
// with what is in the way when the server named it.
export function useProblemText() {
  const { t } = useT();
  return (err: unknown): string => {
    if (!(err instanceof ApiError)) return t("error.internal");
    const key = `error.${err.code}`;
    const text = t(key, err.problem.server);
    // A code without words of its own falls back to the server's English detail.
    return text === key ? err.problem.detail || t("error.internal") : text;
  };
}

// lost is whether a thing cannot be shown for its error: nothing of it has come yet, or the
// answer says it is gone or no longer this person's to see. An answer that fails for another
// reason while the thing is on the page leaves what is there.
export const lost = (q: { data?: unknown; error: unknown }): boolean =>
  !!q.error && (q.data === undefined || (q.error instanceof ApiError && (q.error.status === 404 || q.error.status === 403)));

// ErrorNote shows an error where the thing would have been, with a way to try again.
// bare is for one that stands in a pane already, whose edge it needs none beside.
export function ErrorNote({ error, retry, bare }: { error: unknown; retry?: () => void; bare?: boolean }) {
  const { t } = useT();
  const text = useProblemText()(error);
  const blockers = error instanceof ApiError ? error.problem.blockers : undefined;
  // The button goes under the words, where it is at any width and length of message; the
  // box's padding is then one on all sides, counted from the words' capitals at the top and the
  // button (or the words' baseline) at the foot.
  return (
    <div className={`flex items-start gap-3 px-4 pt-3 ${bare ? "sm:px-5" : "rounded-[var(--r-md)] border border-line bg-panel"} ${retry ? (bare ? "pb-5" : "pb-4") : "pb-2.5"}`}>
      {/* Something gone is not a failure: grey for "not there", red for the rest. */}
      <span className={`dot mt-1.5 ${error instanceof ApiError && error.status === 404 ? "" : "dot-bad"}`} />
      <div className="min-w-0 flex-1">
        <div>{withCode(text)}</div>
        {blockers && blockers.length > 0 && <Blockers blockers={blockers} />}
        {retry && (
          <button className="btn btn-sm mt-3" onClick={retry}>
            {t("action.retry")}
          </button>
        )}
      </div>
    </div>
  );
}

// Blockers lists what is in the way, each a link to it.
export function Blockers({ blockers }: { blockers: { entity: string; id: number; name: string; by?: string; unseen?: boolean }[] }) {
  const { t } = useT();
  const href = (b: { entity: string; id: number }) => entityHref(b.entity, b.id);
  return (
    <div className="mt-1 text-ink-2">
      {t("error.in_use.blockers")}{" "}
      {blockers.map((b, i) => {
        const h = href(b);
        // The path that was made with a gateway has the name of that.
        const name = b.entity === "access_path" ? t("devices.by_path", { name: b.name }) : b.name;
        return (
          // One that is not saved yet (another of the same batch) has no id, only its name.
          <span key={`${b.entity}${b.id || b.name || i}`}>
            {i > 0 && ", "}
            {/* One in a place that who is signed in does not see is there, and no more is said of it. */}
            {b.unseen ? (
              t("teams.other.thing")
            ) : h ? (
              <Link className="underline decoration-line-2 underline-offset-2 hover:decoration-[var(--ink)]" to={h}>
                {name}
              </Link>
            ) : (
              name
            )}
            {/* Whose the units are, of a reservation. */}
            {b.by && ` (${b.by})`}
          </span>
        );
      })}
    </div>
  );
}

// entityHref is the page of a thing the server named (in the way of a change, or in the audit
// log), or nothing for a kind of thing without a page of its own.
export function entityHref(entity: string, id: number | null | undefined): string | undefined {
  if (!id) return undefined;
  switch (entity) {
    case "device":
      return `/devices/${id}`;
    case "rack":
      return `/racks/${id}`;
    case "cluster":
      // Its nodes, under the line with the cluster itself.
      return `/clusters?cluster=${id}`;
    case "room":
      return `/plan/${id}`;
    case "team":
      return `/teams/${id}`;
    case "rack_check":
      return `/checks/${id}`;
    case "rack_reservation":
      return `/racks/reserved?reservation=${id}`;
    case "work_order":
      return `/work/${id}`;
    case "photo":
      return `/photos?photo=${id}`;
    case "prefix":
      return `/ip/${id}`;
    case "cable":
      // The list of that one cable, where an operator can open it and a viewer read it.
      return `/cables?cable=${id}`;
    case "credential":
      return "/access/credentials";
    case "secret_store":
      return "/access/stores";
    case "snmp_definition":
      return "/access/snmp";
    case "credential_rule":
      return "/access/rules";
    case "access_path":
      return "/access/paths";
    case "gateway":
      return "/access/gateways";
    case "host_key":
    case "tls_pin":
      return "/access/keys";
    case "user":
      return "/users";
    case "identity_provider":
    case "saml_key":
      return "/users/providers";
    case "settings":
      return "/settings";
    case "job":
      return `/jobs/${id}`;
    case "scan":
      return "/devices/find";
    case "alert_channel":
      return "/alerts";
    case "issue":
      return `/issues?id=${id}`;
    case "netbox":
    case "opendcim":
      return "/import";
  }
  return undefined;
}

// ProblemLine is an error said in one line, for inside something that already has a frame (a
// dialog, a sheet), where a framed note would be a box in a box.
// ServerWords is the server's own sentence under the page's words for it, closed until asked for.
// It is English whatever the page's language, and says the same again with what only it has (what
// NetBox answered, where in NetBox a thing is): shown open, every error was said twice, half of it
// in another language.
export function ServerWords({ text }: { text: string }) {
  const { t } = useT();
  return (
    <details className="mt-1 text-xs">
      <summary className="w-fit cursor-pointer text-ink-3 hover:text-ink-2">{t("problem.server_words")}</summary>
      <p className="mono mt-1 break-words text-ink-3">{text}</p>
    </details>
  );
}

export function ProblemLine({ error }: { error: unknown }) {
  const text = useProblemText()(error);
  const blockers = error instanceof ApiError ? error.problem.blockers : undefined;
  return (
    <div role="alert" className="flex items-start gap-2.5">
      <span className="dot dot-bad mt-1.5" />
      <div className="min-w-0 flex-1 text-ink">
        {withCode(text)}
        {blockers && blockers.length > 0 && <Blockers blockers={blockers} />}
      </div>
    </div>
  );
}

// Empty is what a list shows with nothing in it: what to do next, not a lesson.
// Set in the middle: the words' capitals as far from the top as the foot of what is lowest
// (the button, or the words' baseline) is from the bottom. A line of words has 5 px over its
// capitals, so the top is 5 px less.
export function Empty({ title, action }: { title: ReactNode; action?: ReactNode }) {
  return (
    // The mark's box is its top edge; the words' or the button's foot the bottom: 64 px each.
    <div className={`arrive flex flex-col items-center gap-3 px-6 pt-16 text-center ${action ? "pb-16" : "pb-[59px]"}`}>
      {/* An empty steamer: nothing in it yet. */}
      <span className="opacity-60">
        <Logo size={40} />
      </span>
      <div className="text-ink-2">{title}</div>
      {action}
    </div>
  );
}

// Bar is a share of a whole, drawn; the number is written beside it. data-drawing marks it as a
// picture whose parts stand where the numbers put them (the layout checks leave it out).
export function Bar({ parts, total }: { parts: { value: number; className: string; label: string }[]; total: number }) {
  return (
    <div data-drawing className="flex h-2 w-full overflow-hidden rounded-xs bg-[var(--hover)]">
      {parts.map((p) =>
        p.value > 0 ? (
          <div
            key={p.label}
            title={`${p.label}: ${p.value}`}
            className={`${p.className} in-grow h-full`}
            style={{ width: `${(100 * p.value) / Math.max(1, total)}%` }}
          />
        ) : null,
      )}
    </div>
  );
}

// Level is the part of a capacity taken, inside a track: ice blue, as every measure, and golden
// yellow only for the part past 90 %, so that a nearly full rack reads as nearly full and not as
// an alarm (the whole bar in yellow made the warning colour outweigh the brand on the overview).
export function Level({ pct }: { pct: number }) {
  const ok = Math.min(pct, 90);
  return (
    <span className="in-grow flex h-full w-full">
      <span className="block h-full flex-none bg-[var(--room)]" style={{ width: `${ok}%` }} />
      {pct > 90 && <span className="block h-full flex-none bg-[var(--warn-dot)]" style={{ width: `${pct - 90}%` }} />}
    </span>
  );
}
