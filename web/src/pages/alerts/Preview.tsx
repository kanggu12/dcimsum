// What a channel as it stands in the form would have told of in the last days, and how a message of it reads: asked
// anew with every change of a condition.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { api, call, type S } from "../../api/client";
import { Segmented, useDebounced } from "../../components/Fields";
import { faultLine, ofIssue } from "../../lib/health";
import { HealthDot } from "../../components/Health";
import { ago, useT } from "../../i18n";
import { bodyOf, isWhole, type Form } from "./form";

const DAYS = 7;
// As many as say what it is about; the rest is counted.
const FEW = 5;

const strips: Record<string, string> = { critical: "var(--bad-dot)", warning: "var(--warn-dot)", good: "var(--ok-dot)", plain: "var(--off-dot)" };

export function Preview({ f, id }: { f: Form; id?: number }) {
  const ctx = useT();
  const { t, locale } = ctx;
  const [all, setAll] = useState(false);
  const [raw, setRaw] = useState<"message" | "raw">("message");
  // Without what is only for the way there: the address and the password are not asked for here.
  const { address: _a, secret: _s, ...body } = bodyOf({ ...f, name: f.name.trim() || "-", mail_port: /^\d+$/.test(f.mail_port) ? f.mail_port : "587" }, true);
  const asked = useDebounced(JSON.stringify({ ...body, ...(id ? { id } : {}) }), 250);
  const q = useQuery({
    queryKey: ["alert-preview", asked],
    queryFn: () => call(api.POST("/alert-channels/preview", { params: { query: { days: DAYS } }, body: JSON.parse(asked) as S["AlertTryInput"] })),
    enabled: isWhole(f),
    placeholderData: keepPreviousData,
    // The issues change by themselves; the sheet is not open for long.
    staleTime: 60_000,
    retry: false,
  });
  // While a condition says nothing yet, what the ones before it gave is not what it would tell.
  const p = isWhole(f) ? q.data : undefined;
  const m = p?.preview;
  const shown = p ? (all ? p.issues : p.issues.slice(0, FEW)) : [];
  return (
    <div className="flex flex-col gap-6" aria-live="polite">
      <section>
        <h2 className="mb-3">{t("alerts.would.title", { n: DAYS })}</h2>
        <p className={`text-ink-2 ${q.isPlaceholderData ? "opacity-60" : ""}`}>{!isWhole(f) ? t("alerts.would.pick") : p ? (p.total ? t(p.messages === 1 ? "alerts.would.one" : "alerts.would", { n: p.total, m: p.messages }) : t("alerts.would.none")) : q.isError ? t("alerts.would.failed") : t("loading")}</p>
        {shown.length > 0 && (
          <ul className={`mt-3 border-t border-line-soft ${q.isPlaceholderData ? "opacity-60" : ""}`}>
            {shown.map((i) => (
              <li key={i.id} className="border-b border-line-soft">
                <span className="flex min-h-8 items-center gap-2.5 py-1">
                  <HealthDot state={i.closed_at ? "unknown" : i.level} title={i.closed_at ? t("issues.ended") : undefined} />
                  <span className="min-w-0 flex-1 truncate" title={`${ofIssue(i)}, ${faultLine(t, locale, i)}`}>
                    <span className="font-medium">{ofIssue(i)}</span> <span className="text-ink-2">{faultLine(t, locale, i)}</span>
                  </span>
                  <span className="flex-none text-ink-3">{ago(ctx, i.told_at)}</span>
                </span>
              </li>
            ))}
          </ul>
        )}
        {p && p.total > FEW && (
          <button type="button" className="btn btn-quiet btn-sm btn-flush mt-2" onClick={() => setAll(!all)}>
            {all ? t("alerts.would.few") : t("alerts.would.all", { n: Math.min(p.total, p.issues.length) })}
          </button>
        )}
      </section>
      {m && (
        <section>
          <div className="mb-3 flex flex-wrap items-center gap-x-4 gap-y-1">
            <h2>{t("alerts.preview.title")}</h2>
            {!m.real && <span className="text-ink-3">{t("alerts.preview.example")}</span>}
            <span className="ml-auto">
              <Segmented label={t("alerts.preview.title")} value={raw} onChange={setRaw} options={(["message", "raw"] as const).map((v) => ({ value: v, label: t(`alerts.preview.${v}`) }))} />
            </span>
          </div>
          {raw === "raw" ? (
            <pre className="mono max-h-[420px] overflow-auto bg-panel-2 p-4 text-[12px] leading-[18px] whitespace-pre-wrap text-ink-2 [overflow-wrap:anywhere]">{f.kind === "email" ? m.plain : JSON.stringify(m.payload, null, 2)}</pre>
          ) : (
            <Message m={m} mail={f.kind === "email"} />
          )}
        </section>
      )}
    </div>
  );
}

// Message is a message as it reads where it arrives: the title, and a strip beside each line in the colour it has there.
function Message({ m, mail }: { m: S["MessagePreview"]; mail: boolean }) {
  return (
    <div className="bg-panel-2 p-4">
      {mail ? (
        <p className="mb-3 border-b border-line-soft pb-3 font-medium [overflow-wrap:anywhere]">{m.subject}</p>
      ) : (
        <p className="mb-3 font-medium [overflow-wrap:anywhere]">
          {m.site}: {m.title}
        </p>
      )}
      {m.body && <p className="mb-3 text-ink-2">{m.body}</p>}
      <ul className="flex flex-col gap-2.5">
        {m.parts.flatMap((part, n) => [
          part.head && (
            <li key={`h${n}`} className="font-medium">
              {part.head}
            </li>
          ),
          ...part.lines.map((l, i) => (
            <li key={`${n}.${i}`} className="border-l-[3px] pl-3" style={{ borderColor: strips[l.tone] }}>
              <p className="[overflow-wrap:anywhere]">
                {l.level && <span className="mr-2 font-medium">{l.level}</span>}
                {l.what}
              </p>
              {l.where && <p className="text-xs text-ink-3">{l.where}</p>}
            </li>
          )),
          part.rest && (
            <li key={`r${n}`} className="text-ink-3">
              {part.rest}
            </li>
          ),
        ])}
      </ul>
      {(m.ack || m.link) && (
        <p className="mt-3 flex gap-4 text-ink-2">
          {m.ack && <span className="underline decoration-line-2 underline-offset-2">{m.ack_text}</span>}
          {m.link && <span className="underline decoration-line-2 underline-offset-2">{m.link_text}</span>}
        </p>
      )}
    </div>
  );
}
