// What a provider is in the page's words. The server knows three kinds; Active Directory is a
// directory with names and rules of its own, which the form fills in.
import type { S } from "../../api/client";

export const variants = ["oidc", "saml", "ad", "ldap"] as const;
export type Variant = (typeof variants)[number];

// What finds a person and their groups in Active Directory: by the short name or by the one with
// the domain, and through groups that are in groups.
export const adUser = "(&(objectClass=user)(!(objectClass=computer))(|(sAMAccountName={username})(userPrincipalName={username})))";
export const adGroups = "(member:1.2.840.113556.1.4.1941:={dn})";

export const variantOf = (p: Pick<S["IdentityProvider"], "kind" | "username_attr">): Variant => (p.kind !== "ldap" ? p.kind : p.username_attr?.toLowerCase() === "samaccountname" ? "ad" : "ldap");

export const whereOf = (p: S["IdentityProvider"]): string => (p.kind !== "ldap" ? (p.issuer ?? "") : (p.servers ?? []).join(", "));

export type Form = {
  name: string;
  variant: Variant;
  enabled: boolean;
  secret: string;
  ca: string;
  issuer: string;
  client_id: string;
  scopes: string;
  username_claim: string;
  groups_claim: string;
  metadata_url: string;
  // read_from is the address that issuer, sign_in_url and certificates were read from: with another one typed
  // since, the server reads them there.
  read_from: string;
  sign_in_url: string;
  certificates: string;
  name_claim: string;
  email_claim: string;
  allow_unsolicited: boolean;
  servers: string[];
  security: "tls" | "starttls" | "none";
  bind_dn: string;
  base_dn: string;
  user_filter: string;
  username_attr: string;
  group_base_dn: string;
  group_filter: string;
  admin_groups: string[];
  operator_groups: string[];
  viewer_groups: string[];
  default_role: "none" | "viewer" | "operator";
  place_groups: S["PlaceGroup"][];
};

export const shape = (p?: S["IdentityProvider"]): Form => ({
  name: p?.name ?? "",
  variant: p ? variantOf(p) : "oidc",
  enabled: p?.enabled ?? true,
  secret: "",
  ca: p?.ca ?? "",
  issuer: p?.issuer ?? "",
  client_id: p?.client_id ?? "",
  scopes: p?.scopes ?? "",
  username_claim: p?.username_claim ?? "",
  groups_claim: p?.groups_claim ?? "",
  metadata_url: p?.metadata_url ?? "",
  read_from: p?.metadata_url ?? "",
  sign_in_url: p?.sign_in_url ?? "",
  certificates: p?.certificates ?? "",
  name_claim: p?.name_claim ?? "",
  email_claim: p?.email_claim ?? "",
  allow_unsolicited: p?.allow_unsolicited ?? false,
  servers: p?.servers ?? [],
  security: (p?.security as Form["security"]) ?? "tls",
  bind_dn: p?.bind_dn ?? "",
  base_dn: p?.base_dn ?? "",
  user_filter: p?.user_filter ?? "",
  username_attr: p?.username_attr ?? "",
  group_base_dn: p?.group_base_dn ?? "",
  group_filter: p?.group_filter ?? "",
  admin_groups: p?.admin_groups ?? [],
  operator_groups: p?.operator_groups ?? [],
  viewer_groups: p?.viewer_groups ?? [],
  default_role: (p?.default_role as Form["default_role"]) ?? "none",
  place_groups: p?.place_groups ?? [],
});

// bodyOf is the form as the server takes it. What is not typed of the secret is not sent, and
// stays as it is. For Active Directory, what is left empty is what it has.
export function bodyOf(f: Form): S["IdentityProviderInput"] {
  const common = {
    name: f.name.trim(),
    enabled: f.enabled,
    ca: f.ca.trim(),
    admin_groups: f.admin_groups,
    operator_groups: f.operator_groups,
    viewer_groups: f.viewer_groups,
    default_role: f.default_role,
    place_groups: f.place_groups.filter((g) => g.name.trim()).map((g) => ({ ...g, name: g.name.trim() })),
    ...(f.secret ? { secret: f.secret } : {}),
  };
  if (f.variant === "oidc")
    return {
      ...common,
      kind: "oidc",
      security: "tls",
      issuer: f.issuer.trim(),
      client_id: f.client_id.trim(),
      scopes: f.scopes.trim(),
      username_claim: f.username_claim.trim(),
      groups_claim: f.groups_claim.trim(),
    };
  if (f.variant === "saml") {
    const anew = toBeRead(f);
    return {
      ...common,
      kind: "saml",
      security: "tls",
      metadata_url: f.metadata_url.trim(),
      issuer: anew ? "" : f.issuer.trim(),
      sign_in_url: anew ? "" : f.sign_in_url.trim(),
      certificates: anew ? "" : f.certificates.trim(),
      username_claim: f.username_claim.trim(),
      name_claim: f.name_claim.trim(),
      email_claim: f.email_claim.trim(),
      groups_claim: f.groups_claim.trim(),
      allow_unsolicited: f.allow_unsolicited,
    };
  }
  const ad = f.variant === "ad";
  return {
    ...common,
    kind: "ldap",
    servers: f.servers,
    security: f.security,
    bind_dn: f.bind_dn.trim(),
    base_dn: f.base_dn.trim(),
    username_attr: f.username_attr.trim() || (ad ? "sAMAccountName" : ""),
    user_filter: f.user_filter.trim() || (ad ? adUser : ""),
    group_base_dn: f.group_base_dn.trim() || (ad ? f.base_dn.trim() : ""),
    group_filter: f.group_filter.trim() || (ad ? adGroups : ""),
  };
}

// toBeRead is whether the metadata has an address that it was not read from yet.
export const toBeRead = (f: Form): boolean => !!f.metadata_url.trim() && f.metadata_url.trim() !== f.read_from;

// sameSecret is whether the stored secret still goes where it was meant for. With another server,
// client or account it is asked for again.
export const sameSecret = (f: Form, p?: S["IdentityProvider"]): boolean => {
  if (!p?.has_secret) return false;
  const b = bodyOf(f);
  return b.kind === "oidc" ? b.issuer === p.issuer && b.client_id === p.client_id : b.bind_dn === p.bind_dn && b.security === p.security && (b.servers ?? []).join(" ") === (p.servers ?? []).join(" ");
};

export const ready = (f: Form, p?: S["IdentityProvider"]): boolean => {
  if (!f.name.trim()) return false;
  if (f.variant === "saml") return toBeRead(f) || (!!f.issuer.trim() && !!f.sign_in_url.trim() && !!f.certificates.trim());
  if (f.variant === "oidc") return !!f.issuer.trim() && !!f.client_id.trim() && (!p?.has_secret || !!f.secret || sameSecret(f, p));
  return f.servers.length > 0 && !!f.base_dn.trim() && !!f.bind_dn.trim() === (!!f.secret || sameSecret(f, p));
};
