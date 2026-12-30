# Sign-in with Keycloak, Entra ID, SAML, Active Directory and LDAP

People sign in to dcimsum with the account they have already: at an OpenID Connect provider such as Keycloak, Entra ID
(formerly Azure AD), Okta or Google, at a SAML 2.0 provider such as Okta, AD FS, Shibboleth or SimpleSAMLphp, or with
their name and password in Active Directory, OpenLDAP or FreeIPA. Their groups there decide whether they are a viewer,
an operator or an admin here.

Admins set this up on the page **Users**, under **Identity providers**. There can be several at once, beside the
accounts dcimsum keeps itself.

The tests sign in against a real Keycloak, with OpenID Connect and with SAML, a real SimpleSAMLphp, a Samba domain with
Active Directory's schema, and OpenLDAP. The steps for Entra ID, Google, Okta, AD FS and Shibboleth follow their
makers' documentation and were not run against them.

- [What happens at a sign-in](#what-happens-at-a-sign-in)
- [Roles by group](#roles-by-group)
- [OpenID Connect](#openid-connect): [Keycloak](#keycloak), [Entra ID](#entra-id), [Google](#google)
- [SAML 2.0](#saml-20): [the attributes](#the-attributes), [Keycloak](#keycloak-with-saml), [Entra
  ID](#entra-id-with-saml), [Okta](#okta), [AD FS](#ad-fs), [Shibboleth and
  SimpleSAMLphp](#shibboleth-and-simplesamlphp), [what is checked](#what-is-checked), [certificates that
  change](#certificates-that-change)
- [Directories](#directories): [Active Directory](#active-directory), [OpenLDAP and FreeIPA](#openldap-and-freeipa)
- [Certificates](#certificates)
- [Accounts, sessions and tokens](#accounts-sessions-and-tokens)
- [When a sign-in is refused](#when-a-sign-in-is-refused)

## What happens at a sign-in

| | OpenID Connect | SAML 2.0 | Directory (LDAP) |
|---|---|---|---|
| On the sign-in page | a button with the provider's name | the same | the same two fields as everyone |
| Where the password is typed | at the provider, with its second factor if it has one | the same | at dcimsum, which asks the directory and does not keep it; [a code](#two-step-sign-in) can be asked for beside it |
| How the person is found | by the subject in the ID token | by the NameID in the assertion | by a lookup, then a bind with the password |
| How they are known later | by that subject, also after a new name | by that NameID; by their user name where the provider makes up another one each time | by the entry's unique ID, also after a new name |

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

### Groups that see some places

A provider also has a list of groups whose people see a part of the installation. Each has a role for the racks and
devices of their teams, and the sites and server rooms they see, in each as a viewer or an operator:

| Group | With what is of their teams | Places |
|---|---|---|
| `seoul-ops` | Operator | the site Seoul as an operator |
| `lab-guests` | Viewer | the room Lab of the site Busan as a viewer |
| `ml-platform` | Operator | none: they see what is of their teams alone |

Somebody in several of them has all their places. A group of the first table counts for every place, and so does a role
for everyone else: whoever has one sees everything, and the places of the second table add to it, as for a viewer of
everything who is an operator in Seoul. A change of the places asks the people of the provider to sign in again, as
every change of a provider does, and their API tokens have the new places at once.

A team takes its people from a group in the same way, on the page **Teams**: whoever is in the group sees the racks and
devices of the team. [Teams and places](features.md#teams-and-places) says what that comes to. Of the way that leads to
a device through jump hosts they see the name; the address of a jump host stands in the check of a connection, and in
why a console did not open.

In a directory a group is written by its own name or by its whole DN. Keycloak's groups are written with or without the
slash in front. With SAML a group is written as the provider sends it, which a [try](#saml-20) shows.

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

## SAML 2.0

For an organization whose identity provider has no OpenID Connect, or whose security team hands out SAML. The people,
their roles and their sessions are the same with either.

dcimsum has to know the address people open it at: the server is started with
[`--public-url`](running.md#settings).

1. Open **Users**, **Identity providers**, **Add provider**, and choose **SAML 2.0**.
2. Register dcimsum at the provider with the **Metadata of dcimsum**: the address shown there, or the file from the
   button beside it. `dcimsum providers metadata --out dcimsum.xml` writes the same file.
3. Put the address of the provider's own metadata into **Metadata of the provider** and press **Read**, or choose its
   file. The form then shows its entity ID, its sign-in URL, and each certificate with its end and its fingerprint.
4. Write down the groups for the roles. With **People can sign in with it** off, nobody else notices the provider yet.
   Save.
5. Press **Try a sign-in**, in the note that says it was added or beside the provider in the list. You sign in there and
   come back to a list of all that the provider sent, with the user name, the groups and the role that follow, or with
   the reason why it would be refused. Nobody is signed in by it. Change the attributes or the groups beside it and
   save, and the same answer is read again with them, for half an hour.
6. Turn **People can sign in with it** on.

A provider without metadata is set up with three values under **Advanced**: its **Entity ID**, its **Sign-in URL** (for
the binding HTTP-Redirect) and its **Signing certificates**.

For a provider that asks for dcimsum's values one by one, and for what they are called there:

| In dcimsum | Keycloak | Entra ID | Okta | AD FS |
|---|---|---|---|---|
| Metadata of dcimsum, `https://dcim.example.com/api/v1/auth/saml/metadata`, which is its entity ID | Client ID | Identifier (Entity ID) | Audience URI (SP Entity ID) | Relying party trust identifier |
| ACS URL, `https://dcim.example.com/api/v1/auth/saml/acs` | Assertion Consumer Service POST Binding URL | Reply URL (Assertion Consumer Service URL) | Single sign-on URL | SAML assertion consumer endpoint |
| Metadata of the provider | SAML 2.0 Identity Provider Metadata | App Federation Metadata Url | Metadata URL | `https://sts.example.com/FederationMetadata/2007-06/FederationMetadata.xml` |
| Attributes | Mappers | Attributes & Claims | Attribute Statements | Claim issuance policy |

### The attributes

**User name**, **Display name**, **Email** and **Groups** can stay empty: dcimsum knows the provider by its addresses
and looks for the names it usually sends, which stand in the empty fields. A name that is typed in is the only one
looked for. It is the attribute's `Name`, not its `FriendlyName`, and `NameID` stands for the identifier of the person
itself.

| Provider | User name | Display name | Email | Groups |
|---|---|---|---|---|
| Keycloak, Okta | `NameID` | `displayName` | `email` | `groups` |
| Entra ID | `http://schemas.xmlsoap.org/ws/2005/05/identity/claims/name` | `http://schemas.microsoft.com/identity/claims/displayname` | `http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress` | `http://schemas.microsoft.com/ws/2008/06/identity/claims/groups` |
| AD FS | `http://schemas.xmlsoap.org/ws/2005/05/identity/claims/upn` | `http://schemas.xmlsoap.org/ws/2005/05/identity/claims/name` | `http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress` | `http://schemas.xmlsoap.org/claims/Group` |
| Shibboleth | `urn:oid:0.9.2342.19200300.100.1.1` (uid) | `urn:oid:2.16.840.1.113730.3.1.241` (displayName) | `urn:oid:0.9.2342.19200300.100.1.3` (mail) | `urn:oid:1.3.6.1.4.1.5923.1.5.1.1` (isMemberOf) |
| SimpleSAMLphp | `uid` | `displayName` | `mail` | `groups` |
| Any other | `username` | `displayName` | `email` | `groups` |

Where that one is not there, the usual names of the others are tried, a display name is put together from a given name
and a surname, and someone without a user name has their mail address as one.

A person is the same user here as long as their NameID stays the same, also under a new name. A provider that sends the
user name or the mail address as the NameID makes another user of someone whose name changes; a NameID in the format
`persistent` does not. One in the format `transient` is another one each time, so those people are known by their user
name.

### Keycloak with SAML

1. In the realm, open **Clients**, **Import client**, choose dcimsum's metadata file under **Browse** and save.
2. On the tab **Client scopes**, open the scope of the client that ends in `-dedicated`. **Add predefined mapper** has
   `X500 email`, `X500 givenName` and `X500 surname`.
3. There too, **Add mapper**, **By configuration**, **Group list**, with the group attribute name `groups`.
4. The realm's metadata is under **Realm settings**, **Endpoints**, and is at
   `https://sso.example.com/realms/main/protocol/saml/descriptor`.

The import turns on that Keycloak checks dcimsum's signature and encrypts the assertion. The user name is the NameID as
the client is imported. The mapper sends whole paths, as `/infra/dcim-admins`, unless **Full group path** is off.

### Entra ID with SAML

1. In the Entra admin center, under **Enterprise apps**, **New application**, press **Create your own application**, one
   that is not in the gallery, and open **Single sign-on**, **SAML**.
2. Edit **Basic SAML Configuration**: the entity ID and the reply URL from the table above.
3. Under **Attributes & Claims**, **Add a group claim**, and choose which groups are sent.
4. Copy the **App Federation Metadata Url** from **SAML Certificates** into dcimsum.
5. Assign the people or groups to the application.

A group is sent as its object ID. For a person who is in more than 150 groups Entra ID leaves the groups out; **Groups
assigned to the application** keeps the list short.

### Okta

1. In the Admin Console, open **Applications**, **Create App Integration**, and choose **SAML 2.0**.
2. Give it the single sign-on URL and the audience URI from the table above.
3. Under **Attribute Statements**, add `displayName` with the value `user.displayName` and `email` with `user.email`.
4. Under **Group Attribute Statements**, add `groups` with a filter for the groups that count, as **Starts with**
   `dcim-`.
5. On the tab **Sign On**, copy the **Metadata URL** under **Metadata details** into dcimsum.
6. Assign the people or groups to the application.

### AD FS

1. In AD FS Management, add a relying party trust that is **Claims aware**, and import its data from the address of
   dcimsum's metadata, or from the file.
2. Open **Edit Claim Issuance Policy** and add a rule **Send LDAP Attributes as Claims** from Active Directory:

   | LDAP attribute | Outgoing claim type |
   |---|---|
   | User-Principal-Name | UPN |
   | Display-Name | Name |
   | E-Mail-Addresses | E-Mail Address |
   | Token-Groups - Unqualified Names | Group |

3. Add a rule **Transform an Incoming Claim** from UPN to **Name ID**, so that each person has one.
4. AD FS encrypts what it sends when it has a certificate for that, as it has from the metadata. An assertion encrypted
   with AES-CBC is taken in a signed answer only, which PowerShell on the AD FS server turns on:
   `Set-AdfsRelyingPartyTrust -TargetName dcimsum -SamlResponseSignature MessageAndAssertion`. To send it without
   encryption: `Set-AdfsRelyingPartyTrust -TargetName dcimsum -EncryptClaims $false`.

### Shibboleth and SimpleSAMLphp

Both take dcimsum's metadata as a file. Shibboleth has to be told to release the attributes to dcimsum's entity ID.

SimpleSAMLphp turns the file into an entry for `metadata/saml20-sp-remote.php` on its page **XML to SimpleSAMLphp
metadata converter**, and works with it as it is. With `'assertion.encryption' => true` added there, what it sends is
encrypted, and the answer around it has to stay signed (`saml20.sign.response`, which it is by itself). Its own metadata
is at `https://sso.example.com/simplesaml/module.php/saml/idp/metadata`.

### What is checked

An answer signs someone in when all of this holds. **Try a sign-in** and the server's log say which part did not.

- The answer or the assertion in it is signed with a certificate of the provider that has not ended, with SHA-256 or
  better. What is read comes out of the signed part alone.
- It is from this provider, for dcimsum's entity ID, and sent to its ACS URL.
- It was made within the last five minutes and is in its time. The clocks may be two minutes apart.
- It answers a request that the same browser took from dcimsum to the provider, and dcimsum signs those.
- Its assertion was not used before, on any server of the installation.
- It has one assertion, and no document type or entities in its XML.

An assertion can be encrypted with RSA-OAEP and AES-GCM. AES-CBC, which can be tampered with, is taken only where the
answer around it is signed.

**People can start at the provider**, under **Advanced**, also takes sign-ins that begin on the provider's page of
applications. Nobody asked for those, so they are taken from any browser that brings them.

Signing out ends the session in dcimsum and leaves the one at the provider: there is no single logout.

### Certificates that change

- **The provider's.** Metadata at an `https://` address is read again every day, and also when an answer is signed with
  a certificate that is not known yet, so a provider can change its certificate at any time. What it lists then takes
  the place of what was there. Metadata from a file, or from an `http://` address, is read again only when an admin does
  it. The list of providers says when the last certificate of one ends within 30 days, as does `dcimsum providers list`.
- **dcimsum's.** It is made when it is first needed and is good for ten years. To change it, open **Advanced** in any
  SAML provider and press **Make the next one**: the metadata then has both. Give it to every provider again, and delete
  the one in use, after which dcimsum signs with the next.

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

## Two-step sign-in

Whoever types their password at dcimsum, with an account of its own or of a directory, can add a code from an
authenticator app on their phone. Any app that makes six-digit codes every 30 seconds does (TOTP, RFC 6238). Someone
who signs in with OpenID Connect or SAML has the second step of that provider.

- **On your account page**, **Turn on** shows a QR code for the app. The first code from it turns the second step on
  and shows ten recovery codes, each of which signs in once without the phone. Other sessions of yours end.
- **On the command line**, `dcimsum second-step on` does the same with the QR code in the terminal, `dcimsum second-step
  codes` makes new recovery codes and `dcimsum second-step off` turns it off. `dcimsum login` asks for the code.
- **For everybody**: the setting **Two-step sign-in** on the page **Settings**, under **Sign-in**, asks it of admins or
  of everyone, and says how many users have one. Whoever has none sets it up at their next sign-in, or at once when they
  are signed in.
- **With the phone and the recovery codes gone**, an admin resets it on the page **Users**. Where no admin can sign in,
  a command on the server does, with the server running or not:

  ```sh
  sudo -u dcimsum /usr/local/bin/dcimsum admin reset-second-step ann --data /var/lib/dcimsum
  ```

- **API tokens** go on working without a code: a program has no phone. They cannot change the second step.

A code works once. After two wrong ones the next try has to wait, each time twice as long, up to 15 minutes. The key of
each user is sealed like a stored credential, and of the recovery codes only hashes are kept. A phone whose clock is off
by more than 30 seconds makes codes that are refused; the first code tells.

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
  https://dcim.example.com`. Someone who signs in with OpenID Connect or SAML makes a token on the page **Account** and
  sets it as `DCIMSUM_TOKEN`, with the address as `DCIMSUM_SERVER`.
- **Deleting a provider** deletes the users who sign in with it, with their tokens. The audit log keeps their names.

The same settings are in the [API](../api/openapi.json) under `/api/v1/identity-providers`, and what SAML has besides
under `/api/v1/saml`. Who can sign in is changed from a signed-in page alone, and not with an API token;
`dcimsum providers list` and `dcimsum providers show NAME` show it on the command line. Client secrets, the password of
the lookup account and dcimsum's own key for SAML are sealed like every stored credential, and neither the API nor an
export gives them back.

## When a sign-in is refused

| The page says | Why | What changes it |
|---|---|---|
| Your account has no access to dcimsum. | None of the person's groups has a role. | **Look up a user** for a directory; the mapper or the groups claim for OpenID Connect; **Try a sign-in** for SAML. |
| Another account already uses your user name. | An account with the same name exists here, dcimsum's own or of another provider. | An admin deletes that account, and the next sign-in makes the new one. |
| The identity provider sent no usable user name. | The claim is missing, or has characters other than letters, digits and `. _ @ -`. | Another **User name claim**, or **User name** attribute for SAML, such as `email`. |
| The identity provider did not answer as expected. | The address, the secret or the certificate; with SAML, one of [these](#what-is-checked). | **Test connection**, or **Try a sign-in** for SAML, and the server's log, which has the reason. |
| The identity provider did not sign you in. | The provider refused: the person is not assigned to dcimsum there, or left its page. | The application at the provider. |
| The sign-in took too long. | It was begun more than ten minutes before, in another browser, or at an address other than the public one. | `--public-url` is the address people open. |
