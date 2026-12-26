// When spare parts were taken out and put back: how many, by whom, into which device and why. Of one
// part, at the foot of its sheet, and of one device, in its history. The server reads them from the
// audit log, where the note and the device could only be seen by opening the entry.
import { useInfiniteQuery } from "@tanstack/react-query";
import { ArrowLeft, ArrowRight } from "lucide-react";
import { Link } from "react-router";
import { By } from "./By";
import { api, call, type S } from "../api/client";
import { formatTime, useT } from "../i18n";
import { olderThan, shownOf } from "../lib/pages";
import { FormSection } from "./EditSheet";
import { MoreRow } from "./Pager";

type Move = S["SpareMoved"];

// useSpareMoves is the moves of a part or of a device, a page at a time. Its key begins as the lists of
// parts do, so that a part taken out by someone else shows here as it does there.
export function useSpareMoves(of: { spare?: number; device?: number }, page: number) {
  const q = useInfiniteQuery({
    queryKey: ["spares", "moves", of],
    // One more than a page shows, to know whether there is an older page (lib/pages.ts).
    queryFn: ({ pageParam }) => call(api.GET("/spares/moves", { params: { query: { ...of, before: pageParam || undefined, limit: page + 1 } } })),
    initialPageParam: 0,
    getNextPageParam: (last) => olderThan(last.items, page),
  });
  return { items: q.data?.pages.flatMap((p) => shownOf(p.items, page)) ?? [], more: q.hasNextPage, loading: q.isFetchingNextPage, next: () => void q.fetchNextPage() };
}

// useMoveWords says what was done, as the buttons of the page call it.
export function useMoveWords() {
  const { t } = useT();
  return (m: Move) => t(m.way === "take" ? "spares.move.take" : "spares.move.put", { n: m.count });
}

// Older asks for the page before.
export function Older({ moves }: { moves: { more: boolean; loading: boolean; next: () => void } }) {
  const { t } = useT();
  if (!moves.more) return null;
  return (
    <MoreRow className="more-row-section" busy={moves.loading} onClick={moves.next}>
      {t("detail.history.older")}
    </MoreRow>
  );
}

// SpareMoves is the history of one part, in its sheet: nothing for a part nobody touched yet.
export function SpareMoves({ spare }: { spare: number }) {
  const ctx = useT();
  const { t } = ctx;
  const moves = useSpareMoves({ spare }, 8);
  const words = useMoveWords();
  if (moves.items.length === 0) return null;
  return (
    <FormSection title={t("spares.moves")}>
      <div className="col-span-2">
        <ul className="border-t border-line">
          {moves.items.map((m) => (
            <li key={m.id} className="border-b border-line py-2">
              <div className="flex items-baseline gap-3">
                <span className="min-w-0 flex-1 break-words">
                  {words(m)}
                  {m.device_name && (
                    <>
                      {m.way === "take" ? <ArrowRight size={12} className="mx-1.5 inline text-ink-3" aria-label={t("spares.move.into")} /> : <ArrowLeft size={12} className="mx-1.5 inline text-ink-3" aria-label={t("spares.move.from")} />}
                      {m.device_id ? (
                        <Link to={`/devices/${m.device_id}`} className="font-medium hover:underline">
                          {m.device_name}
                        </Link>
                      ) : (
                        m.device_name
                      )}
                    </>
                  )}
                </span>
                <span className="flex-none text-ink-2 tabular-nums">{t("spares.move.left", { n: m.quantity })}</span>
              </div>
              <div className="flex flex-wrap gap-x-3 text-xs break-words text-ink-3">
                <span className="tabular-nums">{formatTime(ctx, m.at, "long")}</span>
                <By of={m.actor} />
                {m.note && <span className="text-ink-2">{m.note}</span>}
              </div>
            </li>
          ))}
        </ul>
        <Older moves={moves} />
      </div>
    </FormSection>
  );
}
