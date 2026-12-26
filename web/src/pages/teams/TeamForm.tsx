// A team's sheet: its name, who is in it, by name or by a group of an identity provider, and the places that its people see
// beside what is the team's own.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Trash2, X } from "lucide-react";
import { useState } from "react";
import { api, call, ifMatch, type S } from "../../api/client";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Combo, Field } from "../../components/Fields";
import { Confirm, useToast } from "../../components/Layer";
import { Several } from "../../components/Several";
import { Places, inOf, type PlaceIn } from "../../components/Where";
import { useT } from "../../i18n";
import { useProviders } from "../users/ProviderForm";

type Form = { name: string; mark: string; description: string; members: number[]; groups: S["ProviderGroup"][]; places: PlaceIn[] };

// shape is what the sheet holds of a team. Who is in it by a group is not named among its people.
const shape = (x?: S["Team"]): Form => ({
  name: x?.name ?? "",
  mark: x?.mark ?? "",
  description: x?.description ?? "",
  members: (x?.members ?? []).filter((m) => !m.by_group).map((m) => m.user_id),
  groups: x?.groups ?? [],
  places: (x?.places ?? []).map(inOf),
});

export function TeamForm({ team, onClose, onSaved, onDeleted }: { team?: S["Team"]; onClose: () => void; onSaved?: (x: S["Team"]) => void; onDeleted?: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  // As it was when this opened: the team is read again as soon as somebody else saves it, and counted from that the sheet was
  // changed here, with nothing typed.
  const [start] = useState(() => shape(team));
  const [f, setF] = useState(start);
  const [deleting, setDeleting] = useState(false);
  const set = (v: Partial<Form>) => setF((x) => ({ ...x, ...v }));
  const users = useQuery({ queryKey: ["users"], queryFn: () => call(api.GET("/users")) }).data?.items ?? [];
  const providers = useProviders().data?.items ?? [];
  const state = useSave({
    version: team?.version,
    form: { start, value: f, set: setF, from: (x: S["Team"]) => shape(x) },
    run: (version, f) => {
      const body = { ...f, name: f.name.trim(), mark: f.mark.trim(), description: f.description.trim(), groups: f.groups.filter((g) => g.name.trim()).map((g) => ({ ...g, name: g.name.trim() })) };
      return team ? call(api.PUT("/teams/{id}", { params: { path: { id: team.id } }, body, headers: ifMatch(version) })) : call(api.POST("/teams", { body }));
    },
    done: (x) => {
      toast(t(team ? "teams.saved" : "teams.created", { name: x.name }));
      for (const k of ["teams", "users", "me", "racks", "devices"]) qc.invalidateQueries({ queryKey: [k] });
      onClose();
      onSaved?.(x);
    },
    words: (field, code) => (field === "name" && code === "taken" ? t("teams.error.name") : undefined),
  });
  return (
    <EditSheet
      title={team ? team.name : t("teams.add")}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={f.name.trim() !== ""}
      creating={!team}
      footerStart={
        team && (
          <button className="btn btn-quiet btn-danger" onClick={() => setDeleting(true)}>
            <Trash2 size={14} /> {t("action.delete")}
          </button>
        )
      }
    >
      <FormSection>
        <Field label={t("teams.field.name")} error={state.fe("name")} className="max-sm:col-span-2">
          {(id) => <input id={id} className="field" autoFocus={!team} autoComplete="off" maxLength={100} value={f.name} onChange={(e) => set({ name: e.target.value })} aria-invalid={!!state.fe("name")} />}
        </Field>
        <Field label={t("teams.field.mark")} hint={t("teams.field.mark.hint")} error={state.fe("mark")} optional className="max-sm:col-span-2">
          {(id) => <input id={id} className="field" autoComplete="off" maxLength={6} value={f.mark} onChange={(e) => set({ mark: e.target.value })} />}
        </Field>
        <Field label={t("teams.field.description")} optional className="col-span-2">
          {(id) => <input id={id} className="field" autoComplete="off" maxLength={2000} value={f.description} onChange={(e) => set({ description: e.target.value })} />}
        </Field>
      </FormSection>
      <FormSection title={t("teams.people")}>
        <Field label={t("teams.field.members")} hint={t("teams.field.members.hint")} error={state.fe("members")} className="col-span-2">
          {() => <Several label={t("teams.field.members")} options={users.filter((u) => !u.disabled || f.members.includes(u.id)).map((u) => ({ value: u.id, label: u.display_name || u.username, text: u.display_name ? `${u.display_name} ${u.username}` : u.username, hint: u.display_name ? u.username : undefined }))} value={f.members} onChange={(members) => set({ members })} />}
        </Field>
        {(providers.length > 0 || f.groups.length > 0) && (
          <Field label={t("teams.field.groups")} hint={t("teams.field.groups.hint")} error={state.fe("groups")} className="col-span-2">
            {() => (
              <div className="flex flex-col gap-2.5">
                {f.groups.map((g, i) => (
                  <div key={i} className="flex items-center gap-2.5">
                    {providers.length > 1 && (
                      <span className="w-[38%] flex-none">
                        <Combo<number> label={t("idp.one")} value={g.provider_id} onChange={(id) => set({ groups: f.groups.map((x, n) => (n === i ? { ...x, provider_id: id } : x)) })} options={providers.map((p) => ({ value: p.id, label: p.name }))} />
                      </span>
                    )}
                    <input className="field mono min-w-0 flex-1" aria-label={t("teams.field.groups")} autoComplete="off" spellCheck={false} maxLength={500} placeholder="dcim-research" value={g.name} onChange={(e) => set({ groups: f.groups.map((x, n) => (n === i ? { ...x, name: e.target.value } : x)) })} />
                    <button type="button" className="btn btn-quiet btn-icon btn-sm" aria-label={t("where.remove", { name: g.name })} onClick={() => set({ groups: f.groups.filter((_, n) => n !== i) })}>
                      <X size={14} />
                    </button>
                  </div>
                ))}
                {providers.length > 0 && f.groups.every((g) => g.name.trim()) && (
                  <button type="button" className="btn btn-sm self-start" onClick={() => set({ groups: [...f.groups, { provider_id: providers[0]!.id, name: "" }] })}>
                    {t("teams.field.groups.add")}
                  </button>
                )}
              </div>
            )}
          </Field>
        )}
      </FormSection>
      <FormSection title={t("teams.places")}>
        <div className="col-span-2">
          <Places label={t("teams.places")} value={f.places} onChange={(places) => set({ places })} error={state.fe("places")} />
          <div className="hint">{t("teams.places.hint")}</div>
        </div>
      </FormSection>
      {deleting && team && (
        <Confirm
          title={t("teams.delete.title", { name: team.name })}
          body={team.racks + team.devices > 0 ? t("teams.delete.body", { racks: t("plan.racks.count", { n: team.racks }), devices: t("plan.racks.devices", { n: team.devices }) }) : t("teams.delete.body_none")}
          action={t("action.delete")}
          name={team.name}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await call(api.DELETE("/teams/{id}", { params: { path: { id: team.id } }, headers: ifMatch(team.version) }));
            toast(t("teams.deleted", { name: team.name }));
            onClose();
            onDeleted?.();
            for (const k of ["teams", "users", "me", "racks", "devices"]) qc.invalidateQueries({ queryKey: [k] });
          }}
        />
      )}
    </EditSheet>
  );
}
