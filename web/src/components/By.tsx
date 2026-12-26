// By is who did something, by the name people know them by, with the user name when it is pointed at: a work order was given to
// "Avery Kim" and made by "akim", who are one person.
import { useQuery } from "@tanstack/react-query";
import { useMemo } from "react";
import { api, call } from "../api/client";
import { nameOf } from "../lib/names";

// useBy gives the name for a user name, for a sentence with it.
export function useBy(): (actor: string | null | undefined) => string {
  const { data } = useQuery({ queryKey: ["work-orders", "people", "all"], queryFn: () => call(api.GET("/work-orders/people", { params: { query: { all: true } } })), staleTime: 60_000 });
  return useMemo(() => {
    const names = new Map((data?.items ?? []).map((p) => [p.username, p.name]));
    return (actor) => nameOf(names, actor);
  }, [data]);
}

export function By({ of }: { of: string | null | undefined }) {
  const name = useBy()(of);
  return <span title={name !== of && of ? of : undefined}>{name}</span>;
}
