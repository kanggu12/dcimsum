import { describe, expect, it } from "vitest";
import { mounts, volumesUnder } from "./volumes";

const rows = [
  { name: "sda1", parents: ["sda"], type: "part", size_bytes: 1, fstype: "vfat", mount: "/boot/efi" },
  { name: "sda2", parents: ["sda"], type: "part", size_bytes: 9, fstype: "LVM2_member", mount: "" },
  { name: "vg-root", parents: ["sda2", "sdb1"], type: "lvm", size_bytes: 5, fstype: "xfs", mount: "/" },
  { name: "vg-swap", parents: ["sda2"], type: "lvm", size_bytes: 1, fstype: "swap", mount: "[SWAP]" },
  { name: "sdb1", parents: ["sdb"], type: "part", size_bytes: 9, fstype: "LVM2_member", mount: "" },
  { name: "sdc", parents: [], type: "disk", size_bytes: 9, fstype: "zfs_member", label: "tank", mount: "" },
];
const tree = (disk: string) => volumesUnder(rows, disk).map((v) => `${"-".repeat(v.depth)}${v.name}`);

describe("what is on a disk", () => {
  it("is a tree from the partitions up", () => {
    expect(tree("sda")).toEqual(["sda1", "sda2", "-vg-root", "-vg-swap"]);
    expect(tree("sdb")).toEqual(["sdb1", "-vg-root"]);
    expect(tree("sdc")).toEqual(["sdc"]);
    expect(tree("sdd")).toEqual([]);
  });
  it("ends on a ring of volumes that stand on each other", () => {
    const ring = [{ name: "a", parents: ["sda", "b"] }, { name: "b", parents: ["a"] }];
    expect(volumesUnder(ring, "sda").map((v) => v.name)).toEqual(["a", "b", "a"]);
  });
  it("is used for what is mounted, or for what is written on it", () => {
    expect(mounts(volumesUnder(rows, "sda"))).toEqual(["/boot/efi", "/", "[SWAP]"]);
    expect(mounts(volumesUnder(rows, "sdc"))).toEqual(["zfs_member"]);
    expect(mounts([])).toEqual([]);
  });
});
