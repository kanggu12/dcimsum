// What the page at an address shows first, asked for before the page is there: once somebody rests on its word in the
// menu, or presses a link to it. A test opens every page of the menu that way and looks that it asks nothing more
// (test/ui/flows/crossing.mjs).
import type { FetchInfiniteQueryOptions, FetchQueryOptions, QueryKey } from "@tanstack/react-query";
import { can } from "../components/Header";
import { idOf } from "../lib/route";
import { everywhere } from "../lib/where";
import { ask, sizes } from "./ask";
import type { S } from "./client";
import { queryClient } from "./queries";

// get asks for what is not there yet. What is there the page shows at once, and asks for again by itself where it is old.
const known = (key: QueryKey) => queryClient.getQueryData(key) !== undefined;
const get = <T, E, D, K extends QueryKey>(o: FetchQueryOptions<T, E, D, K>) => (known(o.queryKey) ? undefined : queryClient.prefetchQuery(o));
const more = <T, E, D, K extends QueryKey, P>(o: FetchInfiniteQueryOptions<T, E, D, K, P>) => (known(o.queryKey) ? undefined : queryClient.prefetchInfiniteQuery(o));

type Asks = (Promise<void> | undefined)[];

// The pages by the first part of their address, each without a filter, as the menu opens it.
const pages: Record<string, (me: S["Me"], id: number, part: string, tab: string) => Asks> = {
  "": () => [get(ask.overview()), get(ask.rooms()), get(ask.racksCounted()), get(ask.wall()), get(ask.reads()), get(ask.front())],
  plan: (_, id) => (id ? [get(ask.room(id)), get(ask.racksIn(id)), get(ask.objectsIn(id)), get(ask.devicesIn(id)), get(ask.roles())] : [get(ask.sites()), get(ask.rooms()), get(ask.racks()), get(ask.objects())]),
  racks: (me, id) => (id ? [get(ask.rack(id)), get(ask.devicesOf(id)), get(ask.roles())] : [get(ask.racksCounted()), get(ask.racksChecked()), get(ask.teams()), get(ask.fields()), get(ask.settings()), can(me, "operator") ? get(ask.rooms()) : undefined]),
  power: (_, _id, part) => (part === "energy" ? [get(ask.chain()), get(ask.energy())] : part ? [] : [get(ask.chain()), get(ask.rooms())]),
  // The first pane of a device's hardware is there or not by the answer about its power cords.
  devices: (_, id, _part, tab) => (id ? [get(ask.device(id)), get(ask.rooms()), ...(tab === "hardware" ? [get(ask.feeds(id)), get(ask.firmwareOff(id))] : tab === "bmc" ? [get(ask.firmwareOff(id))] : [])] : [get(ask.fields()), get(ask.devices({ sort: "name", limit: sizes.devices, offset: 0 })), get(ask.devices({ health: "critical", limit: 1 })), get(ask.devices({ health: "warning", limit: 1 })), get(ask.rooms()), get(ask.clusters()), get(ask.warranties()), get(ask.teams())]),
  monitor: (_, _id, side) => {
    const what = { source: "os" as const, bad: true };
    return [get(ask.rooms()), get(ask.settings()), get(ask.reads()), side === "bmc" ? get(ask.bmcs({})) : get(ask.systems({})), ...(side === "log" ? [get(ask.eventsGraph(what, "168")), more(ask.events(what, "168", 50))] : [])];
  },
  issues: () => [get(ask.issues({ state: "open", limit: sizes.issues, offset: 0 })), get(ask.issues({ state: "open", level: "critical", limit: 1 })), get(ask.issues({ state: "open", level: "warning", limit: 1 })), get(ask.rooms()), get(ask.teams())],
  reliability: () => [get(ask.reliability({ days: 30 })), get(ask.rooms()), get(ask.teams())],
  cables: (_, _id, view) => (view ? [] : [get(ask.cables({ limit: sizes.cables, offset: 0 })), get(ask.drift({ kind: "cable" }))]),
  ip: (_, _id, network) => (network ? [] : [get(ask.networks()), get(ask.outside())]),
  drift: (_, _id, part) =>
    part
      ? []
      : [
          get(ask.rooms()),
          get(ask.overview()),
          get(ask.unsettled()),
          // The devices of the page come after it.
          known(ask.drift(drifts).queryKey) ? undefined : queryClient.fetchQuery(ask.drift(drifts)).then((d) => (d.items.length ? get(ask.drifted([...new Set(d.items.map((x) => x.device_id))])) : undefined)),
        ],
  work: (_, id) => (id ? [] : [get(ask.work({ open: true, limit: sizes.work, offset: 0 }))]),
  models: (_, _id, part) => (part ? [get(ask.firmware())] : [get(ask.models()), get(ask.warranties())]),
  spares: () => [get(ask.spares({ limit: 5000 })), get(ask.spares({ low: true, limit: 5000 })), get(ask.rooms())],
  rma: (_, id) => (id ? [get(ask.rma(id))] : [get(ask.rmas({ state: "open" })), get(ask.rmas({ state: "late" }))]),
  rca: (_, id, part) => (id ? [get(ask.rca(id))] : part === "actions" ? [get(ask.rcaActions({ state: "open" }))] : part === "analysis" ? [get(ask.rcaAnalysis({ months: 12 }))] : [get(ask.rcas({}))]),
  disposals: () => [get(ask.disposals({}))],
  clusters: () => [get(ask.clusters())],
  access: (me) => (everywhere(me, "operator") ? [ask.credentials(), ask.rules(), ask.accessPaths(), ask.gateways(), ask.hostKeys(), ask.stores(), ask.definitions(), ask.pins()].map((o) => get(o as FetchQueryOptions)) : []),
  alerts: () => [get(ask.channels())],
  jobs: (_, id) => (id ? [] : [more(ask.jobs())]),
  consoles: () => [get(ask.consoles()), get(ask.screens())],
  audit: () => [get(ask.actors()), more(ask.audit({ q: "", user: 0, entity: "", action: "", period: "" }))],
  teams: (_, id) => (id ? [] : [get(ask.teams())]),
  users: () => [get(ask.users())],
  fields: () => [get(ask.fieldsCounted())],
  settings: () => [get(ask.settings()), get(ask.servers()), get(ask.storage()), get(ask.backups())],
  labels: (me) => [
    get(ask.labelled.devices({ limit: sizes.labels, offset: 0 })),
    get(ask.labelTemplates(document.documentElement.lang === "ko" ? "ko" : "en")),
    can(me, "operator") ? get(ask.labelPrinters()) : undefined,
  ],
  import: () => [get(ask.rooms()), get(ask.example()), get(ask.netboxes())],
};
const drifts = { limit: sizes.drift, offset: 0 };

// first asks for it, and says when all of it is there or could not be had: the page says then what is wrong. A list that
// is opened with a filter asks for itself: what it has without one was waited for, and was of no use.
export function first(path: string, search = ""): Promise<unknown> {
  const me = queryClient.getQueryData<S["Me"] | null>(["me"]);
  const [, section = "", part = "", tab = ""] = path.split("/");
  // What is no number under a part of the app is a page of its own, or one of its tabs.
  const id = idOf(part);
  if (search && !id) return Promise.resolve();
  const asks = me && (!part || id || ["monitor", "ip", "cables", "drift", "models", "power", "rca"].includes(section)) ? pages[section]?.(me, id, part, tab) : undefined;
  const waits = asks?.filter((p) => p !== undefined);
  return waits?.length ? Promise.all(waits.map((p) => p.catch(() => {}))) : Promise.resolve();
}
