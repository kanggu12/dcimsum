-- Devices of more makers over SNMP: units that watch the room, and devices that a person describes.

-- One kind of device more: a unit that watches the room (temperature, humidity, water, smoke, doors). SQLite
-- has no statement that changes a CHECK. The text of the table is changed in place, as its documentation has
-- it for a constraint, which leaves every column that the table has by now as it is. RESET reads the schema
-- again, and the statements below tell every other connection of it.
PRAGMA writable_schema = ON;
UPDATE sqlite_schema SET sql = replace(sql, '''cooling'', ''other''', '''cooling'', ''sensor'', ''other''') WHERE type = 'table' AND name = 'devices';
PRAGMA writable_schema = RESET;

-- Which sensor of its device a room object of the kind sensor stands for, by the name the device has for it
-- (the column probe of the fact env.sensors); empty is the device as a whole.
ALTER TABLE room_objects ADD COLUMN probe TEXT NOT NULL DEFAULT '';

-- How to read a device that no list of a maker here fits: what each of its objects is. object_id is what
-- sysObjectID begins with for the devices it is for, and empty when they are picked by hand alone. entries is a
-- list of model.SNMPEntry.
CREATE TABLE snmp_definitions (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  name        TEXT    NOT NULL COLLATE NOCASE UNIQUE,
  object_id   TEXT    NOT NULL DEFAULT '',
  description TEXT    NOT NULL DEFAULT '',
  entries     TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(entries) AND json_type(entries) = 'array'),
  version     INTEGER NOT NULL DEFAULT 1,
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL
) STRICT;

-- The devices picked by hand. A device has one definition at most this way, which goes before those that fit
-- it by their object_id.
CREATE TABLE snmp_definition_devices (
  device_id     INTEGER PRIMARY KEY REFERENCES devices (id) ON DELETE CASCADE,
  definition_id INTEGER NOT NULL REFERENCES snmp_definitions (id) ON DELETE CASCADE
) STRICT;
CREATE INDEX snmp_definition_devices_definition ON snmp_definition_devices (definition_id);

-- The phases and breakers of a PDU and the sensors in it were issues of the kind sensor, and have kinds of their
-- own now: a channel that tells of that kind, or leaves it out, does the same with them.
UPDATE alert_channels SET codes = json_insert(codes, '$[#]', 'snmp.bank_over', '$[#]', 'snmp.smoke') WHERE codes LIKE '%"sensor"%';
UPDATE alert_channels SET match_except = json_set(match_except, '$.codes', json_insert(json_extract(match_except, '$.codes'), '$[#]', 'snmp.bank_over', '$[#]', 'snmp.smoke'))
  WHERE json_extract(match_except, '$.codes') LIKE '%"sensor"%';
-- The others are new. As in 0011, a channel that told of every kind does not begin to tell of them by itself.
UPDATE alert_channels SET match_except = json_set(match_except, '$.codes', json_insert(coalesce(json_extract(match_except, '$.codes'), '[]'), '$[#]', 'snmp.battery_replace', '$[#]', 'snmp.self_test'))
  WHERE codes = '[]' AND code_groups = '[]';
