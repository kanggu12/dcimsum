// The tickets of an issue or of a work order: each by its key, which opens it where it is, and its state there. The
// names of keys and states come from that system and are shown as text.
import { ExternalLink } from "lucide-react";
import type { S } from "../api/client";
import { ago, useT } from "../i18n";

export type Ticket = S["Ticket"];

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

export function TicketLink({ ticket: k, short }: { ticket: Ticket; short?: boolean }) {
  const ctx = useT();
  const { t } = ctx;
  const read = k.checked_at ? t("ticket.read", { channel: k.channel, ago: ago(ctx, k.checked_at) }) : t("ticket.unread", { channel: k.channel });
  // One that is still to be opened has no key: what it waits for is in the log of its channel.
  if (!k.key)
    return (
      <span className="text-ink-3" title={k.channel}>
        {t("ticket.waiting")}
      </span>
    );
  const state = k.gone ? t("ticket.gone") : k.state;
  return (
    <span className="inline-flex min-w-0 items-baseline gap-1.5" title={[short && state, read].filter(Boolean).join("\n")}>
      <a href={k.url} target="_blank" rel="noreferrer noopener" className="mono inline-flex flex-none items-center gap-1 hover:underline" aria-label={t("ticket.opens", { key: k.key })}>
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
  if (w.ticket) return <TicketLink ticket={w.ticket} />;
  if (!w.ticket_url) return null;
  const key = keyIn(w.ticket_url);
  return (
    <a href={w.ticket_url} target="_blank" rel="noreferrer noopener" className="inline-flex items-center gap-1 hover:underline" aria-label={key && t("ticket.opens", { key })}>
      <span className={key && "mono"}>{key ?? t("work.ticket")}</span>
      <ExternalLink size={12} className="text-ink-3" aria-hidden="true" />
    </a>
  );
}
