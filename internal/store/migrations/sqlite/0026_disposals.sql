-- Devices that leave: which way, when, to whom, and what was done with their disks.

-- A disposal is planned while done_on is null, and is a record once it has a day. It says itself what
-- the device was: name to place are as they were when it was written down, as the device is deleted
-- when it leaves (device_id is null then), and may never have been on record here.
--
-- way is how it leaves: recycled, sold, donated, returned (to a lessor or its maker), destroyed or
-- other. receiver is who gets it and document the number of the paper that they gave for it. done_by
-- is who handed it over. room_id is the room that it stood in, for who may see the record once the
-- device is gone, and user_id who wrote it down.
CREATE TABLE disposals (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  device_id    INTEGER REFERENCES devices (id) ON DELETE SET NULL,
  room_id      INTEGER REFERENCES rooms (id) ON DELETE SET NULL,
  name         TEXT    NOT NULL,
  kind         TEXT    NOT NULL DEFAULT 'server',
  manufacturer TEXT    NOT NULL DEFAULT '',
  model        TEXT    NOT NULL DEFAULT '',
  serial       TEXT    NOT NULL DEFAULT '',
  asset_tag    TEXT    NOT NULL DEFAULT '',
  bought_on    TEXT    CHECK (bought_on IS NULL OR bought_on GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
  place        TEXT    NOT NULL DEFAULT '',
  way          TEXT    NOT NULL DEFAULT 'recycled' CHECK (way IN ('recycled', 'sold', 'donated', 'returned', 'destroyed', 'other')),
  planned_on   TEXT    CHECK (planned_on IS NULL OR planned_on GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
  done_on      TEXT    CHECK (done_on IS NULL OR done_on GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
  done_by      TEXT    NOT NULL DEFAULT '',
  receiver     TEXT    NOT NULL DEFAULT '',
  document     TEXT    NOT NULL DEFAULT '',
  note         TEXT    NOT NULL DEFAULT '',
  user_id      INTEGER REFERENCES users (id) ON DELETE SET NULL,
  version      INTEGER NOT NULL DEFAULT 1,
  created_at   INTEGER NOT NULL,
  updated_at   INTEGER NOT NULL
) STRICT;
CREATE INDEX disposals_done ON disposals (done_on);
CREATE INDEX disposals_device ON disposals (device_id) WHERE device_id IS NOT NULL;
CREATE INDEX disposals_room ON disposals (room_id) WHERE room_id IS NOT NULL;
CREATE INDEX disposals_user ON disposals (user_id) WHERE user_id IS NOT NULL;

-- The disks of a device that leaves, in the order of seq. erased is what was done with what is on
-- one: none yet, wiped (written over), crypto (its key thrown away), degaussed, destroyed, or removed
-- (it stays here). certificate is the number of the paper that says so.
CREATE TABLE disposal_disks (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  disposal_id INTEGER NOT NULL REFERENCES disposals (id) ON DELETE CASCADE,
  seq         INTEGER NOT NULL,
  name        TEXT    NOT NULL DEFAULT '',
  model       TEXT    NOT NULL DEFAULT '',
  serial      TEXT    NOT NULL DEFAULT '',
  size_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (size_bytes >= 0),
  media       TEXT    NOT NULL DEFAULT '' CHECK (media IN ('', 'hdd', 'ssd')),
  erased      TEXT    NOT NULL DEFAULT 'none' CHECK (erased IN ('none', 'wiped', 'crypto', 'degaussed', 'destroyed', 'removed')),
  erased_on   TEXT    CHECK (erased_on IS NULL OR erased_on GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
  erased_by   TEXT    NOT NULL DEFAULT '',
  certificate TEXT    NOT NULL DEFAULT ''
) STRICT;
CREATE INDEX disposal_disks_of ON disposal_disks (disposal_id, seq);
