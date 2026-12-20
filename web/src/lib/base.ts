// The path dcimsum is opened under, such as /dcim, or nothing when it has the whole address. The
// server writes it into the page (internal/webui); the router adds it to the app's own links, and
// what is asked for past the router gets it here.
const told = typeof document === "undefined" ? "" : document.documentElement.dataset.base ?? "";

export const base = told;

// at is the address of something of this server: at("/api/v1/export").
export const at = (path: string) => base + path;

// inside is a path as the app's routes know it, without the base.
export function inside(path: string, under = base): string {
  if (!under || !isUnder(path, under)) return path;
  return path.slice(under.length) || "/";
}

// isUnder is whether a path is the base or below it; /dcimsum is not below /dcim.
export const isUnder = (path: string, under = base) => path === under || path.startsWith(`${under}/`);
