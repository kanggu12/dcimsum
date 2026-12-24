// The tickets of an issue or of a work order: each by its key, which opens it where it is, and its state there. The
// names of keys and states come from that system and are shown as text.
import { ExternalLink, Ticket as TicketIcon } from "lucide-react";
import type { MouseEvent } from "react";
import type { S } from "../api/client";
import { ago, useT } from "../i18n";
import { useToast } from "./Layer";

export type Ticket = S["Ticket"];

// useLeads is what a link to a ticket does when it is pressed. The demo's tickets are at an address that nobody has, and
// it says so instead of opening a page that is not there.
function useLeads() {
  const { t } = useT();
  const toast = useToast();
  return (e: MouseEvent<HTMLAnchorElement>) => {
    if (!("dcimsumDemo" in window) || !/(^|\.)example(\.com|\.net|\.org)?$/i.test(e.currentTarget.hostname)) return;
    e.preventDefault();
    toast(t("error.demo"));
  };
}

// Tickets stands beside an issue, outside of what else its row leads to. short is the key alone, with its state in the
// hint, where a line has no room for more.
export function Tickets({ list, short, className = "" }: { list?: Ticket[]; short?: boolean; className?: string }) {
  if (!list?.length) return null;
  return (
    <span className={`inline-flex min-w-0 flex-wrap items-baseline gap-x-3 gap-y-1 ${className}`}>
      {list.map((k) => (
        <TicketLink key={k.id} ticket={k} short={short} />
      ))}
    </span>
  );
}

// hintOf is what the hint of a ticket says: its state, and which channel read it when. One whose channel goes to
// another server by now, or is deleted, is read no more.
function hintOf(ctx: ReturnType<typeof useT>, k: Ticket, more: (string | false | undefined)[]) {
  const { t } = ctx;
  const read = !k.channel_id ? t("ticket.left") : k.checked_at ? t("ticket.read", { channel: k.channel, ago: ago(ctx, k.checked_at) }) : t("ticket.unread", { channel: k.channel });
  return [...more, read].filter(Boolean).join("\n");
}

// TicketMark is a ticket where the line belongs to its issue: a mark that leads to it, with its key in the hint, and the
// key beside it on a window that has room for both, unless tight says that something else took it.
export function TicketMark({ ticket: k, tight }: { ticket: Ticket; tight?: boolean }) {
  const ctx = useT();
  const leads = useLeads();
  if (!k.key) return null;
  return (
    <a href={k.url} target="_blank" rel="noreferrer noopener" onClick={leads} className="group/t -my-1 inline-flex flex-none items-center gap-1 self-center py-1 text-ink-3 hover:text-ink" aria-label={ctx.t("ticket.opens", { key: k.key })} title={hintOf(ctx, k, [[k.key, k.gone ? ctx.t("ticket.gone") : k.state].filter(Boolean).join(" ")])}>
      <TicketIcon size={14} aria-hidden="true" />
      {!tight && <span className="mono hidden text-ink group-hover/t:underline min-[1900px]:inline">{k.key}</span>}
    </a>
  );
}

export function TicketLink({ ticket: k, short }: { ticket: Ticket; short?: boolean }) {
  const ctx = useT();
  const { t } = ctx;
  const leads = useLeads();
  // One that is still to be opened has no key: what it waits for is in the log of its channel.
  if (!k.key)
    return (
      <span className="text-ink-3" title={k.channel}>
        {t("ticket.waiting")}
      </span>
    );
  const state = k.gone ? t("ticket.gone") : k.state;
  return (
    <span className="inline-flex min-w-0 items-baseline gap-1.5" title={hintOf(ctx, k, [short && state])}>
      <a href={k.url} target="_blank" rel="noreferrer noopener" onClick={leads} className="mono inline-flex flex-none items-center gap-1 hover:underline" aria-label={t("ticket.opens", { key: k.key })}>
        {k.key}
        <ExternalLink size={12} className="text-ink-3" aria-hidden="true" />
      </a>
      {!short && state && <span className="min-w-0 truncate text-ink-2">{state}</span>}
    </span>
  );
}

// keyIn is the key at the end of a ticket's address, where one is.
export const keyIn = (address: string) => /\/([A-Z][A-Z0-9_]*-\d+|[A-Z]{2,10}\d{4,})\/?(?:[?#]|$)/.exec(address)?.[1];

// WorkTicket is the ticket of a work order: that of an alert channel's system with its state, any other as a link.
export function WorkTicket({ of: w }: { of: Pick<S["WorkOrder"], "ticket" | "ticket_url"> }) {
  const { t } = useT();
  const leads = useLeads();
  if (w.ticket) return <TicketLink ticket={w.ticket} />;
  if (!w.ticket_url) return null;
  const key = keyIn(w.ticket_url);
  return (
    <a href={w.ticket_url} target="_blank" rel="noreferrer noopener" onClick={leads} className="inline-flex items-center gap-1 hover:underline" aria-label={key && t("ticket.opens", { key })}>
      <span className={key && "mono"}>{key ?? t("work.ticket")}</span>
      <ExternalLink size={12} className="text-ink-3" aria-hidden="true" />
    </a>
  );
}
