// The names of the rooms where rooms of several sites are together: two sites can each have a hall of one name.
import type { S } from "../api/client";

export type RoomNames = {
  // of is the name of a room, with that of its site where there is more than one.
  of: (id: number, name: string) => string;
};

export function roomNames(rooms: readonly Pick<S["Room"], "id" | "name" | "site_id" | "site_name">[] = []): RoomNames {
  const many = new Set(rooms.map((r) => r.site_id)).size > 1;
  const by = new Map(rooms.map((r) => [r.id, many ? `${r.site_name} / ${r.name}` : r.name]));
  return { of: (id, name) => by.get(id) ?? name };
}
