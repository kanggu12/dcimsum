// What is still to do after the first run, along the top of the overview: the plan, the accounts,
// the devices, the first collection and where alerts go. Each is ticked by what is there, however
// it came to be, so that a setup cut short goes on from here. It goes away by itself once all of
// it is done, and before that for whoever puts it away.
import { useQuery } from "@tanstack/react-query";
import { Check, X } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../api/client";
import { useT } from "../i18n";
import { keep, recall } from "../lib/keep";

const HIDDEN = "guide";

export function Guide({ o }: { o: S["Overview"] }) {
  const { t } = useT();
  const [off, setOff] = useState(() => recall(HIDDEN) === "off");
  const credentials = useQuery({ queryKey: ["credentials"], queryFn: () => call(api.GET("/credentials")), enabled: !off });
  const channels = useQuery({ queryKey: ["alert-channels"], queryFn: () => call(api.GET("/alert-channels")), enabled: !off });
  // Only once all of it is known: a line of steps that ticks itself one by one says nothing.
  if (off || !credentials.data || !channels.data) return null;
  const steps = [
    { key: "racks", done: o.racks > 0, to: "/plan" },
    { key: "accounts", done: credentials.data.items.length > 0, to: "/access" },
    { key: "devices", done: o.devices > 0, to: "/devices/find" },
    { key: "collect", done: o.collected > 0, to: "/devices?never=1" },
    { key: "alerts", done: channels.data.items.length > 0, to: "/alerts" },
  ];
  const left = steps.filter((s) => !s.done);
  if (!left.length) return null;
  const now = left[0]!;
  return (
    <section className="panel mb-4">
      <div className="pane-head">
        <h2>{t("guide.title")}</h2>
        <span className="text-ink-3 tabular-nums">
          {steps.length - left.length}/{steps.length}
        </span>
        <button
          type="button"
          className="btn btn-quiet btn-icon btn-sm -mr-2 ml-auto pointer-coarse:-my-2"
          aria-label={t("guide.hide")}
          title={t("guide.hide")}
          onClick={() => {
            keep(HIDDEN, "off");
            setOff(true);
          }}
        >
          <X size={14} />
        </button>
      </div>
      <ol className="grid border-t border-line-soft sm:grid-cols-5">
        {steps.map((s, i) => (
          <li key={s.key} className="border-b border-line-soft last:border-b-0 sm:border-r sm:border-b-0 sm:last:border-r-0">
            <Link to={s.to} className="group flex h-full items-start gap-3 px-4 py-3 sm:px-5 hover:bg-[var(--hover)] focus-visible:outline-offset-[-3px]">
              <span
                className={`mt-px grid h-5 w-5 flex-none place-items-center rounded-xs border text-xs ${
                  s.done ? "border-[var(--primary)] bg-[var(--primary)] text-[var(--on-primary)]" : s === now ? "border-[var(--accent)] text-ink" : "border-line-2 text-ink-3"
                }`}
              >
                {s.done ? <Check size={12} aria-label={t("guide.done")} /> : i + 1}
              </span>
              <span className="min-w-0">
                <span className={`block ${s === now ? "font-semibold" : s.done ? "text-ink-3" : ""}`}>{t(`guide.${s.key}`)}</span>
                {!s.done && <span className="block text-ink-3">{t(`guide.${s.key}.body`)}</span>}
              </span>
            </Link>
          </li>
        ))}
      </ol>
    </section>
  );
}
