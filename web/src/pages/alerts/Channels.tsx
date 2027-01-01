// The channels: where each sends, what it tells of and how its last message went. A row opens
// the channel; the button in it sends a test.
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Plus, Send } from "lucide-react";
import { useState } from "react";
import { api, call, type S } from "../../api/client";
import { Ago } from "../../components/Ago";
import { Empty, ErrorNote, useProblemText } from "../../components/Bits";
import { useToast } from "../../components/Layer";
import { ListBox } from "../../components/ListBox";
import { SkeletonRows, useArrive } from "../../components/Skeleton";
import { formatTime, useT } from "../../i18n";
import type { ListQ } from "../access/Credentials";
import { ChannelForm, ChannelView, usePlaces } from "./ChannelForm";
import { opensTickets, type Kind } from "./form";
import { tellsText, toText, whyText, refusedText } from "./words";
import { Sign } from "../../components/Signs";

// useTest sends a test message and says how it went, as nobody should have to look for it.
export function useTest() {
  const { t } = useT();
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  return useMutation({
    mutationFn: (c: { id: number; name: string; kind: string }) => call(api.POST("/alert-channels/{id}/test", { params: { path: { id: c.id } } })),
    onSuccess: (s, c) => (s.state === "sent" ? toast(t(opensTickets(c.kind as Kind) ? "alerts.test.opened" : "alerts.test.ok", { name: c.name })) : toast(t("alerts.test.bad", { name: c.name, why: whyText(t, s) }), "bad")),
    onError: (e) => toast(problem(e), "bad"),
    onSettled: () => {
      for (const k of ["alert-channels", "alert-sends"]) qc.invalidateQueries({ queryKey: [k] });
    },
  });
}

export function Channels({ list, adding, onAdd, onAdded, admin }: { list: ListQ<S["AlertChannel"]>; adding: boolean; onAdd: () => void; onAdded: () => void; admin: boolean }) {
  const ctx = useT();
  const { t } = ctx;
  const [editing, setEditing] = useState<S["AlertChannel"] | null>(null);
  const test = useTest();
  const arrive = useArrive(!!list.data);
  const items = list.data?.items ?? [];
  const { names } = usePlaces();
  if (list.error && !list.data) return <ErrorNote error={list.error} retry={() => list.refetch()} />;
  return (
    <>
      <div className="panel overflow-clip">
        <ListBox>
          <table className="table">
            <thead>
              <tr>
                <th>{t("alerts.col.name")}</th>
                <th className="hidden sm:table-cell">{t("alerts.col.kind")}</th>
                <th className="hidden xl:table-cell">{t("alerts.col.to")}</th>
                <th className="hidden md:table-cell">{t("alerts.col.tells")}</th>
                <th className="hidden sm:table-cell">{t("alerts.col.last")}</th>
                <th />
              </tr>
            </thead>
            <tbody className={arrive}>
              {!list.data && <SkeletonRows rows={3} cols={["", "hidden sm:table-cell", "hidden xl:table-cell", "hidden md:table-cell", "hidden sm:table-cell", ""]} />}
              {items.map((c) => (
                <tr key={c.id} data-call={c.enabled && c.last_error ? "bad" : undefined} className="cursor-default" onClick={() => setEditing(c)} tabIndex={0} onKeyDown={(e) => e.key === "Enter" && e.target === e.currentTarget && setEditing(c)}>
                  <td className="max-sm:py-2">
                    <span className="flex items-center gap-2">
                      <span className={`font-medium ${c.enabled ? "" : "text-ink-2"}`}>{c.name}</span>
                      {/* A phone has no room for the column that says it in words. */}
                      {c.last_error ? (
                        <span className="dot dot-bad sm:hidden" role="img" aria-label={whyText(t, { error: c.last_error })} />
                      ) : (
                        (c.read_error || c.refused.length > 0) && <span className="dot dot-warn sm:hidden" role="img" aria-label={c.read_error ? t("alerts.read_failed", { why: whyText(t, { error: c.read_error }) }) : refusedText(t, c)} />
                      )}
                      {!c.enabled && <span className="tag">{t("alerts.off")}</span>}
                      {c.waiting > 0 && <span className="tag">{t("alerts.waiting", { n: c.waiting })}</span>}
                    </span>
                    <span className="block text-xs text-ink-3 sm:hidden">{t(`alerts.kind.${c.kind}`)}</span>
                  </td>
                  <td className="hidden text-ink-2 sm:table-cell">
                    <span className="inline-flex items-center gap-2.5">
                      <Sign of="channel" kind={c.kind} />
                      {t(`alerts.kind.${c.kind}`)}
                    </span>
                  </td>
                  <td className="mono hidden max-w-[290px] truncate xl:table-cell" title={toText(c)}>
                    {toText(c)}
                  </td>
                  <td className="hidden max-w-[150px] truncate text-ink-2 md:table-cell lg:max-w-[230px] min-[1440px]:max-w-[340px] min-[1680px]:max-w-[520px]" title={tellsText(t, c, names, items)}>
                    {tellsText(t, c, names, items)}
                  </td>
                  {/* Cut on a tablet before it pushes the button out of the pane. */}
                  <td className="hidden sm:table-cell max-lg:max-w-[190px]">
                    {c.last_error ? (
                      <span className="flex items-center gap-2 text-bad" title={[whyText(t, { error: c.last_error }), c.last_detail].filter(Boolean).join("\n")}>
                        <span className="dot dot-bad flex-none" />
                        <span className="min-w-0 truncate">{whyText(t, { error: c.last_error })}</span>
                      </span>
                    ) : c.read_error ? (
                      // It still sends: what became of its tickets is not known.
                      <span className="flex items-center gap-2" title={[t("alerts.read_failed", { why: whyText(t, { error: c.read_error }) }), c.read_detail].filter(Boolean).join("\n")}>
                        <span className="dot dot-warn flex-none" />
                        <span className="min-w-0 truncate">{t("alerts.read_failed", { why: whyText(t, { error: c.read_error }) })}</span>
                      </span>
                    ) : c.refused.length > 0 ? (
                      // One ticket is no failure of the channel: the others get what there is to say.
                      <span className="flex items-center gap-2" title={c.refused.map((r) => [r.key, r.detail].filter(Boolean).join(": ")).join("\n")}>
                        <span className="dot dot-warn flex-none" />
                        <span className="min-w-0 truncate">{refusedText(t, c)}</span>
                      </span>
                    ) : c.last_sent_at ? (
                      <span className="text-ink-2" title={formatTime(ctx, c.last_sent_at, "long")}>
                        <Ago at={c.last_sent_at} />
                      </span>
                    ) : (
                      <span className="text-ink-3">{t("alerts.never")}</span>
                    )}
                  </td>
                  <td className="text-right">
                    {admin && <button
                      // The two words are of different lengths, and the buttons stand under each other.
                      className="btn btn-sm btn-icon-phone lg:min-w-[102px]"
                      aria-label={t(opensTickets(c.kind as Kind) ? "alerts.test.list_ticket" : "alerts.test")}
                      disabled={test.isPending}
                      onClick={(e) => {
                        e.stopPropagation();
                        test.mutate(c);
                      }}
                    >
                      {/* On a phone and a tablet the mark alone: with the words the button was past the edge. */}
                      <Send size={14} /> <span className="max-lg:hidden">{t(opensTickets(c.kind as Kind) ? "alerts.test.list_ticket" : "alerts.test")}</span>
                    </button>}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {list.data && items.length === 0 && (
            <Empty
              of="message"
              title={t("alerts.none")}
              action={
                admin && <button className="btn btn-primary" onClick={onAdd}>
                  <Plus size={14} /> {t("alerts.add")}
                </button>
              }
            />
          )}
        </ListBox>
      </div>
      {editing && !admin && <ChannelView channel={editing} onClose={() => setEditing(null)} />}
      {admin && (adding || editing) && (
        <ChannelForm
          channel={editing ?? undefined}
          onClose={() => {
            setEditing(null);
            onAdded();
          }}
        />
      )}
    </>
  );
}
