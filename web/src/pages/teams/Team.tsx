// A team's page: what it has and how that is, its power over time, its racks, who is in it and which places they see.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Pencil } from "lucide-react";
import { useState } from "react";
import { Link, useNavigate, useParams } from "react-router";
import { api, call, type S } from "../../api/client";
import { Empty, ErrorNote, Level, lost, PageHead, Under } from "../../components/Bits";
import { useFew } from "../../components/Few";
import { can } from "../../components/Header";
import { RackDot } from "../../components/Health";
import { PlaceTrend, peakOf, unread, usePlaceGraph } from "../../components/PlaceTrend";
import { SkText } from "../../components/Skeleton";
import { TimeBar, useRange } from "../../components/TimeBar";
import { placeName } from "../../components/Where";
import { useT } from "../../i18n";
import { lastOf } from "../../lib/chart";
import { kwText } from "../../lib/facts";
import { queryOf } from "../../lib/range";
import { idOf, notThere } from "../../lib/route";
import { inOrder } from "../../lib/text";
import { rackTrouble } from "../plan/paint";
import { TeamForm } from "./TeamForm";
import { UsageOf } from "./Usage";
import { Plate } from "../../components/People";

export function TeamPage({ me }: { me: S["Me"] }) {
  const { t, locale } = useT();
  const id = idOf(useParams().id);
  const go = useNavigate();
  const qc = useQueryClient();
  const admin = can(me, "admin");
  const [editing, setEditing] = useState(false);
  const q = useQuery({ queryKey: ["team", id], queryFn: () => call(api.GET("/teams/{id}", { params: { path: { id } } })), enabled: id > 0, retry: false });
  const racks = useQuery({ queryKey: ["racks", "of-team", id], queryFn: () => call(api.GET("/racks", { params: { query: { team: id, stats: true } } })), enabled: id > 0 });
  const x = q.data;
  const list = [...(racks.data?.items ?? [])].sort((a, b) => inOrder(a.room_name, b.room_name) || inOrder(a.name, b.name));
  const { shown, more } = useFew(list, 15);
  if (!(id > 0) || lost(q))
    return (
      <>
        <PageHead title={<Under to="/teams" of={t("teams.title")} />} />
        <ErrorNote error={id > 0 ? q.error : notThere} retry={id > 0 ? () => q.refetch() : undefined} />
      </>
    );
  // Whose own it is: of another team they see the name, and no more is told.
  const theirs = me.where.everywhere !== "" || me.where.teams.some((w) => w.id === id);
  return (
    <>
      <PageHead
        title={
          <Under to="/teams" of={t("teams.title")} waiting={!x}>
            {x?.name}
            {x?.mark && <span className="tag ml-3 align-middle">{x.mark}</span>}
          </Under>
        }
        facts={
          x && theirs ? (
            <>
              {x.description && <span className="min-w-0 [overflow-wrap:anywhere]">{x.description}</span>}
              <Link to={`/racks?team=${id}`} className="hover:text-ink hover:underline">
                {t("racks.count", { n: x.racks })}
              </Link>
              <Link to={`/devices?team=${id}`} className="hover:text-ink hover:underline">
                {t("plan.racks.devices", { n: x.devices })}
              </Link>
              <span>{t("teams.units", { n: x.units_used })}</span>
              {x.power_w != null && <span>{t("rack.power", { now: kwText(locale, x.power_w) })}</span>}
              {x.critical > 0 && (
                <Link to={`/issues?team=${id}&level=critical`} className="text-bad hover:underline">
                  {t("rack.critical", { n: x.critical })}
                </Link>
              )}
              {x.warning > 0 && (
                <Link to={`/issues?team=${id}`} className="text-warn hover:underline">
                  {t("rack.warning", { n: x.warning })}
                </Link>
              )}
            </>
          ) : (
            !x && <SkText w={280} />
          )
        }
        actions={
          admin &&
          x && (
            <button className="btn" onClick={() => setEditing(true)}>
              <Pencil size={14} /> {t("action.edit")}
            </button>
          )
        }
      />
      {x && !theirs && <Empty of="people" title={t("teams.not_yours")} />}
      {x && theirs && (
        <div className="grid grid-cols-1 gap-3 lg:grid-cols-3 lg:grid-rows-[auto_auto_1fr]">
          <Trend id={id} />
          <section className="panel overflow-hidden pb-2 lg:col-span-2 lg:row-span-2 lg:self-start" aria-label={t("teams.racks")}>
            <div className="pane-head">
              <h2>{t("teams.racks")}</h2>
              {x.racks_in > x.racks && <span className="text-ink-3">{t("teams.racks_in", { n: x.racks_in - x.racks })}</span>}
            </div>
            {/* Fifteen racks at first: what is beside it is about as high. */}
            <div className="overflow-x-auto">
              {list.length > 0 ? (
                // Its rows are as high as those of the people beside it, and the last of both ends without a rule.
                <table className="table [&_td]:h-[43px] [&_tr:last-child>td]:border-b-0">
                  <tbody>
                    {shown.map((r) => (
                      <tr key={r.id} className="cursor-pointer" onClick={() => go(`/racks/${r.id}`)}>
                        <td>
                          <span className="flex items-center gap-2.5">
                            <RackDot trouble={rackTrouble(r)} rack={r} />
                            <Link to={`/racks/${r.id}`} className="mono font-medium hover:underline" onClick={(e) => e.stopPropagation()}>
                              {r.name}
                            </Link>
                          </span>
                        </td>
                        <td className="text-ink-2">{r.room_name}</td>
                        <td className="w-[40%]">
                          <span className="flex items-center gap-3 max-sm:justify-end">
                            <span data-drawing className="track hidden h-2.5 min-w-0 flex-1 sm:block" aria-hidden="true">
                              <Level pct={Math.round((100 * r.used_u) / r.height_u)} />
                            </span>
                            <span className="w-[66px] flex-none text-right">
                              {r.used_u} / {r.height_u}
                            </span>
                          </span>
                        </td>
                        <td className="num hidden sm:table-cell">{r.stats?.power_w != null ? `${kwText(locale, r.stats.power_w)} kW` : <span className="text-ink-3">-</span>}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              ) : (
                racks.data && (
                  <Empty
                    of="racks"
                    title={t("teams.racks.none")}
                    action={
                      admin && (
                        <Link to="/racks" className="btn">
                          {t("teams.racks.give")}
                        </Link>
                      )
                    }
                  />
                )
              )}
            </div>
            {more}
          </section>
          <section className="panel" aria-label={t("teams.people")}>
            <div className="pane-head">
              <h2>{t("teams.people")}</h2>
              <span className="text-ink-3">{x.members.length > 0 ? t("teams.people.n", { n: x.members.length }) : ""}</span>
            </div>
            <div className="px-4 pb-2 sm:px-5">
              {x.members.length === 0 && (
                <p className="flex min-h-9 flex-wrap items-center justify-between gap-x-4 gap-y-2 pb-2">
                  <span className="text-ink-2">{t("teams.people.none")}</span>
                  {admin && (
                    <button className="btn btn-sm" onClick={() => setEditing(true)}>
                      {t("teams.people.add")}
                    </button>
                  )}
                </p>
              )}
              <ul className="flex flex-col">
                {x.members.map((m) => (
                  <li key={m.user_id} className="flex min-h-[43px] items-center gap-3 border-b border-line-soft last:border-b-0">
                    <Plate name={m.display_name || m.username} role={m.role} />
                    <span className="min-w-0 flex-1 truncate">
                      {m.display_name || m.username}
                      {m.display_name && <span className="mono ml-2 text-ink-3">{m.username}</span>}
                    </span>
                    {m.by_group && <span className="flex-none text-ink-3">{t("teams.by_group")}</span>}
                    <span className="flex-none text-ink-2">{t(`role.${m.role}`)}</span>
                  </li>
                ))}
              </ul>
              {x.places.length > 0 && (
                <>
                  <h3 className="mt-4 mb-1.5 font-[550]">{t("teams.places")}</h3>
                  <ul className="flex flex-col">
                    {x.places.map((p) => (
                      <li key={`${p.site_id ?? ""}/${p.room_id ?? ""}`} className="flex min-h-8 items-center gap-3 border-b border-line-soft last:border-b-0">
                        <span className="min-w-0 flex-1 truncate">{placeName(p)}</span>
                        <span className="flex-none text-ink-2">{t(`role.${p.role}`)}</span>
                      </li>
                    ))}
                  </ul>
                </>
              )}
            </div>
          </section>
          <UsageOf id={id} />
        </div>
      )}
      {editing && x && (
        <TeamForm
          team={x}
          onClose={() => setEditing(false)}
          onSaved={() => void qc.invalidateQueries({ queryKey: ["team", id] })}
          onDeleted={() => go("/teams", { replace: true })}
        />
      )}
    </>
  );
}

// Trend is the power of the team's devices over time and the warmest air among them, once anything was read.
function Trend({ id }: { id: number }) {
  const { t, locale } = useT();
  const ranged = useRange("168");
  const [read, all] = [usePlaceGraph({ team: id }, queryOf(ranged.range)), usePlaceGraph({ team: id }, { hours: 4320, fit: true })];
  const [g, ever, failed] = [read.data, all.data, unread(read, all)];
  if (!failed && (!g || !ever || (lastOf(ever.watts) === null && lastOf(ever.inlet_c) === null))) return null;
  const top = g ? peakOf(g) : 0;
  return (
    <section className="panel lg:col-span-3">
      <div className="pane-head flex-wrap gap-x-5 gap-y-1.5 sm:py-3">
        <span className="flex flex-wrap items-baseline gap-x-5">
          <h2>{t("place.title")}</h2>
          {top > 0 && <span className="text-ink-3">{t("place.top", { kw: kwText(locale, top) })}</span>}
        </span>
        <div className="sm:ml-auto">
          <TimeBar ranged={ranged} compare />
        </div>
      </div>
      {failed ? (
        <ErrorNote bare error={failed.error} retry={() => failed.refetch()} />
      ) : (
        <div className="px-4 pt-1 pb-5 sm:px-5">
          <PlaceTrend place={{ team: id }} ranged={ranged} />
        </div>
      )}
    </section>
  );
}
