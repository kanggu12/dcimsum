// What stands in for a page that could not be drawn. Without it one value the page did not
// expect took everything away, the bar and the menu too, and left an empty window.
import { Component, useEffect, type ReactNode } from "react";
import { useT } from "../i18n";
import { at } from "../lib/base";
import { askAgain } from "../lib/lost";

// at is where the person is: going elsewhere is a new try, also within one part of the app, where
// the same boundary stays (a device that could not be drawn, and then the list of devices).
export class Broken extends Component<{ children: ReactNode; whole?: boolean; at?: string }, { error: unknown; failed: boolean }> {
  state = { error: null as unknown, failed: false };
  static getDerivedStateFromError(error: unknown) {
    return { error, failed: true };
  }
  componentDidUpdate(was: { at?: string }) {
    if (this.state.failed && was.at !== this.props.at) this.setState({ error: null, failed: false });
  }
  render() {
    return this.state.failed ? <BrokenNote error={this.state.error} whole={this.props.whole} /> : this.props.children;
  }
}

// Away is that the code of a page did not come while the server did not answer. Once it does the page is read again, with
// nobody pressing anything: a line that was gone for a second left the note there for good.
export class Away extends Error {}

const LOOKS = 3_000;

// The error's own words go under the note, for a report.
function BrokenNote({ error, whole }: { error: unknown; whole?: boolean }) {
  const { t } = useT();
  const away = error instanceof Away;
  useEffect(() => {
    if (!away) return;
    let on = true;
    let timer = 0;
    const look = async () => {
      window.clearTimeout(timer);
      if (!(await reload(() => on)) && on) timer = window.setTimeout(look, LOOKS);
    };
    timer = window.setTimeout(look, LOOKS);
    window.addEventListener("online", look);
    return () => {
      on = false;
      window.clearTimeout(timer);
      window.removeEventListener("online", look);
    };
  }, [away]);
  if (away)
    return (
      <div className={`mx-auto max-w-[560px] ${whole ? "px-4 pt-24" : "pt-[26px]"}`}>
        <div className="panel flex items-start gap-3 px-5 pt-4 pb-5" role="alert" data-broken="">
          <span className="dot dot-bad mt-1.5" />
          <div className="min-w-0 flex-1">
            <div className="font-semibold">{t("broken.title")}</div>
            <p className="mt-1 text-ink-2">{t("broken.away")}</p>
          </div>
        </div>
      </div>
    );
  return (
    <div className={`mx-auto max-w-[560px] ${whole ? "px-4 pt-24" : "pt-[26px]"}`}>
      <div className="panel flex items-start gap-3 px-5 pt-4 pb-5" role="alert" data-broken="">
        <span className="dot dot-bad mt-1.5" />
        <div className="min-w-0 flex-1">
          <div className="font-semibold">{t("broken.title")}</div>
          <p className="mt-1 text-ink-2">{t("broken.body")}</p>
          <p className="mono mt-2 text-xs break-words text-ink-3">{String(error)}</p>
          <button className="btn btn-primary mt-4" onClick={() => void askAgain().then(() => window.location.reload())}>
            {t("action.reload")}
          </button>
        </div>
      </div>
    </div>
  );
}

// readAgain is for a page's script that did not come, most likely because the server was upgraded
// while this tab was open and the new one serves files of other names. The whole page is read
// again, once, which brings the new ones; a second failure within a minute is something else, and
// the note says so. Only when the server answers: with it away, reading the page again would lose
// the page too. True when it is being read again.
//
// Only for a page the person went to, which the way there has asked about work not saved. A
// script that was fetched ahead and did not come is no reason to take a form away.
export async function readAgain(here: () => boolean): Promise<boolean | "away"> {
  let last = 0;
  try {
    last = Number(sessionStorage.getItem("dcimsum.reloaded"));
    sessionStorage.setItem("dcimsum.reloaded", String(Date.now()));
  } catch {
    // Nothing kept here: without knowing whether it was tried, it is not.
    return false;
  }
  if (Date.now() - last < 60_000) return (await answers()) ? false : "away";
  return (await reload(here)) || "away";
}

// answers is whether the server does.
const answers = () =>
  fetch(at("/api/v1/info")).then(
    (r) => r.ok,
    () => false,
  );

// reload reads the page again if the server answers, and if the person is still here by then:
// one who went to another page while it was asked may be typing there.
export async function reload(here: () => boolean): Promise<boolean> {
  const up = await answers();
  if (up) await askAgain();
  if (up && here()) window.location.reload();
  return up;
}
