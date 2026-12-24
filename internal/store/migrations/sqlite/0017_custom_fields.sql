-- What a company writes down of its devices and racks beside what dcimsum has a field for: the cost center, the
-- contract, who put it in.

-- The fields, as an admin defines them.
--   field_key    what a file, the API and the command line call it. It never changes.
--   name         what people read. Any two are different, in any case.
--   kind         what a value is. It changes only while nothing has a value.
--   unit         what a number is of, as kW.
--   targets      what has it: devices, racks or both, as a JSON list.
--   choices      the values there are to pick, for a choice, in the order they are shown and sorted in.
--   former       what choices were called before they got another name, as {"Production": "Live"}: a file, a sheet and
--                a DCIM that is followed go on with the old one.
--   position     where it stands among the others.
CREATE TABLE custom_fields (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  field_key   TEXT    NOT NULL CONSTRAINT custom_fields__key UNIQUE,
  name        TEXT    NOT NULL COLLATE NOCASE CONSTRAINT custom_fields__name UNIQUE,
  kind        TEXT    NOT NULL CHECK (kind IN ('text', 'number', 'date', 'choice', 'boolean', 'link')),
  unit        TEXT    NOT NULL DEFAULT '',
  description TEXT    NOT NULL DEFAULT '',
  targets     TEXT    NOT NULL CHECK (json_type(targets) = 'array'),
  choices     TEXT    NOT NULL DEFAULT '[]' CHECK (json_type(choices) = 'array'),
  former      TEXT    NOT NULL DEFAULT '{}' CHECK (json_type(former) = 'object'),
  position    INTEGER NOT NULL DEFAULT 0,
  version     INTEGER NOT NULL DEFAULT 1,
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL
) STRICT;

-- The values, each of one device or one rack, and gone with it and with its field.
--   value   the value as text, whatever its kind: 4711, 2027-03-31, true.
--   words   the first 100 letters of it in lower case, which a list is filtered, sorted and searched by. The whole
--           text is too long for an index of the servers' databases.
--   number  what a number, the place of a choice in its list, and yes (1) or no (0) are sorted by.
CREATE TABLE field_values (
  id        INTEGER PRIMARY KEY AUTOINCREMENT,
  field_id  INTEGER NOT NULL REFERENCES custom_fields (id) ON DELETE CASCADE,
  device_id INTEGER REFERENCES devices (id) ON DELETE CASCADE,
  rack_id   INTEGER REFERENCES racks (id) ON DELETE CASCADE,
  value     TEXT    NOT NULL,
  words     TEXT    NOT NULL,
  number    REAL,
  CHECK ((device_id IS NULL) <> (rack_id IS NULL))
) STRICT;
CREATE UNIQUE INDEX field_values_device ON field_values (device_id, field_id) WHERE device_id IS NOT NULL;
CREATE UNIQUE INDEX field_values_rack ON field_values (rack_id, field_id) WHERE rack_id IS NOT NULL;
-- With the device and the rack in them, so that a filter and a search are answered from the index alone.
CREATE INDEX field_values_words ON field_values (field_id, words, device_id, rack_id);
CREATE INDEX field_values_number ON field_values (field_id, number, device_id, rack_id);

-- The custom attributes that are read of the devices of an openDCIM, by their labels, as a JSON list: its API does not
-- say which there are.
ALTER TABLE opendcims ADD COLUMN attributes TEXT NOT NULL DEFAULT '[]' CHECK (json_type(attributes) = 'array');
