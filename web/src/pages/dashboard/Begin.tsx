// The dashboard with nothing in it yet.
import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router";
import { api, call, type S } from "../../api/client";
import { Empty, ErrorNote } from "../../components/Bits";
import { can } from "../../components/Header";
import { useNavigateHere } from "../../components/Leave";
import { useT } from "../../i18n";
import { everywhere, mayAt, narrow } from "../../lib/where";
import { FirstRoom, Floor } from "../plan/FirstRoom";

// Begin is the overview with nothing in it yet: the first room is made right here, or begun with
// the devices; a room that has no rack is drawn, with the way to its racks.
export function Begin({ me, rooms }: { me: S["Me"]; rooms: S["Room"][] }) {
  const { t } = useT();
  const nav = useNavigateHere();
  const sites = useQuery({ queryKey: ["sites"], queryFn: () => call(api.GET("/sites")) });
  const room = rooms[0];
  // Somebody who is given places and has none yet, or none with anything in it.
  if (narrow(me) && !room)
    return (
      <div className="panel">
        <Empty
          of="people"
          title={
            <>
              <p className="mb-1.5 font-medium text-ink">{t("where.empty")}</p>
              <p>{t("where.empty.body")}</p>
            </>
          }
        />
      </div>
    );
  if (!everywhere(me, "operator"))
    return (
      <div className="panel">
        <Empty
          of="plan"
          title={t("overview.empty.title")}
          action={
            room && mayAt(me, "operator", { room_id: room.id }) ? (
              <Link to={`/plan/${room.id}?edit=1`} className="btn">
                {t("racks.to_plan")}
              </Link>
            ) : undefined
          }
        />
      </div>
    );
  const ways = (
    <div className="flex flex-wrap gap-3">
      {can(me, "admin") && (
        <Link to="/devices/find" className="btn">
          {t("overview.empty.find")}
        </Link>
      )}
      <Link to="/import" className="btn">
        {t("overview.empty.import")}
      </Link>
    </div>
  );
  if (!room) {
    if (!sites.data) return <ErrorNote error={sites.error} retry={() => sites.refetch()} />;
    return (
      <FirstRoom
        sites={sites.data.items}
        onMade={(id) => nav(`/plan/${id}?edit=1`)}
        also={
          <>
            <p className="mb-2.5 text-ink-2">{t("overview.empty.devices")}</p>
            {ways}
          </>
        }
      />
    );
  }
  return (
    <div className="panel grid overflow-hidden lg:grid-cols-[minmax(0,1.25fr)_minmax(340px,1fr)]">
      <div className="flex items-center border-b border-line bg-[var(--desk)] px-6 py-6 lg:border-r lg:border-b-0">
        <div className="h-[150px] w-full sm:h-[300px]">
          <Floor room={room} racks={[]} height="100%" />
        </div>
      </div>
      <div className="flex flex-col items-start justify-center gap-3 px-6 py-6">
        <h2>{t("overview.empty.racks", { room: room.name })}</h2>
        <p className="text-ink-2">{t("overview.empty.body")}</p>
        <div className="mt-2 flex flex-wrap gap-3">
          <Link to={`/plan/${room.id}?edit=1`} className="btn btn-primary">
            {t("overview.empty.plan")}
          </Link>
          {ways}
        </div>
      </div>
    </div>
  );
}
