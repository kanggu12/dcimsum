import { describe, expect, it } from "vitest";
import type { S } from "../../api/client";
import { adGroups, adUser, bodyOf, ready, sameSecret, shape, variantOf } from "./provider";

const stored = {
  id: 1,
  version: 1,
  name: "AD",
  kind: "ldap",
  enabled: true,
  has_secret: true,
  users: 0,
  servers: ["dc1"],
  security: "tls",
  bind_dn: "r@ad",
  base_dn: "dc=ad",
  username_attr: "sAMAccountName",
  user_filter: adUser,
  group_base_dn: "dc=ad",
  group_filter: adGroups,
} as unknown as S["IdentityProvider"];

describe("a provider's form", () => {
  it("fills in what Active Directory has", () => {
    const b = bodyOf({ ...shape(), variant: "ad", name: " AD ", servers: ["dc1"], base_dn: "dc=ad", bind_dn: "r@ad", secret: "x" });
    expect(b).toMatchObject({ kind: "ldap", name: "AD", username_attr: "sAMAccountName", user_filter: adUser, group_base_dn: "dc=ad", group_filter: adGroups, secret: "x" });
    expect(variantOf(b as S["IdentityProvider"])).toBe("ad");
  });
  it("sends only the fields of its kind", () => {
    expect(bodyOf({ ...shape(), name: "K", issuer: "https://sso", client_id: "d", servers: ["dc1"] })).not.toHaveProperty("servers");
    expect(bodyOf({ ...shape(), variant: "ldap", name: "L", issuer: "https://sso" })).not.toHaveProperty("issuer");
  });
  it("asks for the password again for another server or account", () => {
    const f = shape(stored);
    expect(bodyOf(f)).not.toHaveProperty("secret");
    expect(sameSecret(f, stored)).toBe(true);
    expect(ready(f, stored)).toBe(true);
    expect(ready({ ...f, servers: ["dc2"] }, stored)).toBe(false);
    expect(ready({ ...f, servers: ["dc2"], secret: "x" }, stored)).toBe(true);
    expect(ready({ ...f, bind_dn: "" }, stored)).toBe(true);
  });
  it("needs a password with an account and none without", () => {
    const f = { ...shape(), variant: "ldap" as const, name: "L", servers: ["l"], base_dn: "dc=x" };
    expect(ready(f)).toBe(true);
    expect(ready({ ...f, bind_dn: "cn=r" })).toBe(false);
    expect(ready({ ...f, secret: "x" })).toBe(false);
  });
});
