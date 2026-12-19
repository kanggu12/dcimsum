// The command that opens a shell on a device the way collection goes to it: as the user of its
// credential, on its port, through its jump hosts.
export type Stop = { host: string; port: number; user?: string };

// at is user@host:port, the port only when it is not 22. An IPv6 address with a port is written in
// brackets, as ssh wants it.
const at = (s: Stop) => `${s.user ? `${s.user}@` : ""}${s.port !== 22 && s.host.includes(":") ? `[${s.host}]` : s.host}${s.port !== 22 ? `:${s.port}` : ""}`;

// A user may be named with anything, and the line is pasted into a shell.
const plain = (s: string) => (/^[\w@%+=:,./[\]-]+$/.test(s) ? s : `'${s.replace(/'/g, `'\\''`)}'`);

export function sshCommand(to: Stop, hops: Stop[]): string {
  const words = ["ssh"];
  if (hops.length) words.push("-J", plain(hops.map(at).join(",")));
  if (to.port !== 22) words.push("-p", String(to.port));
  words.push(plain(`${to.user ? `${to.user}@` : ""}${to.host}`));
  return words.join(" ");
}
