-- The openDCIMs that things are taken in from. PostgreSQL and MySQL have the same in files of the
-- same number.

-- An openDCIM: its address, and how it is signed in to. auth key sends the user and the API key that
-- openDCIM gives each user, as it asks when it signs people in itself (LDAP, AD, SAML, OIDC); basic
-- sends the user name and password to the web server in front of it, as with openDCIM's default.
-- weights is the unit openDCIM's weights are in, a setting of openDCIM that its API does not show.
-- imported_at is when what it had was last taken in.
CREATE TABLE opendcims (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  name         TEXT    NOT NULL COLLATE NOCASE UNIQUE,
  url          TEXT    NOT NULL,
  auth         TEXT    NOT NULL DEFAULT 'basic' CHECK (auth IN ('key', 'basic')),
  username     TEXT    NOT NULL,
  ca           TEXT    NOT NULL DEFAULT '',
  insecure_tls INTEGER NOT NULL DEFAULT 0 CHECK (insecure_tls IN (0, 1)),
  weights      TEXT    NOT NULL DEFAULT 'lb' CHECK (weights IN ('lb', 'kg')),
  description  TEXT    NOT NULL DEFAULT '',
  has_secret   INTEGER NOT NULL DEFAULT 0 CHECK (has_secret IN (0, 1)),
  imported_at  INTEGER,
  version      INTEGER NOT NULL DEFAULT 1,
  created_at   INTEGER NOT NULL,
  updated_at   INTEGER NOT NULL
) STRICT;

-- The API key or password of an openDCIM, sealed with its id bound in.
CREATE TABLE opendcim_secrets (
  opendcim_id INTEGER PRIMARY KEY REFERENCES opendcims (id) ON DELETE CASCADE,
  sealed      BLOB    NOT NULL
) STRICT;
