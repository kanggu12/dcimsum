// Shared queries, keyed so that an event about a kind of thing refreshes every view of it.
import { QueryClient, useQuery } from "@tanstack/react-query";
import { ApiError, api, call, setCsrf } from "./client";

export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      // Events say what changed, so data is fresh until one does; a focus refetch would only
      // repeat requests.
      staleTime: 30_000,
      refetchOnWindowFocus: false,
      retry: (n, err) => !(err instanceof ApiError && err.status > 0 && err.status < 500) && n < 2,
    },
  },
});

// Signing out, or a session that ended, shows the sign-in page wherever the user was.
queryClient.getQueryCache().subscribe((e) => {
  if (e.type === "updated" && e.action.type === "error") {
    const err = e.action.error;
    if (err instanceof ApiError && err.status === 401 && e.query.queryKey[0] !== "me") {
      queryClient.setQueryData(["me"], null);
    }
  }
});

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

// Which query keys an event about an entity makes stale, by the first part of the key. A
// device moves rack counts, drift, address use and cable names with it, and its tags and role
// decide which credentials reach it. A user's new password revokes their tokens. Every key
// here is one a page asks with (a test reads the pages for them): a key no query has makes the
// event refresh nothing.
export const affects: Record<string, string[]> = {
  device: ["devices", "device", "device-credentials", "racks", "rack", "drift", "prefixes", "addresses", "cables", "overview"],
  rack: ["racks", "rack", "rooms", "devices", "overview"],
  room: ["rooms", "room", "racks", "overview"],
  room_object: ["room-objects"],
  site: ["sites", "rooms", "prefixes"],
  role: ["roles", "devices"],
  cable: ["cables", "device", "drift"],
  prefix: ["prefixes", "addresses"],
  reservation: ["reservations", "addresses", "prefixes"],
  credential: ["credentials", "device-credentials", "access-paths"],
  credential_rule: ["credential-rules", "device-credentials"],
  access_path: ["access-paths", "devices"],
  host_key: ["host-keys"],
  tls_pin: ["tls-pins"],
  user: ["users", "me", "tokens"],
  token: ["tokens"],
  settings: ["settings", "info"],
  job: ["jobs"],
  // Sent once for each entry written to the audit log.
  audit: ["audit"],
};
