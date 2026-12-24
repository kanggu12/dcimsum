// What can be done with the devices picked in a rack: a bar across the foot of the window, as the
// device list has. Moving opens the sheet that gives them a place; the rest is done at once, on
// all of them or none.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowRightLeft, RefreshCw, Tags, Trash2, X } from "lucide-react";
import { useState } from "react";
import { api, call, type S } from "../../api/client";
import { Status, useProblemText } from "../../components/Bits";
import { CompareButton } from "../../components/CompareButton";
import { DeleteDevices } from "../../components/DeleteDevices";
import { Combo, Field, TagInput } from "../../components/Fields";
import { FootBar } from "../../components/FootBar";
import { Dialog, useToast } from "../../components/Layer";
import { PowerMenu } from "../../components/Power";
import { useTeams } from "../../components/Teams";
import { useT } from "../../i18n";
import { rackKeys } from "./move";

const statuses = ["active", "planned", "staged", "offline", "decommissioning", "failed"] as const;

// Someone who may only look compares them, which changes nothing.
export function SelectBar({ devices, operator, power, onMove, onCollect, collecting, onClear }: { devices: S["Device"][]; operator: boolean; power: boolean; onMove: () => void; onCollect: () => void; collecting: boolean; onClear: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const problem = useProblemText();
  const [tagging, setTagging] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const teams = useTeams().data?.items;
  // All of it is in one row from 1024 px on, where three choices are narrower than two.
  const wide = teams?.length ? "sm:w-[130px] lg:max-xl:w-[112px]" : "sm:w-[150px]";
  const roles = useQuery({ queryKey: ["roles"], queryFn: () => call(api.GET("/roles")) });
  const bulk = useMutation({
    mutationFn: (set: S["BulkSet"]) => call(api.POST("/devices/bulk", { body: { items: devices.map((d) => ({ id: d.id, version: d.version })), set } })),
    onSuccess: (r) => {
      toast(t("devices.bulk.done", { n: r.items.length }));
      for (const k of rackKeys) void qc.invalidateQueries({ queryKey: [k] });
    },
    onError: (e) => {
      void qc.invalidateQueries({ queryKey: ["devices"] });
      toast(problem(e), "bad");
    },
  });
  // A phone, and the narrowest window that holds all of it in one row, have no room for the signs.
  const sign = "max-sm:hidden lg:max-xl:hidden";
  return (
    <>
      <FootBar>
        <div className="mx-auto flex max-w-[1680px] flex-wrap items-center gap-2.5 px-4 py-3 lg:h-14 lg:flex-nowrap lg:px-6 lg:py-0">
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
                <button className="btn flex-auto sm:flex-none" onClick={() => setTagging(true)}>
                  <Tags size={14} className={sign} /> {t("rack.act.tags")}
                </button>
                <div className={`w-[calc(50%-5px)] ${wide}`}>
                  <Combo<(typeof statuses)[number] | "">
                    value=""
                    placeholder={t("devices.set_status")}
                    label={t("devices.set_status")}
                    onChange={(v) => v && bulk.mutate({ status: v })}
                    options={statuses.map((s) => ({ value: s, label: <Status status={s} />, text: t(`status.${s}`) }))}
                  />
                </div>
                <div className={`w-[calc(50%-5px)] ${wide}`}>
                  {/* A role of 0 is no role, as the server takes it. */}
                  <Combo<number>
                    value={-1}
                    placeholder={t("rack.act.role")}
                    label={t("rack.act.role")}
                    onChange={(v) => bulk.mutate({ role_id: v })}
                    options={[{ value: 0, label: t("device.no_role") }, ...(roles.data?.items ?? []).map((r) => ({ value: r.id, label: r.name }))]}
                  />
                </div>
                {!!teams?.length && (
                  <div className={`w-[calc(50%-5px)] ${wide}`}>
                    {/* Of no team of their own they are of the one that their rack is of. */}
                    <Combo<number>
                      value={-1}
                      placeholder={t("teams.assign")}
                      label={t("teams.assign")}
                      onChange={(v) => bulk.mutate({ team_id: v })}
                      options={[{ value: 0, label: t("teams.by_rack") }, ...teams.map((x) => ({ value: x.id, label: x.name, text: x.name }))]}
                    />
                  </div>
                )}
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
      {tagging && <TagDialog devices={devices} onClose={() => setTagging(false)} onSave={(set) => bulk.mutate(set)} />}
    </>
  );
}

// TagDialog adds tags to the devices, and takes away any that one of them has.
function TagDialog({ devices, onClose, onSave }: { devices: S["Device"][]; onClose: () => void; onSave: (set: S["BulkSet"]) => void }) {
  const { t } = useT();
  const [add, setAdd] = useState<string[]>([]);
  const [remove, setRemove] = useState<Set<string>>(new Set());
  const has = [...new Set(devices.flatMap((d) => d.tags ?? []))].sort();
  return (
    <Dialog
      title={t("rack.tags.title", { n: devices.length })}
      onClose={onClose}
      actions={
        <>
          <button className="btn" onClick={onClose}>
            {t("action.cancel")}
          </button>
          <button
            className="btn btn-primary"
            disabled={!add.length && !remove.size}
            onClick={() => {
              onSave({ ...(add.length ? { tags_add: add } : {}), ...(remove.size ? { tags_remove: [...remove] } : {}) });
              onClose();
            }}
          >
            {t("action.save")}
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-4 pt-1">
        <Field label={t("rack.tags.add")}>{(id) => <TagInput id={id} value={add} onChange={setAdd} />}</Field>
        {has.length > 0 && (
          <div>
            <div className="label">{t("rack.tags.remove")}</div>
            <div className="flex flex-wrap gap-1.5">
              {has.map((tag) => (
                <label key={tag} className="flex h-7 cursor-pointer items-center gap-2 pr-2">
                  <input
                    type="checkbox"
                    className="check"
                    checked={remove.has(tag)}
                    onChange={() =>
                      setRemove((r) => {
                        const n = new Set(r);
                        if (!n.delete(tag)) n.add(tag);
                        return n;
                      })
                    }
                  />
                  <span className={remove.has(tag) ? "line-through" : ""}>{tag}</span>
                </label>
              ))}
            </div>
          </div>
        )}
      </div>
    </Dialog>
  );
}
