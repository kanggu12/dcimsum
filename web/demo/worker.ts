// The worker of the demo: it fetches the server, which is dcimsum compiled to WebAssembly (cmd/dcimsum-demo), runs it
// and passes on what the pages ask. The data is in the worker's memory and ends with it.
import { XzReadableStream } from "xz-decompress";
import type { Headers, State, ToPage, ToWorker } from "./words";

// Go's own part of running a program of its in a browser (wasm_exec.js of its distribution).
declare const Go: new () => { importObject: WebAssembly.Imports; run(i: WebAssembly.Instance): Promise<void> };
// The server, and the database that it begins with.
const SERVER = "server.wasm.xz";
const DATABASE = "example.db.xz";

type Port = { postMessage(m: ToPage, transfer?: Transferable[]): void };
type Asked = { method: string; url: string; headers: Headers; body: Uint8Array | null };
type Answer = { head(status: number, headers: Headers): void; data(b: Uint8Array): void; end(): void };

const scope = self as unknown as {
  importScripts(...files: string[]): void;
  postMessage: Port["postMessage"];
  onmessage: ((m: MessageEvent<ToWorker>) => void) | null;
  WebSocket: unknown;
  dcimsumDemo: { timezone: string; database: Uint8Array; serve(f: (r: Asked, to: Answer) => () => void): void; whole(): void; failed(why: string): void };
};

let state: State = { at: "waiting", loaded: 0, total: 0 };
let serve: (r: Asked, to: Answer) => () => void;
const ports = new Set<Port>();

function tell(s: Partial<State>) {
  state = { ...state, ...s };
  for (const p of ports) p.postMessage({ say: "state", state });
}

// Line is a WebSocket between a page and the server, neither end of which is on a network. The server makes its end
// as a program in a browser makes any (accept in internal/api/accept_js.go), by the name that the request for it
// brought along.
class Line extends EventTarget {
  static waiting = new Map<string, { protocols: string[]; page: (m: ToPage) => void; id: number; taken?: Line }>();
  binaryType = "arraybuffer";
  protocol = "";
  private page: (m: ToPage) => void;
  private id: number;
  private open = true;

  constructor(name: string, protocols: string[] = []) {
    super();
    const w = Line.waiting.get(name);
    if (!w) throw new Error("no page waits for " + name);
    w.taken = this;
    this.page = w.page;
    this.id = w.id;
    this.protocol = protocols.find((p) => w.protocols.includes(p)) ?? "";
    // Who made it listens first.
    queueMicrotask(() => {
      this.page({ say: "opened", id: this.id, protocol: this.protocol });
      this.dispatchEvent(new Event("open"));
    });
  }
  send(data: string | Uint8Array) {
    if (this.open) this.page({ say: "sent", id: this.id, data: typeof data === "string" ? data : (data.slice().buffer as ArrayBuffer) });
  }
  // close is of the server's end, and gone of the page's.
  close(code = 1000, reason = "") {
    if (this.open) this.page({ say: "closed", id: this.id, code, reason });
    this.gone(code, reason);
  }
  gone(code: number, reason: string) {
    if (!this.open) return;
    this.open = false;
    queueMicrotask(() => this.dispatchEvent(Object.assign(new Event("close"), { code, reason, wasClean: true })));
  }
  heard(data: string | ArrayBuffer) {
    if (this.open) this.dispatchEvent(Object.assign(new Event("message"), { data }));
  }
}

let lines = 0;

// attend listens to a page.
function attend(port: Port): (m: MessageEvent<ToWorker>) => void {
  const calls = new Map<number, () => void>();
  const open = new Map<number, string>();
  ports.add(port);
  port.postMessage({ say: "state", state });
  return ({ data: m }) => {
    switch (m.say) {
      case "start":
        if (state.at === "waiting") void start(m.timezone).catch((e: unknown) => tell({ at: "failed", why: String(e) }));
        break;
      case "join":
        m.port.onmessage = attend(m.port);
        break;
      case "leave":
        ports.delete(port);
        for (const off of calls.values()) off();
        for (const name of open.values()) Line.waiting.get(name)?.taken?.gone(1001, "");
        break;
      case "ask": {
        let over = false;
        const off = serve(m, {
          head: (status, headers) => port.postMessage({ say: "head", id: m.id, status, headers }),
          data: (data) => port.postMessage({ say: "data", id: m.id, data }, [data.buffer as ArrayBuffer]),
          end: () => {
            over = true;
            calls.delete(m.id);
            port.postMessage({ say: "end", id: m.id });
          },
        });
        // Most answers are whole by the time that serve is back.
        if (!over) calls.set(m.id, off);
        break;
      }
      case "off":
        calls.get(m.id)?.();
        break;
      case "open": {
        const name = `demo:${++lines}`;
        const w: { protocols: string[]; page: (m: ToPage) => void; id: number; taken?: Line } = { protocols: m.protocols, page: (x) => port.postMessage(x), id: m.id };
        Line.waiting.set(name, w);
        open.set(m.id, name);
        const over = () => {
          Line.waiting.delete(name);
          open.delete(m.id);
          // Refused, or left without a word: to the page both are a line that broke.
          if (w.taken) w.taken.close(1006);
          else port.postMessage({ say: "closed", id: m.id, code: 1006, reason: "" });
        };
        serve({ method: "GET", url: m.url, headers: [...m.headers, ["Upgrade", "websocket"], ["Connection", "Upgrade"], ["Demo-Socket", name]], body: null }, { head: () => {}, data: () => {}, end: over });
        break;
      }
      case "send":
        Line.waiting.get(open.get(m.id) ?? "")?.taken?.heard(m.data);
        break;
      case "close":
        Line.waiting.get(open.get(m.id) ?? "")?.taken?.gone(m.code, m.reason);
    }
  };
}

// start fetches the server and runs it.
async function start(timezone: string) {
  tell({ at: "loading" });
  scope.importScripts("wasm_exec.js");
  scope.WebSocket = Line;
  const go = new Go();
  const [instance, database] = await Promise.all([
    again(async () => (await WebAssembly.instantiateStreaming(await unpacked(SERVER, "application/wasm"), go.importObject)).instance),
    again(async () => new Uint8Array(await (await unpacked(DATABASE, "")).arrayBuffer())),
  ]);
  scope.dcimsumDemo = {
    timezone,
    database,
    serve: (f) => ((serve = f), tell({ at: "ready" })),
    whole: () => tell({ at: "whole" }),
    failed: (why) => tell({ at: "failed", why }),
  };
  tell({ at: "starting", loaded: state.total });
  await go.run(instance);
  // The server never ends by itself, but where it could not begin, which it has said.
  if (state.at !== "failed") tell({ at: "failed", why: "the server ended" });
}

// again tries something three times: a line can break on the way, as a phone's does.
async function again<T>(f: () => Promise<T>): Promise<T> {
  for (let n = 1; ; n++) {
    try {
      return await f();
    } catch (e) {
      if (n === 3) throw e;
      await new Promise((r) => setTimeout(r, n * 3000));
    }
  }
}

// How much of each file is here, and how much each is.
const coming = new Map<string, { loaded: number; total: number }>();
let said = 0;

// unpacked fetches a file and unpacks it while it comes. xz makes a third less of the server than gzip does, which
// is what a browser unpacks by itself.
async function unpacked(file: string, type: string): Promise<Response> {
  // After whatever the pages still load.
  const res = await fetch(file, { priority: "low" } as RequestInit);
  if (!res.ok || !res.body) throw new Error(`${file}: ${res.status}`);
  const c = { loaded: 0, total: Number(res.headers.get("Content-Length")) || 0 };
  coming.set(file, c);
  const counted = res.body.pipeThrough(
    new TransformStream<Uint8Array, Uint8Array>({
      transform(b, to) {
        c.loaded += b.length;
        // Some times a second is enough to look at.
        if (performance.now() - said > 200) {
          said = performance.now();
          const all = [...coming.values()];
          tell({ loaded: all.reduce((n, x) => n + x.loaded, 0), total: all.reduce((n, x) => n + x.total, 0) });
        }
        to.enqueue(b);
      },
    }),
  );
  return new Response(new XzReadableStream(counted), { headers: { "Content-Type": type } });
}

scope.onmessage = attend({ postMessage: (m, t) => scope.postMessage(m, t) });
