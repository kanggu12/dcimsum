// The app: who is signed in decides what is shown. Before setup is done, the first-run
// wizard; with nobody signed in, the sign-in card; otherwise the header and the pages.
import { useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { createBrowserRouter, Navigate, redirect, Route, Routes, useLocation, useNavigate } from "react-router";
import { RouterProvider } from "react-router/dom";
import { Logo } from "./components/Logo";
import { later, type LaterPage } from "./components/Later";
import { Broken, readAgain } from "./components/Broken";
import { ErrorNote } from "./components/Bits";
import { ConsolesProvider } from "./components/console/Dock";
import { Desk } from "./components/Desk";
import { Header, can } from "./components/Header";
import { Nowhere } from "./components/Nowhere";
import { Footer } from "./components/Project";
import { useToast } from "./components/Layer";
import { JobWatch } from "./components/Watch";
import { SearchPalette } from "./components/Search";
import { Shortcuts } from "./components/Shortcuts";
import { DemoWait } from "./components/DemoWait";
import { Tips } from "./components/Tips";
import { I18nProvider, browserLocale, systemLocale, useT, useWords, type Locale } from "./i18n";
import { useFlow } from "./lib/flow";
import { followHand } from "./lib/hand";
import { keyOf } from "./lib/keys";
import { useLive } from "./lib/live";
import { everywhere } from "./lib/where";
import { useScreenKeys } from "./lib/screenkeys";
import { storedTheme, useTheme, type Theme } from "./lib/theme";
import { SAID } from "./lib/title";
import { first } from "./api/first";
import { useInfo, useMe } from "./api/queries";
import { Login, SecondFirst, Setup, useSetup } from "./pages/Start";
import { useRest } from "./pages/setup/rest";
import { Dashboard } from "./pages/Dashboard";
import { Devices } from "./pages/Devices";
import { secondNeeded, signedOut, type S } from "./api/client";
import { askLeave, hasWork, LeaveBlocker } from "./components/Leave";
import { SignInAgain } from "./components/SignInAgain";
import { loadEditor } from "./components/Write";
import { ahead } from "./lib/ahead";
import { base, inside } from "./lib/base";
import { watchEntrances } from "./lib/enter";
import { pageOf, softly } from "./lib/softly";

// Pages that are not the first thing anyone opens load when first visited, or a moment after the
// first page has been drawn (Shell), so that going to one for the first time is as quick as
// going back to it, and a tab left open through an upgrade of the server has them all.
type Mine = { me: S["Me"] };
const Plan = later<Mine>(() => import("./pages/Plan"));
const Racks = later<Mine>(() => import("./pages/Racks"));
const PowerChain = later<Mine & { racks?: boolean }>(() => import("./pages/Chain"));
const Space = later<Mine>(() => import("./pages/Space"));
const Reserved = later<Mine>(() => import("./pages/Reserved"));
const RackPage = later<Mine>(() => import("./pages/Rack"));
const CheckPage = later<Mine>(() => import("./pages/Check"));
const Photos = later<Mine>(() => import("./pages/Photos"));
const DevicePage = later<Mine>(() => import("./pages/Device"));
const Find = later<Mine>(() => import("./pages/Find"));
const Compare = later<Mine>(() => import("./pages/Compare"));
const Energy = later<Mine>(() => import("./pages/Energy"));
const Reliability = later<Mine>(() => import("./pages/Reliability"));
const RcaPages = later<Mine>(() => import("./pages/Rca"));
const Display = later<Mine>(() => import("./pages/Display"));
const Cables = later<Mine>(() => import("./pages/Cables"));
const Addresses = later<Mine & { outside?: boolean }>(() => import("./pages/Addresses"));
const Drift = later<Mine>(() => import("./pages/Drift"));
const Issues = later<Mine>(() => import("./pages/Issues"));
const Monitor = later<Mine>(() => import("./pages/Monitor"));
const Clusters = later<Mine>(() => import("./pages/Clusters"));
const Work = later<Mine & { steps?: boolean }>(() => import("./pages/Work"));
const Models = later<Mine>(() => import("./pages/Models"));
const Firmware = later<Mine>(() => import("./pages/Firmware"));
const Fields = later<Mine>(() => import("./pages/Fields"));
const Spares = later<Mine>(() => import("./pages/Spares"));
const Rma = later<Mine>(() => import("./pages/Rma"));
const Disposals = later<Mine>(() => import("./pages/Disposals"));
const Labels = later<Mine>(() => import("./pages/Labels"));
const Jobs = later<Mine>(() => import("./pages/Jobs"));
const Consoles = later<Mine>(() => import("./pages/Consoles"));
const Access = later<Mine>(() => import("./pages/Access"));
const Audit = later<Mine>(() => import("./pages/Audit"));
const Alerts = later<Mine>(() => import("./pages/Alerts"));
const Users = later<Mine>(() => import("./pages/Users"));
const Teams = later<Mine>(() => import("./pages/Teams"));
const Settings = later<Mine>(() => import("./pages/Settings"));
const Account = later<Mine>(() => import("./pages/Account"));
const Transfer = later<Mine>(() => import("./pages/Transfer"));
const ConsoleWindow = later<Mine>(() => import("./pages/ConsoleWindow"));
const ScreenWindow = later<Mine>(() => import("./pages/ScreenWindow"));

// By the first part of the address.
const pages: Record<string, LaterPage<Mine>> = {
  plan: Plan,
  racks: RackPage,
  power: PowerChain,
  devices: DevicePage,
  photos: Photos,
  cables: Cables,
  ip: Addresses,
  drift: Drift,
  issues: Issues,
  reliability: Reliability,
  rca: RcaPages,
  monitor: Monitor,
  clusters: Clusters,
  work: Work,
  models: Models,
  fields: Fields,
  spares: Spares,
  rma: Rma,
  disposals: Disposals,
  labels: Labels,
  jobs: Jobs,
  consoles: Consoles,
  access: Access,
  audit: Audit,
  alerts: Alerts,
  users: Users,
  teams: Teams,
  settings: Settings,
  account: Account,
  import: Transfer,
};

// loadPage asks for the code of the page at an address, beside the questions the app starts with
// (who is signed in), not after their answers.
export function loadPage(path: string): Promise<void> {
  // The list of devices is in the first file. The page of one device, which is under the same name, is a dozen files more:
  // asked for with the list, they held up its first questions by a third of a second on a slow line.
  if (path === "/devices") return Promise.resolve();
  // A rack, the list of racks and what belongs to it are pages under one name.
  const page = path === "/racks" ? Racks : path === "/racks/find" ? Space : path === "/racks/reserved" ? Reserved : path === "/power/energy" ? Energy : path === "/devices/find" ? Find : path === "/devices/compare" ? Compare : path === "/models/firmware" ? Firmware : pages[path.split("/")[1] ?? ""];
  return page?.load().catch(() => {}) ?? Promise.resolve();
}

// How long the page being left stays for the next one, in ms, so that the one gives way to the other whole and not to
// blocks where its parts will be. What takes longer is waited for on the new page.
const STAYS = 120;

// ready gets the page at an address together: its code, and what it shows first.
const ready = (path: string, search: string) => Promise.all([loadPage(path), first(path, search)]);

export function App() {
  const info = useInfo();
  const me = useMe();
  const setupNeeded = info.data ? !info.data.setup_done : false;
  const rest = useRest();
  const setup = useSetup(setupNeeded || !!rest);
  const user = me.data?.user;
  // Of the person signed in, who may have left it to the browser, or before that the one last used here.
  const locale = useWords(user ? (user.locale as Locale) || systemLocale() : browserLocale(), user?.id, async (here) => (await readAgain(here)) === true);
  const theme: Theme = user ? (user.theme as Theme) : storedTheme();
  useTheme(theme);
  useScreenKeys();

  // The words come beside the first answers (main.tsx); after signing in, those of the account.
  if (!locale) return <Splash />;
  let body;
  // An answer that fails while the app is open leaves it open, with what is being written in it: the
  // connection notice says the rest.
  if ((info.error && !info.data) || (me.error && me.data === undefined)) {
    body = (
      <div className="mx-auto max-w-[480px] px-4 pt-24">
        <ErrorNote error={info.error || me.error} retry={() => (info.refetch(), me.refetch())} />
      </div>
    );
  } else if (!info.data || me.data === undefined || ((setupNeeded || rest) && !setup.data && !setup.error)) {
    body = <Splash />;
  } else if (setupNeeded && setup.data && (setup.data.step === "admin" || me.data)) {
    body = <Setup state={setup.data} me={me.data} />;
  } else if (!me.data) {
    body = <Login midway={setupNeeded} />;
  } else if (me.data.second_step.needed) {
    body = <SecondFirst me={me.data} />;
  } else if (rest && can(me.data, "admin")) {
    // The first run's later steps, after the server's setup is done (pages/setup/rest.ts).
    body = <Setup state={setup.data ?? { step: "done", code_required: false, example_available: false }} me={me.data} />;
  } else {
    body = <RouterProvider router={routerOnce()} />;
  }
  return (
    <I18nProvider locale={locale} tz={info.data?.timezone || "UTC"}>
      <Broken whole>{body}</Broken>
      {info.data?.demo && <DemoWait />}
      <Tips />
    </I18nProvider>
  );
}

// Splash is what shows while the app asks who is signed in: the same as index.html's, which
// it takes the place of, so a reload goes from one to the other without a change.
function Splash() {
  return (
    <div className="splash" aria-hidden="true">
      <Logo size={56} busy />
    </div>
  );
}

// The router is a data router, made once, so that a page with unsaved work can hold a
// navigation and ask first (useBlocker works only in one). Its one route is the shell, whose own
// <Routes> pick the page; the shell reads who is signed in from the query.
let router: ReturnType<typeof createBrowserRouter> | undefined;
function routerOnce() {
  router ??= softly(
    createBrowserRouter(
      [
        {
          id: "app",
          path: "*",
          element: <SignedIn />,
          loader: async ({ request }) => {
            const { pathname, search } = new URL(request.url);
            const path = inside(pathname);
            // Before anything is drawn: drawn first, a page that only leads on was a blank one between the two.
            if (path === "/monitor") return redirect("/monitor/os");
            await Promise.race([ready(path, search), new Promise((go) => window.setTimeout(go, STAYS))]);
            return null;
          },
          shouldRevalidate: ({ currentUrl, nextUrl }) => currentUrl.pathname !== nextUrl.pathname,
        },
      ],
      // The first page is not waited for: it stands on its own blocks.
      { basename: base || "/", hydrationData: { loaderData: { app: null } } },
    ),
  );
  return router;
}

function SignedIn() {
  const me = useMe().data;
  const path = useLocation().pathname;
  const alone = path.startsWith("/console/") || path.startsWith("/screen/") || path === "/display";
  useLayoutEffect(() => void document.documentElement.toggleAttribute("data-alone", alone), [alone]);
  if (!me) return null;
  // Another person at this window has pages of their own, and nothing of what the last one had open.
  if (!alone) return <Shell key={me.user.id} me={me} />;
  // A console in a window of its own, and the screen on a wall, have nothing of the app around them.
  return (
    <Broken whole>
      <JobWatch>
        <Routes>
          <Route path="/console/:id" element={<ConsoleWindow me={me} />} />
          <Route path="/screen/:id" element={<ScreenWindow me={me} />} />
          <Route path="/display" element={<Display me={me} />} />
        </Routes>
      </JobWatch>
    </Broken>
  );
}

function Shell({ me }: { me: S["Me"] }) {
  const qc = useQueryClient();
  const toast = useToast();
  const { t } = useT();
  const [online, setOnline] = useState(true);
  const [search, setSearch] = useState(false);
  const [keys, setKeys] = useState(false);
  // The sign-in over a form that is open, when its session ended.
  const [again, setAgain] = useState(false);
  // sayAgain has the notice of an ended session back, when the sign-in was not made after all: with it went the way to it.
  const sayAgain = useRef(() => {});
  // letIn takes the notice away: while the sign-in is open, whose own refusals are no news, and once it is made.
  const letIn = useRef(() => {});
  const signing = useRef(false);
  signing.current = again;
  const nav = useNavigate();
  const page = useRef<HTMLElement>(null);
  useFlow(page);
  useEffect(() => followHand(page.current!), []);
  // The pictures of a page come in as they are first seen.
  useEffect(() => watchEntrances(page.current!, () => pageOf(inside(window.location.pathname))), []);
  // A page comes in softly when the menu takes you to another one (not when its own tabs or
  // rows change the address).
  const { pathname } = useLocation();
  const section = pathname.split("/")[1] ?? "";
  const onPlan = section === "plan";
  // A room's plan takes the window whole, and is no page with a foot.
  const whole = onPlan && pathname.split("/").length > 2;
  const onConnection = useCallback(
    (up: boolean) =>
      setOnline((was) => {
        if (was !== up) toast(up ? t("toast.back") : t("toast.offline"), up ? "ok" : "bad");
        return up;
      }),
    [toast, t],
  );
  useLive(qc, true, onConnection);
  // The settings ask a second step of this person from now on: who is signed in is read again, and the page for it comes.
  useEffect(() => {
    const told = () => void qc.invalidateQueries({ queryKey: ["me"] });
    window.addEventListener(secondNeeded, told);
    return () => window.removeEventListener(secondNeeded, told);
  }, [qc]);
  // A session that has ended: whatever the page was doing is refused from now on.
  useEffect(() => {
    // One word of it is enough for all that is refused at a time.
    let at = -Infinity;
    let gone = () => {};
    const leave = () => void askLeave({ back: true }).then((go) => go && qc.setQueryData(["me"], null));
    const told = () => {
      if (signing.current || performance.now() - at < 8000) return;
      at = performance.now();
      gone = toast(t("session.ended"), "bad", { action: { label: t("login.submit"), run: () => (hasWork() ? setAgain(true) : leave()) } });
    };
    sayAgain.current = () => {
      signing.current = false;
      at = -Infinity;
      told();
    };
    letIn.current = () => gone();
    window.addEventListener(signedOut, told);
    return () => {
      window.removeEventListener(signedOut, told);
      // Whoever signs in now is.
      gone();
    };
  }, [qc, toast, t]);

  useEffect(() => {
    const id = window.setTimeout(() => [...Object.values(pages), Racks, Space, Reserved, Find, Compare, { load: loadEditor }].forEach((p) => void p.load().catch(() => {})), 1500);
    return () => window.clearTimeout(id);
  }, []);

  useEffect(() => ahead((path, search) => void ready(path === "/monitor" ? "/monitor/os" : path, search)), []);

  // "/" opens the search from anywhere but a field, Ctrl+K from a field too, as no field has a use
  // for it, and "?" the list of shortcuts. The plan
  // answers "?" itself, with the keys of the tool in hand; over an open sheet or dialog it waits.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement;
      // A console has every key: Ctrl-K there cuts the rest of a line. So has one that is on its way.
      if (el.closest(".term, [data-opening]")) return;
      const k = keyOf(e);
      if (k === "k" && (e.metaKey || e.ctrlKey) && !e.altKey && !e.shiftKey) {
        e.preventDefault();
        setSearch(true);
        return;
      }
      if (el.closest("input, textarea, [contenteditable]")) return;
      if (k === "/" && !e.metaKey && !e.ctrlKey && !e.altKey) {
        e.preventDefault();
        setSearch(true);
      }
      if (k === "?" && !e.metaKey && !e.ctrlKey && !e.altKey && !onPlan && !document.querySelector("[aria-modal=true]")) setKeys(true);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onPlan]);

  return (
    <JobWatch>
     <ConsolesProvider me={me}>
      {/* The one blocker of the router: a page or form with work not saved asks before a link
          or the back button takes it away (components/Leave.tsx). */}
      <LeaveBlocker />
      <Desk />
      {/* The first stop of Tab: past the thirteen of the header to the page. Seen only when it
          has the keyboard. */}
      <a
        href="#main"
        // Out of sight it is out of every picture too: moved above the window alone, a picture of
        // the whole page had it where the window had been.
        className="btn btn-primary fixed top-2 left-3 z-[60] -translate-y-16 opacity-0 focus:translate-y-0 focus:opacity-100"
        onClick={(e) => {
          e.preventDefault();
          document.getElementById("main")?.focus();
        }}
      >
        {t("nav.skip")}
      </a>
      <p id={SAID} className="sr-only" aria-live="polite" />
      <div className="shell">
      <Header me={me} online={online} onSearch={() => setSearch(true)} onKeys={() => setKeys(true)} />
      <main ref={page} id="main" tabIndex={-1} className={`frame outline-none ${whole ? "" : "pb-8"}`}>
        <div key={section} className="page-in">
          <Broken at={pathname}>
            <Routes>
              <Route path="/" element={<Dashboard me={me} />} />
              <Route path="/plan" element={<Plan me={me} />} />
              <Route path="/plan/:room" element={<Plan me={me} />} />
              <Route path="/racks" element={<Racks me={me} />} />
              {/* Before a rack's page, which would take "find" and "reserved" for a rack. */}
              <Route path="/racks/find" element={<Space me={me} />} />
              <Route path="/racks/reserved" element={<Reserved me={me} />} />
              <Route path="/racks/:id" element={<RackPage me={me} />} />
              <Route path="/checks/:id" element={<CheckPage me={me} />} />
              <Route path="/power" element={<PowerChain me={me} />} />
              <Route path="/power/racks" element={<PowerChain me={me} racks />} />
              <Route path="/power/energy" element={<Energy me={me} />} />
              <Route path="/devices" element={<Devices me={me} />} />
              {/* Before a device's page, which would take "find" and "compare" for a device. */}
              <Route path="/devices/compare" element={<Compare me={me} />} />
              <Route path="/devices/find" element={everywhere(me, "operator") ? <Find me={me} /> : <Nowhere me={me} page="find.title" />} />
              <Route path="/devices/:id" element={<DevicePage me={me} />} />
              <Route path="/devices/:id/:tab" element={<DevicePage me={me} />} />
              <Route path="/photos" element={<Photos me={me} />} />
              <Route path="/cables" element={<Cables me={me} />} />
              <Route path="/cables/:view" element={<Cables me={me} />} />
              <Route path="/ip" element={<Addresses me={me} />} />
              <Route path="/ip/outside" element={<Addresses me={me} outside />} />
              <Route path="/ip/:prefix" element={<Addresses me={me} />} />
              <Route path="/drift" element={<Drift me={me} />} />
              <Route path="/monitor" element={<Navigate to="/monitor/os" replace />} />
              <Route path="/monitor/:side" element={<Monitor me={me} />} />
              <Route path="/issues" element={<Issues me={me} />} />
              <Route path="/drift/:part" element={<Drift me={me} />} />
              <Route path="/clusters" element={<Clusters me={me} />} />
              <Route path="/work" element={<Work me={me} />} />
              <Route path="/work/:id" element={<Work me={me} />} />
              <Route path="/work/:id/steps" element={<Work me={me} steps />} />
              <Route path="/models" element={<Models me={me} />} />
              <Route path="/models/firmware" element={<Firmware me={me} />} />
              <Route path="/spares" element={<Spares me={me} />} />
              <Route path="/reliability" element={<Reliability me={me} />} />
              <Route path="/rca" element={<RcaPages me={me} />} />
              <Route path="/rca/:part" element={<RcaPages me={me} />} />
              <Route path="/rma" element={<Rma me={me} />} />
              <Route path="/rma/:id" element={<Rma me={me} />} />
              <Route path="/disposals" element={<Disposals me={me} />} />
              <Route path="/labels" element={<Labels me={me} />} />
              <Route path="/jobs" element={<Jobs me={me} />} />
              <Route path="/jobs/:id" element={<Jobs me={me} />} />
              {me.can_console && <Route path="/consoles" element={<Consoles me={me} />} />}
              {everywhere(me, "operator") && <Route path="/access/*" element={<Access me={me} />} />}
              {can(me, "operator") && <Route path="/audit" element={<Audit me={me} />} />}
              {everywhere(me, "operator") && <Route path="/alerts/*" element={<Alerts me={me} />} />}
              {everywhere(me, "operator") && <Route path="/import" element={<Transfer me={me} />} />}
              <Route path="/teams/*" element={<Teams me={me} />} />
              {can(me, "admin") && <Route path="/fields" element={<Fields me={me} />} />}
              {can(me, "admin") && <Route path="/users/*" element={<Users me={me} />} />}
              {can(me, "admin") && <Route path="/settings/*" element={<Settings me={me} />} />}
              <Route path="/account/*" element={<Account me={me} />} />
              {/* The link of the first run, opened once more when that is done. */}
              <Route path="/setup" element={<Navigate to="/" replace />} />
              <Route path="*" element={<Nowhere me={me} />} />
            </Routes>
          </Broken>
        </div>
      </main>
      {!whole && <Footer />}
      </div>
      {keys && <Shortcuts me={me} onClose={() => setKeys(false)} />}
      {again && (
        <SignInAgain
          me={me}
          onOther={() => {
            setAgain(false);
            void askLeave().then((go) => (go ? qc.setQueryData(["me"], null) : sayAgain.current()));
          }}
          onClose={(done) => {
            setAgain(false);
            if (done) letIn.current();
            else sayAgain.current();
          }}
        />
      )}
      {search && <SearchPalette me={me} onClose={() => setSearch(false)} onPick={(path, onPlan) => (setSearch(false), nav(path, onPlan ? { state: { show: true } } : undefined))} />}
     </ConsolesProvider>
    </JobWatch>
  );
}
