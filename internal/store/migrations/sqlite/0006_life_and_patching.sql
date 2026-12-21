-- How long devices are kept and looked after, the spare parts kept for them, and the paired ports
-- of patch panels. PostgreSQL and MySQL have the same in files of the same number.
--
-- A day is written as 2027-03-31, with no time and no zone: SQLite has no type for a day, and so
-- written the days sort and compare as text in the order they come. Which day it is today is the
-- installation's, in the time zone of its settings.

-- A device's life on record: the day it was bought, the day its warranty ends, and the support
-- contract it is under, by the name people know it by and its number with whoever supports it.
ALTER TABLE devices ADD COLUMN bought_on TEXT CHECK (bought_on IS NULL OR bought_on GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]');
ALTER TABLE devices ADD COLUMN warranty_ends TEXT CHECK (warranty_ends IS NULL OR warranty_ends GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]');
ALTER TABLE devices ADD COLUMN support_contract TEXT NOT NULL DEFAULT '';
ALTER TABLE devices ADD COLUMN support_number TEXT NOT NULL DEFAULT '';

-- What is known of a model as a whole, kept once for every device of it: the day its maker stops
-- selling it and the day its maker stops supporting it. A model is a maker and a model name as
-- devices are recorded with them (recorded_manufacturer and recorded_model), in any case, as the
-- list of models takes them. A row is made the first time someone gives a model a day.
CREATE TABLE device_models (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  manufacturer   TEXT    NOT NULL COLLATE NOCASE DEFAULT '',
  model          TEXT    NOT NULL COLLATE NOCASE,
  end_of_sale    TEXT    CHECK (end_of_sale IS NULL OR end_of_sale GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
  end_of_support TEXT    CHECK (end_of_support IS NULL OR end_of_support GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
  version        INTEGER NOT NULL DEFAULT 1,
  created_at     INTEGER NOT NULL,
  updated_at     INTEGER NOT NULL,
  UNIQUE (manufacturer, model)
) STRICT;

-- The spare parts kept in each room for the devices there: a part by its name, with its maker and
-- its model or part number, how many there are, where in the room they are kept, and the fewest to
-- keep, 0 for no fewest. Taking some out and putting some in are steps of their own, written in the
-- audit log with the device a part went into or came out of; quantity is what they leave. A room
-- that keeps parts is not deleted with them in it.
CREATE TABLE spares (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  room_id      INTEGER NOT NULL REFERENCES rooms (id) ON DELETE RESTRICT,
  name         TEXT    NOT NULL COLLATE NOCASE,
  manufacturer TEXT    NOT NULL DEFAULT '',
  part_number  TEXT    NOT NULL DEFAULT '',
  quantity     INTEGER NOT NULL DEFAULT 0 CHECK (quantity >= 0),
  minimum      INTEGER NOT NULL DEFAULT 0 CHECK (minimum >= 0),
  location     TEXT    NOT NULL DEFAULT '',
  description  TEXT    NOT NULL DEFAULT '',
  version      INTEGER NOT NULL DEFAULT 1,
  created_at   INTEGER NOT NULL,
  updated_at   INTEGER NOT NULL,
  UNIQUE (room_id, name)
) STRICT;

-- A patch panel's ports come in pairs: front port 3 is wired to rear port 3 inside the panel, so a
-- cable plugged into one goes on from the cable plugged into the other. panel_ports is how many
-- pairs a panel has, and its ports are then called F1 to Fn and R1 to Rn. A panel without it has
-- ports by any names, as before, and a cable is not followed through it.
ALTER TABLE devices ADD COLUMN panel_ports INTEGER CHECK (panel_ports IS NULL OR panel_ports BETWEEN 1 AND 512);
