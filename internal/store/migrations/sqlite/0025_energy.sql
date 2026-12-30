-- The electricity of a month: what the whole facility took beside what its devices did.

-- What measures the power of a whole site or room: the UPS or the meter that everything there hangs on, with its
-- cooling and its lights. A place has as many as it takes, whose power is added up.
--   device_id  null once the device is gone. name is what it was called, and its hours stay in energy_hours, so that
--              the months before a UPS was replaced are what they were.
--   from_hour, until_hour
--              the first and the last hour that it counts in, in hours since 1970; null for all there are.
--   kept_hour  the last hour of it that is in energy_hours, 0 for none. The hours after it are read of the device.
CREATE TABLE energy_meters (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  site_id    INTEGER REFERENCES sites (id) ON DELETE CASCADE,
  room_id    INTEGER REFERENCES rooms (id) ON DELETE CASCADE,
  device_id  INTEGER REFERENCES devices (id) ON DELETE SET NULL,
  name       TEXT    NOT NULL,
  from_hour  INTEGER,
  until_hour INTEGER,
  kept_hour  INTEGER NOT NULL DEFAULT 0,
  version    INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  CHECK ((site_id IS NULL) <> (room_id IS NULL))
) STRICT;
CREATE INDEX energy_meters_site ON energy_meters (site_id) WHERE site_id IS NOT NULL;
CREATE INDEX energy_meters_room ON energy_meters (room_id) WHERE room_id IS NOT NULL;
CREATE INDEX energy_meters_device ON energy_meters (device_id) WHERE device_id IS NOT NULL;

-- The average power of each meter in each hour that is over, out of sample_hours, which is let go of sooner and goes
-- with its device. It is a year and more that a report looks back on.
CREATE TABLE energy_hours (
  meter_id INTEGER NOT NULL REFERENCES energy_meters (id) ON DELETE CASCADE,
  hour     INTEGER NOT NULL,
  watts    REAL    NOT NULL,
  PRIMARY KEY (meter_id, hour)
) WITHOUT ROWID, STRICT;

-- What the bill of a site or a room says of a month: the energy of the whole facility, and what it cost, null where the
-- bill was only read for the energy. month is of the calendar of the installation, as 2027-03. A month with a bill goes
-- by it, whatever the meters say.
CREATE TABLE energy_months (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  site_id    INTEGER REFERENCES sites (id) ON DELETE CASCADE,
  room_id    INTEGER REFERENCES rooms (id) ON DELETE CASCADE,
  month      TEXT    NOT NULL,
  kwh        REAL    NOT NULL CHECK (kwh > 0),
  cost       REAL    CHECK (cost >= 0),
  note       TEXT    NOT NULL DEFAULT '',
  version    INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  UNIQUE (site_id, month),
  UNIQUE (room_id, month),
  CHECK ((site_id IS NULL) <> (room_id IS NULL))
) STRICT;
