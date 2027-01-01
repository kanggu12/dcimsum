// The statement for the vendor: who asks, under which numbers, and for each part what it is, of which machine, what is
// wrong with it and what shows it.
import { Fragment, useEffect, useState } from "react";
import { PaperDialog, Facts, type Say } from "../../components/Paper";
import { api } from "../../api/client";
import { useThisDay } from "../../components/Calendar";
import { Prose } from "../../components/Prose";
import { loadWords, useT, type Locale } from "../../i18n";
import { nameOf, save } from "../../lib/file";
import { deviceLine, faultOf, modelOf, partName, returnTo, shipTo, statementText, type Rma } from "../../lib/rma";

export function Statement({ rma: r, onClose }: { rma: Rma; onClose: () => void }) {
  const { t } = useT();
  const today = useThisDay();
  // What an issue said is known for that in either language, whichever it was written in.
  const [, setBoth] = useState(false);
  useEffect(() => void Promise.all([loadWords("en"), loadWords("ko")]).then(() => setBoth(true), () => {}), []);
  const file = (format: "csv" | "xlsx") => async () => {
    const { data, response } = await api.GET("/rmas/export", { params: { query: { id: r.id, format } }, parseAs: "blob" });
    if (!response.ok || !data) throw new Error("no file");
    save(data as unknown as Blob, nameOf(response, `rma-${r.id}.${format}`));
  };
  return (
    <PaperDialog
      title={t("rma.statement")}
      name={`RMA ${r.rma_number || r.case_number || r.id} ${r.vendor}`}
      text={(say, lang) => statementText(say, r, today, lang)}
      files={[
        { label: "Excel (.xlsx)", run: file("xlsx") },
        { label: "CSV (.csv)", run: file("csv") },
      ]}
      onClose={onClose}
    >
      {(say, lang) => <StatementPaper r={r} t={say} lang={lang} today={today} />}
    </PaperDialog>
  );
}

export function StatementPaper({ r, t, lang, today }: { r: Rma; t: Say; lang: Locale; today: string }) {
  return (
    <article className="doc">
      <header>
        <div>
          <h1>{t("rma.doc.title")}</h1>
          <p>{r.vendor}</p>
        </div>
        <Facts
          of={[
            [t("rma.field.number"), r.rma_number],
            [t("rma.field.case"), r.case_number],
            [t("rma.field.kind"), t(`rma.kind.${r.kind ?? "advance"}`)],
            // The statement goes out before it is asked for, and is of the day it is printed until then.
            [t("rma.doc.on"), r.requested_on || today],
          ]}
        />
      </header>
      <div className="doc-two">
        <Facts
          of={[
            [t("rma.field.contact"), r.contact],
            [t("rma.field.ship_to"), shipTo(r)],
          ]}
        />
        <Facts
          of={[
            [t("rma.field.contract"), r.contract],
            [t("rma.field.vendor_contact"), r.vendor_contact],
            [t("rma.field.return_to"), returnTo(r)],
          ]}
        />
      </div>
      <table>
        <thead>
          <tr>
            <th>{t("rma.doc.device")}</th>
            <th>{t("rma.doc.part")}</th>
            <th>{t("device.model")}</th>
            <th>{t("device.serial")}</th>
          </tr>
        </thead>
        <tbody>
          {r.items.map((it, i) => (
            <Fragment key={i}>
              <tr>
                <td>
                  <b>{deviceLine(it)}</b>
                  {it.device_serial && <div className="mono">{it.device_serial}</div>}
                  {it.asset_tag && (
                    <div>
                      {t("device.asset_tag")} {it.asset_tag}
                    </div>
                  )}
                  {it.place && <div>{it.place}</div>}
                  {it.warranty_ends && (
                    <div>
                      {t("devices.col.warranty")} {it.warranty_ends}
                    </div>
                  )}
                </td>
                <td>{partName(t, it)}</td>
                <td>
                  {modelOf(it)}
                  {it.part_number && <div className="mono">P/N {it.part_number}</div>}
                  {it.firmware && (
                    <div>
                      {t("rma.field.firmware")} <span className="mono">{it.firmware}</span>
                    </div>
                  )}
                </td>
                <td className="mono">
                  <b>{it.serial}</b>
                </td>
              </tr>
              {(it.fault || it.evidence) && (
                <tr>
                  <td colSpan={4} className="doc-said">
                    {it.fault && <Prose text={faultOf(it, lang)} />}
                    {it.evidence && <pre>{it.evidence}</pre>}
                  </td>
                </tr>
              )}
            </Fragment>
          ))}
        </tbody>
      </table>
      {r.note && <Prose text={r.note} className="doc-note" />}
    </article>
  );
}

