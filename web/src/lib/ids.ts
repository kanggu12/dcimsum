// Numbers of things in an address, with a run of them as its ends: 3,7-12. A whole list that is chosen is mostly runs, and
// many proxies take an address of 8 KB at most.

export function packed(ids: number[]): string {
  const out: string[] = [];
  for (let i = 0; i < ids.length; ) {
    let n = 1;
    while (ids[i + n] === ids[i]! + n) n++;
    // Two that follow each other are as short by themselves.
    if (n > 2) out.push(`${ids[i]}-${ids[i]! + n - 1}`);
    else out.push(...ids.slice(i, i + n).map(String));
    i += n;
  }
  return out.join(",");
}

// unpacked reads them, each once and at most so many: an address is typed by hand, too.
export function unpacked(text: string, most: number): number[] {
  const out = new Set<number>();
  for (const part of text.split(",")) {
    const m = /^(\d{1,15})(?:-(\d{1,15}))?$/.exec(part);
    if (!m) continue;
    for (let n = Number(m[1]); n <= Number(m[2] ?? m[1]) && out.size < most; n++) if (n > 0) out.add(n);
  }
  return [...out];
}
