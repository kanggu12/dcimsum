// Where a person may do what. The role of an account holds in every place, or for the places and the teams that it is
// given; the server refuses the rest, and what a page asks here is only whether to offer it. A button that would be refused
// is not shown.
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

// rooms leaves of the rooms those where they have a role, for a form that puts something into one.
export const placesFor = <T extends { id: number }>(me: S["Me"], role: Role, rooms: T[]): T[] => rooms.filter((r) => mayAt(me, role, { room_id: r.id }));
