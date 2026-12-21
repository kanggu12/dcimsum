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

-- Two kinds of device more: a UPS and a cooling unit, which are read over SNMP and stand on the
-- plan of their room. SQLite changes a CHECK only by making the table again, so devices_new is made
-- as 0001 and 0002 made devices, with the two kinds; the rows
-- go over with their ids, and it takes the name. The tables that point at devices point at the
-- name and so at the new table: the migration runs with the foreign keys off and checks them all
-- after.
CREATE TABLE devices_new (
  id                    INTEGER PRIMARY KEY AUTOINCREMENT,
  name                  TEXT    NOT NULL COLLATE NOCASE UNIQUE,
  kind                  TEXT    NOT NULL CHECK (kind IN ('server', 'switch', 'storage', 'pdu', 'patch_panel', 'ups', 'cooling', 'other')),
  role_id               INTEGER REFERENCES device_roles (id) ON DELETE RESTRICT,
  status                TEXT    NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'planned', 'staged', 'offline', 'decommissioning', 'failed')),
  -- Where it is mounted. position_u is the lowest unit it takes, as NetBox counts.
  rack_id               INTEGER REFERENCES racks (id) ON DELETE RESTRICT,
  position_u            INTEGER CHECK (position_u IS NULL OR position_u BETWEEN 1 AND 100),
  height_u              INTEGER NOT NULL DEFAULT 1 CHECK (height_u BETWEEN 0 AND 100),
  face                  TEXT    NOT NULL DEFAULT 'front' CHECK (face IN ('front', 'rear')),
  full_depth            INTEGER NOT NULL DEFAULT 1 CHECK (full_depth IN (0, 1)),
  -- The units can be split across into bays, for the nodes of a chassis and half-width gear:
  -- node 2 of a four-node chassis is bay 2 of 4, and a device as wide as the rack bay 1 of 1.
  bays                  INTEGER NOT NULL DEFAULT 1 CHECK (bays BETWEEN 1 AND 24),
  bay                   INTEGER NOT NULL DEFAULT 1 CHECK (bay BETWEEN 1 AND 24),
  -- How to reach it: the first address cannot be found out by collection, so a person gives it.
  host_ip               TEXT,
  ssh_port              INTEGER NOT NULL DEFAULT 22 CHECK (ssh_port BETWEEN 1 AND 65535),
  access_path_id        INTEGER REFERENCES access_paths (id) ON DELETE RESTRICT,
  bmc_address           TEXT,
  bmc_protocol          TEXT    NOT NULL DEFAULT 'auto' CHECK (bmc_protocol IN ('auto', 'redfish', 'ipmi', 'none')),
  -- How a BMC's HTTPS certificate is trusted: the first one seen is kept (pin), the system's
  -- authorities check it (verify), or it is not checked at all (insecure, said per device).
  bmc_tls               TEXT    NOT NULL DEFAULT 'pin' CHECK (bmc_tls IN ('pin', 'verify', 'insecure')),
  bmc_access_path_id    INTEGER REFERENCES access_paths (id) ON DELETE RESTRICT,
  -- Switches and PDUs are read over SNMP, at host_ip when no other address is given. SNMP goes
  -- over UDP, which no SSH host passes on, so there is no path to choose for it.
  snmp_enabled          INTEGER NOT NULL DEFAULT 0 CHECK (snmp_enabled IN (0, 1)),
  snmp_address          TEXT,
  -- Whoever chooses where a device is reached gets what collection sends there, the secrets of
  -- the credentials included. A change to the columns above made by someone who is not an
  -- admin is marked here, with who made it, and collection sends nothing to the device until
  -- an admin confirms the change.
  reach_unconfirmed     INTEGER NOT NULL DEFAULT 0 CHECK (reach_unconfirmed IN (0, 1)),
  reach_changed_by      TEXT    NOT NULL DEFAULT '',
  -- What a person (or an import) says the device is. Collection keeps its own values in facts,
  -- and the two are compared, never merged.
  recorded_hostname     TEXT    NOT NULL DEFAULT '',
  recorded_manufacturer TEXT    NOT NULL DEFAULT '',
  recorded_model        TEXT    NOT NULL DEFAULT '',
  recorded_serial       TEXT    NOT NULL DEFAULT '',
  asset_tag             TEXT    NOT NULL DEFAULT '',
  description           TEXT    NOT NULL DEFAULT '',
  tags                  TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(tags) AND json_type(tags) = 'array'),
  collect_enabled       INTEGER NOT NULL DEFAULT 1 CHECK (collect_enabled IN (0, 1)),
  collect_interval_min  INTEGER CHECK (collect_interval_min IS NULL OR collect_interval_min >= 5),
  -- What is on a PDU's label: what it can give, and how many sockets it has.
  pdu_volts             INTEGER CHECK (pdu_volts IS NULL OR pdu_volts BETWEEN 1 AND 1000),
  pdu_amps              INTEGER CHECK (pdu_amps IS NULL OR pdu_amps BETWEEN 1 AND 1000),
  pdu_phases            INTEGER NOT NULL DEFAULT 1 CHECK (pdu_phases IN (1, 3)),
  pdu_outlets           INTEGER CHECK (pdu_outlets IS NULL OR pdu_outlets BETWEEN 1 AND 200),
  version               INTEGER NOT NULL DEFAULT 1,
  created_at            INTEGER NOT NULL,
  updated_at            INTEGER NOT NULL,
  weight_kg             REAL    CHECK (weight_kg IS NULL OR weight_kg > 0),
  -- A mounted device has a unit, and a unit means nothing without a rack.
  CHECK ((rack_id IS NULL AND position_u IS NULL) OR rack_id IS NOT NULL),
  CHECK (bay <= bays)
) STRICT;
INSERT INTO devices_new (id, name, kind, role_id, status, rack_id, position_u, height_u, face, full_depth, bays, bay, host_ip, ssh_port, access_path_id, bmc_address, bmc_protocol, bmc_tls, bmc_access_path_id, snmp_enabled, snmp_address, reach_unconfirmed, reach_changed_by, recorded_hostname, recorded_manufacturer, recorded_model, recorded_serial, asset_tag, description, tags, collect_enabled, collect_interval_min, pdu_volts, pdu_amps, pdu_phases, pdu_outlets, version, created_at, updated_at, weight_kg)
  SELECT id, name, kind, role_id, status, rack_id, position_u, height_u, face, full_depth, bays, bay, host_ip, ssh_port, access_path_id, bmc_address, bmc_protocol, bmc_tls, bmc_access_path_id, snmp_enabled, snmp_address, reach_unconfirmed, reach_changed_by, recorded_hostname, recorded_manufacturer, recorded_model, recorded_serial, asset_tag, description, tags, collect_enabled, collect_interval_min, pdu_volts, pdu_amps, pdu_phases, pdu_outlets, version, created_at, updated_at, weight_kg FROM devices;
-- The next id stays where it was, also past devices deleted from the top of the list, so that an
-- id is never given twice.
DELETE FROM sqlite_sequence WHERE name = 'devices_new';
INSERT INTO sqlite_sequence (name, seq) SELECT 'devices_new', seq FROM sqlite_sequence WHERE name = 'devices';
DROP TABLE devices;
ALTER TABLE devices_new RENAME TO devices;
CREATE UNIQUE INDEX devices_host_ip ON devices (host_ip, ifnull(access_path_id, 0)) WHERE host_ip IS NOT NULL;
CREATE UNIQUE INDEX devices_bmc_address ON devices (bmc_address, ifnull(bmc_access_path_id, 0)) WHERE bmc_address IS NOT NULL;
CREATE INDEX devices_snmp_address ON devices (snmp_address) WHERE snmp_address IS NOT NULL;
CREATE INDEX devices_rack ON devices (rack_id);
CREATE INDEX devices_role ON devices (role_id);

-- The device that a cooling unit or a UPS drawn on the plan is, whose readings are then shown
-- there. A room object of another kind has none; the store holds that.
ALTER TABLE room_objects ADD COLUMN device_id INTEGER REFERENCES devices (id) ON DELETE SET NULL;
CREATE INDEX room_objects_device ON room_objects (device_id) WHERE device_id IS NOT NULL;
