// IP addresses as numbers, for what a form can say before the server is asked: whether an address
// is one at all, and whether a network holds it. BigInt, since an IPv6 address has 128 bits.

export type IP = { bits: 32 | 128; n: bigint };

// parseIP reads an IPv4 or IPv6 address, or null for anything else.
export function parseIP(text: string): IP | null {
  const s = text.trim();
  if (!s.includes(":")) {
    const parts = s.split(".");
    if (parts.length !== 4) return null;
    let n = 0n;
    for (const p of parts) {
      // "010" is refused, as the server does: some programs read it as octal.
      if (!/^(0|[1-9]\d{0,2})$/.test(p) || Number(p) > 255) return null;
      n = (n << 8n) + BigInt(p);
    }
    return { bits: 32, n };
  }
  // The last 32 bits may be written as IPv4 (::ffff:10.0.0.1).
  let rest = s;
  const tail: string[] = [];
  const dotted = /^(.*:)([\d.]+)$/.exec(s);
  if (dotted && dotted[2]!.includes(".")) {
    const v4 = parseIP(dotted[2]!);
    if (!v4) return null;
    tail.push((v4.n >> 16n).toString(16), (v4.n & 0xffffn).toString(16));
    // "1:2:" loses its colon; "::" stays as it is.
    rest = dotted[1]!.endsWith("::") ? dotted[1]! : dotted[1]!.slice(0, -1);
  }
  const halves = rest.split("::");
  if (halves.length > 2) return null;
  const groups = (h: string | undefined) => (h ? h.split(":") : []);
  const head = groups(halves[0]);
  const end = [...groups(halves[1]), ...tail];
  const gap = 8 - head.length - end.length;
  // "::" stands for one group or more; without it all eight are written.
  if (halves.length === 2 ? gap < 1 : gap !== 0) return null;
  const all = [...head, ...Array<string>(halves.length === 2 ? gap : 0).fill("0"), ...end];
  let n = 0n;
  for (const g of all) {
    if (!/^[0-9a-f]{1,4}$/i.test(g)) return null;
    n = (n << 16n) + BigInt("0x" + g);
  }
  return { bits: 128, n };
}

// inNetwork tells whether a network ("10.0.0.0/24") holds an address; null when either is not one.
export function inNetwork(cidr: string, address: string): boolean | null {
  const [base = "", len = ""] = cidr.trim().split("/");
  const net = parseIP(base);
  const ip = parseIP(address);
  if (!net || !ip || !/^\d+$/.test(len) || Number(len) > net.bits) return null;
  const shift = BigInt(net.bits - Number(len));
  return net.bits === ip.bits && net.n >> shift === ip.n >> shift;
}

// textOf writes an address the short way: for IPv6 the longest run of zero groups as "::".
export function textOf(ip: IP): string {
  if (ip.bits === 32) return [24n, 16n, 8n, 0n].map((s) => (ip.n >> s) & 255n).join(".");
  const g = Array.from({ length: 8 }, (_, i) => ((ip.n >> BigInt(112 - 16 * i)) & 0xffffn).toString(16)).join(":");
  const zeros = [...g.matchAll(/(?:^|:)(0(?::0)+)(?=:|$)/g)].map((m) => m[1]!).sort((a, b) => b.length - a.length)[0];
  if (!zeros) return g;
  return g.replace(new RegExp(`(^|:)${zeros}(:|$)`), "::");
}

// addressesFrom is as many addresses as asked for, one after the other from the first; null when
// the first is none, or they run past the last there is.
export function addressesFrom(first: string, count: number): string[] | null {
  const ip = parseIP(first);
  if (!ip || ip.n + BigInt(Math.max(0, count - 1)) >> BigInt(ip.bits)) return null;
  return Array.from({ length: count }, (_, i) => textOf({ bits: ip.bits, n: ip.n + BigInt(i) }));
}
