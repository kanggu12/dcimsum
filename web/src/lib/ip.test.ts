import { expect, test } from "vitest";
import { addressesFrom, inNetwork, parseIP, textOf } from "./ip";

test("an address is read in every form it is written in, and nothing else is", () => {
  expect(parseIP("10.0.0.1")).toEqual({ bits: 32, n: 0x0a000001n });
  expect(parseIP("::1")).toEqual({ bits: 128, n: 1n });
  expect(parseIP("2001:DB8::8:800:200c:417a")).toEqual(parseIP("2001:db8:0:0:8:800:200c:417a"));
  expect(parseIP("::ffff:10.0.0.1")).toEqual({ bits: 128, n: 0xffff0a000001n });
  expect(parseIP("1:2:3:4:5:6:10.0.0.1")).toEqual(parseIP("1:2:3:4:5:6:a00:1"));
  for (const bad of ["", "10.0.0", "10.0.0.256", "10.0.0.01", "10.0.0.1/24", "cn01", "1::2::3", "1:2:3", "fe80::1%eth0", "1:2:3:4:5:6:7:8:9", "12345::"]) {
    expect(parseIP(bad), bad).toBeNull();
  }
});

test("a network holds its own addresses only", () => {
  expect(inNetwork("10.0.0.0/24", "10.0.0.255")).toBe(true);
  expect(inNetwork("10.0.0.0/24", "10.0.1.0")).toBe(false);
  expect(inNetwork("fd00::/64", "fd00::abcd")).toBe(true);
  expect(inNetwork("fd00::/64", "fd00:0:0:1::1")).toBe(false);
  // An IPv4 address is in no IPv6 network.
  expect(inNetwork("::/0", "10.0.0.1")).toBe(false);
  expect(inNetwork("0.0.0.0/0", "203.0.113.9")).toBe(true);
  expect(inNetwork("10.0.0.0/24", "not one")).toBeNull();
  expect(inNetwork("10.0.0.0", "10.0.0.1")).toBeNull();
});

test("addresses count on from the first", () => {
  expect(addressesFrom("198.51.100.254", 3)).toEqual(["198.51.100.254", "198.51.100.255", "198.51.101.0"]);
  expect(addressesFrom("2001:db8::ffff", 2)).toEqual(["2001:db8::ffff", "2001:db8::1:0"]);
  expect(addressesFrom("255.255.255.255", 2)).toBeNull();
  expect(addressesFrom("cn01", 2)).toBeNull();
  for (const a of ["::", "::1", "1::", "2001:db8::1:0:0:1", "fe80:1:2:3:4:5:6:7", "0:1:0:1:0:1:0:1", "10.0.0.1"]) expect(textOf(parseIP(a)!), a).toBe(a);
});
