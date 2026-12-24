// The teams that racks and devices are of, as the pages show and choose them: the letters of one in a list, the filter by
// team, and the field of a form.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, type ReactNode } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../api/client";
import { useMe } from "../api/queries";
import { useT } from "../i18n";
import { roomed, teamsFor } from "../lib/where";
import { useProblemText } from "./Bits";
import { Combo, Field, withGone, type Option } from "./Fields";
import { useToast } from "./Layer";

export function useTeams() {
  return useQuery({ queryKey: ["teams"], queryFn: () => call(api.GET("/teams")) });
}

// OfTeam is the team of a rack or a device on its own page: its name, which leads to it.
export function OfTeam({ team }: { team?: S["TeamRef"] | null }) {
  const { t } = useT();
  if (!team) return null;
  return (
    <Link to={`/teams/${team.id}`} className="min-w-0 truncate hover:text-ink hover:underline" title={team.inherited ? t("teams.by_rack") : undefined}>
      {t("where.team", { name: team.name })}
    </Link>
  );
}

// TeamMark is a team in a list, by its short name: one that a device has from its rack is dimmer than one of its own.
export function TeamMark({ team }: { team?: S["TeamRef"] | null }) {
  const { t } = useT();
  if (!team) return <span className="text-ink-3">-</span>;
  return (
    <span className={`block max-w-[110px] truncate ${team.inherited ? "text-ink-3" : "text-ink-2"}`} title={team.inherited ? `${team.name}, ${t("teams.by_rack")}` : team.name}>
      {team.mark}
    </span>
  );
}

// AssignTeam gives the racks picked in a list to a team.
export function AssignTeam({ racks, onDone }: { racks: number[]; onDone: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const problem = useProblemText();
  const qc = useQueryClient();
  const me = useMe().data;
  const teams = teamsFor(me, useTeams().data?.items ?? []);
  const give = useMutation({
    mutationFn: (team: number) => call(api.POST("/teams/assign", { body: { team_id: team, racks } })),
    onSuccess: (r, team) => {
      const to = teams.find((x) => x.id === team);
      toast(to ? t("teams.given", { n: r.racks, name: to.name }) : t("teams.taken_back", { n: r.racks }));
      for (const k of ["racks", "rack", "devices", "device", "teams", "team"]) qc.invalidateQueries({ queryKey: [k] });
      onDone();
    },
    onError: (e) => toast(problem(e), "bad"),
  });
  return (
    <div className="w-[150px]">
      <Combo<number> value={-1} placeholder={t("teams.assign")} label={t("teams.assign")} disabled={give.isPending} onChange={(v) => give.mutate(v)} options={[...(roomed(me, "operator") ? [{ value: 0, label: t("teams.none") }] : []), ...teams.map((x) => ({ value: x.id, label: x.name, text: x.name }))]} />
    </div>
  );
}

// NONE is those of no team, among the choices of a filter.
export const NONE = -1;

// TeamFilter narrows a list to the things of a team. It is there once there are teams.
export function TeamFilter({ value, onChange, className = "" }: { value: number; onChange: (v: number) => void; className?: string }) {
  const { t } = useT();
  const teams = useTeams().data?.items;
  if (!teams || (teams.length === 0 && !value)) return null;
  const options: Option<number>[] = [{ value: 0, label: t("teams.any") }, ...teams.map((x) => ({ value: x.id, label: x.name, text: x.name })), { value: NONE, label: t("teams.none"), rule: true }];
  return (
    <div className={className}>
      <Combo label={t("teams.one")} value={value} onChange={onChange} options={withGone(options, value, true, t("views.gone"))} />
    </div>
  );
}

// usePlaceFilter is the choice of a room or of a team in one combo, for a row of filters that has no room for one more.
// Both at once come with a link alone. has is whether there is anything to choose, and none adds what is of no team.
export function usePlaceFilter(room: number, team: number, onChange: (v: { room: number | null; team: number | null }) => void, none = true) {
  const { t } = useT();
  const teams = useTeams().data?.items;
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")) }).data?.items;
  const value = [room && `room:${room}`, team && `team:${team}`].filter(Boolean).join(" ");
  const options = useMemo(() => {
    const all = rooms ?? [];
    const teamName = (id: number) => (id === NONE ? t("teams.none") : t("where.team", { name: teams?.find((x) => x.id === id)?.name ?? t("views.gone") }));
    const list: Option<string>[] = [
      { value: "", label: t(teams?.length ? "teams.any_place" : "devices.any_room") },
      ...(all.length > 1 ? all.map((r) => ({ value: `room:${r.id}`, label: r.name, text: r.name, hint: r.site_name })) : []),
      ...(teams ?? []).map((x, i) => ({ value: `team:${x.id}`, label: t("where.team", { name: x.name }), text: x.name, rule: i === 0 && all.length > 1 })),
      ...(none && teams?.length ? [{ value: `team:${NONE}`, label: t("teams.none") }] : []),
    ];
    if (room && team) list.push({ value, label: `${all.find((r) => r.id === room)?.name ?? t("views.gone")}, ${teamName(team)}` });
    return withGone(list, value, !!rooms && !!teams, t("views.gone"));
  }, [rooms, teams, room, team, value, none, t]);
  const label = t(teams?.length ? "teams.filter.place" : "devices.filter.room");
  const pick = (v: string) => {
    const [kind, id] = v.split(" ")[0]!.split(":");
    onChange({ room: kind === "room" ? Number(id) : null, team: kind === "team" ? Number(id) : null });
  };
  return { has: options.length > 2 || !!value, label, combo: (id?: string) => <Combo id={id} label={id ? undefined : label} value={value} onChange={pick} options={options} /> };
}

// teamQuery is that filter as the server takes it.
export const teamQuery = (team: number) => (team === NONE ? { no_team: true } : { team: team || undefined });

// TeamField is the team of a rack or a device in its form. rack is the team that the device's rack is of, which it is of as
// well while it has none of its own. Without any team there is no field.
export function TeamField({ value, onChange, rack, error, className }: { value: number | null | undefined; onChange: (v: number | null) => void; rack?: S["TeamRef"] | null; error?: string; className?: string }) {
  const { t } = useT();
  const me = useMe().data;
  const all = useTeams().data?.items;
  // The one it is of stays among them, also where it is not theirs to give.
  const teams = all?.filter((x) => x.id === value || teamsFor(me, [x]).length > 0);
  if (!teams?.length && !value) return null;
  const none: ReactNode = rack ? t("teams.of_rack", { name: rack.name }) : t("teams.none");
  return (
    <Field label={t("teams.one")} error={error} className={className}>
      {(id) => <Combo<number> id={id} value={value ?? 0} onChange={(v) => onChange(v || null)} invalid={!!error} options={withGone([{ value: 0, label: none }, ...(teams ?? []).map((x) => ({ value: x.id, label: x.name, text: x.name, hint: x.mark }))], value ?? 0, !!teams, t("views.gone"))} />}
    </Field>
  );
}
