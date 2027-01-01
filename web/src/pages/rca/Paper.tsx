// The report on paper, for those who read it and do not look things up: what it comes to, what people wrote, and the lines
// of the timeline that tell the story.
import { Fragment, useEffect, useState } from "react";
import { api } from "../../api/client";
import { By } from "../../components/By";
import { Facts, PaperDialog, type Say } from "../../components/Paper";
import { Prose } from "../../components/Prose";
import { formatTime, loadWords, useT, type Locale } from "../../i18n";
import { duration, useCatalog } from "../../lib/facts";
import { nameOf, save } from "../../lib/file";
import { byModel, byRole, isEmpty, onPaper, rcaText, sayEntry, type Entry, type Rca } from "../../lib/rca";

export function RcaPaper({ rca: r, onClose }: { rca: Rca; onClose: () => void }) {
  const { t, tz } = useT();
  const catalog = useCatalog().data;
  const fact = (key: string) => catalog?.find((f) => f.key === key);
  // The words of both languages, as the paper is read in either.
  const [, setBoth] = useState(false);
  useEffect(() => void Promise.all([loadWords("en"), loadWords("ko")]).then(() => setBoth(true), () => {}), []);
  const file = (format: "csv" | "xlsx") => async () => {
    const { data, response } = await api.GET("/rcas/export", { params: { query: { id: r.id, format } }, parseAs: "blob" });
    if (!response.ok || !data) throw new Error("no file");
    save(data as unknown as Blob, nameOf(response, `rca-${r.id}.${format}`));
  };
  const time = (lang: Locale) => (iso: string) => formatTime({ locale: lang, tz, t }, iso, "dated");
  return (
    <PaperDialog
      title={t("rca.paper")}
      name={`RCA ${r.id} ${r.title}`}
      text={(say, lang) => rcaText(say, lang, r, time(lang), (s) => duration(lang, s), fact)}
      files={[
        { label: "Excel (.xlsx)", run: file("xlsx") },
        { label: "CSV (.csv)", run: file("csv") },
      ]}
      onClose={onClose}
    >
      {(say, lang) => <ReportPaper rca={r} t={say} lang={lang} time={time(lang)} said={(e) => sayEntry(say, lang, e, time(lang), fact)} />}
    </PaperDialog>
  );
}

export function ReportPaper({ rca: r, t, lang, time, said }: { rca: Rca; t: Say; lang: Locale; time: (iso: string) => string; said: (e: Entry) => ReturnType<typeof sayEntry> }) {
  const n = r.numbers;
  const { list, left } = onPaper(r.entries);
  return (
    <article className="doc">
      <header className="!grid-cols-1 !gap-0">
        <p>{t("rca.paper.title")}</p>
        <h1>{r.title}</h1>
      </header>
      <div className="doc-two">
        <Facts
          of={[
            [t("rca.field.started"), r.started_at && time(r.started_at)],
            [t("rca.field.noticed"), r.noticed_at && `${time(r.noticed_at)}${n.noticed_s ? ` (+${duration(lang, n.noticed_s)})` : ""}`],
            [t("rca.field.ended"), r.ended_at ? time(r.ended_at) : t("rca.not_over")],
            [t(r.ended_at ? "rca.lasted" : "rca.lasting"), <b key="l">{duration(lang, n.lasted_s)}</b>],
            [t("rca.down"), n.down_s > 0 && duration(lang, n.down_s)],
          ]}
        />
        <Facts
          of={[
            [t("rca.severity"), <b key="s">{t(`rca.severity.${r.severity}`)}</b>],
            [t("rca.paper.state"), t(`rca.state.${r.state}`)],
            [t("rca.paper.by"), r.by && <By key="b" of={r.by} />],
            [t("rca.of"), byModel(r.things).join("\n")],
          ]}
        />
      </div>
      {(["summary", "impact"] as const).map((part) => !isEmpty(r, part) && <Words key={part} title={t(`rca.${part}`)} text={r[part]!} />)}
      {!isEmpty(r, "causes") && (
        <section>
          <h2>{t("rca.causes")}</h2>
          <table>
            <tbody>
              {byRole(r.causes).map(({ cause: c, at }) => (
                <tr key={at}>
                  <td className="w-[124px]">
                    <b>{t(`rca.role.${c.role}`)}</b>
                    <div>{t(`rca.kind.${c.kind}`)}</div>
                  </td>
                  <td>
                    <Prose text={c.text} />
                    {(c.whys?.length ?? 0) > 0 && (
                      <ol className="mt-1">
                        {c.whys!.map((w, i) => (
                          <li key={i} style={{ paddingLeft: Math.min(i, 5) * 14 }}>
                            {i + 1}. {w}
                          </li>
                        ))}
                      </ol>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      )}
      {!isEmpty(r, "actions") && (
        <section>
          <h2>{t("rca.actions")}</h2>
          <table>
            <thead>
              <tr>
                <th className="w-[124px]">{t("rca.kind")}</th>
                <th>{t("rca.action.text")}</th>
                <th className="w-[110px]">{t("rca.action.owner")}</th>
                <th className="w-[92px]">{t("rca.action.due")}</th>
                <th className="w-[92px]">{t("rca.action.done_on")}</th>
              </tr>
            </thead>
            <tbody>
              {r.actions!.map((a, i) => (
                <tr key={i}>
                  <td>{t(`rca.remedy.${a.kind}`)}</td>
                  <td>
                    <Prose text={a.text} />
                    {(a.work || a.rma) && <div>{[a.work && `${t("rca.action.work")}: ${a.work.name}`, a.rma && `RMA: ${a.rma.name}`].filter(Boolean).join(", ")}</div>}
                  </td>
                  <td>{a.owner}</td>
                  <td className="tabular-nums">{a.due_on}</td>
                  <td className="tabular-nums">{a.done_on}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      )}
      {!isEmpty(r, "lessons") && <Words title={t("rca.lessons")} text={r.lessons!} />}
      {list.length > 0 && (
        <section>
          <h2>{t("rca.timeline")}</h2>
          <table>
            <thead>
              <tr>
                <th className="w-[124px]">{t("rca.paper.when")}</th>
                <th className="w-[120px]">{t("rca.paper.device")}</th>
                <th>{t("rca.paper.what")}</th>
              </tr>
            </thead>
            <tbody>
              {list.map((e) => {
                const s = said(e);
                return (
                  <tr key={e.id}>
                    <td className="tabular-nums">{time(e.at)}</td>
                    <td>{e.device_name}</td>
                    <td>
                      {e.kind === "note" ? (
                        <Prose text={s.text} />
                      ) : (
                        <Fragment>
                          {e.pinned ? <b>{s.kind}</b> : s.kind}: {[s.text, s.more].filter(Boolean).join(", ")}
                        </Fragment>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
          {left > 0 && <p className="doc-note">{t("rca.paper.left_out", { n: left })}</p>}
        </section>
      )}
    </article>
  );
}

function Words({ title, text }: { title: string; text: string }) {
  return (
    <section>
      <h2>{title}</h2>
      <Prose text={text} />
    </section>
  );
}
