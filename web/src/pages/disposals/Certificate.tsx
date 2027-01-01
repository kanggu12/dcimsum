// The paper of a device that has left: what it was, where it went, and what was done with each of its disks.
import { Facts, PaperDialog, type Say } from "../../components/Paper";
import { Prose } from "../../components/Prose";
import { useT, type Locale } from "../../i18n";
import { withUnit } from "../../lib/facts";
import { modelOf } from "../../lib/rma";
import type { S } from "../../api/client";

export type Disposal = S["Disposal"];

export function Certificate({ of, onClose }: { of: Disposal[]; onClose: () => void }) {
  const { t } = useT();
  return (
    <PaperDialog title={t("disposal.paper")} name={`${t("disposal.paper")} ${of.length === 1 ? of[0]!.name : of.length}`} onClose={onClose}>
      {(say, lang) => of.map((d) => <Sheet key={d.id} d={d} t={say} lang={lang} />)}
    </PaperDialog>
  );
}

function Sheet({ d, t, lang }: { d: Disposal; t: Say; lang: Locale }) {
  const disks = d.disks ?? [];
  return (
    <article className="doc">
      <header>
        <div>
          <h1>{t("disposal.paper")}</h1>
          <p>{d.name}</p>
        </div>
        <Facts
          of={[
            [t("disposal.field.document"), d.document],
            [t(d.done_on ? "disposal.field.done_on" : "disposal.field.planned_on"), d.done_on || d.planned_on],
          ]}
        />
      </header>
      <div className="doc-two">
        <Facts
          of={[
            [t("device.kind"), d.kind && t(`kind.${d.kind}`)],
            [t("device.model"), modelOf(d)],
            [t("device.serial"), d.serial],
            [t("device.asset_tag"), d.asset_tag],
            [t("disposal.field.bought_on"), d.bought_on],
          ]}
        />
        <Facts
          of={[
            [t("disposal.field.place"), d.place],
            [t("disposal.field.way"), t(`disposal.way.${d.way ?? "recycled"}`)],
            [t("disposal.field.receiver"), d.receiver],
            [t("disposal.field.done_by"), d.done_by],
          ]}
        />
      </div>
      {disks.length > 0 && (
        <table>
          <thead>
            <tr>
              <th>{t("rma.part.disk")}</th>
              <th>{t("device.model")}</th>
              <th>{t("device.serial")}</th>
              <th>{t("disposal.disk.erased")}</th>
              <th>{t("disposal.disk.on")}</th>
              <th>{t("disposal.disk.by")}</th>
              <th>{t("disposal.disk.certificate")}</th>
            </tr>
          </thead>
          <tbody>
            {disks.map((k, i) => (
              <tr key={i}>
                <td>{k.name}</td>
                <td>
                  {k.model} {k.size_bytes ? <span className="whitespace-nowrap">{withUnit(lang, k.size_bytes, "bytes")}</span> : null}
                </td>
                <td className="mono">{k.serial}</td>
                <td>{t(`disposal.erased.${k.erased ?? "none"}`)}</td>
                <td>{k.erased_on}</td>
                <td>{k.erased_by}</td>
                <td>{k.certificate}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {d.note && <Prose text={d.note} className="doc-note" />}
      {/* Whoever hands it over and whoever takes it put their names here. */}
      <div className="doc-signs">
        <span>{t("disposal.sign.gave")}</span>
        <span>{t("disposal.sign.took")}</span>
      </div>
    </article>
  );
}
