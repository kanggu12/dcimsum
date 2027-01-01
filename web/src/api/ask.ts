// The questions that a page begins with, each in one place: the page asks them, and so does what gets a page together
// before it is opened (first.ts), which are the same questions then and are asked once.
import { infiniteQueryOptions, queryOptions } from "@tanstack/react-query";
import { fetchAll, olderThan } from "../lib/pages";
import { api, call } from "./client";
import type { paths } from "./schema";

// QueryOf is what a list takes in its address.
type QueryOf<P extends keyof paths> = paths[P] extends { get: { parameters: { query?: infer Q } } } ? NonNullable<Q> : never;

type EventsOf = Omit<QueryOf<"/device-events/graph">, "hours">;

// How many of each list are asked for at a time.
export const sizes = { devices: 50, issues: 50, cables: 50, work: 50, drift: 50, jobs: 100, audit: 100, labels: 100 } as const;

// The periods of the audit log, in ms.
export const periods = { "1d": 86_400_000, "7d": 7 * 86_400_000, "30d": 30 * 86_400_000 } as const;
export type Audited = { q: string; user: number; entity: string; action: string; period: keyof typeof periods | "" };

export const ask = {
  overview: () => queryOptions({ queryKey: ["overview"], queryFn: () => call(api.GET("/overview")) }),
  sites: () => queryOptions({ queryKey: ["sites"], queryFn: () => call(api.GET("/sites")) }),
  rooms: () => queryOptions({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")) }),
  room: (id: number) => queryOptions({ queryKey: ["room", id], queryFn: () => call(api.GET("/rooms/{id}", { params: { path: { id } } })) }),
  roles: () => queryOptions({ queryKey: ["roles"], queryFn: () => call(api.GET("/roles")) }),
  settings: () => queryOptions({ queryKey: ["settings"], queryFn: () => call(api.GET("/settings")) }),
  teams: () => queryOptions({ queryKey: ["teams"], queryFn: () => call(api.GET("/teams")) }),
  users: () => queryOptions({ queryKey: ["users"], queryFn: () => call(api.GET("/users")) }),
  providers: () => queryOptions({ queryKey: ["identity-providers"], queryFn: () => call(api.GET("/identity-providers")) }),
  // The custom fields, and those with how many have a value of each.
  fields: () => queryOptions({ queryKey: ["fields"], queryFn: () => call(api.GET("/fields")) }),
  fieldsCounted: () => queryOptions({ queryKey: ["fields", "counted"], queryFn: () => call(api.GET("/fields", { params: { query: { counts: true } } })) }),

  racks: () => queryOptions({ queryKey: ["racks"], queryFn: () => call(api.GET("/racks")) }),
  // Every rack with what its devices come to.
  racksCounted: () => queryOptions({ queryKey: ["racks", { stats: true }], queryFn: () => call(api.GET("/racks", { params: { query: { stats: true } } })) }),
  racksIn: (room: number) => queryOptions({ queryKey: ["racks", { room }], queryFn: () => call(api.GET("/racks", { params: { query: { room_id: room } } })) }),
  rack: (id: number) => queryOptions({ queryKey: ["rack", id], queryFn: () => call(api.GET("/racks/{id}", { params: { path: { id } } })) }),
  // When each rack, or the one asked for, was last checked at the rack.
  racksChecked: (rack?: number) => queryOptions({ queryKey: ["racks-checked", rack ?? 0], queryFn: () => call(api.GET("/rack-checks/racks", { params: { query: rack ? { rack } : {} } })) }),
  objects: () => queryOptions({ queryKey: ["room-objects"], queryFn: () => call(api.GET("/room-objects")) }),
  objectsIn: (room: number) => queryOptions({ queryKey: ["room-objects", room], queryFn: () => call(api.GET("/room-objects", { params: { query: { room_id: room } } })) }),

  devices: (query: QueryOf<"/devices">) => queryOptions({ queryKey: ["devices", query], queryFn: () => call(api.GET("/devices", { params: { query } })) }),
  // Every device in a room, all its pages, as a hall can hold more devices than one page.
  devicesIn: (room: number) =>
    queryOptions({ queryKey: ["devices", { room, all: true }], queryFn: () => fetchAll((offset, limit) => call(api.GET("/devices", { params: { query: { room, limit, offset } } })), 5000) }),
  // The devices of a rack, under the one key every page asks for them with.
  devicesOf: (rack: number | null) => queryOptions({ queryKey: ["devices", { rack, limit: 5000 }], queryFn: () => call(api.GET("/devices", { params: { query: { rack: rack!, limit: 5000, sort: "name" } } })) }),
  device: (id: number) => queryOptions({ queryKey: ["device", id], queryFn: () => call(api.GET("/devices/{id}", { params: { path: { id } } })) }),
  // Where the power cords of a device come from.
  feeds: (id: number) => queryOptions({ queryKey: ["feeds", id], queryFn: () => call(api.GET("/devices/{id}/feeds", { params: { path: { id } } })) }),
  // The mounted devices of a room, or of all.
  wall: (room?: number) => queryOptions({ queryKey: ["devices", "wall", room ?? 0], queryFn: () => call(api.GET("/wall", { params: { query: { room } } })) }),
  warranties: () => queryOptions({ queryKey: ["warranties"], queryFn: () => call(api.GET("/warranties")) }),
  models: () => queryOptions({ queryKey: ["device-models", { seen: true }], queryFn: () => call(api.GET("/device-models", { params: { query: { seen: true } } })) }),
  // Every model with its versions: the page filters them itself, as that of the models does.
  firmware: () => queryOptions({ queryKey: ["firmware"], queryFn: () => call(api.GET("/firmware", { params: { query: { limit: 5000 } } })) }),
  // The parts of a device that have another version than is wanted.
  firmwareOff: (device: number) => queryOptions({ queryKey: ["firmware", "off", device], queryFn: () => call(api.GET("/firmware/devices", { params: { query: { device, differ: true } } })) }),
  spares: (query: QueryOf<"/spares">) => queryOptions({ queryKey: ["spares", query], queryFn: () => call(api.GET("/spares", { params: { query } })) }),
  // What goes back to its maker, and one of them.
  rmas: (query: QueryOf<"/rmas">) => queryOptions({ queryKey: ["rmas", query], queryFn: () => fetchAll((offset, limit) => call(api.GET("/rmas", { params: { query: { ...query, limit, offset } } })), 500) }),
  rma: (id: number) => queryOptions({ queryKey: ["rma", id], queryFn: () => call(api.GET("/rmas/{id}", { params: { path: { id } } })), enabled: id > 0 }),
  // What went wrong and why: the reports, one of them, what all of them have to be done, and what they come to.
  rcas: (query: QueryOf<"/rcas">) => queryOptions({ queryKey: ["rcas", query], queryFn: () => fetchAll((offset, limit) => call(api.GET("/rcas", { params: { query: { ...query, limit, offset } } })), 500) }),
  rca: (id: number) => queryOptions({ queryKey: ["rca", id], queryFn: () => call(api.GET("/rcas/{id}", { params: { path: { id } } })), enabled: id > 0 }),
  rcaActions: (query: QueryOf<"/rcas/actions">) => queryOptions({ queryKey: ["rcas", "actions", query], queryFn: () => fetchAll((offset, limit) => call(api.GET("/rcas/actions", { params: { query: { ...query, limit, offset } } })), 500, (a) => `${a.rca.id} ${a.nr}`) }),
  rcaAnalysis: (query: QueryOf<"/rcas/analysis">) => queryOptions({ queryKey: ["rcas", "analysis", query], queryFn: () => call(api.GET("/rcas/analysis", { params: { query } })) }),
  rcaSuggestion: (issue: number[]) => queryOptions({ queryKey: ["rcas", "suggestion", issue], queryFn: () => call(api.GET("/rcas/suggest", { params: { query: { issue } } })), enabled: issue.length > 0 }),
  // The devices that leave the record for good.
  disposals: (query: QueryOf<"/disposals">) => queryOptions({ queryKey: ["disposals", query], queryFn: () => fetchAll((offset, limit) => call(api.GET("/disposals", { params: { query: { ...query, limit, offset } } })), 500) }),
  disposal: (id: number) => queryOptions({ queryKey: ["disposal", id], queryFn: () => call(api.GET("/disposals/{id}", { params: { path: { id } } })), enabled: id > 0 }),
  // What a device is made of, as collection saw it last.
  parts: (device: number) => queryOptions({ queryKey: ["device", device, "parts"], queryFn: () => call(api.GET("/devices/{id}/parts", { params: { path: { id: device } } })) }),
  clusters: () => queryOptions({ queryKey: ["clusters"], queryFn: () => call(api.GET("/clusters")) }),

  chain: (room = 0, rack = 0) => queryOptions({ queryKey: ["power-chain", room, rack], queryFn: () => call(api.GET("/power", { params: { query: { room_id: room || undefined, rack_id: rack || undefined } } })) }),
  // How dependable the devices were: of the last days, of a month, or of some of them.
  reliability: (query: QueryOf<"/reliability">) => queryOptions({ queryKey: ["reliability", query], queryFn: () => call(api.GET("/reliability", { params: { query } })), staleTime: 5 * 60_000 }),
  reliabilityTargets: () => queryOptions({ queryKey: ["reliability-targets"], queryFn: () => call(api.GET("/reliability/targets")) }),
  // The energy of the twelve months up to one, or up to the one that is under way.
  energy: (to = "") => queryOptions({ queryKey: ["energy", to], queryFn: () => call(api.GET("/energy", { params: { query: { to: to || undefined } } })), staleTime: 5 * 60_000 }),
  systems: (query: QueryOf<"/monitoring/systems">) => queryOptions({ queryKey: ["monitoring", "systems", query], queryFn: () => call(api.GET("/monitoring/systems", { params: { query } })) }),
  bmcs: (query: QueryOf<"/monitoring/bmcs">) => queryOptions({ queryKey: ["monitoring", "bmcs", query], queryFn: () => call(api.GET("/monitoring/bmcs", { params: { query } })) }),
  // How many devices were read in the minute before; from then on the live updates tell of each (lib/reads.ts).
  reads: () => queryOptions({ queryKey: ["monitoring", "reads"], queryFn: () => call(api.GET("/monitoring/reads")), staleTime: Infinity }),
  // What the lights on the fronts in a rack go by (components/Lamps.tsx): asked for again now and then, not with each read.
  activity: (rack: number) => queryOptions({ queryKey: ["monitoring", "activity", rack], queryFn: () => call(api.GET("/monitoring/activity", { params: { query: { rack } } })), staleTime: 60_000, refetchInterval: 60_000 }),
  // The worst of what nobody has said they know of: as many as the largest screen has room for, so that all ask the same.
  front: () => queryOptions({ queryKey: ["issues", { front: true }], queryFn: () => call(api.GET("/issues", { params: { query: { acked: "no", limit: 40 } } })) }),
  issues: (query: QueryOf<"/issues">) => queryOptions({ queryKey: ["issues", query], queryFn: () => call(api.GET("/issues", { params: { query } })) }),
  cables: (query: QueryOf<"/cables">) => queryOptions({ queryKey: ["cables", query], queryFn: () => call(api.GET("/cables", { params: { query } })) }),
  drift: (query: QueryOf<"/drift">) => queryOptions({ queryKey: ["drift", query], queryFn: () => call(api.GET("/drift", { params: { query } })) }),
  // The devices of a page of it, for their place and status.
  drifted: (ids: number[]) => queryOptions({ queryKey: ["devices", { id: ids }], queryFn: () => call(api.GET("/devices", { params: { query: { id: ids, limit: sizes.drift } } })) }),
  unsettled: () => queryOptions({ queryKey: ["rack-checks", "unsettled"], queryFn: () => call(api.GET("/rack-checks", { params: { query: { state: "done", unsettled: true, limit: 1 } } })) }),
  networks: () => queryOptions({ queryKey: ["prefixes"], queryFn: () => call(api.GET("/prefixes")) }),
  // The addresses set aside in no network there is.
  outside: () => queryOptions({ queryKey: ["reservations", "outside"], queryFn: () => call(api.GET("/reservations", { params: { query: { outside: true } } })) }),
  work: (query: QueryOf<"/work-orders">) => queryOptions({ queryKey: ["work-orders", query], queryFn: () => call(api.GET("/work-orders", { params: { query } })) }),

  // What the machines wrote of themselves: how much of it over so many hours, and the entries, the newest first.
  eventsGraph: (what: EventsOf, span: string) => queryOptions({ queryKey: ["device-events", "graph", what, span], queryFn: () => call(api.GET("/device-events/graph", { params: { query: { ...what, hours: Number(span) } } })) }),
  events: (what: EventsOf, span: string, page: number) =>
    infiniteQueryOptions({
      queryKey: ["device-events", "list", what, span, page],
      queryFn: ({ pageParam }) => call(api.GET("/device-events", { params: { query: { ...what, from: Math.floor(Date.now() / 60_000) * 60_000 - Number(span) * 3_600_000, before: pageParam || undefined, limit: page + 1 } } })),
      initialPageParam: 0,
      getNextPageParam: (last) => olderThan(last.items, page),
    }),
  // What labels can be made for.
  labelled: {
    cables: (query: QueryOf<"/cables">) => queryOptions({ queryKey: ["cables", "labels", query], queryFn: () => call(api.GET("/cables", { params: { query } })) }),
    racks: (query: QueryOf<"/racks">) => queryOptions({ queryKey: ["racks", "labels", query], queryFn: () => call(api.GET("/racks", { params: { query } })) }),
    devices: (query: QueryOf<"/devices">) => queryOptions({ queryKey: ["devices", "labels", query], queryFn: () => call(api.GET("/devices", { params: { query } })) }),
  },
  labelTemplates: (lang: "en" | "ko") => queryOptions({ queryKey: ["label-templates", lang], queryFn: () => call(api.GET("/label-templates", { params: { query: { drawn: true, lang } } })) }),
  labelPrinters: () => queryOptions({ queryKey: ["label-printers"], queryFn: () => call(api.GET("/label-printers")) }),
  example: () => queryOptions({ queryKey: ["example"], queryFn: () => call(api.GET("/example")), retry: false }),
  netboxes: () => queryOptions({ queryKey: ["netboxes"], queryFn: () => call(api.GET("/netboxes")) }),
  servers: () => queryOptions({ queryKey: ["servers"], queryFn: () => call(api.GET("/servers")) }),
  storage: () => queryOptions({ queryKey: ["storage"], queryFn: () => call(api.GET("/storage")) }),
  backups: () => queryOptions({ queryKey: ["backups"], queryFn: () => call(api.GET("/backups")) }),

  credentials: () => queryOptions({ queryKey: ["credentials"], queryFn: () => call(api.GET("/credentials")) }),
  rules: () => queryOptions({ queryKey: ["credential-rules"], queryFn: () => call(api.GET("/credential-rules")) }),
  accessPaths: () => queryOptions({ queryKey: ["access-paths"], queryFn: () => call(api.GET("/access-paths")) }),
  gateways: () => queryOptions({ queryKey: ["gateways"], queryFn: () => call(api.GET("/gateways")) }),
  hostKeys: () => queryOptions({ queryKey: ["host-keys"], queryFn: () => call(api.GET("/host-keys")) }),
  stores: () => queryOptions({ queryKey: ["secret-stores"], queryFn: () => call(api.GET("/secret-stores")) }),
  definitions: () => queryOptions({ queryKey: ["snmp-definitions"], queryFn: () => call(api.GET("/snmp/definitions")) }),
  pins: () => queryOptions({ queryKey: ["tls-pins"], queryFn: () => call(api.GET("/tls-pins")) }),
  channels: () => queryOptions({ queryKey: ["alert-channels"], queryFn: () => call(api.GET("/alert-channels")) }),
  consoles: () => queryOptions({ queryKey: ["consoles"], queryFn: () => call(api.GET("/consoles")) }),
  screens: () => queryOptions({ queryKey: ["screens"], queryFn: () => call(api.GET("/kvm")) }),

  // The newest jobs, and older ones a page at a time by "older than the last shown", as the audit log pages.
  jobs: () =>
    infiniteQueryOptions({
      queryKey: ["jobs", { limit: sizes.jobs }],
      // One more than a page shows, to know whether there is an older page (lib/pages.ts).
      queryFn: ({ pageParam }) => call(api.GET("/jobs", { params: { query: { limit: sizes.jobs + 1, before: pageParam || undefined } } })),
      initialPageParam: 0,
      getNextPageParam: (last) => olderThan(last.items, sizes.jobs),
    }),
  actors: () => queryOptions({ queryKey: ["audit", "actors"], queryFn: () => call(api.GET("/audit/actors")) }),
  audit: ({ q, user, entity, action, period }: Audited) =>
    infiniteQueryOptions({
      queryKey: ["audit", { q, user, entity, action, period }],
      queryFn: ({ pageParam }) =>
        call(
          api.GET("/audit", {
            params: {
              query: {
                q: q || undefined,
                user_id: user || undefined,
                entity: entity || undefined,
                action: action || undefined,
                // The window is counted back from when the page asks, so a refresh moves it along.
                since: period ? new Date(Date.now() - periods[period]).toISOString() : undefined,
                before: pageParam || undefined,
                // One more than a page shows, to know whether there is an older page.
                limit: sizes.audit + 1,
              },
            },
          }),
        ),
      initialPageParam: 0,
      getNextPageParam: (last) => olderThan(last.items, sizes.audit),
    }),
};
