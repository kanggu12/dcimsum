// The page's part of the demo. It runs before the app and stands in for the network: what the app asks of its server
// goes to the one in the worker (worker.ts), and until that is there to the answers that were recorded when the site
// was built, so that a page is there at once. The app itself knows nothing of it.
//
// A change, or anything that was not recorded, waits for the server. From the first change on, and once the server
// has all of its graphs, everything is asked of the server.
import { asAsked, moved } from "./times";
import type { Headers as Pairs, State, ToPage, ToWorker } from "./words";

// The recorded answers: when they were recorded, and what was asked, in the order of their files, with the type of
// what is no JSON; which of them, by their place, the server takes long for; and what pages send by themselves, by its
// shape: nobody did anything while they were recorded, so those are questions as well, or say who looks. reads are the
// devices that the server read meanwhile, each with the ms since it began to be listened to. site.mjs puts it before this
// script.
declare const RECORDED: { at: number; asked: (string | [path: string, type: string])[]; slow: number[]; sent: string[]; reads: [ms: number, device: number][] };

type Host = { join(port: MessagePort): void; state(): State; changed(): boolean; change(): void };
declare global {
  interface Window {
    dcimsumDemo?: Host;
    // What the recorder listens with (record.mjs): each question, with its shape where it sends something, and its answer.
    // told is each word of the stream of what changed.
    dcimsumRecorder?: { asked(sent: string): void; heard(asked: string, status: number, type: string, body: ArrayBuffer): void; told(data: string): void };
  }
}

const here = document.currentScript as HTMLScriptElement;
const files = new URL(".", here.src).href;
const base = document.documentElement.dataset.base ?? "";
const root = base + "/api/v1";

// ofServer is the path within the API of an address that the app asks for, nothing for any other address.
function ofServer(address: string): string | undefined {
  const u = new URL(address, location.href);
  if (u.host !== location.host || !(u.pathname + "/").startsWith(root + "/")) return undefined;
  return u.pathname.slice(root.length) + u.search;
}

// atServer is that path as the server knows it, which is not told where the pages are.
const atServer = (path: string) => "/api/v1" + path;

// The server. A window that this one opened, as a console's own, has the server of the page it came from: what is
// open there is known to no other.
const opener = (() => {
  try {
    return (window.opener as Window | null)?.dcimsumDemo;
  } catch {
    // Opened by a page of another site.
    return undefined;
  }
})();
let state: State = { at: "waiting", loaded: 0, total: 0 };
let post: (m: ToWorker, transfer?: Transferable[]) => void;
let begin = () => {};
const heard = new Map<number, (m: ToPage) => void>();
let ids = 0;

let live = !!opener;
// Whether anything was changed here. What takes the server seconds, as what deleting the whole example would come to,
// is as it was recorded until then.
let changed = false;
let answers: () => void;
let refuses: (why: Error) => void;
const ready = new Promise<void>((ok, no) => ((answers = ok), (refuses = no)));
ready.catch(() => {});

// Whether something that somebody did waits for the server. The app says so once that takes longer than a moment.
let wanted = false;
const tell = () => window.dispatchEvent(new CustomEvent("dcimsum:demo", { detail: { ...state, wanted } }));
async function there(): Promise<void> {
  const late = setTimeout(() => ((wanted = true), tell()), 600);
  try {
    await ready;
  } finally {
    clearTimeout(late);
    if (wanted) {
      wanted = false;
      tell();
    }
  }
}

function onMessage({ data: m }: MessageEvent<ToPage>) {
  if (m.say !== "state") return heard.get(m.id)?.(m);
  state = m.state;
  if (state.at === "ready" || state.at === "whole") answers();
  if (state.at === "failed") {
    console.error("the demo's server:", state.why);
    refuses(new TypeError(state.why));
  }
  if (state.at === "whole") goLive(true);
  // For the mark in the header (components/Header.tsx) and the note over the page (components/DemoWait.tsx).
  tell();
}

if (opener) {
  // Both ends are made here: what comes out of one that the other page made is of that page's kinds, and its
  // ArrayBuffer is none to this one.
  const { port1: port, port2 } = new MessageChannel();
  opener.join(port2);
  port.onmessage = onMessage;
  post = (m, t = []) => {
    // Nothing answers any more once that page is closed.
    if (window.opener?.closed) throw new TypeError("the demo was closed");
    port.postMessage(m, t);
  };
  // Not one that the browser puts aside whole, to be come back to.
  addEventListener("pagehide", (e) => e.persisted || port.postMessage({ say: "leave" } satisfies ToWorker));
} else {
  let worker: Worker | undefined;
  begin = () => {
    if (worker) return;
    worker = new Worker(files + "worker.js");
    worker.onmessage = onMessage;
    // One that cannot be had at all, or that ended by a fault of its own.
    worker.onerror = (e) => onMessage(new MessageEvent("message", { data: { say: "state", state: { ...state, at: "failed", why: e.message || "the worker did not start" } } satisfies ToPage }));
    worker.postMessage({ say: "start", timezone: Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC" } satisfies ToWorker);
  };
  post = (m, t = []) => (begin(), worker!.postMessage(m, t));
  // After the first page, which has the line to itself until then; a phone that is slow to draw it waits longer.
  const later = () => setTimeout(begin, 2500);
  if (document.readyState === "complete") later();
  else addEventListener("load", later);
}
window.dcimsumDemo = {
  state: () => state,
  // A window of another has the same server, and what is changed in one of them is so in all.
  changed: () => changed || !!opener?.changed(),
  change: () => ((changed = true), opener?.change()),
  join: (port) => post({ say: "join", port }, [port]),
};

type Recorded = { file: string; type: string; slow: boolean };
const recorded = new Map<string, Recorded>(
  RECORDED.asked.map((a, i) => {
    const slow = RECORDED.slow.includes(i);
    return typeof a === "string" ? [a, { file: `${i}.json`, type: "", slow }] : [a[0], { file: String(i), type: a[1], slow }];
  }),
);

// was is what the session of the recorded answers sends with a change, which is another than the visitor's.
let was: string | undefined;

async function replay({ file, type }: Recorded, path: string): Promise<Response | undefined> {
  const res = await original.fetch(`${files}answers/${file}`);
  if (!res.ok) return undefined;
  if (type) return new Response(await res.arrayBuffer(), { headers: { "Content-Type": type } });
  let text = moved(await res.text(), RECORDED.at, Date.now(), -new Date().getTimezoneOffset());
  // The server in the browser has the visitor's time zone.
  if (path === "/auth/me") was = (JSON.parse(text) as { csrf: string }).csrf;
  if (path === "/info") text = text.replace(/"timezone":"[^"]*"/, () => `"timezone":${JSON.stringify(Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC")}`);
  return new Response(text, { headers: { "Content-Type": "application/json" } });
}

// goLive has everything asked of the server from now on. again has what is on the page asked for once more, also where
// that was so already: after the first change, and once the server has its graphs.
function goLive(again = false) {
  if (live && !again) return;
  live = true;
  for (const s of streams) s.goLive();
}

// passOn asks the server.
async function passOn(request: Request): Promise<Response> {
  const body = request.method === "GET" || request.method === "HEAD" ? null : new Uint8Array(await request.arrayBuffer());
  await there();
  request.signal.throwIfAborted();
  const id = ++ids;
  return new Promise((ok, no) => {
    let to: ReadableStreamDefaultController<Uint8Array> | undefined;
    const off = () => {
      heard.delete(id);
      post({ say: "off", id });
      no(request.signal.reason);
      try {
        to?.error(request.signal.reason);
      } catch {
        // It had ended.
      }
    };
    request.signal.addEventListener("abort", off, { once: true });
    heard.set(id, (m) => {
      if (m.say === "head") {
        // These have no body, and a Response of them refuses even an empty one.
        const none = m.status === 204 || m.status === 304 || request.method === "HEAD";
        const stream = none ? null : new ReadableStream<Uint8Array>({ start: (c) => void (to = c), cancel: () => (heard.delete(id), post({ say: "off", id })) });
        ok(new Response(stream, { status: m.status, headers: m.headers }));
      } else if (m.say === "data") to?.enqueue(m.data);
      else if (m.say === "end") {
        request.signal.removeEventListener("abort", off);
        heard.delete(id);
        to?.close();
      }
    });
    try {
      post({ say: "ask", id, method: request.method, url: atServer(ofServer(request.url)!), headers: pairs(request.headers), body }, body ? [body.buffer] : []);
    } catch (e) {
      no(e);
    }
  });
}

function pairs(h: Headers): Pairs {
  const out: Pairs = [["Host", location.host]];
  h.forEach((v, k) => out.push([k, v]));
  return out;
}

// shapeOf is a request that changes something or not, without what is another each time: PUT /presence/#.
const shapeOf = (r: Request, path: string) => `${r.method} ${path.replace(/\?.*/, "").replace(/[^/]*\d[^/]*/g, "#")}`;

// signed has a request that sends something pass for one of the visitor's session. The app may have that of a recorded
// answer in hand.
async function signed(request: Request) {
  if (was === undefined || request.headers.get("X-CSRF-Token") !== was) return;
  const me = await passOn(new Request(root + "/auth/me"));
  if (me.ok) request.headers.set("X-CSRF-Token", ((await me.json()) as { csrf: string }).csrf);
}

async function answer(request: Request, path: string): Promise<Response> {
  const reads = request.method === "GET";
  // At once: a page that is left says so, and is gone before anything is waited for.
  window.dcimsumRecorder?.asked(reads ? "" : shapeOf(request, path));
  const asks = reads || RECORDED.sent.includes(shapeOf(request, path)) || !!window.dcimsumRecorder;
  // What it is known by among the recorded ones.
  const key = asAsked(path, Date.now());
  const known = reads ? key : asks ? `${request.method} ${key} ${await request.clone().text()}` : "";
  if (asks && !(live && window.dcimsumDemo!.changed())) {
    const r = recorded.get(known);
    const res = r && (!live || r.slow) && (await replay(r, path));
    if (res) return res;
  }
  // Now it is wanted, whatever the first page still loads.
  begin();
  if (!asks) {
    await there();
    window.dcimsumDemo!.change();
    const first = !live;
    // What is asked from here on is asked of the server, and what is on the page again once it has the change: all of
    // that would stand in line before it.
    live = true;
    await signed(request);
    const res = await passOn(request);
    if (first) goLive(true);
    return res;
  }
  if (!reads) await signed(request);
  const res = await passOn(request);
  window.dcimsumRecorder?.heard(known, res.status, res.headers.get("Content-Type") ?? "", await res.clone().arrayBuffer());
  return res;
}

const original = { fetch: window.fetch.bind(window), open: window.open.bind(window), WebSocket: window.WebSocket };

window.fetch = async (input, init) => {
  const path = ofServer(input instanceof Request ? input.url : String(input));
  if (path === undefined) return original.fetch(input, init);
  return answer(new Request(input, init), path);
};

// The stream of what changed. Until the server is asked it has the devices that were read while the answers were recorded,
// one after the other as they were then.
const streams = new Set<Events>();
class Events extends EventTarget {
  readyState = 0;
  onopen: ((e: Event) => void) | null = null;
  onmessage: ((e: MessageEvent) => void) | null = null;
  onerror: ((e: Event) => void) | null = null;
  private stop = new AbortController();
  private running = false;

  constructor(readonly url: string) {
    super();
    streams.add(this);
    setTimeout(() => {
      if (this.readyState === 2) return;
      if (live) return void this.run();
      this.readyState = 1;
      this.onopen?.(new Event("open"));
      for (const [ms, id] of RECORDED.reads) setTimeout(() => !this.running && this.readyState === 1 && this.tell(JSON.stringify({ type: "changed", entity: "device", id, read: true })), ms);
    });
  }
  private tell(data: string) {
    this.onmessage?.(new MessageEvent("message", { data }));
  }
  goLive() {
    if (this.readyState === 2) return;
    // Everything on the page may be another now.
    if (this.running) this.tell('{"type":"resync"}');
    else void this.run(true);
  }
  private async run(again = false) {
    this.running = true;
    try {
      const res = await passOn(new Request(this.url, { headers: { Accept: "text/event-stream" }, signal: this.stop.signal }));
      if (!res.ok || !res.body) throw new Error(`${res.status}`);
      this.readyState = 1;
      if (again) this.tell('{"type":"resync"}');
      else this.onopen?.(new Event("open"));
      const from = res.body.pipeThrough(new TextDecoderStream() as ReadableWritablePair<string, Uint8Array>).getReader();
      let text = "";
      for (;;) {
        const { done, value } = await from.read();
        if (done) break;
        text += value;
        const parts = text.split("\n\n");
        text = parts.pop()!;
        for (const p of parts) {
          const data = p.split("\n").filter((l) => l.startsWith("data:")).map((l) => l.slice(5).trimStart()).join("\n");
          if (data) (window.dcimsumRecorder?.told(data), this.tell(data));
        }
      }
    } catch {
      // Told below, as an end is.
    }
    this.running = false;
    if (this.readyState === 2) return;
    this.readyState = 0;
    this.onerror?.(new Event("error"));
  }
  close() {
    this.readyState = 2;
    streams.delete(this);
    this.stop.abort();
  }
}
window.EventSource = Events as unknown as typeof EventSource;

// The lines of consoles.
class Socket extends EventTarget {
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSING = 2;
  static readonly CLOSED = 3;
  readyState = 0;
  binaryType: BinaryType = "blob";
  protocol = "";
  extensions = "";
  bufferedAmount = 0;
  onopen: ((e: Event) => void) | null = null;
  onmessage: ((e: MessageEvent) => void) | null = null;
  onerror: ((e: Event) => void) | null = null;
  onclose: ((e: CloseEvent) => void) | null = null;
  private id = ++ids;

  constructor(readonly url: string, protocols: string | string[] = []) {
    super();
    heard.set(this.id, (m) => {
      if (m.say === "opened") {
        this.protocol = m.protocol;
        this.readyState = 1;
        this.tell("onopen", new Event("open"));
      } else if (m.say === "sent") this.tell("onmessage", new MessageEvent("message", { data: typeof m.data === "string" || this.binaryType === "arraybuffer" ? m.data : new Blob([m.data]) }));
      else if (m.say === "closed") this.over(m.code, m.reason);
    });
    begin();
    goLive();
    ready.then(
      () => post({ say: "open", id: this.id, url: atServer(ofServer(url.replace(/^ws/, "http"))!), protocols: [protocols].flat(), headers: [["Host", location.host], ["Origin", location.origin]] }),
      () => this.over(1006, ""),
    );
  }
  private tell(on: "onopen" | "onmessage" | "onerror" | "onclose", e: Event) {
    (this[on] as ((e: Event) => void) | null)?.(e);
    this.dispatchEvent(e);
  }
  private over(code: number, reason: string) {
    if (this.readyState === 3) return;
    this.readyState = 3;
    heard.delete(this.id);
    if (code === 1006) this.tell("onerror", new Event("error"));
    this.tell("onclose", new CloseEvent("close", { code, reason, wasClean: code !== 1006 }));
  }
  send(data: string | ArrayBuffer | ArrayBufferView) {
    if (this.readyState !== 1) return;
    const part = typeof data === "string" ? data : data instanceof ArrayBuffer ? data.slice(0) : (data.buffer.slice(data.byteOffset, data.byteOffset + data.byteLength) as ArrayBuffer);
    post({ say: "send", id: this.id, data: part });
  }
  close(code = 1000, reason = "") {
    if (this.readyState >= 2) return;
    this.readyState = 2;
    post({ say: "close", id: this.id, code, reason });
    setTimeout(() => this.over(code, reason));
  }
}
Object.assign(Socket.prototype, { CONNECTING: 0, OPEN: 1, CLOSING: 2, CLOSED: 3 });
window.WebSocket = function (url: string | URL, protocols?: string | string[]) {
  return ofServer(String(url).replace(/^ws/, "http")) === undefined ? new original.WebSocket(url, protocols) : new Socket(String(url), protocols);
} as unknown as typeof WebSocket;
Object.assign(window.WebSocket, { CONNECTING: 0, OPEN: 1, CLOSING: 2, CLOSED: 3 });

// A window of the app's own is opened with nothing to do with this one, and in the demo has its server.
window.open = (url, target, features) => original.open(url, target, url && new URL(url, location.href).origin === location.origin ? features?.replace(/\b(noopener|noreferrer),?/g, "") : features);

// Pictures and files, which the browser itself would ask for, over the network.
async function local(address: string): Promise<{ url: string; name?: string } | undefined> {
  const res = await window.fetch(address);
  if (!res.ok) return undefined;
  const says = res.headers.get("Content-Disposition") ?? "";
  const name = /filename\*=UTF-8''([^;]+)/i.exec(says)?.[1];
  return { url: URL.createObjectURL(await res.blob()), name: name ? decodeURIComponent(name) : /filename="?([^";]+)/.exec(says)?.[1] };
}

function pictures(of: { prototype: Element }, attribute: string) {
  const set = Element.prototype.setAttribute;
  const wanted = new WeakMap<Element, string>();
  of.prototype.setAttribute = function (this: Element, name: string, value: string) {
    if (name !== attribute || ofServer(value) === undefined) {
      if (name === attribute) wanted.delete(this);
      return set.call(this, name, value);
    }
    wanted.set(this, value);
    void local(value).then(
      (got) => {
        // Another picture may be wanted by now.
        if (wanted.get(this) !== value) return;
        if (got) set.call(this, name, got.url);
        else this.dispatchEvent(new Event("error"));
      },
      () => this.dispatchEvent(new Event("error")),
    );
  };
}
pictures(HTMLImageElement, "src");
pictures(SVGImageElement, "href");
const src = Object.getOwnPropertyDescriptor(HTMLImageElement.prototype, "src")!;
Object.defineProperty(HTMLImageElement.prototype, "src", {
  ...src,
  set(this: HTMLImageElement, v: string) {
    if (ofServer(v) === undefined) src.set!.call(this, v);
    else this.setAttribute("src", v);
  },
});

// save is a link to a file of the server.
function save(a: HTMLAnchorElement): boolean {
  if (!a.hasAttribute("download") || !a.href || ofServer(a.href) === undefined) return false;
  void local(a.href).then((got) => {
    if (!got) return;
    const link = document.createElement("a");
    link.href = got.url;
    link.download = a.download || got.name || "";
    link.click();
    setTimeout(() => URL.revokeObjectURL(got.url), 60_000);
  });
  return true;
}
addEventListener(
  "click",
  (e) => {
    const a = (e.target as Element | null)?.closest?.("a");
    if (a && save(a)) e.preventDefault();
  },
  true,
);
// One that is not in the page is clicked where the listener above does not hear it.
const click = HTMLAnchorElement.prototype.click;
HTMLAnchorElement.prototype.click = function () {
  if (this.isConnected || !save(this)) click.call(this);
};
