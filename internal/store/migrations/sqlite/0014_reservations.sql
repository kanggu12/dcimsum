-- Units of a rack that are reserved for something that is to come.

-- A reservation holds the units from position_u on, height_u of them, over the whole width of the
-- rack: on both faces, or on one with full_depth 0. name is what they are reserved for and kept_by
-- whom they are reserved for, which may be another person or a team; user_id is the user who made
-- the reservation and may put devices there, null once that user is deleted.
--
-- devices is how many devices are to come, 0 where nobody has said. device_u and device_bays are how
-- high each of them is and how many of them share their units side by side, device_name the name of
-- the first one, from which the others count on, and kind, manufacturer and model what they are: with
-- these the devices are put in without typing it all again. power_w and weight_kg are of all of
-- them together. As devices come, the units they take leave the reservation, and with the last
-- device it is deleted.
--
-- kept_until is the last day it is reserved for, as 2027-03-31, null for no end. Past it the
-- reservation still holds its units, and the rack has an issue (space.reservation_over).
CREATE TABLE rack_reservations (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  rack_id      INTEGER NOT NULL REFERENCES racks (id) ON DELETE CASCADE,
  name         TEXT    NOT NULL,
  position_u   INTEGER NOT NULL CHECK (position_u >= 1),
  height_u     INTEGER NOT NULL CHECK (height_u >= 1),
  face         TEXT    NOT NULL DEFAULT 'front' CHECK (face IN ('front', 'rear')),
  full_depth   INTEGER NOT NULL DEFAULT 1 CHECK (full_depth IN (0, 1)),
  devices      INTEGER NOT NULL DEFAULT 0 CHECK (devices >= 0),
  device_u     INTEGER NOT NULL DEFAULT 0 CHECK (device_u >= 0),
  device_bays  INTEGER NOT NULL DEFAULT 1 CHECK (device_bays >= 1),
  device_name  TEXT    NOT NULL DEFAULT '',
  kind         TEXT    NOT NULL DEFAULT 'server',
  manufacturer TEXT    NOT NULL DEFAULT '',
  model        TEXT    NOT NULL DEFAULT '',
  power_w      INTEGER CHECK (power_w IS NULL OR power_w > 0),
  weight_kg    REAL    CHECK (weight_kg IS NULL OR weight_kg > 0),
  kept_until   TEXT    CHECK (kept_until IS NULL OR kept_until GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
  note         TEXT    NOT NULL DEFAULT '',
  kept_by      TEXT    NOT NULL DEFAULT '',
  user_id      INTEGER REFERENCES users (id) ON DELETE SET NULL,
  version      INTEGER NOT NULL DEFAULT 1,
  created_at   INTEGER NOT NULL,
  updated_at   INTEGER NOT NULL
) STRICT;
CREATE INDEX rack_reservations_rack ON rack_reservations (rack_id, position_u);
CREATE INDEX rack_reservations_user ON rack_reservations (user_id) WHERE user_id IS NOT NULL;

-- A reservation whose day has passed is a kind of issue of its own. As in 0011, a channel that told of
-- every kind does not begin to tell of it by itself.
UPDATE alert_channels SET match_except = json_set(match_except, '$.codes', json_insert(coalesce(json_extract(match_except, '$.codes'), '[]'), '$[#]', 'space.reservation_over'))
  WHERE codes = '[]' AND code_groups = '[]';
