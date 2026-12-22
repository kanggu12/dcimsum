// One console in a window of its own, without the rest of the app around it.
import { useEffect, useState } from "react";
import { useParams } from "react-router";
import { useQuery } from "@tanstack/react-query";
import { api, call, type S } from "../api/client";
import { ErrorNote } from "../components/Bits";
import { openConsole } from "../components/console/Dock";
import { ConsoleKeys, kindIcon, Pane, tabOf, Tools, useLook, type Tab } from "../components/console/Pane";
import { useT } from "../i18n";
import { at } from "../lib/base";

export default function ConsoleWindow({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const { id } = useParams();
  const [tab, setTab] = useState<Tab | null>(null);
  const [look, setLook] = useLook();
  const there = useQuery({ queryKey: ["consoles"], queryFn: () => call(api.GET("/consoles")), enabled: !tab });
  const found = there.data?.items.find((c) => c.id === id);
  useEffect(() => {
    if (found) setTab((was) => was ?? tabOf(found));
  }, [found]);
  useEffect(() => {
    if (tab) document.title = `${tab.name}, ${t(`console.kind.${tab.kind}`)}`;
  }, [tab?.name, tab?.kind, t]);
  if (!tab) {
    return (
      <div className="mx-auto max-w-[480px] px-4 pt-24">
        {there.error ? (
          <ErrorNote error={there.error} retry={() => there.refetch()} />
        ) : (
          there.data &&
          !found && (
            <div className="panel p-5">
              <p>{t("console.window.gone")}</p>
              <a className="btn mt-4" href={at("/")}>
                {t("console.window.home")}
              </a>
            </div>
          )
        )}
      </div>
    );
  }
  const Icon = kindIcon[tab.kind];
  const patch = (p: Partial<Tab>) => setTab((x) => x && { ...x, ...p });
  // A window that a page opened can close itself; one the person opened by its address cannot, and
  // then says that the console is over.
  const close = () => window.close();
  // The next console stands under what this one printed, and is the window's from then on.
  const again = async (force?: boolean) => {
    patch({ problem: undefined, end: undefined, id: undefined, seen: undefined, away: false, unsent: 0, quiet: false });
    try {
      const c = await openConsole(tab.device, tab.kind, { way: tab.way, force });
      patch({ id: c.id, opener: c.opened_by_id, account: c.account });
      window.history.replaceState(null, "", at(`/console/${encodeURIComponent(c.id)}`));
    } catch (e) {
      patch({ problem: e });
    }
  };
  return (
    <main className="dock fixed inset-0 flex flex-col">
      <div className="flex h-10 flex-none items-center gap-3 border-b border-line pr-1.5 pl-3">
        <Icon size={16} className="flex-none text-ink-2" />
        <h1 className="min-w-0 truncate text-md">{tab.name}</h1>
        <span className="min-w-0 flex-1 truncate text-ink-2">{[t(`console.kind.${tab.kind}`), tab.account].filter(Boolean).join(", ")}</span>
        <Tools
          tab={tab}
          me={me}
          look={look}
          setLook={setLook}
          onFind={() => patch({ find: true })}
          onEnd={() => void call(api.DELETE("/consoles/{id}", { params: { path: { id: tab.id! } } })).then(close, () => {})}
          onLeave={close}
          onDevice={() => window.open(at(`/devices/${tab.device}`), "_blank", "noopener")}
        />
      </div>
      <div data-pane="" className="flex min-h-0 flex-1 flex-col bg-[var(--term)]">
        {/* One signed in to with an account of the person's own is opened on the device's page: its
            password is not kept. */}
        <Pane tab={tab} me={me} shown look={look} patch={patch} again={tab.shared ? again : undefined} onClose={close} />
        <ConsoleKeys tab={tab} look={look} setLook={setLook} />
      </div>
    </main>
  );
}
