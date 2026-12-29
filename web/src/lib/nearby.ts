// The networks that a search for devices is offered: those on record, those that the server stands in, and the one of the
// address that the browser has it at, for a server that sees no more than the network of its container. Pure, with a test.
import { inNetwork, parseIP, textOf } from "./ip";

export type Near = { cidr: string; name: string };

// MOST is the most addresses of one that is offered: a larger one takes long, and is asked for by writing it.
const MOST = 4096;

// The private addresses: nobody is offered a search through the internet around them.
const ours = ["10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"];

// around is the /24 of a private IPv4 address, or nothing.
export function around(host: string): string {
  const ip = parseIP(host);
  if (!ip || ip.bits !== 32 || !ours.some((n) => inNetwork(n, host))) return "";
  return `${textOf({ bits: 32, n: (ip.n >> 8n) << 8n })}/24`;
}

const within = (a: string, b: string) => {
  const [base = "", len = ""] = a.split("/");
  return Number(len) >= Number(b.split("/")[1]) && inNetwork(b, base) === true;
};

// nearby lists them once each: one that another holds already is left out.
export function nearby(recorded: readonly { cidr: string; name?: string; size: number }[], server: readonly string[], host: string): Near[] {
  const out: Near[] = recorded.filter((p) => p.size <= MOST).map((p) => ({ cidr: p.cidr, name: p.name ?? "" }));
  for (const cidr of [...server, around(host)]) if (cidr && !out.some((n) => within(cidr, n.cidr))) out.push({ cidr, name: "" });
  return out;
}
