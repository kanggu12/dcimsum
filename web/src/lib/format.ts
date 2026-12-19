// Numbers and states written for people.
import type { S } from "../api/client";
import { lastTry, ways } from "./ways";

// bytes writes a size in binary units: memory and disks are counted that way.
export function bytes(n: number): string {
  const units = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v >= 100 || i === 0 ? Math.round(v) : v.toFixed(1).replace(/\.0$/, "")} ${units[i]}`;
}

// bits writes bytes a second as a port's speed is told: decimal, in bits.
export function bits(bytesPerSec: number): string {
  const units = ["b/s", "kb/s", "Mb/s", "Gb/s", "Tb/s"];
  let i = 0;
  let v = bytesPerSec * 8;
  while (v >= 1000 && i < units.length - 1) {
    v /= 1000;
    i++;
  }
  return `${v >= 100 || i === 0 ? Math.round(v) : v.toFixed(1).replace(/\.0$/, "")} ${units[i]}`;
}

// lastSeen is the newest of a device's collections by any way, and whether it failed.
export function lastSeen(d: S["Device"]): { at: string; failed: boolean; error: string } {
  const all = ways.map((w) => lastTry(d.observed, w)).map((x) => ({ at: x.at ?? "", failed: x.outcome === "failed", error: x.error })).filter((x) => x.at);
  // A failure of any is what matters most: it is what someone has to fix.
  const failed = all.find((x) => x.failed);
  if (failed) return failed;
  return all.reduce((a, b) => (b.at > a.at ? b : a), { at: "", failed: false, error: "" });
}
