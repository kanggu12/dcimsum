// Teams: who the racks and the devices belong to. The list with what each has, and under it what the devices of each drew
// over a month, to share out the costs of a room by. A team has a page of its own.
import { useQuery } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { useState } from "react";
import { Navigate, Route, Routes, useNavigate } from "react-router";
import { api, call, type S } from "../api/client";
import { Empty, ErrorNote, Level, PageHead } from "../components/Bits";
import { Fact, OfWhole } from "../components/Emphasis";
import { can } from "../components/Header";
import { ListBox } from "../components/ListBox";
import { SkText, SkeletonRows, useArrive } from "../components/Skeleton";
import { useTeams } from "../components/Teams";
import { useT } from "../i18n";
import { kwTenths } from "../lib/facts";
import { narrow } from "../lib/where";
import { TeamPage } from "./teams/Team";
import { TeamForm } from "./teams/TeamForm";
import { Usage } from "./teams/Usage";

export default function Teams({ me }: { me: S["Me"] }) {
  return (
    <Routes>
      <Route index element={<List me={me} />} />
      <Route path=":id" element={<TeamPage me={me} />} />
      <Route path="*" element={<Navigate to="/teams" replace />} />
    </Routes>
  );
}

function List({ me }: { me: S["Me"] }) {
  const { t, locale } = useT();
  const go = useNavigate();
  const admin = can(me, "admin");
  const [adding, setAdding] = useState(false);
  const list = useTeams();
  const arrive = useArrive(!!list.data);
  // Of another team, whose name stands on something they see, somebody who does not see everything has no numbers.
  const mine = new Set(me.where.teams.map((x) => x.id));
  const items = (list.data?.items ?? []).filter((x) => !narrow(me) || mine.has(x.id));
  const things = useQuery({ queryKey: ["racks", "of-no-team"], queryFn: () => call(api.GET("/racks", { params: { query: { no_team: true } } })), enabled: !narrow(me) && items.length > 0 });
  const cols = ["", "num hidden sm:table-cell", "num", "num", "hidden md:table-cell", "num hidden sm:table-cell", ""];
  return (
    <>
      <PageHead
        title={t("teams.title")}
        facts={
          list.data ? (
            <>
              <Fact of="teams.count" with={{ n: items.length }} />
              {!!things.data?.total && <Fact of="teams.racks_of_none" with={{ n: things.data.total }} />}
            </>
          ) : (
            !list.error && <SkText w={120} />
          )
        }
        actions={
          admin &&
          items.length > 0 && (
            <button className="btn btn-primary" onClick={() => setAdding(true)}>
              <Plus size={14} /> {t("teams.add")}
            </button>
          )
        }
      />
      {list.error && !list.data ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : (
        <div className="flex flex-col gap-3">
          <div className="panel overflow-clip">
            <ListBox>
              <table className="table">
                <thead>
                  <tr>
                    <th>{t("teams.one")}</th>
                    <th className="num hidden sm:table-cell">{t("teams.col.people")}</th>
                    <th className="num">{t("teams.col.racks")}</th>
                    <th className="num">{t("teams.col.devices")}</th>
                    <th className="hidden w-[24%] md:table-cell">{t("teams.col.units")}</th>
                    <th className="num hidden sm:table-cell">{t("teams.col.power")}</th>
                    <th>{t("teams.col.health")}</th>
                  </tr>
                </thead>
                <tbody className={arrive}>
                  {!list.data && <SkeletonRows rows={3} cols={cols} />}
                  {items.map((x) => (
                    <tr key={x.id} className="cursor-default" tabIndex={0} onClick={() => go(`/teams/${x.id}`)} onKeyDown={(e) => e.key === "Enter" && e.target === e.currentTarget && go(`/teams/${x.id}`)}>
                      <td>
                        <span className="flex min-w-0 items-center gap-2.5">
                          <span className="truncate font-medium">{x.name}</span>
                          {x.mark && <span className="tag max-sm:hidden">{x.mark}</span>}
                        </span>
                      </td>
                      <td className="num hidden sm:table-cell">{x.members.length}</td>
                      <td className="num">{x.racks}</td>
                      <td className="num">{x.devices}</td>
                      <td className="hidden md:table-cell">
                        <Units team={x} />
                      </td>
                      <td className="num hidden sm:table-cell">{x.power_w != null ? kwTenths(locale, x.power_w) : <span className="text-ink-3">-</span>}</td>
                      <td>
                        <Health team={x} />
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
              {list.data && items.length === 0 && (
                <Empty
                  of="people"
                  title={t(admin ? "teams.empty" : narrow(me) ? "teams.empty.mine" : "teams.empty.none")}
                  action={
                    admin && (
                      <button className="btn btn-primary" onClick={() => setAdding(true)}>
                        <Plus size={14} /> {t("teams.add")}
                      </button>
                    )
                  }
                />
              )}
            </ListBox>
          </div>
          {items.length > 0 && <Usage teams={items} />}
        </div>
      )}
      {adding && <TeamForm onClose={() => setAdding(false)} onSaved={(x) => go(`/teams/${x.id}`)} />}
    </>
  );
}

// Units are those its devices take, against those of its racks: more than all of them where it has devices in the racks of
// others.
export function Units({ team: x }: { team: Pick<S["Team"], "units_used" | "units_own"> }) {
  const { t } = useT();
  if (!x.units_own) return <span className="block text-right text-ink-2">{x.units_used > 0 ? `${x.units_used} U` : <span className="text-ink-3">-</span>}</span>;
  return (
    <span className="flex items-center gap-3" title={t("teams.units.title", { used: x.units_used, own: x.units_own })}>
      <span data-drawing className="track h-2.5 min-w-[60px] flex-1" aria-hidden="true">
        <Level pct={Math.min(100, (100 * x.units_used) / x.units_own)} />
      </span>
      <span className="w-[86px] flex-none text-right">
        <OfWhole text={`${x.units_used} / ${x.units_own} U`} />
      </span>
    </span>
  );
}

// Health is how its devices are, in dots with their numbers.
export function Health({ team: x }: { team: Pick<S["Team"], "critical" | "warning" | "devices"> }) {
  const { t } = useT();
  if (!x.critical && !x.warning) return <span className="text-ink-3">{x.devices > 0 ? t("health.ok") : "-"}</span>;
  return (
    <span className="flex flex-wrap items-center gap-x-3">
      {x.critical > 0 && (
        <span className="flex items-center gap-1.5" title={t("health.critical")}>
          <span className="dot dot-bad" /> <span>{x.critical}</span>
        </span>
      )}
      {x.warning > 0 && (
        <span className="flex items-center gap-1.5" title={t("health.warning")}>
          <span className="dot dot-warn" /> <span>{x.warning}</span>
        </span>
      )}
    </span>
  );
}
