// What the rule in the form would do with the devices there are: which it matches, and which of
// them would really get its credential, since a device's own choice and a stronger rule come
// first. A pattern with a slip in it shows here, before it hands a password to the wrong hosts.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { api, call, type S } from "../../api/client";
import { FormSection } from "../../components/EditSheet";
import { useSaveCredentials } from "../../components/OwnCredentials";
import { useDebounced } from "../../components/Fields";
import { Confirm, useToast } from "../../components/Layer";
import { Sk } from "../../components/Skeleton";
import { useT } from "../../i18n";

const named = 8;

// saved is whether the rule is as it is kept: devices are not handed to one that is only typed.
export function RulePreview({ id, rule, saved }: { id?: number; rule: S["CredentialRuleInput"]; saved: boolean }) {
  const { t } = useT();
  const value = rule.match === "all" ? "" : (rule.value ?? "").trim();
  // The credential is left out: changing only it changes nothing of the answer.
  const typed = JSON.stringify({ id: id ?? 0, purpose: rule.purpose, match: rule.match, value, priority: rule.priority ?? 0 } satisfies S["RuleTry"]);
  const ask = useDebounced(typed, 300);
  const ready = rule.match === "all" || value !== "";
  const q = useQuery({
    queryKey: ["credential-rules", "preview", ask],
    queryFn: () => call(api.POST("/credential-rules/preview", { params: { query: { limit: named } }, body: JSON.parse(ask) as S["RuleTry"] })),
    enabled: ready,
    placeholderData: keepPreviousData,
    // A value half typed is refused, and asking again does not make it right.
    retry: false,
  });
  const p = ready && !q.isError ? q.data : undefined;
  // Those that have a credential of their own are asked for by name when they are to follow the rules, a thousand at a time:
  // who follows them by then is not among the next.
  const save = useSaveCredentials();
  const toast = useToast();
  const [asking, setAsking] = useState(false);
  const follow = async () => {
    for (let n = 0; ; ) {
      const some = (await call(api.POST("/credential-rules/preview", { params: { query: { limit: 1000, own: true } }, body: JSON.parse(ask) as S["RuleTry"] }))).devices;
      if (some.length > 0) await save(some, { [rule.purpose]: 0 });
      n += some.length;
      if (some.length < 1000) return void toast(t("access.preview.followed", { n }));
    }
  };
  // The numbers of the rule as it was a moment ago stay, dimmed, until those of now are here.
  const old = typed !== ask || q.isPlaceholderData;
  const line = (label: string, n: number, strong = false) => (
    <div className="contents" key={label}>
      <dt className={strong ? "" : "text-ink-2"}>{label}</dt>
      <dd className={`num text-right ${strong ? "font-medium" : "text-ink-2"}`}>{t("access.preview.n", { n })}</dd>
    </div>
  );
  return (
    <FormSection title={t("access.preview.title")}>
      <div className="col-span-2" aria-live="polite">
        {!ready || q.isError ? (
          <p className="text-ink-2">{t("access.preview.unready")}</p>
        ) : !p ? (
          <Sk h={120} />
        ) : p.matched === 0 ? (
          <p className="text-warn">{t("access.preview.none")}</p>
        ) : (
          <div aria-busy={old} className={`transition-opacity duration-150 ${old ? "opacity-50" : ""}`}>
            <dl className="grid grid-cols-[1fr_auto] gap-x-4 gap-y-2.5">
              {line(t("access.preview.matched"), p.matched)}
              {line(t("access.preview.used"), p.used, true)}
              {p.own > 0 && line(t("access.preview.own"), p.own)}
              {id !== undefined && saved && p.own > 0 && (
                <dd className="col-span-2 -mt-1">
                  <button type="button" className="text-ink-2 underline decoration-line-2 underline-offset-2 hover:text-ink hover:decoration-[var(--ink)]" disabled={old} onClick={() => setAsking(true)}>
                    {t("access.preview.follow")}
                  </button>
                </dd>
              )}
              {p.beaten.map((b) => line(t("access.preview.beaten", { name: b.rule.credential_name, priority: b.rule.priority ?? 0 }), b.devices))}
              {p.no_address > 0 && line(t(`access.preview.no_address.${rule.purpose === "ssh" ? "host" : rule.purpose}`), p.no_address)}
            </dl>
            <ul className="mt-4 border border-line">
              {p.devices.map((d) => (
                <li key={d.id} className="flex items-baseline gap-3 border-b border-line px-3 py-1.5 last:border-b-0">
                  <span className="min-w-0 flex-1 truncate">{d.name}</span>
                  <span className="mono hidden text-ink-2 sm:inline">{d.address}</span>
                  <span className={`w-[150px] flex-none truncate text-right ${d.via === "this" ? "" : "text-ink-3"}`}>{d.via === "this" ? t("access.preview.this") : d.credential_name}</span>
                </li>
              ))}
              {p.matched > p.devices.length && <li className="px-3 py-1.5 text-ink-2">{t("access.preview.more", { n: p.matched - p.devices.length })}</li>}
            </ul>
          </div>
        )}
      </div>
      {asking && p && (
        <Confirm title={t("access.preview.follow.title", { n: p.own })} body={t("access.preview.follow.body", { purpose: t(`access.purpose.${rule.purpose}`) })} action={t("access.preview.follow.do")} danger={false} onConfirm={follow} onClose={() => setAsking(false)} />
      )}
    </FormSection>
  );
}
