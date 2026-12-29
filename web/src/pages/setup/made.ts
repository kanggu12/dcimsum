// What the first run has made so far: for the list of its steps, which says it beside each, and for its last one. working is
// while devices are being collected from, whose numbers then come again by themselves.
import { useQuery } from "@tanstack/react-query";
import { api, call, type S } from "../../api/client";
import { unread } from "./Foot";

type Purpose = "ssh" | "bmc";

// found is how many devices there are but for the PDUs, which setting up the power records by itself.
export const found = (o: S["Overview"]) => o.devices - (o.by_kind.pdu ?? 0);

export function useMade(on = true) {
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")), enabled: on });
  const racks = useQuery({ queryKey: ["racks", {}], queryFn: () => call(api.GET("/racks")), enabled: on });
  const panels = useQuery({ queryKey: ["power-panels"], queryFn: () => call(api.GET("/power/panels")), enabled: on });
  const circuits = useQuery({ queryKey: ["power-circuits"], queryFn: () => call(api.GET("/power/circuits")), enabled: on });
  const rules = useQuery({ queryKey: ["credential-rules"], queryFn: () => call(api.GET("/credential-rules")), enabled: on });
  const credentials = useQuery({ queryKey: ["credentials"], queryFn: () => call(api.GET("/credentials")), enabled: on });
  // Nothing is told of here as in the app (the wizard has no events): asked again while something is under way.
  const overview = useQuery({
    queryKey: ["overview"],
    queryFn: () => call(api.GET("/overview")),
    enabled: on,
    refetchInterval: (q) => ((q.state.data?.never_collected ?? 0) > 0 ? 3000 : false),
  });
  const asked = [rooms, racks, panels, circuits, rules, credentials, overview];
  const room = rooms.data?.items[0];
  const mine = racks.data?.items.filter((r) => r.room_id === room?.id) ?? [];
  const inRoom = panels.data?.items.filter((p) => p.room_id === room?.id) ?? [];
  // The account that every device gets, of each way.
  const account = (p: Purpose): S["Credential"] | undefined => {
    const rule = rules.data?.items.find((r) => r.purpose === p && r.match === "all");
    return rule && credentials.data?.items.find((c) => c.id === rule.credential_id);
  };
  return {
    ready: asked.every((q) => !!q.data),
    // Why some of it is not known, and the way to ask for it once more.
    unread: unread(asked),
    // The same of the accounts alone, for the search, which needs nothing else.
    keys: { ready: !!rules.data && !!credentials.data, unread: unread([rules, credentials]) },
    room,
    racks: mine,
    panels: inRoom,
    circuits: circuits.data?.items.filter((c) => inRoom.some((p) => p.id === c.panel_id)).length ?? 0,
    account,
    accounts: (["ssh", "bmc"] as const).flatMap((p) => (account(p) ? [`${p.toUpperCase()} ${account(p)!.username}`] : [])).join(", "),
    devices: overview.data ? found(overview.data) : 0,
    collected: overview.data?.collected ?? 0,
    never: overview.data?.never_collected ?? 0,
    failing: overview.data?.failing ?? 0,
    unplaced: overview.data?.unplaced ?? 0,
  };
}
export type Made = ReturnType<typeof useMade>;
