// What is still to do after the first run, along the top of the overview: from the racks and the accounts to the places of the
// devices, their cables, their power and where alerts go. Each is ticked by what is there, however it came to be, so that a
// setup cut short goes on from here. The one that is next has the words and the button; another is chosen by its name, and one
// that is not wanted is passed over. It goes away by itself once all of it is done, and before that for whoever puts it away.
import { useQuery } from "@tanstack/react-query";
import { ArrowRight, Check, Minus, X } from "lucide-react";
import { useEffect, useState } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../api/client";
import { useT } from "../i18n";
import { guideOf, type Key } from "../lib/guide";
import { keep, recall } from "../lib/keep";
import { MOST, placing } from "../lib/placing";
import { found } from "./setup/made";

const HIDDEN = "guide";
const PASSED = "guide.passed";

export function Guide({ o }: { o: S["Overview"] }) {
  const { t } = useT();
  const [state, setState] = useState(() => recall(HIDDEN));
  const [passed, setPassed] = useState<readonly string[]>(() => (recall(PASSED) ?? "").split(",").filter(Boolean));
  const [picked, setPicked] = useState<Key | null>(null);
  const on = state !== "off";
  const credentials = useQuery({ queryKey: ["credentials"], queryFn: () => call(api.GET("/credentials")), enabled: on });
  const channels = useQuery({ queryKey: ["alert-channels"], queryFn: () => call(api.GET("/alert-channels")), enabled: on });
  const cables = useQuery({ queryKey: ["cables", { limit: 1 }], queryFn: () => call(api.GET("/cables", { params: { query: { limit: 1 } } })), enabled: on });
  const sources = useQuery({ queryKey: ["power-sources"], queryFn: () => call(api.GET("/power/sources")), enabled: on });
  const known = credentials.data && channels.data && cables.data && sources.data;
  const guide = known && guideOf({ racks: o.racks, accounts: credentials.data.items.length, devices: found(o), collected: o.collected, unplaced: o.unplaced, cables: cables.data.total, sources: sources.data.items.length, channels: channels.data.items.length }, passed, state === "begun");
  // Once it was here it goes on to its end: an installation that had all of the first steps before there were more is left alone.
  const begun = !!guide && guide.first;
  useEffect(() => {
    if (!begun || state) return;
    keep(HIDDEN, "begun");
    setState("begun");
  }, [begun, state]);
  // Once all of it was done it is over: a device that comes later, in no rack yet, is no first step.
  const over = !!known && !guide && state === "begun";
  useEffect(() => {
    if (!over) return;
    keep(HIDDEN, "off");
    setState("off");
  }, [over]);
  const now = guide?.steps.find((s) => s.key === picked) ?? guide?.steps.find((s) => s.key === guide.now);
  const links = useQuery({ queryKey: ["cables", "links", { limit: 1 }], queryFn: () => call(api.GET("/cables/links", { params: { query: { limit: 1 } } })), enabled: on && now?.key === "cables" });
  const homeless = useQuery({ queryKey: ["devices", { unplaced: true, limit: MOST }], queryFn: () => call(api.GET("/devices", { params: { query: { unplaced: true, limit: MOST } } })), enabled: on && now?.key === "place" });
  // Only once all of it is known: a line of steps that ticks itself one by one says nothing.
  if (!on || !guide || !now) return null;

  const pass = () => {
    const next = [...passed.filter((k) => k !== now.key), now.key];
    keep(PASSED, next.join(","));
    setPassed(next);
    setPicked(null);
  };
  const ids = homeless.data?.items.map((d) => d.id) ?? [];
  const n = { collect: o.never_collected, place: o.unplaced, cables: links.data?.total ?? 0 }[now.key as string];
  const to: Record<Key, string> = {
    racks: "/plan",
    accounts: "/access",
    devices: "/devices/find",
    collect: "/devices?never=1",
    place: ids.length ? placing(ids) : "/devices?unplaced=1",
    cables: "/cables",
    power: "/power?build=1",
    alerts: "/alerts",
  };
  return (
    <section className="panel mb-4 overflow-clip" aria-label={t("guide.title")}>
      <div className="pane-head">
        <h2>{t("guide.title")}</h2>
        <span className="text-ink-3 tabular-nums">
          {guide.done}/{guide.steps.length}
        </span>
        <button
          type="button"
          className="btn btn-quiet btn-icon btn-sm -mr-2 ml-auto pointer-coarse:-my-2"
          aria-label={t("guide.hide")}
          title={t("guide.hide")}
          onClick={() => {
            keep(HIDDEN, "off");
            setState("off");
          }}
        >
          <X size={14} />
        </button>
      </div>
      <ol className="grid grid-cols-2 border-t border-line-soft sm:grid-cols-4 xl:grid-cols-8">
        {guide.steps.map((s, i) => {
          const at = s === now;
          return (
            <li key={s.key} className="min-w-0">
              <button
                type="button"
                aria-current={at ? "step" : undefined}
                onClick={() => setPicked(s.key)}
                className={`flex h-11 w-full items-center gap-2.5 border-b-2 px-4 text-left transition-colors duration-150 hover:bg-[var(--hover)] focus-visible:outline-offset-[-3px] sm:px-5 ${at ? "border-[var(--accent)]" : "border-transparent"}`}
              >
                <span
                  className={`grid h-5 w-5 flex-none place-items-center rounded-xs border text-xs ${
                    s.how === "done" ? "border-[var(--primary)] bg-[var(--primary)] text-[var(--on-primary)]" : at ? "border-[var(--accent)] text-ink" : "border-line-2 text-ink-3"
                  }`}
                >
                  {s.how === "done" ? <Check size={12} aria-label={t("guide.done")} /> : s.how === "passed" ? <Minus size={12} aria-label={t("guide.passed")} /> : <span aria-hidden="true">{i + 1}</span>}
                </span>
                <span className={`min-w-0 truncate ${at ? "font-semibold" : s.how === "ahead" ? "text-ink-2" : "text-ink-3"}`}>{t(`guide.${s.key}`)}</span>
              </button>
            </li>
          );
        })}
      </ol>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-3 border-t border-line-soft px-4 py-3 sm:px-5">
        <p className="min-w-0 flex-[1_1_260px] text-ink-2">{n ? t(`guide.${now.key}.body`, { n }) : t(["collect", "place", "cables"].includes(now.key) ? `guide.${now.key}.none` : `guide.${now.key}.body`)}</p>
        <div className="flex gap-3">
          {now.how === "ahead" && (
            <button type="button" className="btn btn-quiet" onClick={pass}>
              {t("guide.skip")}
            </button>
          )}
          <Link to={to[now.key]} className={`btn ${now.how === "done" ? "" : "btn-primary"}`}>
            {t(`guide.${now.key}.go`)} <ArrowRight size={14} />
          </Link>
        </div>
      </div>
    </section>
  );
}
