# Sign-in with Keycloak, Entra ID, Active Directory and LDAP

People sign in to dcimsum with the account they have already: at an OpenID Connect provider such as Keycloak, Entra ID
(formerly Azure AD), Okta or Google, or with their name and password in Active Directory, OpenLDAP or FreeIPA. Their
groups there decide whether they are a viewer, an operator or an admin here.

Admins set this up on the page **Users**, under **Identity providers**. There can be several at once, beside the
accounts dcimsum keeps itself.

The tests sign in against a real Keycloak, a Samba domain with Active Directory's schema, and OpenLDAP. The steps for
the others follow their own documentation, and the same two standards.

- [What happens at a sign-in](#what-happens-at-a-sign-in)
- [Roles by group](#roles-by-group)
- [OpenID Connect](#openid-connect): [Keycloak](#keycloak), [Entra ID](#entra-id), [Google](#google)
- [Directories](#directories): [Active Directory](#active-directory), [OpenLDAP and FreeIPA](#openldap-and-freeipa)
- [Certificates](#certificates)
- [Accounts, sessions and tokens](#accounts-sessions-and-tokens)
- [When a sign-in is refused](#when-a-sign-in-is-refused)

## What happens at a sign-in

| | OpenID Connect | Directory (LDAP) |
|---|---|---|
| On the sign-in page | a button with the provider's name | the same two fields as everyone |
| Where the password is typed | at the provider, with its second factor if it has one | at dcimsum, which asks the directory and does not keep it |
| How the person is found | by the subject in the ID token | by a lookup, then a bind with the password |
| How they are known later | by that subject, also after a new name | by the entry's unique ID, also after a new name |

A name typed in the two fields is looked for among dcimsum's own accounts first, and then in each directory in the
order they are listed.

The first sign-in makes a user here. Nobody has to be added by hand, and nobody is imported ahead of time.

## Roles by group

Each provider has a list of groups for each role:

| Field | Example |
|---|---|
| Groups with the role Admin | `dcim-admins` |
| Groups with the role Operator | `dcim-operators`, `facility` |
| Groups with the role Viewer | `it-staff` |
| Everyone else | Cannot sign in, Viewer or Operator |

Someone in several of the groups has the highest of their roles. The role and the name are read again at every sign-in,
so a person who changed teams has the new role the next time. Someone who is in none of the groups any more is not let
in, and the sessions, the API tokens and the [calendar address](connections.md#alerts) they had end at that moment.

In a directory a group is written by its own name or by its whole DN. Keycloak's groups are written with or without the
slash in front.

## OpenID Connect

Every provider needs the same four things:

1. Open **Users**, **Identity providers**, **Add provider**, and copy the **Redirect URI** shown there. It is
   `https://dcim.example.com/api/v1/auth/oidc/callback` for a server whose [public address](running.md#settings) is
   `https://dcim.example.com`.
2. Register a web application at the provider with that redirect URI.
3. Copy its issuer, client ID and client secret into the form.
4. Write down the groups for the roles, then save and press **Test connection**.

dcimsum uses the authorization code flow with PKCE and asks for the scopes `openid profile email`. The user name is the
claim `preferred_username`, or `email` where there is none, and the groups are the claim `groups`. **Advanced** has
other names for them. A claim inside another one is written with dots, as `realm_access.roles`.

### Keycloak

1. In the realm, open **Clients** and press **Create client**. The type is OpenID Connect and the client ID `dcimsum`.
2. Turn **Client authentication** on and leave **Standard flow** checked.
3. Paste the redirect URI into **Valid redirect URIs** and save. The secret is on the tab **Credentials**.
4. On the tab **Client scopes**, open `dcimsum-dedicated`, add a mapper **By configuration** of the type **Group
   Membership**, and give it the token claim name `groups`.

| Field in dcimsum | Value |
|---|---|
| Issuer URL | `https://sso.example.com/realms/main` |
| Client ID | `dcimsum` |
| Groups with the role Admin | `dcim-admins`, or `/infra/dcim-admins` for a group inside another |

The mapper sends whole paths unless **Full group path** is turned off there. With it off, `dcim-admins` is enough for a
group at any depth.

### Entra ID

1. In the Entra admin center, open **App registrations** and register an application. The redirect URI is of the type
   **Web**.
2. Under **Certificates & secrets**, add a client secret and copy its value.
3. Under **Token configuration**, press **Add groups claim** and choose which groups are sent.

| Field in dcimsum | Value |
|---|---|
| Issuer URL | `https://login.microsoftonline.com/TENANT-ID/v2.0` |
| Client ID | the Application (client) ID |
| Groups with the role Admin | the group's object ID, as `3f1c9a52-…` |

Entra ID sends the object ID of a group and not its name. It leaves the groups out for a person who is in more than
200. **Groups assigned to the application** keeps the list short, and app roles do without it:

1. Under **App roles**, create roles such as `dcim-admin` for users and groups, and assign people or groups to them in
   the enterprise application.
2. In dcimsum, set **Advanced**, **Groups claim** to `roles`, and write `dcim-admin` where a group would stand.

### Google

The issuer is `https://accounts.google.com`. Google sends no groups, so everyone who can sign in there gets the role of
**Everyone else**. The consent screen's user type decides who that is: **Internal** is the people of your own Google
Workspace, **External** is anyone with a Google account. The user name is the mail address.

## Directories

| Field | What it is |
|---|---|
| Servers | `ldap1.example.com`, several if there are several. The next one is asked when one does not answer. |
| Encryption | TLS on port 636, or STARTTLS on port 389. With None, passwords cross the network as they are. |
| Account for lookups | An account that may read people and groups. Without one, the lookup is anonymous. |
| Base DN | Where the people are, as `dc=example,dc=com`. |

After saving, **Look up a user** shows whether a name is found, in which groups the directory has it, and the role that
follows. No password is needed for it.

### Active Directory

Choose **Active Directory** as the type. The account for lookups is an ordinary domain user, written as
`svc-dcimsum@example.com` or as its DN.

People sign in with their short name (`mina`) or with their domain (`mina@example.com`). Groups inside groups count: a
member of `gpu-team`, which is in `dcim-operators`, is an operator.

The primary group of an account, usually Domain Users, is not in the list a domain controller gives. The role for
everyone in the domain is the one of **Everyone else**.

### OpenLDAP and FreeIPA

Choose **LDAP directory**. People are found by `uid`, and their groups are read from `memberOf`, which FreeIPA always
has and OpenLDAP has with its memberof overlay. FreeIPA's base DN is `cn=accounts,dc=example,dc=com`.

For an OpenLDAP without the overlay, **Advanced** has where the groups are:

| Groups of the class | Group base DN | Group filter |
|---|---|---|
| `groupOfNames` | `ou=groups,dc=example,dc=com` | empty, which is `(member={dn})` |
| `groupOfUniqueNames` | `ou=groups,dc=example,dc=com` | `(uniqueMember={dn})` |
| `posixGroup` | `ou=groups,dc=example,dc=com` | `(memberUid={username})` |

**User filter** narrows down who is found, as `(&(uid={username})(objectClass=person))`.

## Certificates

A provider's certificate is checked against the authorities the system trusts. For an authority of your own, paste its
certificate in PEM into **Trusted certificate** under **Advanced**. A domain controller or an LDAP server with a
certificate it signed itself takes that certificate in the same field:

```sh
openssl s_client -connect dc1.example.com:636 -showcerts </dev/null | openssl x509
```

## Accounts, sessions and tokens

- **An admin with a password here stays.** The last admin account of dcimsum's own cannot be deleted, disabled or given
  another role, so there is a way in while a provider is down.
- **A session lasts at most 24 hours** from the sign-in with a provider, whatever the setting for the others says.
- **An account that is disabled at the provider** cannot sign in again. The session it has ends within those 24 hours.
  Disabling the user on the page **Users** ends it at once, and their tokens and their calendar address are refused
  while they are disabled.
- **API tokens** belong to a user and work until they run out, are revoked, or their user is disabled, deleted or left
  without a role. A script that must not depend on one person has an account of dcimsum's own.
- **The calendar address** of a user, which a calendar program reads the maintenance windows and work orders at, works
  until it is replaced or turned off, the password changes, or the user is disabled, deleted or left without a role.
- **The command line** signs in with a name and password, dcimsum's own or a directory's: `dcimsum login
  https://dcim.example.com`. Someone who signs in with OpenID Connect makes a token on the page **Account** and sets it
  as `DCIMSUM_TOKEN`, with the address as `DCIMSUM_SERVER`.
- **Deleting a provider** deletes the users who sign in with it, with their tokens. The audit log keeps their names.

The same settings are in the [API](../api/openapi.json) under `/api/v1/identity-providers`. Client secrets and the
password of the lookup account are sealed like every stored credential, and neither the API nor an export gives them
back.

## When a sign-in is refused

| The page says | Why | What changes it |
|---|---|---|
| Your account has no access to dcimsum. | None of the person's groups has a role. | **Look up a user** for a directory; the mapper or the groups claim for OpenID Connect. |
| Another account already uses your user name. | An account with the same name exists here, dcimsum's own or of another provider. | An admin deletes that account, and the next sign-in makes the new one. |
| The identity provider sent no usable user name. | The claim is missing, or has characters other than letters, digits and `. _ @ -`. | Another **User name claim**, such as `email`. |
| The identity provider did not answer as expected. | The address, the secret or the certificate. | **Test connection**, and the server's log, which has the reason. |
| The sign-in took too long. | It was begun in another browser, or at an address other than the public one. | `--public-url` is the address people open. |
