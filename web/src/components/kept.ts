// The units of racks that are reserved, asked for once for all racks: there are few of them, and the
// drawings of a row, of the plan and of the forms all show theirs.
import { useQuery } from "@tanstack/react-query";
import { useMemo } from "react";
import { api, call } from "../api/client";
import { useMe } from "../api/queries";
import { keptMount, ofRack, type Kept } from "../lib/reserve";

export function useReservations(on = true) {
  return useQuery({ queryKey: ["rack-reservations"], queryFn: () => call(api.GET("/rack-reservations")), enabled: on });
}

const none: Kept[] = [];

// useKept is what is reserved in a rack, but for one of them: the one that is being filled or moved.
// mounts is all of it as things that take units, where no place is offered, and theirs what others
// reserved, which is in the way of a device that is put there.
export function useKept(rack: number | null, but?: number) {
  const list = useReservations(!!rack).data?.items;
  const me = useMe().data?.user.id;
  return useMemo(() => {
    const all = rack ? ofRack(list, rack).filter((r) => r.id !== but) : none;
    return { all, mounts: all.map(keptMount), theirs: all.filter((r) => r.user_id == null || r.user_id !== me).map(keptMount) };
  }, [list, rack, but, me]);
}
