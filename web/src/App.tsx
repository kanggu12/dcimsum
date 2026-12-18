// The app: who is signed in decides what is shown. Before setup is done, the first-run
// wizard; with nobody signed in, the sign-in card; otherwise the header and the pages.
import { useQueryClient } from "@tanstack/react-query";
import { lazy, Suspense, useCallback, useEffect, useState } from "react";
import { createBrowserRouter, Navigate, Route, RouterProvider, Routes, useLocation, useNavigate } from "react-router";
import { Logo } from "./components/Logo";
import { SkeletonPage } from "./components/Skeleton";
import { Broken } from "./components/Broken";
import { ErrorNote } from "./components/Bits";
import { Header, can } from "./components/Header";
import { useToast } from "./components/Layer";
import { JobWatch } from "./components/Watch";
import { SearchPalette } from "./components/Search";
import { I18nProvider, browserLocale, useT, type Locale } from "./i18n";
import { keyOf } from "./lib/keys";
import { useLive } from "./lib/live";
import { storedTheme, useTheme, type Theme } from "./lib/theme";
import { useInfo, useMe } from "./api/queries";
import { Login, Setup, useCollecting, useSetup } from "./pages/Start";
import { Overview } from "./pages/Overview";
import { Devices } from "./pages/Devices";
import type { S } from "./api/client";
import { LeaveBlocker } from "./components/Leave";

// Pages that are not the first thing anyone opens load when first visited, or a moment after the
// first page has been drawn (Shell), so that going to one for the first time is as quick as
// going back to it, and a tab left open through an upgrade of the server has them all.
const load = {
  Plan: () => import("./pages/Plan"),
  Rack: () => import("./pages/Rack"),
  Device: () => import("./pages/Device"),
  Cables: () => import("./pages/Cables"),
  Addresses: () => import("./pages/Addresses"),
  Drift: () => import("./pages/Drift"),
  Jobs: () => import("./pages/Jobs"),
  Access: () => import("./pages/Access"),
  Audit: () => import("./pages/Audit"),
  Users: () => import("./pages/Users"),
  Settings: () => import("./pages/Settings"),
  Account: () => import("./pages/Account"),
  Transfer: () => import("./pages/Transfer"),
};
const Plan = lazy(load.Plan);
const RackPage = lazy(load.Rack);
const DevicePage = lazy(load.Device);
const Cables = lazy(load.Cables);
const Addresses = lazy(load.Addresses);
const Drift = lazy(load.Drift);
const Jobs = lazy(load.Jobs);
const Access = lazy(load.Access);
const Audit = lazy(load.Audit);
const Users = lazy(load.Users);
const Settings = lazy(load.Settings);
const Account = lazy(load.Account);
const Transfer = lazy(load.Transfer);

export function App() {
  const info = useInfo();
  const me = useMe();
  const setupNeeded = info.data ? !info.data.setup_done : false;
  const setup = useSetup(setupNeeded);
  const collecting = useCollecting();
  const user = me.data?.user;
  const locale: Locale = (user?.locale as Locale) || browserLocale();
  const theme: Theme = user ? (user.theme as Theme) : storedTheme();
  useTheme(theme);

  let body;
  if (info.error || me.error) {
    body = (
      <div className="mx-auto max-w-[480px] px-4 pt-24">
        <ErrorNote error={info.error || me.error} retry={() => (info.refetch(), me.refetch())} />
      </div>
    );
  } else if (!info.data || me.data === undefined || (setupNeeded && !setup.data)) {
    body = <Splash />;
  } else if (setupNeeded && setup.data && (setup.data.step === "admin" || me.data)) {
    body = <Setup state={setup.data} me={me.data} />;
  } else if (!me.data) {
    body = <Login />;
  } else if (collecting && can(me.data, "admin")) {
    // The first run's last step, after the server's setup is done (pages/Start.tsx).
    body = <Setup state={setup.data ?? { step: "done", code_required: false, example_available: false }} me={me.data} />;
  } else {
    body = <RouterProvider router={routerOnce()} />;
  }
  return (
    <I18nProvider locale={locale} tz={info.data?.timezone || "UTC"}>
      <Broken whole>{body}</Broken>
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
  router ??= createBrowserRouter([{ path: "*", element: <SignedIn /> }]);
  return router;
}

function SignedIn() {
  const me = useMe().data;
  return me ? <Shell me={me} /> : null;
}

function Shell({ me }: { me: S["Me"] }) {
  const qc = useQueryClient();
  const toast = useToast();
  const { t } = useT();
  const [online, setOnline] = useState(true);
  const [search, setSearch] = useState(false);
  const nav = useNavigate();
  // A page comes in softly when the menu takes you to another one (not when its own tabs or
  // rows change the address).
  const { pathname } = useLocation();
  const section = pathname.split("/")[1] ?? "";
  const onConnection = useCallback(
    (up: boolean) =>
      setOnline((was) => {
        if (was !== up) toast(up ? t("toast.back") : t("toast.offline"), up ? "ok" : "bad");
        return up;
      }),
    [toast, t],
  );
  useLive(qc, true, onConnection);

  useEffect(() => {
    const id = window.setTimeout(() => Object.values(load).forEach((f) => void f().catch(() => {})), 1500);
    return () => window.clearTimeout(id);
  }, []);

  // "/" opens the device search from anywhere but a field.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement;
      if (el.closest("input, textarea, [contenteditable]")) return;
      const k = keyOf(e);
      if ((k === "/" && !e.metaKey && !e.ctrlKey && !e.altKey) || (k === "k" && (e.metaKey || e.ctrlKey))) {
        e.preventDefault();
        setSearch(true);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  return (
    <JobWatch>
      {/* The one blocker of the router: a page or form with work not saved asks before a link
          or the back button takes it away (components/Leave.tsx). */}
      <LeaveBlocker />
      <Header me={me} online={online} onSearch={() => setSearch(true)} />
      <main className="mx-auto max-w-[1680px] px-4 pb-16 lg:px-6">
        <Suspense fallback={<SkeletonPage />}>
          <div key={section} className="page-in">
            <Broken at={pathname}>
              <Routes>
                <Route path="/" element={<Overview me={me} />} />
                <Route path="/plan" element={<Plan me={me} />} />
                <Route path="/plan/:room" element={<Plan me={me} />} />
                <Route path="/racks/:id" element={<RackPage me={me} />} />
                <Route path="/devices" element={<Devices me={me} />} />
                <Route path="/devices/:id" element={<DevicePage me={me} />} />
                <Route path="/devices/:id/:tab" element={<DevicePage me={me} />} />
                <Route path="/cables" element={<Cables me={me} />} />
                <Route path="/ip" element={<Addresses me={me} />} />
                <Route path="/ip/:prefix" element={<Addresses me={me} />} />
                <Route path="/drift" element={<Drift me={me} />} />
                <Route path="/jobs" element={<Jobs me={me} />} />
                <Route path="/jobs/:id" element={<Jobs me={me} />} />
                {can(me, "operator") && <Route path="/access/*" element={<Access me={me} />} />}
                {can(me, "operator") && <Route path="/audit" element={<Audit me={me} />} />}
                {can(me, "operator") && <Route path="/import" element={<Transfer me={me} />} />}
                {can(me, "admin") && <Route path="/users" element={<Users me={me} />} />}
                {can(me, "admin") && <Route path="/settings/*" element={<Settings me={me} />} />}
                <Route path="/account/*" element={<Account me={me} />} />
                <Route path="*" element={<Navigate to="/" replace />} />
              </Routes>
            </Broken>
          </div>
        </Suspense>
      </main>
      {search && <SearchPalette onClose={() => setSearch(false)} onPick={(id) => (setSearch(false), nav(`/devices/${id}`))} />}
    </JobWatch>
  );
}
