-- Secrets of credentials that are kept elsewhere, and when a secret was last changed.

-- A HashiCorp Vault or an OpenBao that credentials name a place in. How the last reading went is with it.
CREATE TABLE secret_stores (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  name        TEXT    NOT NULL COLLATE NOCASE UNIQUE,
  url         TEXT    NOT NULL,
  ca          TEXT    NOT NULL DEFAULT '',
  namespace   TEXT    NOT NULL DEFAULT '',
  auth        TEXT    NOT NULL CHECK (auth IN ('token', 'approle')),
  auth_mount  TEXT    NOT NULL DEFAULT '',
  role_id     TEXT    NOT NULL DEFAULT '',
  description TEXT    NOT NULL DEFAULT '',
  has_secret  INTEGER NOT NULL DEFAULT 0 CHECK (has_secret IN (0, 1)),
  asked_at    INTEGER,
  answered_at INTEGER,
  error       TEXT    NOT NULL DEFAULT '',
  detail      TEXT    NOT NULL DEFAULT '',
  version     INTEGER NOT NULL DEFAULT 1,
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL
) STRICT;

-- The token or the secret id that signs in to it, sealed with its id bound in.
CREATE TABLE store_secrets (
  store_id INTEGER PRIMARY KEY REFERENCES secret_stores (id) ON DELETE CASCADE,
  sealed   BLOB    NOT NULL
) STRICT;

-- With store_id a credential's secret is at store_path in that store, and secret is empty. secret_at is
-- when the secret was last changed, here or as the store says; null for one that is older than this.
ALTER TABLE credentials ADD COLUMN store_id INTEGER REFERENCES secret_stores (id) ON DELETE RESTRICT;
ALTER TABLE credentials ADD COLUMN store_path TEXT NOT NULL DEFAULT '';
ALTER TABLE credentials ADD COLUMN store_field TEXT NOT NULL DEFAULT '';
ALTER TABLE credentials ADD COLUMN store_passphrase_field TEXT NOT NULL DEFAULT '';
ALTER TABLE credentials ADD COLUMN secret_at INTEGER;
CREATE INDEX credentials_store ON credentials (store_id);

-- What each kind of data took on each day it was looked at, for how fast it grows.
CREATE TABLE storage_days (
  day       TEXT    NOT NULL,
  kind      TEXT    NOT NULL,
  bytes     INTEGER NOT NULL,
  row_count INTEGER NOT NULL,
  PRIMARY KEY (day, kind)
) WITHOUT ROWID, STRICT;
-- What a rack, a room or everything drew in an hour and the warmest air that went into its devices, added
-- up from sample_hours once the hour is over: a graph of half a year of 20,000 devices would read every
-- one of their hours. kind says what place_id is of, which is 0 for everything. A place keeps what was
-- read in it when a device leaves it, and what is left of one that is gone goes with the old hours.
CREATE TABLE place_hours (
  kind     TEXT    NOT NULL CHECK (kind IN ('all', 'room', 'rack')),
  place_id INTEGER NOT NULL,
  hour     INTEGER NOT NULL,
  -- The average power, and the highest it was at once as read every few minutes; null where nothing
  -- was read, and the highest where only the hours were left to add up.
  watts    REAL,
  peak     REAL,
  -- How many devices said what they draw, and of how many racks it is what their PDUs measured.
  devices  INTEGER NOT NULL DEFAULT 0,
  metered  INTEGER NOT NULL DEFAULT 0,
  inlet    REAL,
  PRIMARY KEY (kind, place_id, hour)
) WITHOUT ROWID, STRICT;

-- The faults that began in a time, for the count of them by the hour.
CREATE INDEX issues_opened ON issues (opened_at);
