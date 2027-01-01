// Shared queries, keyed so that an event about a kind of thing refreshes every view of it.
import { QueryClient, useQuery } from "@tanstack/react-query";
import { useMemo } from "react";
import { ask } from "./ask";
import { ApiError, api, call, ifMatch, setCsrf, type S } from "./client";
import { hasWork } from "../components/Leave";
import { forget, keep, recall } from "../lib/keep";
import { forgetReads } from "../lib/reads";
import { forgetSeen } from "../lib/recent";
import { roomNames, type RoomNames } from "../lib/rooms";

export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      // Events say what changed, so data is fresh until one does; a focus refetch would only
      // repeat requests.
      staleTime: 30_000,
      // A page that is opened again within half an hour has what it had, and asks for it anew behind that.
      gcTime: 30 * 60_000,
      refetchOnWindowFocus: false,
      retry: (n, err) => !(err instanceof ApiError && err.status > 0 && err.status < 500) && n < 2,
    },
  },
});

// forgetAll takes away what was fetched for one person, so that the next one to sign in here sees none of it. What the
// app itself watches before anyone signs in stays: it is no one's data.
export function forgetAll() {
  forgetSeen();
  forgetReads();
  queryClient.removeQueries({ predicate: (q) => !["me", "info", "setup"].includes(String(q.queryKey[0])) });
}

// Signing out, or a session that ended, shows the sign-in page wherever the user was, but for a form or a plan that is not
// saved: the notice that offers to sign in again asks about that first (App.tsx).
let whose: number | undefined;
queryClient.getQueryCache().subscribe((e) => {
  // Who signs in where the session of another ended finds nothing of theirs. The same person goes on where they were. What
  // was fetched is this tab's, and what was looked at last the browser's, which another tab may have cleared already.
  if (e.type === "updated" && e.query.queryKey[0] === "me" && e.action.type === "success") {
    const id = (e.query.state.data as S["Me"] | null | undefined)?.user.id;
    if (id === undefined) return;
    if (whose !== undefined && whose !== id) forgetAll();
    const last = recall("person");
    if (last !== null && last !== String(id)) forgetSeen();
    keep("person", String(id));
    whose = id;
  }
  if (e.type === "updated" && e.action.type === "error") {
    const err = e.action.error;
    if (err instanceof ApiError && err.status === 401 && e.query.queryKey[0] !== "me" && !hasWork()) {
      queryClient.setQueryData(["me"], null);
    }
  }
});

// useManyRooms is whether there is more than one server room: a rack is then named with its room,
// as every room has its own A01.
export function useManyRooms(): boolean {
  const rooms = useQuery(ask.rooms());
  return (rooms.data?.items.length ?? 0) > 1;
}

// useRoomNames is what a room is called where rooms of several sites are together.
export function useRoomNames(): RoomNames {
  const rooms = useQuery(ask.rooms());
  return useMemo(() => roomNames(rooms.data?.items), [rooms.data]);
}

export function useInfo() {
  return useQuery({ queryKey: ["info"], queryFn: () => call(api.GET("/info")), staleTime: 60_000 });
}

// useMe is who is signed in; null when nobody is.
export function useMe() {
  return useQuery({
    queryKey: ["me"],
    queryFn: async () => {
      try {
        const me = await call(api.GET("/auth/me"));
        setCsrf(me.csrf ?? "");
        return me;
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) return null;
        throw err;
      }
    },
    staleTime: Infinity,
  });
}

// savePrefs saves the signed-in person's own language and theme as they are picked: shown at
// once, kept by the server for the next sign-in. The saves go one after another, each with the
// version the one before it left and all that has been picked by then: two picks in a row sent
// the second at a version the first had moved on from, it was refused, and the page went back
// to the first pick. It gives back what the save was refused for, if it was.
let prefsQueue: Promise<unknown> = Promise.resolve();
// Whether the one before was refused, which took what was picked since off the page as well.
let refused = false;
export function savePrefs(p: Partial<S["PrefsInputBody"]>): Promise<unknown> {
  const picked = () => queryClient.setQueryData<S["Me"] | null>(["me"], (m) => (m ? { ...m, user: { ...m.user, ...p } } : m));
  if (!queryClient.getQueryData<S["Me"] | null>(["me"])) return prefsQueue;
  picked();
  // The system's language is the browser's from now on: the one picked before was still taken for it.
  if (p.locale) keep("locale", p.locale);
  else if (p.locale === "") forget("locale");
  if (p.theme !== undefined) keep("theme", p.theme);
  prefsQueue = prefsQueue.then(async () => {
    if (refused) picked();
    refused = false;
    const cur = queryClient.getQueryData<S["Me"] | null>(["me"]);
    if (!cur) return;
    const u = cur.user;
    const body = { display_name: u.display_name, locale: (u.locale || "") as S["PrefsInputBody"]["locale"], theme: u.theme as S["PrefsInputBody"]["theme"] };
    try {
      const saved = await call(api.PUT("/auth/prefs", { body, headers: ifMatch(u.version) }));
      // Only the version is taken: a pick made while this save was on its way is shown already,
      // and is the next save's.
      queryClient.setQueryData<S["Me"] | null>(["me"], (m) => (m ? { ...m, user: { ...m.user, version: saved.version } } : m));
    } catch (e) {
      // Refused or not sent: the page shows what the server keeps.
      await queryClient.invalidateQueries({ queryKey: ["me"] });
      refused = true;
      return e;
    }
  });
  return prefsQueue;
}

// Which query keys an event about an entity makes stale, by the first part of the key. A
// device moves rack counts, drift, address use and cable names with it, and its tags and role
// decide which credentials reach it. A user's new password revokes their tokens. Every key
// here is one a page asks with (a test reads the pages for them): a key no query has makes the
// event refresh nothing.
export const affects: Record<string, string[]> = {
  device: ["firmware", "rmas", "rma", "rcas", "rca", "disposals", "disposal", "teams", "team", "devices", "device", "model-facts", "device-events", "limits", "device-credentials", "racks", "rack", "drift", "prefixes", "addresses", "cables", "links", "overview", "issues", "uplinks", "pdu", "device-models", "paused", "credential-rules", "fleet", "power", "scan", "cluster-nodes", "photos", "compare", "work-order", "warranties", "labels", "power-chain", "power-failure", "feeds", "rack-check", "work-orders", "rack-reservations", "space", "energy-meters", "reliability"],
  // A label says the names and places of what it is stuck on. An issue of the rack itself that somebody acknowledged is a
  // change of the rack.
  rack: ["teams", "team", "racks", "rack", "rooms", "devices", "cables", "overview", "issues", "photos", "compare", "work-order", "labels", "power-chain", "power-failure", "work-orders", "rack-check", "rack-checks", "rack-reservations", "space"],
  // Units that are reserved: they count toward what is left of their rack, and one past its day is an issue.
  rack_reservation: ["rack-reservations", "racks", "rack", "space", "issues", "overview", "work-order"],
  // The spare parts are listed under the rooms that keep them, and the panels and the racks' budgets
  // on the power page are named with their room.
  room: ["me", "rooms", "room", "monitoring", "limits", "racks", "overview", "photos", "compare", "labels", "spares", "power-chain", "power-panels", "energy", "energy-bills", "energy-meters", "reliability", "reliability-targets"],
  // An issue of no device: of a rack, of a room or of the installation.
  issue: ["issues", "overview", "racks", "rack", "rcas", "rca"],
  // A ticket that was opened, or whose state changed: it stands beside its issues and on its work order.
  ticket: ["issues", "device", "devices", "work-orders", "work-order", "alert-sends", "alert-send"],
  photo: ["photos", "photo"],
  room_object: ["room-objects"],
  room_picture: ["rooms", "room"],
  // Who has a plan open: nothing is stored of it.
  presence: ["presence"],
  // What a site or a room takes, by its bills or its meters, is a change of the site or the room.
  site: ["sites", "rooms", "prefixes", "energy", "energy-bills", "energy-meters", "reliability", "reliability-targets"],
  role: ["roles", "devices", "fleet", "compare"],
  // What a custom field is stands on every device and rack that has a value in it, and a channel may pick by it.
  custom_field: ["label-fields", "fields", "devices", "device", "racks", "rack", "compare", "alert-channels"],
  cable: ["cables", "device", "drift", "links", "uplinks", "pdu", "work-order", "labels", "power-chain", "power-failure", "feeds"],
  // The chain of power: a change of a part changes what each part below and above it carries.
  power_source: ["power-chain", "power-failure", "power-sources", "power-panels", "feeds"],
  power_panel: ["power-chain", "power-failure", "power-panels", "power-circuits", "feeds"],
  power_circuit: ["power-chain", "power-failure", "power-circuits", "feeds"],
  // The labels on the page are drawn with the templates.
  label_template: ["label-templates", "labels"],
  label_printer: ["label-printers"],
  prefix: ["prefixes", "addresses"],
  reservation: ["reservations", "addresses", "prefixes"],
  credential: ["credentials", "credential-uses", "device-credentials", "access-paths", "paused", "secret-stores"],
  secret_store: ["secret-stores", "credentials"],
  snmp_definition: ["snmp-definitions"],
  credential_rule: ["credential-rules", "device-credentials"],
  access_path: ["access-paths", "gateways", "devices", "compare"],
  // Whether one is connected stands on the devices behind it.
  gateway: ["gateways", "access-paths", "devices", "device"],
  host_key: ["host-keys"],
  tls_pin: ["tls-pins"],
  // The views somebody shared go with their account.
  user: ["users", "me", "tokens", "views", "teams", "team"],
  // What a person sees comes of the teams they are in, and a team's name stands on its racks and devices.
  team: ["teams", "team", "team-usage", "me", "users", "racks", "rack", "devices", "device", "reliability", "reliability-targets"],
  view: ["views"],
  token: ["tokens"],
  // Who may turn devices on and off is a setting, and what the page offers follows it.
  settings: ["settings", "info", "backups", "me", "warranties", "energy", "reliability"],
  backup: ["backups", "storage"],
  alert_channel: ["alert-channels", "overview", "secret-stores"],
  identity_provider: ["identity-providers", "users", "secret-stores"],
  // A message that went out, or did not, changes how its channel is doing.
  alert_send: ["alert-sends", "alert-send", "alert-channels", "overview"],
  quiet_time: ["quiet-times", "issues", "work-orders", "work-order"],
  // A work order's steps name devices, racks and cables, whose changes those steps show.
  work_order: ["work-orders", "work-order", "calendar", "quiet-times", "space", "rcas", "rca"],
  // A check of a rack begun, marked, ended or settled: the check, the lists of them, the racks' last checks.
  rack_check: ["rack-check", "rack-checks", "racks-checked"],
  calendar: ["calendar"],
  // A console that was opened or has ended, or whose keyboard somebody else has now.
  console: ["consoles", "screens"],
  // The days kept for a model are shown on each device of it; a spare part only on its own page.
  device_model: ["device-models", "model-facts", "devices", "device", "issues", "overview", "warranties"],
  // Which version is wanted. The devices whose issues change with it are told of by themselves.
  firmware_want: ["firmware"],
  spare: ["spares", "overview"],
  // An old part that is to go back is an issue of its device.
  rma: ["rmas", "rma", "rca", "issues", "device", "devices", "overview"],
  // One whose day has passed is counted on the dashboard.
  rca: ["rcas", "rca", "overview"],
  disposal: ["disposals", "disposal"],
  job: ["jobs"],
  // A cluster that was read, and a node that was said to be a device.
  cluster: ["clusters", "cluster-nodes", "overview", "secret-stores"],
  cluster_node: ["cluster-nodes", "clusters"],
  // A run of a followed NetBox that began or ended.
  netbox: ["netboxes", "netbox-runs", "overview", "secret-stores"],
  // The look around the network: what it found so far, and how far it is.
  scan: ["scan"],
  // Sent once for each entry written to the audit log.
  audit: ["audit"],
};
