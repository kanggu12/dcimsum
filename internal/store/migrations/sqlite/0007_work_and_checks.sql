-- Work orders: what is to be done at the racks, in steps planned against the records, and who
-- does it when.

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
