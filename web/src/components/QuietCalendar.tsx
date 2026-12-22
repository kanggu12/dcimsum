// The address at which a calendar program reads the maintenance windows: whether there is one, and the
// buttons that make, replace and end it. The address itself is shown once, when it is made.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api, call } from "../api/client";
import { ago, formatTime, useT } from "../i18n";
import { ErrorNote, useProblemText } from "./Bits";
import { Confirm, Dialog, useToast } from "./Layer";
import { Once } from "./Once";
import { SkText } from "./Skeleton";

export function QuietCalendar() {
  const ctx = useT();
  const { t, locale } = ctx;
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  // Nobody tells the pages when a program reads it, so it is asked for each time the sheet is opened.
  const q = useQuery({ queryKey: ["calendar"], queryFn: () => call(api.GET("/calendar")), staleTime: 0 });
  const [ask, setAsk] = useState<"replace" | "off" | null>(null);
  const [busy, setBusy] = useState(false);
  const [url, setUrl] = useState("");
  const make = async () => {
    const { url, ...now } = await call(api.POST("/calendar", { body: { locale } }));
    qc.setQueryData(["calendar"], now);
    setUrl(url);
  };
  const first = async () => {
    setBusy(true);
    try {
      await make();
    } catch (e) {
      toast(problem(e), "bad");
    } finally {
      setBusy(false);
    }
  };
  const has = q.data?.created_at;
  return (
    <>
      <p className="text-ink-2">{t("calendar.body")}</p>
      {q.error && !q.data ? (
        <div className="mt-3">
          <ErrorNote error={q.error} retry={() => q.refetch()} />
        </div>
      ) : (
        // The words and the buttons keep the height of the buttons, so that nothing moves when one changes.
        <div className="mt-3 flex min-h-8 flex-wrap items-center gap-x-4 gap-y-2">
          {!q.data ? (
            <SkText w={180} />
          ) : !has ? (
            <button type="button" className="btn" disabled={busy} onClick={first}>
              {t("calendar.make")}
            </button>
          ) : (
            <>
              <span className="min-w-0 flex-1">
                {t("calendar.made", { at: formatTime(ctx, has) })}
                <span className="text-ink-2">{", " + (q.data.used_at ? t("calendar.read", { ago: ago(ctx, q.data.used_at) }) : t("calendar.unread"))}</span>
              </span>
              <span className="flex flex-none gap-2.5">
                <button type="button" className="btn btn-sm" onClick={() => setAsk("replace")}>
                  {t("calendar.replace")}
                </button>
                <button type="button" className="btn btn-sm" onClick={() => setAsk("off")}>
                  {t("calendar.off")}
                </button>
              </span>
            </>
          )}
        </div>
      )}
      {ask === "replace" && <Confirm title={t("calendar.replace.title")} body={t("calendar.replace.body")} action={t("calendar.replace")} danger={false} onConfirm={make} onClose={() => setAsk(null)} />}
      {ask === "off" && (
        <Confirm
          title={t("calendar.off.title")}
          body={t("calendar.off.body")}
          action={t("calendar.off")}
          onConfirm={async () => {
            await call(api.DELETE("/calendar"));
            qc.setQueryData(["calendar"], { created_at: null, used_at: null });
            toast(t("calendar.off.done"));
          }}
          onClose={() => setAsk(null)}
        />
      )}
      {url && !ask && (
        <Dialog
          title={t("calendar.reveal.title")}
          onClose={() => setUrl("")}
          keep
          width={520}
          actions={
            <button type="button" className="btn btn-primary" onClick={() => setUrl("")}>
              {t("account.reveal.done")}
            </button>
          }
        >
          <p>{t("calendar.reveal.body")}</p>
          <Once text={url} label={t("calendar.reveal.title")} />
        </Dialog>
      )}
    </>
  );
}
