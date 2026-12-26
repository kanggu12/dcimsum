// Where a rack's network goes: each port in it that is joined to something outside, by a recorded
// cable, by what LLDP saw, or by both; and where the two do not agree.
import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router";
import { api, call, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { useFew } from "../../components/Few";
import { KindIcon } from "../../components/KindIcon";
import { SkText } from "../../components/Skeleton";
import { useT } from "../../i18n";
import { withUnit } from "../../lib/facts";

// How many are shown at first.
const FEW = 8;

export function Uplinks({ rack }: { rack: number }) {
  const { t, locale } = useT();
  const q = useQuery({ queryKey: ["uplinks", rack], queryFn: () => call(api.GET("/racks/{id}/uplinks", { params: { path: { id: rack } } })) });
  const items = q.data?.items ?? [];
  // How it is known; a cable LLDP contradicts says what is really there.
  const from = (l: S["RackUplink"]) => {
    if (l.cable_id == null) return <span className="text-ink-2">{t("rack.links.lldp")}</span>;
    if (l.seen_peer) return <span className="text-warn">{t("rack.links.other", { name: l.seen_peer })}</span>;
    return <span className="text-ink-2">{l.seen ? t("rack.links.both") : t("rack.links.cable")}</span>;
  };
  const { shown, more } = useFew(items, FEW);
  return (
    <section className="panel mt-4 overflow-hidden" aria-label={t("rack.links")}>
      <div className="pane-head">
        <h2>{t("rack.links")}</h2>
      </div>
      {q.error && !q.data ? (
        <div className="px-4 pb-4 sm:px-5">
          <ErrorNote error={q.error} retry={() => q.refetch()} />
        </div>
      ) : !q.data ? (
        <p className="px-4 pb-4 sm:px-5">
          <SkText w={260} />
        </p>
      ) : items.length === 0 ? (
        <p className="px-4 pb-4 text-ink-3 sm:px-5">{t("rack.links.none")}</p>
      ) : (
        <div className="overflow-x-auto border-t border-line">
          <table className="table table-in">
            <thead>
              <tr>
                <th>{t("rack.links.device")}</th>
                <th>{t("rack.links.port")}</th>
                <th>{t("rack.links.peer")}</th>
                <th className="hidden sm:table-cell">{t("rack.links.peer_port")}</th>
                <th className="hidden md:table-cell">{t("rack.links.rack")}</th>
                <th className="num hidden sm:table-cell">{t("rack.links.speed")}</th>
                <th className="hidden md:table-cell">{t("rack.links.from")}</th>
              </tr>
            </thead>
            <tbody>
              {shown.map((l) => (
                <tr key={`${l.device_id}/${l.port}/${l.cable_id ?? ""}`}>
                  <td>
                    <span className="flex items-center gap-2">
                      <KindIcon kind={l.device_kind} className="text-ink-3" />
                      <Link to={`/devices/${l.device_id}/network`} className="hover:underline">
                        {l.device_name}
                      </Link>
                    </span>
                  </td>
                  <td className="mono">{l.port}</td>
                  <td>
                    {l.peer_id ? (
                      <Link to={`/devices/${l.peer_id}`} className="hover:underline">
                        {l.peer_name}
                      </Link>
                    ) : (
                      l.peer_name
                    )}
                  </td>
                  <td className="mono hidden sm:table-cell">{l.peer_port}</td>
                  <td className="mono hidden md:table-cell">{l.peer_rack}</td>
                  {/* In Gb/s as everywhere else: "100G" stood here against "25 Gb/s" on the device. */}
                  <td className="num hidden sm:table-cell">{l.speed_mbps ? withUnit(locale, l.speed_mbps, "mbps") : ""}</td>
                  <td className="hidden md:table-cell">{from(l)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {more}
    </section>
  );
}
