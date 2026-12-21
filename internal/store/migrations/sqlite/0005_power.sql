-- Where the power of the PDUs comes from. PostgreSQL and MySQL have the same in files of the same
-- number.
--
-- The chain is kept as short as the questions it answers: which devices go dark, or are left on one
-- way, when a source, a panel, a circuit or a PDU fails, and what the rest then carries. A source
-- feeds panels, a panel has circuits, a circuit feeds PDUs, and the power cables recorded already go
-- from a PDU's outlets to the devices. What feeds a source (the utility feed behind a UPS) is left
-- out: the sources are where the two ways of a room part.

-- A UPS or a feed from the utility, by the name it has on the drawings (UPS-A). side is the word
-- the room uses for the two ways power comes (A, B), shown beside it; which devices have two ways is
-- worked out from the sources themselves and not from this word. rated_w is what it can give, in
-- watts, null while nobody has said. device_id is the UPS as a device, when it is one that is read,
-- whose state and minutes left are then shown with the source.
CREATE TABLE power_sources (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  name        TEXT    NOT NULL COLLATE NOCASE UNIQUE,
  kind        TEXT    NOT NULL DEFAULT 'ups' CHECK (kind IN ('ups', 'utility')),
  side        TEXT    NOT NULL DEFAULT '',
  rated_w     INTEGER CHECK (rated_w IS NULL OR rated_w > 0),
  device_id   INTEGER REFERENCES devices (id) ON DELETE SET NULL,
  description TEXT    NOT NULL DEFAULT '',
  version     INTEGER NOT NULL DEFAULT 1,
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL
) STRICT;
CREATE INDEX power_sources_device ON power_sources (device_id) WHERE device_id IS NOT NULL;

-- A distribution panel, in the room it hangs in, which may be another room than that of the racks
-- it feeds. source_id is what feeds it, null while that is not recorded. volts, amps and phases are
-- what its main breaker allows, when known.
CREATE TABLE power_panels (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  room_id     INTEGER NOT NULL REFERENCES rooms (id) ON DELETE RESTRICT,
  source_id   INTEGER REFERENCES power_sources (id) ON DELETE SET NULL,
  name        TEXT    NOT NULL COLLATE NOCASE,
  volts       INTEGER CHECK (volts IS NULL OR volts BETWEEN 1 AND 1000),
  amps        INTEGER CHECK (amps IS NULL OR amps BETWEEN 1 AND 10000),
  phases      INTEGER NOT NULL DEFAULT 3 CHECK (phases IN (1, 3)),
  description TEXT    NOT NULL DEFAULT '',
  version     INTEGER NOT NULL DEFAULT 1,
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL,
  UNIQUE (room_id, name)
) STRICT;
CREATE INDEX power_panels_source ON power_panels (source_id) WHERE source_id IS NOT NULL;

-- A circuit of a panel, by the name on its label, with the number of its breaker (or numbers, for
-- one of three poles) and what the breaker allows. Power in watts is volts times amps, times the
-- square root of 3 with three phases, whose volts are between two of them, as for a PDU.
CREATE TABLE power_circuits (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  panel_id    INTEGER NOT NULL REFERENCES power_panels (id) ON DELETE CASCADE,
  name        TEXT    NOT NULL COLLATE NOCASE,
  breaker     TEXT    NOT NULL DEFAULT '',
  volts       INTEGER NOT NULL CHECK (volts BETWEEN 1 AND 1000),
  amps        INTEGER NOT NULL CHECK (amps BETWEEN 1 AND 1000),
  phases      INTEGER NOT NULL DEFAULT 1 CHECK (phases IN (1, 3)),
  description TEXT    NOT NULL DEFAULT '',
  version     INTEGER NOT NULL DEFAULT 1,
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL,
  UNIQUE (panel_id, name)
) STRICT;

-- Which circuit each PDU is plugged into. A table of its own, and no column of devices: a source
-- names a device too, and the copy of a database puts a table after those it points at.
CREATE TABLE pdu_circuits (
  device_id  INTEGER PRIMARY KEY REFERENCES devices (id) ON DELETE CASCADE,
  circuit_id INTEGER NOT NULL REFERENCES power_circuits (id) ON DELETE CASCADE
) STRICT;
CREATE INDEX pdu_circuits_circuit ON pdu_circuits (circuit_id);
