// The demo in the browser (web/demo): how far its server is, and the note over the page while something that somebody
// did waits for it.
import { useEffect, useState, type CSSProperties } from "react";
import { createPortal } from "react-dom";
import { useT } from "../i18n";

// Coming is how far the server is, as the demo's own script says it (web/demo/page.ts). wanted is set while something
// waits for it.
type Coming = { at: "waiting" | "loading" | "starting" | "ready" | "whole" | "failed"; loaded: number; total: number; wanted?: boolean };

export function useComing() {
  const [server, setServer] = useState<Coming>(() => (window as { dcimsumDemo?: { state(): Coming } }).dcimsumDemo?.state() ?? { at: "waiting", loaded: 0, total: 0 });
  useEffect(() => {
    const told = (e: Event) => setServer((e as CustomEvent<Coming>).detail);
    window.addEventListener("dcimsum:demo", told);
    return () => window.removeEventListener("dcimsum:demo", told);
  }, []);
  // Its file is all here once it starts.
  const share = server.at === "starting" ? 100 : server.total ? Math.floor((100 * server.loaded) / server.total) : 0;
  return { ...server, share, here: server.at === "ready" || server.at === "whole" };
}

// under is how high the row at the foot of the page is that the note stands over: that of a list, or the keys of the floor
// plan, which stand clear of the plan's edge.
function under() {
  const list = document.querySelector<HTMLElement>(".list-foot[data-stuck]");
  const keys = document.querySelector<HTMLElement>("[data-hints]");
  return list ? list.offsetHeight : keys ? keys.offsetHeight + 24 : 0;
}

// DemoWait stands over whatever is open: the buttons of a dialog were grey for as long as the server took, and what they
// waited for was said in the menu behind it.
export function DemoWait() {
  const { t } = useT();
  const server = useComing();
  if (!server.wanted || server.here || server.at === "failed") return null;
  return createPortal(
    // At the foot of the page's left side, which no sheet reaches, over what stands there; on a phone, which a sheet fills,
    // over the bar.
    <div
      className="pointer-events-none fixed inset-x-4 z-[70] flex max-sm:top-2.5 max-sm:justify-center sm:bottom-[calc(var(--dock)+var(--foot)+var(--pager)+16px)] lg:inset-x-6 lg:bottom-[calc(var(--dock)+var(--foot)+var(--pager)+24px)]"
      style={{ "--pager": `${under()}px` } as CSSProperties}
    >
      <div className="demo-wait relative overflow-hidden px-4 py-2.5" role="status">
        {t(server.at === "starting" ? "demo.wait.starting" : "demo.wait", { n: server.share })}
        <span className="absolute bottom-0 left-0 h-0.5 bg-[var(--accent)] transition-[width] duration-200" style={{ width: `${server.share}%` }} aria-hidden="true" />
      </div>
    </div>,
    document.body,
  );
}
