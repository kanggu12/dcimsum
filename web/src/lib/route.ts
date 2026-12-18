// What a page reads from its address: the id of the thing it shows, and the place in a list.
import { ApiError } from "../api/client";

// idOf is the id in a path like /racks/12, or 0 when the part is not an id (/racks/abc,
// /racks/0, /racks/1.5): a page then says the thing is not there, as for an id that is not
// stored, instead of asking the server with it and showing whatever that refuses with.
export function idOf(part: string | undefined): number {
  if (!part || !/^[1-9][0-9]{0,15}$/.test(part)) return 0;
  return Number(part);
}

// pastEnd is the offset of the last page when offset is past the end of total things (an old
// link, the last rows deleted while the page was open), or null when it is in range. A list
// past its end showed "nothing here yet" with no pager to go back by.
export function pastEnd(offset: number, limit: number, total: number): number | null {
  if (offset <= 0 || offset < total) return null;
  return total <= 0 ? 0 : Math.floor((total - 1) / limit) * limit;
}

// notThere is what a page shows for an address whose id is not one: the server's own answer for
// an id that is not stored, so that the two read the same.
export const notThere = new ApiError(404, { status: 404, title: "Not Found", detail: "", code: "not_found" });
