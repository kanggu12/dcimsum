// The credential that devices have of their own for a way of collecting, which goes before every rule, or none of their own: then
// the rules give them one. For one device from its page, for many beside what else is changed of them.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api, call, type S } from "../api/client";
import { useT } from "../i18n";
import { kindsFor, purposes, type Purpose } from "../lib/creds";
import { hasWay } from "../lib/ways";
import { ProblemLine } from "./Bits";
import { Combo, Field } from "./Fields";
import { Dialog, useToast } from "./Layer";

// AS_IS changes nothing. 0 is none of their own, as the server takes it.
export const AS_IS = -1;
export type Picks = Partial<Record<Purpose, number>>;

// purposesOf are the ways that one of the devices is reached. What outlets are switched with is the PDU's alone.
const purposesOf = (devices: S["Device"][]) => purposes.filter((p) => devices.some((d) => (p === "snmp_write" ? d.kind === "pdu" && hasWay(d, "snmp") : hasWay(d, p))));

export function useSaveCredentials() {
  const qc = useQueryClient();
  return async (devices: { id: number }[], picks: Picks) => {
    for (const [purpose, credential] of Object.entries(picks) as [Purpose, number][]) {
      if (credential === AS_IS) continue;
      await call(api.POST("/devices/credentials", { body: { device_ids: devices.map((d) => d.id), purpose, credential_id: credential } }));
    }
    for (const key of ["device-credentials", "credentials", "credential-uses", "credential-rules"]) qc.invalidateQueries({ queryKey: [key] });
  };
}

// CredentialPicks is a field for each way that one of the devices has. now is what one device has, and is not given for many.
export function CredentialPicks({ devices, picks, now, onPicks }: { devices: S["Device"][]; picks: Picks; now?: S["ResolvedCredential"][]; onPicks: (p: Picks) => void }) {
  const { t } = useT();
  const creds = useQuery({ queryKey: ["credentials"], queryFn: () => call(api.GET("/credentials")) }).data?.items ?? [];
  return purposesOf(devices).map((p) => {
    const own = now?.find((c) => c.purpose === p && c.via === "device")?.credential_id ?? 0;
    return (
      <Field key={p} label={t("creds.own.for", { purpose: t(`access.purpose.${p}`) })}>
        {(id) => (
          <Combo<number>
            id={id}
            value={picks[p] ?? (now ? own : AS_IS)}
            onChange={(v) => onPicks({ ...picks, [p]: v })}
            options={[
              ...(now ? [] : [{ value: AS_IS, label: t("devices.change.as_is") }]),
              { value: 0, label: t("creds.own.rules"), rule: true },
              ...creds.filter((c) => kindsFor[p].includes(c.kind)).map((c) => ({ value: c.id, label: c.name, text: c.name, hint: c.username })),
            ]}
          />
        )}
      </Field>
    );
  });
}

// OwnCredentials is the dialog of one device.
export function OwnCredentials({ device, now, onClose }: { device: S["Device"]; now: S["ResolvedCredential"][]; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const [picks, setPicks] = useState<Picks>({});
  const save = useSaveCredentials();
  const go = useMutation({
    mutationFn: () => save([device], picks),
    onSuccess: () => {
      toast(t("creds.own.saved", { name: device.name }));
      onClose();
    },
  });
  return (
    <Dialog
      title={t("creds.own.title", { name: device.name })}
      onClose={onClose}
      hold={() => go.isPending}
      actions={
        <>
          <button className="btn" onClick={onClose} disabled={go.isPending}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" onClick={() => go.mutate()} disabled={go.isPending || !Object.keys(picks).length}>
            {go.isPending ? t("action.saving") : t("action.save")}
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-4 pt-1">
        <CredentialPicks devices={[device]} picks={picks} now={now} onPicks={setPicks} />
        {go.error && <ProblemLine error={go.error} />}
      </div>
    </Dialog>
  );
}
