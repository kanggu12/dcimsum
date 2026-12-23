// Who else has this room's plan open, and whether they edit it: told beside the room's name, as
// two people who draw the same hall at once find out at the save otherwise.
import { useQuery } from "@tanstack/react-query";
import { Eye, Pencil } from "lucide-react";
import { useEffect } from "react";
import { api, call, type S } from "../../api/client";
import { Drop } from "../../components/Drop";
import { useT } from "../../i18n";

// This page's name for itself. Not randomUUID, which a browser has only over HTTPS.
const tab = [...crypto.getRandomValues(new Uint8Array(12))].map((b) => b.toString(16).padStart(2, "0")).join("");

// How often the page says that it is open; the server forgets it 90 seconds after the last time.
const EVERY = 30_000;

// useHere says that this page has the room open, and gives who else does. The answer to the one
// is the other; news in between comes as an event, which asks again.
function useHere(roomId: number, editing: boolean): S["Present"][] {
  const q = useQuery({
    queryKey: ["presence", roomId, editing],
    queryFn: () => call(api.PUT("/rooms/{id}/presence", { params: { path: { id: roomId } }, body: { tab, editing } })),
    refetchInterval: EVERY,
    // A plan being edited is so also while another tab is looked at.
    refetchIntervalInBackground: editing,
    // Coming and going is said each time, however lately it was asked.
    staleTime: 0,
    gcTime: 0,
    retry: false,
    placeholderData: (was, of) => (of?.queryKey[1] === roomId ? was : undefined),
  });
  useEffect(() => {
    // Told to fetch itself: Firefox leaves keepalive out of a Request, and a page that was closed or read
    // again there stayed on the plan until the server forgot it.
    const last = (r: Request) => fetch(r, { keepalive: true });
    const leave = () => void api.DELETE("/rooms/{id}/presence", { params: { path: { id: roomId }, query: { tab } }, fetch: last }).catch(() => {});
    window.addEventListener("pagehide", leave);
    return () => {
      window.removeEventListener("pagehide", leave);
      leave();
    };
  }, [roomId]);
  return q.data?.items ?? [];
}

// small leaves the words out, where the toolbar has no room for them.
export function Here({ me, roomId, editing, small }: { me: S["Me"]; roomId: number; editing: boolean; small: boolean }) {
  const { t } = useT();
  const mine = (p: S["Present"]) => p.user_id === me.user.id;
  // Another page of one's own is worth telling only when it has the plan under edit.
  const there = useHere(roomId, editing).filter((p) => !mine(p) || p.editing);
  if (!there.length) return null;
  const nameOf = (p: S["Present"]) => (mine(p) ? t("plan.here.mine") : p.name);
  const first = there[0]!;
  const Icon = first.editing ? Pencil : Eye;
  const words = there.length > 1 ? t("plan.here.many", { n: there.length }) : t(first.editing ? "plan.here.edits" : "plan.here.looks", { name: nameOf(first) });
  return (
    <Drop
      name={t("plan.here")}
      title={words}
      button={
        <span className="flex items-center gap-1.5" data-here="">
          <Icon size={14} className={first.editing ? "text-[var(--page-accent)]" : ""} />
          {small ? there.length : <span className="max-w-[180px] truncate">{words}</span>}
        </span>
      }
    >
      <div className="drop-rows">
        {there.map((p) => (
          <div key={p.user_id} className="drop-row">
            <span className="max-w-[200px] flex-1 truncate pr-4 font-medium">{nameOf(p)}</span>
            <span className="flex items-center gap-1.5 text-ink-2">
              {p.editing ? <Pencil size={14} className="text-[var(--page-accent)]" /> : <Eye size={14} />}
              {t(p.editing ? "plan.here.editing" : "plan.here.looking")}
            </span>
          </div>
        ))}
      </div>
    </Drop>
  );
}
