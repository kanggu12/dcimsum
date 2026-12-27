// What several devices are given at once: a role, a team, the way they are reached, tags, a warranty, fields of one's own. What is left alone here
// stays as it is on each of them, and all of it is saved with one press, on all of them or none.
import { useMutation, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { ApiError, api, call, type S } from "../api/client";
import { can } from "./Header";
import { useMe } from "../api/queries";
import { useT } from "../i18n";
import { bad, type CustomField, type Values } from "../lib/custom";
import { everywhere, teamsFor } from "../lib/where";
import { ProblemLine } from "./Bits";
import { DateField } from "./Calendar";
import { customWords } from "./Custom";
import { ManyFields, valuesOf } from "./CustomMany";
import { useFieldText } from "./EditSheet";
import { Combo, Field, TagInput, Typing, useTyping } from "./Fields";
import { Dialog, useToast } from "./Layer";
import { AS_IS, CredentialPicks, useSaveCredentials, type Picks } from "./OwnCredentials";
import { useTeams } from "./Teams";
import { useUnsaved } from "./Unsaved";

export function ChangeMany({ devices, fields, save, onDone, onClose }: { devices: S["Device"][]; fields: CustomField[]; save: (set: S["BulkSet"]) => Promise<unknown>; onDone: () => void; onClose: () => void }) {
  const { t } = useT();
  const me = useMe().data;
  const teams = teamsFor(me, useTeams().data?.items ?? []);
  const roles = useQuery({ queryKey: ["roles"], queryFn: () => call(api.GET("/roles")) }).data?.items ?? [];
  const toast = useToast();
  const [role, setRole] = useState(AS_IS);
  const [team, setTeam] = useState(AS_IS);
  // The ways are of no place: who sees some rooms alone is not told of them.
  const paths = useQuery({ queryKey: ["access-paths"], queryFn: () => call(api.GET("/access-paths")), enabled: everywhere(me, "operator") }).data?.items ?? [];
  const [path, setPath] = useState(AS_IS);
  const [bmcPath, setBmcPath] = useState(AS_IS);
  const [warranty, setWarranty] = useState("");
  const [add, setAdd] = useState<string[]>([]);
  const [remove, setRemove] = useState<string[]>([]);
  const [picked, setPicked] = useState<string[]>([]);
  const [values, setValues] = useState<Values>({});
  // A path of 0 is none: they are reached straight.
  const pathOptions = [{ value: AS_IS, label: t("devices.change.as_is") }, { value: 0, label: t("device.direct"), rule: true }, ...paths.map((p) => ({ value: p.id, label: p.name, text: p.name, hint: p.gateway_name && p.gateway_name !== p.name ? p.gateway_name : undefined }))];
  const has = [...new Set(devices.flatMap((d) => d.tags ?? []))].sort();
  const mine = picked.map((k) => fields.find((f) => f.key === k)).filter((f): f is CustomField => !!f);
  const given = valuesOf(mine, values);
  const set: S["BulkSet"] = {
    ...(role !== AS_IS ? { role_id: role } : {}),
    ...(team !== AS_IS ? { team_id: team } : {}),
    ...(path !== AS_IS ? { access_path_id: path } : {}),
    ...(bmcPath !== AS_IS ? { bmc_access_path_id: bmcPath } : {}),
    ...(warranty ? { warranty_ends: warranty } : {}),
    ...(add.length ? { tags_add: add } : {}),
    ...(remove.length ? { tags_remove: remove } : {}),
    ...(Object.keys(given).length ? { fields: given } : {}),
  };
  // Which secret goes to an address is for an admin to say.
  const [creds, setCreds] = useState<Picks>({});
  const saveCreds = useSaveCredentials();
  const others = Object.values(creds).some((c) => c !== AS_IS);
  const go = useMutation({
    mutationFn: async () => {
      // These first: said again they change nothing, where the rest is refused and tried once more.
      await saveCreds(devices, creds);
      if (Object.keys(set).length) return void (await save(set));
      // What is saved with the rest says so itself.
      toast(t("devices.bulk.done", { n: devices.length }));
      onDone();
    },
    onSuccess: onClose,
  });
  // A tag that is typed and not among them yet is one all the same: the press on the button takes it along.
  const [typing, onTyping] = useTyping();
  const some = Object.keys(set).length > 0 || others || typing;
  const { hold, close, question } = useUnsaved(some, go.isPending, onClose);
  const err = go.error instanceof ApiError ? go.error : null;
  const { fe } = useFieldText(err, (field, code) => customWords(t, fields, field, code) ?? (field === "warranty_ends" ? t("life.error.day") : undefined));
  const day = !warranty || /^\d{4}-\d{2}-\d{2}$/.test(warranty);
  const told = !!fe("warranty_ends") || mine.some((f) => fe(`fields.${f.key}`));
  const ends = (
    <Field label={t("life.warranty")} error={fe("warranty_ends")}>
      {(id) => <DateField id={id} value={warranty} onChange={setWarranty} invalid={!!fe("warranty_ends")} />}
    </Field>
  );
  return (
    <Dialog
      title={t("devices.change.title", { n: devices.length })}
      onClose={onClose}
      hold={hold}
      actions={
        <>
          <button className="btn" onClick={close} disabled={go.isPending}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" disabled={go.isPending || !some || !day || mine.some((f) => bad(f, values[f.key]))} onClick={() => go.mutate()}>
            {go.isPending ? t("action.saving") : t("action.apply")}
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-4 pt-1">
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <Field label={t("device.role")}>
            {/* A role of 0 is no role, as the server takes it. */}
            {(id) => <Combo<number> id={id} value={role} onChange={setRole} options={[{ value: AS_IS, label: t("devices.change.as_is") }, { value: 0, label: t("device.no_role"), rule: true }, ...roles.map((r) => ({ value: r.id, label: r.name, text: r.name }))]} />}
          </Field>
          {teams.length > 0 && (
            <Field label={t("teams.one")}>
              {/* Of no team of their own they are of the one that their rack is of. */}
              {(id) => <Combo<number> id={id} value={team} onChange={setTeam} options={[{ value: AS_IS, label: t("devices.change.as_is") }, { value: 0, label: t("teams.by_rack"), rule: true }, ...teams.map((x) => ({ value: x.id, label: x.name, text: x.name }))]} />}
            </Field>
          )}
        </div>
        {/* A gateway or a jump host that is new is that of many devices. */}
        {paths.length > 0 && (
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <Field label={t("device.access_path")}>{(id) => <Combo<number> id={id} value={path} onChange={setPath} options={pathOptions} />}</Field>
            {devices.some((d) => d.bmc_address) && <Field label={t("device.bmc_access_path")}>{(id) => <Combo<number> id={id} value={bmcPath} onChange={setBmcPath} options={pathOptions} />}</Field>}
          </div>
        )}
        {can(me, "admin") && (
          <div className="grid grid-cols-1 gap-4 empty:hidden sm:grid-cols-2">
            <CredentialPicks devices={devices} picks={creds} onPicks={setCreds} />
          </div>
        )}
        {/* The day beside the tags, or after both kinds of them: no field stands alone with others after it. */}
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          {!has.length && ends}
          <Field label={t("rack.tags.add")}>{(id) => <Typing value={onTyping}><TagInput id={id} value={add} onChange={setAdd} /></Typing>}</Field>
          {has.length > 0 && (
            <Field label={t("rack.tags.remove")}>
              {(id) => (
                <Combo<string>
                  id={id}
                  value=""
                  picked={remove}
                  placeholder={t("devices.change.as_is")}
                  shows={remove.join(", ")}
                  onChange={(x) => setRemove((r) => (r.includes(x) ? r.filter((y) => y !== x) : [...r, x]))}
                  options={has.map((x) => ({ value: x, label: x, text: x }))}
                />
              )}
            </Field>
          )}
          {has.length > 0 && ends}
        </div>
        {fields.length > 0 && <ManyFields fields={fields} picked={picked} onPicked={setPicked} values={values} onValues={setValues} fe={fe} />}
        {go.error && !told && <ProblemLine error={go.error} />}
      </div>
      {question}
    </Dialog>
  );
}
