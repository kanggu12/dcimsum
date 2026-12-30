// The API client, typed from api/openapi.json: a path or field the server does not have is a
// type error here, not a 404 in a browser. The earlier tool's hand-written client drifted from
// its server one field at a time.
import createClient, { createQuerySerializer, type Middleware } from "openapi-fetch";
import type { components, paths } from "./schema";
import { at } from "../lib/base";
import { noteAnswer } from "../lib/line";

export type S = components["schemas"];

// The session's CSRF value, sent with every write; it comes from sign-in and /auth/me.
let csrf = "";
export function setCsrf(value: string) {
  csrf = value;
}

const withCsrf: Middleware = {
  onRequest({ request }) {
    if (csrf && request.method !== "GET" && request.method !== "HEAD") {
      request.headers.set("X-CSRF-Token", csrf);
    }
    return request;
  },
};

// How long an answer to a read may take: longer than any device that is asked for one. Behind a load
// balancer a server that stands still has the request for as long as that waits, which is minutes.
const READ = 120_000;

const withEnd: Middleware = {
  onRequest({ request }) {
    // Older browsers wait as long as it takes.
    if (request.method !== "GET" || !("any" in AbortSignal)) return request;
    return new Request(request, { signal: AbortSignal.any([request.signal, AbortSignal.timeout(READ)]) });
  },
};

// withLine keeps how much of the time of each read was the line's (lib/line.ts).
const asked = new Map<string, number>();
const withLine: Middleware = {
  onRequest({ request, id }) {
    if (request.method === "GET") asked.set(id, performance.now());
  },
  onResponse({ response, id }) {
    const from = asked.get(id);
    asked.delete(id);
    if (from !== undefined) noteAnswer(from, performance.now(), response.headers.get("Server-Timing"));
  },
  onError({ id }) {
    asked.delete(id);
  },
};

// Lists in a query are one comma-separated value (?id=1,2,3), as the server's schema says of
// every list it takes; the client's own default repeats the name, which the server reads as
// only the first value.
const inOne = createQuerySerializer({ array: { style: "form", explode: false } });
export const api = createClient<paths>({
  baseUrl: at("/api/v1"),
  // A list is one text with commas between, but for the filters by custom fields: their values may have commas.
  querySerializer: (query) => {
    const { field, ...rest } = query as Record<string, unknown>;
    if (!Array.isArray(field)) return inOne(query);
    return [inOne(rest), ...field.map((f) => `field=${encodeURIComponent(String(f))}`)].filter(Boolean).join("&");
  },
});
api.use(withCsrf, withEnd, withLine);

// A problem the server answered with (RFC 9457 and a code). Pages decide by status and code.
// The server lists its codes in the API description; "offline" is this client's own, for a
// request that got no answer at all.
export type Problem = Omit<S["Problem"], "code"> & { code: S["Problem"]["code"] | "offline" };

export class ApiError extends Error {
  status: number;
  problem: Problem;
  constructor(status: number, problem: Problem) {
    super(problem.detail || `HTTP ${status}`);
    this.status = status;
    this.problem = problem;
  }
  get code() {
    return this.problem.code;
  }
  // field is the message for one field of the request, for the form to show beside it.
  field(name: string) {
    return this.problem.fields?.find((f) => f.field === name);
  }
}

// collectsNothing is whether an error is that of a server that is set to collect nothing: how it is, and
// not a failure. Other answers with a 503 are of the moment, as while another server takes over.
export const collectsNothing = (e: unknown): boolean => e instanceof ApiError && e.status === 503 && e.code === "stopping";

// signedOut is the event that a request was refused for want of a session.
export const signedOut = "dcimsum:signed-out";

// secondNeeded is the event that a request was refused as the settings now ask a second step of whoever is signed in.
export const secondNeeded = "dcimsum:second-needed";

// call turns an openapi-fetch answer into its data, or throws an ApiError.
export async function call<T>(p: Promise<{ data?: T; error?: unknown; response: Response }>): Promise<T> {
  let r;
  try {
    r = await p;
  } catch {
    // No answer at all: the server is down or the network is.
    throw new ApiError(0, { status: 0, title: "", code: "offline", detail: "dcimsum does not answer." } as Problem);
  }
  if (r.response.ok) return r.data as T;
  // The session has ended: the app says so and offers to sign in again (App.tsx), as what was
  // refused may be a save with an hour's work in it.
  if (r.response.status === 401) window.dispatchEvent(new Event(signedOut));
  const problem = (r.error && typeof r.error === "object" ? r.error : { detail: String(r.error ?? "") }) as Problem;
  if (problem.code === "second_step_needed") window.dispatchEvent(new Event(secondNeeded));
  throw new ApiError(r.response.status, { ...problem, code: problem.code || "internal" });
}

// ifMatch is the header that names the version a change is made from.
export function ifMatch(version: number) {
  return { "If-Match": `"${version}"` };
}
