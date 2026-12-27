// What can be done with the devices picked in a rack: a bar across the foot of the window, as the
// device list has. Moving opens the sheet that gives them a place; the rest is done at once, on
// all of them or none.
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { ArrowRightLeft, RefreshCw, SlidersHorizontal, Trash2, X } from "lucide-react";
import { useState } from "react";
import { api, call, type S } from "../../api/client";
import { Status, useProblemText } from "../../components/Bits";
import { ChangeMany } from "../../components/ChangeMany";
import { CompareButton } from "../../components/CompareButton";
import { useCustomFields } from "../../components/Custom";
import { DeleteDevices } from "../../components/DeleteDevices";
import { Combo } from "../../components/Fields";
import { FootBar } from "../../components/FootBar";
import { useToast } from "../../components/Layer";
import { PowerMenu } from "../../components/Power";
import { useT } from "../../i18n";
import { rackKeys } from "./move";

const statuses = ["active", "planned", "staged", "offline", "decommissioning", "failed"] as const;

// Someone who may only look compares them, which changes nothing.
export function SelectBar({ devices, operator, power, onMove, onCollect, collecting, onClear }: { devices: S["Device"][]; operator: boolean; power: boolean; onMove: () => void; onCollect: () => void; collecting: boolean; onClear: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const problem = useProblemText();
  const [changing, setChanging] = useState(false);
  const custom = useCustomFields("device");
  const [deleting, setDeleting] = useState(false);
  const bulk = useMutation({
    mutationFn: (set: S["BulkSet"]) => call(api.POST("/devices/bulk", { body: { items: devices.map((d) => ({ id: d.id, version: d.version })), set } })),
    onSuccess: (r) => {
      toast(t("devices.bulk.done", { n: r.items.length }));
      for (const k of rackKeys) void qc.invalidateQueries({ queryKey: [k] });
    },
    onError: (e, set) => {
      void qc.invalidateQueries({ queryKey: ["devices"] });
      // The dialog says itself what was wrong.
      if (set.status) toast(problem(e), "bad");
    },
  });
  // A phone, and the narrowest window that holds all of it in one row, have no room for the signs.
  const sign = "max-sm:hidden lg:max-xl:hidden";
  return (
    <>
      <FootBar>
        <div className="frame flex flex-wrap items-center gap-2.5 py-3 lg:h-14 lg:pointer-coarse:h-16 lg:flex-nowrap lg:py-0">
          <span className="mr-2 font-medium whitespace-nowrap">{t("rack.selected", { n: devices.length })}</span>
          {/* On a phone the buttons share a row, without their signs, and the two lists the one
              under it; up to the width that holds all of it in one row they stand under the count. */}
          <div className="order-2 flex w-full flex-wrap gap-2.5 sm:items-center lg:order-1 lg:w-auto lg:flex-nowrap">
            {operator && (
              <>
                <button className="btn flex-auto sm:flex-none" onClick={onMove}>
                  <ArrowRightLeft size={14} className={sign} /> {t("rack.act.move")}
                </button>
                <button className="btn flex-auto sm:flex-none" onClick={onCollect} disabled={collecting}>
                  <RefreshCw size={14} className={sign} /> {t("devices.collect_now")}
                </button>
                {power && <PowerMenu devices={devices} onDone={onClear} className="flex-auto sm:flex-none" iconClass={sign} />}
                <div className="w-[calc(50%-5px)] sm:w-[150px]">
                  <Combo<(typeof statuses)[number] | "">
                    value=""
                    placeholder={t("devices.set_status")}
                    label={t("devices.set_status")}
                    onChange={(v) => v && bulk.mutate({ status: v })}
                    options={statuses.map((s) => ({ value: s, label: <Status status={s} />, text: t(`status.${s}`) }))}
                  />
                </div>
                <button className="btn flex-auto sm:flex-none" onClick={() => setChanging(true)}>
                  <SlidersHorizontal size={14} className={sign} /> {t("devices.change")}
                </button>
              </>
            )}
            <CompareButton ids={devices.map((d) => d.id)} className="flex-auto sm:flex-none" iconClass={sign} />
            {operator && (
              <button className="btn btn-danger flex-auto sm:flex-none" onClick={() => setDeleting(true)}>
                <Trash2 size={14} className={sign} /> {t("action.delete")}
              </button>
            )}
          </div>
          <button className="btn btn-quiet btn-icon order-1 ml-auto lg:order-2" onClick={onClear} aria-label={t("action.clear")} title={t("action.clear")}>
            <X size={16} />
          </button>
        </div>
      </FootBar>
      {deleting && <DeleteDevices devices={devices} onClose={() => setDeleting(false)} onDeleted={onClear} />}
      {changing && <ChangeMany devices={devices} fields={custom.fields} save={(set) => bulk.mutateAsync(set)} onDone={onClear} onClose={() => setChanging(false)} />}
    </>
  );
}
