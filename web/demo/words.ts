// What the page and the worker of the demo say to each other. The page's part (page.ts) stands in for the network
// of the app's own pages, and the worker (worker.ts) runs the server and carries what they ask to it.

// State is how far the server is: its file is coming, it is filling itself with the example, it answers, its graphs
// go back weeks (whole), or it will not come at all.
export type State = { at: "waiting" | "loading" | "starting" | "ready" | "whole" | "failed"; loaded: number; total: number; why?: string };

export type Headers = [name: string, value: string][];

// ToWorker is what a page says. id names a request or a socket among those of its page.
export type ToWorker =
  | { say: "start"; timezone: string }
  // Another window of the same demo, as a console's own, with the port that it speaks through.
  | { say: "join"; port: MessagePort }
  // That window goes, and with it all that it asked for.
  | { say: "leave" }
  | { say: "ask"; id: number; method: string; url: string; headers: Headers; body: Uint8Array | null }
  | { say: "off"; id: number }
  | { say: "open"; id: number; url: string; protocols: string[]; headers: Headers }
  | { say: "send"; id: number; data: string | ArrayBuffer }
  | { say: "close"; id: number; code: number; reason: string };

// ToPage is what the worker says.
export type ToPage =
  | { say: "state"; state: State }
  | { say: "head"; id: number; status: number; headers: Headers }
  | { say: "data"; id: number; data: Uint8Array }
  | { say: "end"; id: number }
  | { say: "opened"; id: number; protocol: string }
  | { say: "sent"; id: number; data: string | ArrayBuffer }
  | { say: "closed"; id: number; code: number; reason: string };
