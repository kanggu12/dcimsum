-- Several servers of dcimsum on one database. An SQLite file has one server, which keeps nothing in
-- these; they are here so that every kind of database has the same tables. PostgreSQL and MySQL have
-- them in files of the same number.

-- A server that is at work on this database. id is made anew at each start; address is where the
-- other servers reach it, and certificate the fingerprint of the one it shows there, empty for plain
-- HTTP. seen_at is written every few seconds, by the clock of the database as every time in these
-- tables is, and one that has not written it for a while is gone. session is how the database knows
-- its connection that writes, so that the others can end that of one that is gone. alone is a
-- command that no server may work beside, as one that puts a backup back, and collects is 0 for a
-- server that was told to collect nothing, which leads only where no other is there.
CREATE TABLE servers (
  id          TEXT    PRIMARY KEY,
  name        TEXT    NOT NULL,
  address     TEXT    NOT NULL,
  certificate TEXT    NOT NULL DEFAULT '',
  version     TEXT    NOT NULL,
  session     TEXT    NOT NULL DEFAULT '',
  alone       INTEGER NOT NULL DEFAULT 0 CHECK (alone IN (0, 1)),
  collects    INTEGER NOT NULL DEFAULT 1 CHECK (collects IN (0, 1)),
  started_at  INTEGER NOT NULL,
  seen_at     INTEGER NOT NULL
) STRICT;

-- Which of them does what only one may do: collect, send alerts, clean up. One row, id 1. It is the
-- server's until ends_at, which it keeps moving on; after that another may take it, and counts term up.
CREATE TABLE leader (
  id      INTEGER PRIMARY KEY CHECK (id = 1),
  server  TEXT    NOT NULL,
  term    INTEGER NOT NULL,
  ends_at INTEGER NOT NULL
) STRICT;

-- What changed on one server, for the pages that are open on the others. Kept for some minutes.
CREATE TABLE events (
  id      INTEGER PRIMARY KEY AUTOINCREMENT,
  server  TEXT    NOT NULL,
  sent_at INTEGER NOT NULL,
  body    TEXT    NOT NULL
) STRICT;
CREATE INDEX events_sent ON events (sent_at);

-- Every table has a key: MySQL's group replication and Percona XtraDB Cluster store nothing in one
-- that has none, and this was the only one.
CREATE TABLE observed_addresses_new (
  id        INTEGER PRIMARY KEY AUTOINCREMENT,
  device_id INTEGER NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  interface TEXT    NOT NULL,
  address   TEXT    NOT NULL DEFAULT '',
  mac       TEXT    NOT NULL DEFAULT '',
  source    TEXT    NOT NULL
) STRICT;
INSERT INTO observed_addresses_new (device_id, interface, address, mac, source)
  SELECT device_id, interface, address, mac, source FROM observed_addresses ORDER BY rowid;
DROP TABLE observed_addresses;
ALTER TABLE observed_addresses_new RENAME TO observed_addresses;
CREATE INDEX observed_addresses_device ON observed_addresses (device_id);
CREATE INDEX observed_addresses_address ON observed_addresses (address);
CREATE INDEX observed_addresses_mac ON observed_addresses (mac);
