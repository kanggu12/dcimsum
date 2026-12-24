// Where a person may do what. The role of an account holds in every place, or for the places and the teams that it is
// given; the server refuses the rest, and what a page asks here is only whether to offer it. A button that would be refused
// is not shown.
import { useMemo } from "react";
import type { S } from "../api/client";

type Role = "viewer" | "operator" | "admin";
const rank = { "": -1, viewer: 0, operator: 1, admin: 2 };

// Thing is what a place and a team are known of: a rack, a device, or a room by its own id.
export type Thing = { room_id?: number | null; site_id?: number | null; team?: { id: number } | null };

// narrow is somebody who is given some places and sees nothing else.
export const narrow = (me: S["Me"]) => me.where.everywhere === "";

// everywhere is whether they may do something that is of no place: the credentials, the models, what dcimsum is connected
// to, and work over all of it.
export const everywhere = (me: S["Me"] | null | undefined, role: Role) => !!me && rank[me.where.everywhere] >= rank[role];

// mayAt is whether they have a role where a thing is.
export function mayAt(me: S["Me"], role: Role, at: Thing | null | undefined): boolean {
  if (everywhere(me, role)) return true;
  if (!at || role === "admin") return false;
  const has = (list: S["HasRole"][], id: number | null | undefined) => id != null && list.some((x) => x.id === id && rank[x.role] >= rank[role]);
  return has(me.where.rooms, at.room_id) || has(me.where.teams, at.team?.id) || (at.room_id == null && has(me.where.sites, at.site_id));
}

// mayNear is the same of a thing that says its room alone, as an issue does: with a team of their own it may be theirs, and
// the server says.
export const mayNear = (me: S["Me"], role: Role, room: number | null | undefined): boolean => mayAt(me, role, { room_id: room }) || (role !== "admin" && me.where.teams.some((x) => rank[x.role] >= rank[role]));

// mayCable is whether they may change a cable, which takes the role at both of its ends.
export function mayCable(me: S["Me"], c: Pick<S["Cable"], "a" | "b" | "elsewhere">): boolean {
  if (everywhere(me, "operator")) return true;
  if (c.elsewhere) return false;
  return [c.a, c.b].every((e) => !e || mayNear(me, "operator", e.room_id));
}

// placesFor leaves of the rooms those where they have a role, for a form that puts something into one.
export const placesFor = <T extends { id: number }>(me: S["Me"], role: Role, rooms: T[]): T[] => rooms.filter((r) => mayAt(me, role, { room_id: r.id }));

// meAt is somebody as they are where a thing stands: a page of one thing, and all that is drawn in it, asks their role as if
// it held everywhere. One who may not change it there is a viewer to it; until the thing is known, too.
export const meAt = (me: S["Me"], at: Thing | null | undefined): S["Me"] => (mayAt(me, "operator", at) ? me : { ...me, role: "viewer", can_power: false, can_console: false });

export function useMeAt(me: S["Me"], at: Thing | null | undefined): S["Me"] {
  const [known, room, site, team] = [!!at, at?.room_id, at?.site_id, at?.team?.id];
  return useMemo(() => meAt(me, known ? { room_id: room, site_id: site, team: team ? { id: team } : null } : null), [me, known, room, site, team]);
}

// noneFor is what an empty list says: to somebody of some places not that there is none, which they are not told.
export const noneFor = (me: S["Me"], key: string): string => (narrow(me) ? "where.none" : key);
