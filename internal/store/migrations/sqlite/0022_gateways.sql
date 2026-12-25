-- Gateways: programs that run in another network and connect outwards to dcimsum, which then reaches the devices
-- there from where they stand.

-- What there is of a gateway, and how it was when it was last heard of. The server that leads has the connection and
-- writes the second part, so that every server can tell it.
--   keep_reading  while the line to it is cut it goes on reading over SSH and Redfish too, for which it holds the
--                 secrets of the devices behind it in its memory. SNMP and IPMI it goes on with in any case.
--   token_prefix  finds the row of a token, and token_hash is of the rest of it. Both are empty until one was made.
--   linked_at     since when it is connected, null while it is not; seen_at is when it was last heard of, and lost_at
--                 and lost_why when and how the last connection ended.
--   address, host, program and networks are where it connected from, what its machine is called, its version, and the
--                 networks it goes to, as it says them.
--   programs      each of those that are connected with the token, the one that connections go through first.
--   addresses     where it has connected from since the token was made, the last ones, and new_from_at when one came to
--                 those that there were: whoever has the token may connect from anywhere.
--   links         how many programs are connected with the token, and connections how many connections they hold open.
--   reads_not     why the readings over SNMP and IPMI are not made there, empty when they are.
--   waiting       how many readings it made while it was cut off that it still has to hand over, the first of them of
--                 waiting_from. handed_over is how many it did since the last cut, the last of them at handed_at.
CREATE TABLE gateways (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  name         TEXT    NOT NULL COLLATE NOCASE UNIQUE,
  description  TEXT    NOT NULL DEFAULT '',
  keep_reading INTEGER NOT NULL DEFAULT 0 CHECK (keep_reading IN (0, 1)),
  token_prefix TEXT    UNIQUE,
  token_hash   TEXT    NOT NULL DEFAULT '',
  token_at     INTEGER,
  linked_at    INTEGER,
  seen_at      INTEGER,
  lost_at      INTEGER,
  lost_why     TEXT    NOT NULL DEFAULT '' CHECK (lost_why IN ('', 'closed', 'silent', 'broken', 'server', 'token')),
  address      TEXT    NOT NULL DEFAULT '',
  host         TEXT    NOT NULL DEFAULT '',
  program      TEXT    NOT NULL DEFAULT '',
  networks     TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(networks) AND json_type(networks) = 'array'),
  programs     TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(programs) AND json_type(programs) = 'array'),
  addresses    TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(addresses) AND json_type(addresses) = 'array'),
  new_from_at  INTEGER,
  links        INTEGER NOT NULL DEFAULT 0,
  connections  INTEGER NOT NULL DEFAULT 0,
  reads_not    TEXT    NOT NULL DEFAULT '',
  waiting      INTEGER NOT NULL DEFAULT 0,
  waiting_from INTEGER,
  handed_over  INTEGER NOT NULL DEFAULT 0,
  handed_at    INTEGER,
  version      INTEGER NOT NULL DEFAULT 1,
  created_at   INTEGER NOT NULL,
  updated_at   INTEGER NOT NULL
) STRICT;

-- An access path may begin at a gateway, and then needs no host to go through.
ALTER TABLE access_paths ADD COLUMN gateway_id INTEGER REFERENCES gateways (id) ON DELETE RESTRICT;
CREATE INDEX access_paths_gateway ON access_paths (gateway_id) WHERE gateway_id IS NOT NULL;

-- Which of the readings that a gateway kept are stored already: of each device and way the number of the last one, in the
-- log that is named by stream. It is written with the reading, so that one that comes twice, as when the line broke before
-- the gateway heard that it had arrived, is stored once. at is when, by which rows are let go once the gateway has no
-- reading of that time any more.
CREATE TABLE gateway_taken (
  stream    TEXT    NOT NULL,
  device_id INTEGER NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  source    TEXT    NOT NULL CHECK (source IN ('ssh', 'bmc', 'snmp')),
  upto      INTEGER NOT NULL,
  at        INTEGER NOT NULL,
  PRIMARY KEY (stream, device_id, source)
) WITHOUT ROWID, STRICT;
CREATE INDEX gateway_taken_device ON gateway_taken (device_id);

-- 1 for a reading that a gateway made while it was cut off, and that came later.
ALTER TABLE runs ADD COLUMN late INTEGER NOT NULL DEFAULT 0 CHECK (late IN (0, 1));

-- What the page of all BMCs shows of each in words (bmcFacts in monitoring.go, the same keys in the same order, which is
-- what lets SQLite use this).
CREATE INDEX facts_bmc ON facts (device_id, key, value)
  WHERE key IN ('bmc.power_state', 'bmc.health', 'bmc.system.model', 'bmc.firmware', 'bmc.bios.version', 'bmc.clock_offset_seconds');
