-- Sign-in with SAML 2.0.

-- A kind of provider more. SQLite has no statement that changes a CHECK: the text of the table is changed in
-- place, as 0015 does it.
PRAGMA writable_schema = ON;
UPDATE sqlite_schema SET sql = replace(sql, '''oidc'', ''ldap''', '''oidc'', ''saml'', ''ldap''') WHERE type = 'table' AND name = 'identity_providers';
PRAGMA writable_schema = RESET;

-- issuer is the entity ID of a SAML provider, and username_claim and groups_claim name attributes of its
-- assertions. certificates is PEM, one after the other. metadata_at is when metadata_url was last read or
-- tried, and metadata_error why that failed, empty when it did not.
ALTER TABLE identity_providers ADD COLUMN metadata_url TEXT NOT NULL DEFAULT '';
ALTER TABLE identity_providers ADD COLUMN sign_in_url TEXT NOT NULL DEFAULT '';
ALTER TABLE identity_providers ADD COLUMN certificates TEXT NOT NULL DEFAULT '';
ALTER TABLE identity_providers ADD COLUMN name_claim TEXT NOT NULL DEFAULT '';
ALTER TABLE identity_providers ADD COLUMN email_claim TEXT NOT NULL DEFAULT '';
ALTER TABLE identity_providers ADD COLUMN allow_unsolicited INTEGER NOT NULL DEFAULT 0 CHECK (allow_unsolicited IN (0, 1));
ALTER TABLE identity_providers ADD COLUMN metadata_at INTEGER;
ALTER TABLE identity_providers ADD COLUMN metadata_error TEXT NOT NULL DEFAULT '';

-- The keys dcimsum signs its requests with and has assertions encrypted to: the certificate in PEM, which
-- its metadata shows, and the private key, sealed (internal/vault). The oldest signs; a newer one is there
-- while the providers are told of it.
CREATE TABLE saml_keys (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  certificate TEXT    NOT NULL,
  sealed      BLOB    NOT NULL,
  created_at  INTEGER NOT NULL
) STRICT;

-- What providers brought and nobody has fetched yet. A provider has the browser send its answer from a page
-- of its own, and a browser sends no cookie of dcimsum with that; so the answer waits here for a moment,
-- until the same browser asks for it with the cookie it began with. token_hash is of what the browser is
-- given for it. request is the request the answer is to. user_id is the admin who tries a provider out,
-- and empty for a sign-in: for such a try the row is there from its start, with an empty answer.
CREATE TABLE saml_answers (
  token_hash  TEXT    PRIMARY KEY,
  provider_id INTEGER NOT NULL REFERENCES identity_providers (id) ON DELETE CASCADE,
  user_id     INTEGER REFERENCES users (id) ON DELETE CASCADE,
  request     TEXT    NOT NULL DEFAULT '',
  answer      TEXT    NOT NULL DEFAULT '',
  expires_at  INTEGER NOT NULL
) STRICT;

-- The assertions that were taken, by a hash of their ID, until the time they could not be taken any more:
-- each is good once, on whichever server of the installation it arrives.
CREATE TABLE saml_used (
  provider_id INTEGER NOT NULL REFERENCES identity_providers (id) ON DELETE CASCADE,
  assertion   TEXT    NOT NULL,
  expires_at  INTEGER NOT NULL,
  PRIMARY KEY (provider_id, assertion)
) STRICT;
