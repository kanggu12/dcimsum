// Where the other end of a power cable goes, asked of whoever is at the rack: a move plans the cable, and which outlet it
// goes into is known by the one who plugs it in. It is written into the step, and then the step is done. The outlet can be
// left open, as before.
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { ApiError, api, call, ifMatch, type S } from "../../api/client";
import { DevicePicker } from "../../components/DevicePicker";
import { useFieldText } from "../../components/EditSheet";
import { Combo, Field } from "../../components/Fields";
import { Dialog } from "../../components/Layer";
import { PortField } from "../../components/PortField";
import { ProblemLine } from "../../components/Bits";
import { useT } from "../../i18n";
import type { Order, Step } from "../../lib/work";

// isOpen is whether a step plugs in a power cable whose other end nobody has decided.
export const isOpen = (s: Step): boolean => s.kind === "connect" && s.cable?.kind === "power" && !s.cable.b && !!s.cable.a.device_id;

const OTHER = 0;

export function OpenEnd({ order, step, onClose, onGo }: { order: Order; step: Step; onClose: () => void; onGo: (s: Step) => void }) {
  const { t } = useT();
  const cable = step.cable!;
  // The rack it stands in now, after the step that took it there.
  const from = useQuery({ queryKey: ["device", cable.a.device_id], queryFn: () => call(api.GET("/devices/{id}", { params: { path: { id: cable.a.device_id! } } })) });
  const rack = from.data?.rack_id ?? 0;
  const pdus = useQuery({ queryKey: ["devices", { rack, kind: "pdu" }], queryFn: () => call(api.GET("/devices", { params: { query: { rack, kind: ["pdu"], limit: 100 } } })), enabled: rack > 0 });
  const here = pdus.data?.items ?? [];
  // Null until one is picked; the only PDU of the rack is the one.
  const [picked, setPicked] = useState<{ id: number; name: string } | null>(null);
  const [other, setOther] = useState(false);
  const [port, setPort] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const { fe } = useFieldText(err instanceof ApiError ? err : null);
  const to = picked ?? (!other && here.length === 1 ? { id: here[0]!.id, name: here[0]!.name } : null);
  const go = async () => {
    setBusy(true);
    setErr(null);
    try {
      const { a, b: _, ...rest } = cable;
      const body = { kind: step.kind, text: step.text, face: step.face || "front", cable: { ...rest, a: { device_id: a.device_id, port: a.port }, b: { device_id: to!.id, port: port.trim() } } } as S["WorkStepInput"];
      onGo(await call(api.PUT("/work-orders/{id}/steps/{step}", { params: { path: { id: order.id, step: step.id } }, body, headers: ifMatch(step.version) })));
    } catch (e) {
      setErr(e);
      setBusy(false);
    }
  };
  const said = fe("cable.b.port") ?? fe("cable.b.device_id");
  return (
    <Dialog
      title={t("work.open.title", { name: `${cable.a.device_name ?? from.data?.name ?? ""} ${cable.a.port}`.trim() })}
      onClose={onClose}
      hold={() => busy}
      actions={
        <>
          <button className="btn mr-auto" onClick={() => onGo(step)} disabled={busy}>
            {t("work.open.unknown")}
          </button>
          <button className="btn" onClick={onClose} disabled={busy}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" onClick={() => void go()} disabled={busy || !to || !port.trim()}>
            {busy ? t("action.saving") : t("work.step.mark")}
          </button>
        </>
      }
    >
      <div className="grid grid-cols-1 gap-4 pt-1 sm:grid-cols-2">
        <Field label={t("kind.pdu")} error={fe("cable.b.device_id")}>
          {(id) =>
            other || (pdus.data && here.length === 0) || (from.data && !rack) ? (
              <DevicePicker id={id} value={to?.id ?? null} name={to?.name ?? ""} kinds={["pdu", "ups"]} onChange={(d, name) => (setPicked(d ? { id: d, name } : null), setPort(""))} placeholder={t("work.step.pick.device")} />
            ) : (
              <Combo<number>
                id={id}
                value={to?.id ?? -1}
                placeholder={t("work.step.pick.device")}
                onChange={(v) => {
                  setPort("");
                  if (v === OTHER) return setOther(true);
                  setPicked({ id: v, name: here.find((d) => d.id === v)?.name ?? "" });
                }}
                // One in another rack is asked for by its name.
                options={[...here.map((d) => ({ value: d.id, label: d.name, text: d.name })), { value: OTHER, label: t("work.open.other"), rule: true }]}
              />
            )
          }
        </Field>
        <Field label={t("work.open.outlet")} error={fe("cable.b.port")}>
          {(id) => <PortField id={id} device={to?.id ?? 0} value={port} onChange={setPort} invalid={!!fe("cable.b.port")} />}
        </Field>
      </div>
      {err != null && !said && (
        <div className="mt-3">
          <ProblemLine error={err} />
        </div>
      )}
    </Dialog>
  );
}
