// What a look learned of one machine, in a sheet beside the list: both its sides, with the key and
// the certificate that are trusted for it once it is added.
import type { ReactNode } from "react";
import { Sheet } from "../../components/Layer";
import { useT } from "../../i18n";
import type { Machine } from "../../lib/found";
import { RecordWord } from "./FoundTable";

export function MachineSheet({ machine: m, onClose }: { machine: Machine; onClose: () => void }) {
  const { t } = useT();
  const { ssh, bmc } = m;
  const mono = (v: ReactNode) => v && <span className="mono break-all">{v}</span>;
  const speaks = bmc ? [bmc.redfish && (bmc.redfish === "yes" ? "Redfish" : `Redfish ${bmc.redfish}`), bmc.ipmi && "IPMI"].filter(Boolean).join(", ") : "";
  // sign is how signing in to a side came out, with the server's own reason where there is one.
  const sign = (f: typeof ssh) =>
    f?.sign_in && (
      <>
        {t(`find.sign.${f.sign_in}`)}
        {f.sign_in_detail && <span className="mono block text-[12px] text-ink-3 [overflow-wrap:anywhere]">{f.sign_in_detail}</span>}
      </>
    );
  const dns = [...new Set([ssh?.name, bmc?.name])].filter((n) => n && n !== m.hostname).join(", ");
  const groups: [string, ReactNode][][] = [
    [
      [t("find.col.record"), <RecordWord m={m} />],
      [t("device.hostname"), mono(m.hostname)],
      [t("find.detail.dns"), mono(dns)],
      [t("device.manufacturer"), m.manufacturer],
      [t("device.model"), m.model],
      [t("device.serial"), mono(m.serial)],
      [t("find.detail.uuid"), mono(ssh?.uuid || bmc?.uuid)],
      [t("find.detail.trusted"), m.trusted && mono(m.trusted)],
    ],
    [
      [t("find.col.host"), ssh && mono(`${ssh.address}${ssh.port === 22 ? "" : `:${ssh.port}`}`)],
      [t("find.detail.also"), m.also.length > 0 && mono(m.also.join(", "))],
      [t("device.os"), ssh?.os],
      [t("find.detail.macs"), mono(ssh?.macs.join(", "))],
      [t("find.detail.banner"), mono(ssh?.banner)],
      [t("find.detail.host_key"), ssh?.fingerprint && mono(`${ssh.key_type} ${ssh.fingerprint}`)],
      [t("find.col.sign"), sign(ssh)],
    ],
    [
      [t("find.col.bmc"), bmc && mono(bmc.address)],
      [t("find.detail.speaks"), speaks],
      [t("find.detail.macs"), mono(bmc?.macs.join(", "))],
      [t("find.detail.banner"), mono(bmc?.banner)],
      [t("find.detail.certificate"), bmc?.fingerprint && mono([bmc.subject, bmc.fingerprint].filter(Boolean).join(" "))],
      [t("find.col.sign"), sign(bmc)],
    ],
  ];
  return (
    <Sheet title={m.name} onClose={onClose} width={480}>
      {/* The machine, its operating system and its BMC, a rule between them. */}
      <div className="flex flex-col gap-4 [&>*+*]:border-t [&>*+*]:border-line [&>*+*]:pt-4">
        {groups
          .map((rows) => rows.filter(([, v]) => v))
          .filter((rows) => rows.length > 0)
          .map((rows) => (
            <dl key={rows[0]![0]} className="grid grid-cols-[minmax(112px,auto)_1fr] gap-x-4 gap-y-2.5">
              {rows.map(([k, v]) => (
                <div key={k} className="contents">
                  <dt className="text-ink-3">{k}</dt>
                  <dd className="min-w-0">{v}</dd>
                </div>
              ))}
            </dl>
          ))}
      </div>
    </Sheet>
  );
}
