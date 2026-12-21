-- Work orders, with their steps; checks of racks done at the racks, with what they found; and
-- faults of a rack, besides those of a device.

-- A work order is work to be done at the racks: moving devices, putting new ones in, taking some
-- out, cabling, or anything else, described in steps. It is done by one person (the assignee), at a
-- time of its own or in one of the maintenance windows, and may point at the ticket of another
-- system (Jira, ServiceNow) by its address. A window that is deleted leaves the work order without a
-- time; a user who is deleted leaves it without an assignee.
CREATE TABLE work_orders (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  title         TEXT    NOT NULL,
  kind          TEXT    NOT NULL DEFAULT 'other' CHECK (kind IN ('move', 'install', 'remove', 'other')),
  state         TEXT    NOT NULL DEFAULT 'draft' CHECK (state IN ('draft', 'planned', 'under_way', 'done', 'called_off')),
  assignee_id   INTEGER REFERENCES users (id) ON DELETE SET NULL,
  quiet_time_id INTEGER REFERENCES quiet_times (id) ON DELETE SET NULL,
  -- A time of its own, when it is in no window. The end may be left open.
  starts_at     INTEGER,
  ends_at       INTEGER,
  ticket_url    TEXT    NOT NULL DEFAULT '',
  notes         TEXT    NOT NULL DEFAULT '',
  created_by    TEXT    NOT NULL DEFAULT '',
  -- When the last step was done or the work order was marked done.
  done_at       INTEGER,
  version       INTEGER NOT NULL DEFAULT 1,
  created_at    INTEGER NOT NULL,
  updated_at    INTEGER NOT NULL,
  CHECK (ends_at IS NULL OR starts_at IS NOT NULL AND ends_at > starts_at),
  CHECK (quiet_time_id IS NULL OR starts_at IS NULL)
) STRICT;
CREATE INDEX work_orders_state ON work_orders (state);
CREATE INDEX work_orders_assignee ON work_orders (assignee_id) WHERE assignee_id IS NOT NULL;
CREATE INDEX work_orders_quiet ON work_orders (quiet_time_id) WHERE quiet_time_id IS NOT NULL;

-- The steps of a work order, in the order of seq. A step that changes the records names what it
-- changes: move a device (device_id) to a rack and unit, put in a new device (plan holds what the
-- device form asks, rack_id and position_u where it goes), take out a device (and with
-- delete_record its record), connect a cable (plan holds the cable), disconnect a cable
-- (cable_id). A note step is only words. was holds what the records were when the step was planned,
-- so that marking it done can say what changed since. Once done, device_id and cable_id name what
-- the step made.
CREATE TABLE work_steps (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  work_order_id INTEGER NOT NULL REFERENCES work_orders (id) ON DELETE CASCADE,
  seq           INTEGER NOT NULL,
  kind          TEXT    NOT NULL CHECK (kind IN ('move', 'install', 'remove', 'connect', 'disconnect', 'note')),
  text          TEXT    NOT NULL DEFAULT '',
  device_id     INTEGER REFERENCES devices (id) ON DELETE SET NULL,
  rack_id       INTEGER REFERENCES racks (id) ON DELETE SET NULL,
  position_u    INTEGER,
  face          TEXT    NOT NULL DEFAULT 'front' CHECK (face IN ('front', 'rear')),
  cable_id      INTEGER REFERENCES cables (id) ON DELETE SET NULL,
  delete_record INTEGER NOT NULL DEFAULT 0 CHECK (delete_record IN (0, 1)),
  plan          TEXT    NOT NULL DEFAULT '',
  was           TEXT    NOT NULL DEFAULT '',
  done_at       INTEGER,
  done_by       TEXT    NOT NULL DEFAULT '',
  version       INTEGER NOT NULL DEFAULT 1,
  created_at    INTEGER NOT NULL,
  updated_at    INTEGER NOT NULL
) STRICT;
CREATE INDEX work_steps_order ON work_steps (work_order_id, seq);
CREATE INDEX work_steps_device ON work_steps (device_id) WHERE device_id IS NOT NULL;
CREATE INDEX work_steps_rack ON work_steps (rack_id) WHERE rack_id IS NOT NULL;
CREATE INDEX work_steps_cable ON work_steps (cable_id) WHERE cable_id IS NOT NULL;

-- A check of a rack at the rack itself: someone went through it with a phone from its top unit to
-- its bottom and said of each device on record whether it is there as recorded, missing, or there
-- but different, and added what is there and not on record. It is open while it is walked, by one
-- person or more, and done once ended; ended_at and ended_by say when and by whom. unmarked is how
-- many devices of the rack it left not marked when it was ended early: such a check is partial,
-- and does not count as the rack checked.
CREATE TABLE rack_checks (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  rack_id    INTEGER NOT NULL REFERENCES racks (id) ON DELETE CASCADE,
  -- The rack again while the check is open, and null once it is ended: a unique index on it lets a
  -- rack have one open check at a time in every database, as they all take many nulls in one.
  open_rack  INTEGER,
  started_by TEXT    NOT NULL DEFAULT '',
  ended_at   INTEGER,
  ended_by   TEXT    NOT NULL DEFAULT '',
  unmarked   INTEGER NOT NULL DEFAULT 0,
  version    INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  CHECK ((open_rack IS NULL) = (ended_at IS NOT NULL)),
  CHECK (open_rack IS NULL OR open_rack = rack_id)
) STRICT;
CREATE UNIQUE INDEX rack_checks__open_rack ON rack_checks (open_rack);
CREATE INDEX rack_checks_rack ON rack_checks (rack_id, ended_at);

-- What a check found: one row for each device on record that was marked, and one for each device
-- found that is not on record (verdict added, device_id null until it is added to the records).
-- name, position_u and height_u are the device's when it was marked, kept when it is gone. A
-- device that is different has the serial read from its label, a note and a photo (of the photos of
-- the device); one that was added has its model and serial as read, and where it is. A finding
-- (missing, different, added) is settled once the records were set right from it, or it was left
-- as it is: settled_how says which (serial taken, device added, left).
CREATE TABLE rack_check_items (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  rack_check_id INTEGER NOT NULL REFERENCES rack_checks (id) ON DELETE CASCADE,
  device_id     INTEGER REFERENCES devices (id) ON DELETE SET NULL,
  verdict       TEXT    NOT NULL CHECK (verdict IN ('as_recorded', 'missing', 'different', 'added')),
  name          TEXT    NOT NULL DEFAULT '',
  position_u    INTEGER,
  height_u      INTEGER NOT NULL DEFAULT 1,
  model         TEXT    NOT NULL DEFAULT '',
  serial        TEXT    NOT NULL DEFAULT '',
  note          TEXT    NOT NULL DEFAULT '',
  photo_id      INTEGER REFERENCES photos (id) ON DELETE SET NULL,
  marked_by     TEXT    NOT NULL DEFAULT '',
  settled_at    INTEGER,
  settled_by    TEXT    NOT NULL DEFAULT '',
  settled_how   TEXT    NOT NULL DEFAULT '' CHECK (settled_how IN ('', 'serial', 'added', 'left')),
  version       INTEGER NOT NULL DEFAULT 1,
  created_at    INTEGER NOT NULL,
  updated_at    INTEGER NOT NULL,
  CHECK ((settled_at IS NULL) = (settled_how = ''))
) STRICT;
CREATE UNIQUE INDEX rack_check_items__rack_check_id__device_id ON rack_check_items (rack_check_id, device_id);
CREATE INDEX rack_check_items_device ON rack_check_items (device_id) WHERE device_id IS NOT NULL;
CREATE INDEX rack_check_items_photo ON rack_check_items (photo_id) WHERE photo_id IS NOT NULL;
CREATE INDEX rack_check_items_open ON rack_check_items (rack_check_id) WHERE settled_at IS NULL AND verdict <> 'as_recorded';

-- A fault is of a device or of a rack: a rack that was not checked at the rack for longer than the
-- setting allows (check.overdue) is the rack's own. The table is made again with device_id that may
-- be null and rack_id beside it; the rows and their ids stay, which the alerts that were told of
-- them point at.
CREATE TABLE issues_new (
  id        INTEGER PRIMARY KEY AUTOINCREMENT,
  device_id INTEGER REFERENCES devices (id) ON DELETE CASCADE,
  rack_id   INTEGER REFERENCES racks (id) ON DELETE CASCADE,
  code      TEXT    NOT NULL,
  subject   TEXT    NOT NULL DEFAULT '',
  level     TEXT    NOT NULL CHECK (level IN ('warning', 'critical')),
  value     REAL,
  unit      TEXT    NOT NULL DEFAULT '',
  detail    TEXT    NOT NULL DEFAULT '',
  opened_at INTEGER NOT NULL,
  closed_at INTEGER,
  acked_at  INTEGER,
  acked_by  TEXT    NOT NULL DEFAULT '',
  ack_note  TEXT    NOT NULL DEFAULT '',
  CHECK ((device_id IS NULL) <> (rack_id IS NULL))
) STRICT;
INSERT INTO issues_new (id, device_id, code, subject, level, value, unit, detail, opened_at, closed_at, acked_at, acked_by, ack_note)
  SELECT id, device_id, code, subject, level, value, unit, detail, opened_at, closed_at, acked_at, acked_by, ack_note FROM issues;
-- The next id stays where it was, also past issues deleted from the top of the list (pruned, or
-- gone with their device), so that an id a message or a webhook already named is never given again.
DELETE FROM sqlite_sequence WHERE name = 'issues_new';
INSERT INTO sqlite_sequence (name, seq) SELECT 'issues_new', seq FROM sqlite_sequence WHERE name = 'issues';
DROP TABLE issues;
ALTER TABLE issues_new RENAME TO issues;
-- A fault is open once, of a device or of a rack.
CREATE UNIQUE INDEX issues_open ON issues (device_id, code, subject) WHERE closed_at IS NULL;
CREATE UNIQUE INDEX issues__rack_id__code__subject ON issues (rack_id, code, subject) WHERE closed_at IS NULL AND rack_id IS NOT NULL;
CREATE INDEX issues_level ON issues (level, device_id) WHERE closed_at IS NULL AND acked_at IS NULL;
CREATE INDEX issues_device ON issues (device_id, opened_at);
CREATE INDEX issues_rack ON issues (rack_id, opened_at) WHERE rack_id IS NOT NULL;
CREATE INDEX issues_closed ON issues (closed_at) WHERE closed_at IS NOT NULL;
