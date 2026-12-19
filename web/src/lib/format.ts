// Numbers and states written for people.
import type { S } from "../api/client";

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

// lastSeen is the newer of a device's two collections, and whether it failed.
export function lastSeen(d: S["Device"]): { at: string; failed: boolean; error: string } {
  const o = d.observed;
  const ssh = { at: o.last_ssh_at, failed: o.last_ssh === "failed", error: o.last_ssh_error };
  const bmc = { at: o.last_bmc_at, failed: o.last_bmc === "failed", error: o.last_bmc_error };
  // A failure of either is what matters most: it is what someone has to fix.
  if (ssh.failed && ssh.at) return ssh;
  if (bmc.failed && bmc.at) return bmc;
  if (!ssh.at) return bmc;
  if (!bmc.at) return ssh;
  return ssh.at > bmc.at ? ssh : bmc;
}
