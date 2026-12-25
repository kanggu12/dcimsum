import type { S } from "../api/client";

// How a gateway is started in the other network: the commands that whoever adds one is given.
export type How = "docker" | "service" | "hand";
export const hows: How[] = ["docker", "service", "hand"];

const isNetwork = (n: string) => {
  if (n === "private") return true;
  const four = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})(?:\/(\d{1,2}))?$/.exec(n);
  if (four) return four.slice(1, 5).every((b) => Number(b) < 256 && !/^0\d/.test(b)) && Number(four[5] ?? 32) <= 32;
  const six = /^([0-9a-f:]+)(?:\/(\d{1,3}))?$/i.exec(n);
  return !!six && URL.canParse(`http://[${six[1]}]/`) && Number(six[2] ?? 128) <= 128;
};

// networksOf reads what was typed as the networks a gateway may go to; null where one of them is none. "private" is a
// word of the program for the private ones, to have others beside them.
export function networksOf(typed: string): string[] | null {
  const all = typed.split(/[\s,]+/).filter(Boolean);
  return all.every(isNetwork) ? all : null;
}

// serverOf is an address of dcimsum as the program takes it, or null: it goes into a line of a shell as it is.
export function serverOf(typed: string): string | null {
  const s = typed.trim().replace(/\/+$/, "");
  return /^https?:\/\/[\w.:[\]~%/-]+$/i.test(s) && URL.canParse(s) ? s : null;
}

// onlyHere is whether an address leads another machine to itself and not to this server.
export const onlyHere = (server: string) => URL.canParse(server) && /^(localhost|.*\.localhost|127\.[\d.]+|\[::1\])$/i.test(new URL(server).hostname);

type Start = { server: string; token: string; version: string; networks?: string[]; again?: boolean };

// startGateway is that command. With again there is one already, whose container has the name.
export function startGateway(how: How, { server, token, version, networks = [], again }: Start): string {
  // A build of somebody's own has no release: the newest one is as near as it gets.
  const released = /^v?(\d+\.\d+\.\d+)$/.exec(version)?.[1];
  // Without TLS the gateway refuses to begin, unless it is told that this is meant.
  const to = [`--server ${/[[~]/.test(server) ? `'${server}'` : server}`, !/^https:/i.test(server) && "--insecure"].filter(Boolean).join(" ");
  const only = networks.map((n) => `--allow ${n}`).join(" ");
  // Each in a line of its own, so that they are seen without scrolling.
  const rest = [to, only, "--token-file gateway.token"].filter(Boolean).join(" \\\n    ");
  const file = `(umask 077; echo ${token} > gateway.token)`;
  const install = released && `curl -fsSL https://github.com/kanggu12/dcimsum/releases/download/v${released}/dcimsum-${released}-linux-installer.sh | sudo sh`;
  // One command of them all: while sudo asks for a password, a terminal takes the lines after it for the password.
  const one = (...lines: string[]) => [install ? [] : ["# dcimsum: https://github.com/kanggu12/dcimsum/releases/latest"], [...(install ? [install] : []), ...lines].join(" && \\\n  ")].flat().join("\n");
  switch (how) {
    case "docker":
      return [
        ...(again ? ["docker rm -f dcimsum-gateway\n"] : []),
        [
          "docker run -d --name dcimsum-gateway --restart unless-stopped",
          // The name of the machine and not a number of the container, which would be another one each time.
          '--hostname "$(hostname)"',
          `-e DCIMSUM_GATEWAY_TOKEN=${token}`,
          "-v dcimsum-gateway:/data",
          `ghcr.io/kanggu12/dcimsum:${released ?? "latest"}`,
          `gateway ${to}`,
          ...(only ? [`  ${only}`] : []),
        ].join(" \\\n  "),
      ].join("");
    case "service":
      // By its whole path: the sudo of Red Hat does not look in /usr/local/bin.
      return one(file, `sudo /usr/local/bin/dcimsum gateway install ${rest}`, "rm gateway.token");
    case "hand":
      return one(file, `/usr/local/bin/dcimsum gateway ${rest}`);
  }
}

// Where the program says why it does not connect. By hand it says so in the terminal it was started in.
export const gatewayLog: Record<How, string> = { docker: "docker logs dcimsum-gateway", service: "sudo journalctl -u dcimsum-gateway", hand: "" };

// privateNetworks are those that a gateway goes to when none is named.
const privateNetworks = ["10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7"];

// namedOf is what was named with --allow of a gateway that goes to these: nothing for the private ones alone.
export const namedOf = (networks: string[]) => (networks.length === privateNetworks.length && privateNetworks.every((n) => networks.includes(n)) ? "" : networks.join(", "));

// awayOf are the gateways on the way to a device that are not connected, with what of it is read through each: all of it,
// or its BMC or its operating system alone, as where only the management network is behind one. None where people had its
// collection turned off: nothing would come in anyway.
export function awayOf(d: Pick<S["Device"], "collect_enabled" | "host_ip" | "snmp_enabled" | "snmp_address" | "bmc_address" | "bmc_protocol" | "gateways">) {
  const own = !!d.host_ip || (d.snmp_enabled && !!d.snmp_address);
  const bmc = !!d.bmc_address && d.bmc_protocol !== "none";
  return d.gateways
    .filter((g) => d.collect_enabled && !g.linked && ((g.host && own) || (g.bmc && bmc)))
    .map((g) => ({ ...g, of: own && !g.host ? ("bmc" as const) : bmc && !g.bmc ? ("host" as const) : ("all" as const) }));
}

// The way that a key or certificate was seen on, with the gateway by its name: the server keeps it by its id.
export const wayOf = (k: { via: string; gateway: string }) => (k.gateway ? k.via.replace(/^gateway#\d+/, () => k.gateway) : k.via);

// rangeOf is a network as its first and its last address, or null for what is none. Those of IPv4 and of IPv6 are apart.
function rangeOf(network: string): { four: boolean; from: bigint; to: bigint } | null {
  const [address = "", length] = network.trim().split("/");
  const four = !address.includes(":");
  if (network === "private" || !isNetwork(network)) return null;
  let n: bigint;
  if (four) n = address.split(".").reduce((sum, b) => sum * 256n + BigInt(b), 0n);
  else {
    const [head = "", tail] = address.split("::");
    const words = (s: string) => s.split(":").filter(Boolean);
    const [left, right] = [words(head), words(tail ?? "")];
    n = [...left, ...Array<string>(tail === undefined ? 0 : 8 - left.length - right.length).fill("0"), ...right].reduce((sum, w) => sum * 65536n + BigInt(`0x${w}`), 0n);
  }
  const bits = BigInt((four ? 32 : 128) - Number(length ?? (four ? 32 : 128)));
  const from = (n >> bits) << bits;
  return { four, from, to: from + (1n << bits) - 1n };
}

// LOOKED is how many addresses are offered to be looked through with one press: more take long, and are asked for by
// writing them.
const LOOKED = 4096n;

// toLook are the networks that a search from a gateway is offered: those that it was given, and those on record that it
// goes to. The ones of the server's own site are refused there.
export function toLook(networks: string[], recorded: { cidr: string; name?: string }[]): { cidr: string; name: string }[] {
  const may = networks.map(rangeOf).filter((r) => r !== null);
  const small = networks.filter((n) => {
    const r = rangeOf(n);
    return r && r.to - r.from < LOOKED;
  });
  const inside = recorded.filter((p) => {
    const r = rangeOf(p.cidr);
    return r && r.to - r.from < LOOKED && may.some((m) => m.four === r.four && m.from <= r.from && r.to <= m.to);
  });
  return [...small.filter((n) => !inside.some((p) => p.cidr === n)).map((cidr) => ({ cidr, name: "" })), ...inside.map(({ cidr, name = "" }) => ({ cidr, name }))];
}
