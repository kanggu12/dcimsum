// Where a role holds: in every place, or for some sites and rooms that are named with what may be done in each. Of an
// account, a group of an identity provider, and a team.
import { useQuery } from "@tanstack/react-query";
import { X } from "lucide-react";
import { api, call, type S } from "../api/client";
import { useT } from "../i18n";
import { Combo, Field, Segmented, type Option } from "./Fields";
import { Several } from "./Several";
import { useTeams } from "./Teams";

export type PlaceIn = S["PlaceInput"];

const key = (p: Pick<PlaceIn, "site_id" | "room_id">) => (p.room_id ? `room:${p.room_id}` : p.site_id ? `site:${p.site_id}` : "");
const of = (k: string): Pick<PlaceIn, "site_id" | "room_id"> => {
  const [kind, id] = k.split(":");
  return kind === "room" ? { room_id: Number(id) } : { site_id: Number(id) };
};

// inOf is a stored place as the server takes it.
export const inOf = (p: S["Place"]): PlaceIn => (p.room_id ? { room_id: p.room_id, role: p.role } : { site_id: p.site_id, role: p.role });

// placeName is a place in words: the site alone for all of it.
export const placeName = (p: Pick<S["Place"], "site_name" | "room_name">) => (p.room_name ? `${p.site_name} / ${p.room_name}` : p.site_name);

// Places are the sites and rooms with a role in each. With only, all of them have that role, and it is not asked. first is
// what one that is added begins with.
export function Places({ value, onChange, label, only, first = "viewer", error }: { value: PlaceIn[]; onChange: (v: PlaceIn[]) => void; label: string; only?: PlaceIn["role"]; first?: PlaceIn["role"]; error?: string }) {
  const { t } = useT();
  const sites = useQuery({ queryKey: ["sites"], queryFn: () => call(api.GET("/sites")) }).data?.items ?? [];
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")) }).data?.items ?? [];
  // A site, and under it its rooms.
  const all: Option<string>[] = sites.flatMap((s) => [
    { value: `site:${s.id}`, label: s.name, text: s.name, hint: t("where.whole_site") },
    ...rooms.filter((r) => r.site_id === s.id).map((r) => ({ value: `room:${r.id}`, label: r.name, text: `${s.name} ${r.name}`, hint: s.name })),
  ]);
  const taken = new Set(value.map(key));
  const nameOf = (p: PlaceIn) => all.find((o) => o.value === key(p));
  const put = (i: number, p: PlaceIn) => onChange(value.map((x, n) => (n === i ? p : x)));
  return (
    <div className="flex flex-col gap-2.5" role="group" aria-label={label}>
      {value.map((p, i) => {
        const at = nameOf(p);
        return (
          <div key={key(p)} className="flex items-center gap-3 border-b border-line-soft pb-2">
            <span className="min-w-0 flex-1 truncate">
              {at?.label ?? t("views.gone")}
              <span className="ml-2 text-ink-3">{at?.hint}</span>
            </span>
            {!only && <Segmented label={t("users.col.role")} value={p.role} onChange={(role) => put(i, { ...p, role })} options={(["viewer", "operator"] as const).map((r) => ({ value: r, label: t(`role.${r}`) }))} />}
            <button type="button" className="btn btn-quiet btn-icon btn-sm" aria-label={t("where.remove", { name: String(at?.label ?? "") })} title={t("where.remove", { name: "" }).trim()} onClick={() => onChange(value.filter((_, n) => n !== i))}>
              <X size={14} />
            </button>
          </div>
        );
      })}
      {all.some((o) => !taken.has(o.value)) && (
        <Combo<string | null> label={t("where.add")} value={null} placeholder={t("where.add")} onChange={(k) => k && onChange([...value, { ...of(k), role: only ?? first }])} options={all.filter((o) => !taken.has(o.value))} />
      )}
      {error && <div className="error-text">{error}</div>}
    </div>
  );
}

// Where is the choice between every place and some. A role that holds everywhere can be a higher one in some places: a
// viewer of everything who is an operator in one site. teams is of how many teams they are.
export function Where({ role, everywhere, places, teams, onChange, error }: { role: S["User"]["role"]; everywhere: boolean; places: PlaceIn[]; teams?: number; onChange: (v: { everywhere: boolean; places: PlaceIn[] }) => void; error?: string }) {
  const { t } = useT();
  const admin = role === "admin";
  return (
    <>
      <Field label={t("where.title")} hint={t(admin ? "where.admin" : everywhere ? "where.all.hint" : teams === 0 && !places.length ? "where.some.none" : "where.some.hint")} className="col-span-2">
        {() => (admin ? <span>{t("where.all")}</span> : <Segmented columns={88} value={everywhere ? "all" : "some"} onChange={(v) => onChange({ everywhere: v === "all", places })} options={(["all", "some"] as const).map((v) => ({ value: v, label: t(`where.${v}`) }))} />)}
      </Field>
      {!admin && (!everywhere || role === "viewer") && (
        <Field label={t(everywhere ? "where.more" : "where.places")} optional={everywhere} className="col-span-2">
          {() => <Places label={t(everywhere ? "where.more" : "where.places")} only={everywhere ? "operator" : undefined} first={role === "operator" ? "operator" : "viewer"} value={places} onChange={(p) => onChange({ everywhere, places: p })} error={error} />}
        </Field>
      )}
    </>
  );
}

// InTeams is which teams a user is put into. Those by a group of the identity provider are the provider's, and are told alone.
export function InTeams({ value, onChange, byGroup = [], error }: { value: number[]; onChange: (v: number[]) => void; byGroup?: S["TeamRef"][]; error?: string }) {
  const { t } = useT();
  const teams = useTeams().data?.items;
  if (!teams?.length && !value.length) return null;
  const rest = (teams ?? []).filter((x) => !byGroup.some((g) => g.id === x.id) || value.includes(x.id));
  return (
    <Field label={t("nav.teams")} optional error={error} className="col-span-2">
      {() => (
        <>
          {byGroup.length > 0 && <p className="mb-2 text-ink-2">{t("where.by_group", { list: byGroup.map((x) => x.name).join(", ") })}</p>}
          <Several label={t("nav.teams")} placeholder={t("where.team.add")} value={value} onChange={onChange} options={rest.map((x) => ({ value: x.id, label: x.name, text: x.name, hint: x.mark }))} />
        </>
      )}
    </Field>
  );
}

// placesOf is what is saved of the places: none for a role that is the highest there is in each of them already.
export const placesOf = (role: S["User"]["role"], everywhere: boolean, places: PlaceIn[]): PlaceIn[] =>
  role === "admin" || (everywhere && role !== "viewer") ? [] : everywhere ? places.map((p) => ({ ...p, role: "operator" as const })) : places;
