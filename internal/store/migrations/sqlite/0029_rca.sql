-- Why something went wrong, and what is done so that it does not come again (root cause analysis).

-- One report. started_at is when it began, noticed_at when somebody knew of it and ended_at when it was over, null
-- while that is not known or has not come. summary is what happened, impact what that did to whom, and lessons what is
-- known since. done_at is when it was said to be done. gathered_at is when the timeline was filled in last, and left_out
-- how many lines of it there was no room for. user_id is who wrote it down.
CREATE TABLE rcas (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  title TEXT NOT NULL,
  state TEXT NOT NULL DEFAULT 'draft' CHECK (state IN ('draft', 'review', 'done')),
  severity TEXT NOT NULL DEFAULT 'major' CHECK (severity IN ('minor', 'major', 'critical')),
  started_at INTEGER NOT NULL,
  noticed_at INTEGER,
  ended_at INTEGER,
  summary TEXT NOT NULL DEFAULT '',
  impact TEXT NOT NULL DEFAULT '',
  lessons TEXT NOT NULL DEFAULT '',
  done_at INTEGER,
  gathered_at INTEGER,
  left_out INTEGER NOT NULL DEFAULT 0,
  user_id INTEGER REFERENCES users (id) ON DELETE SET NULL,
  version INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
) STRICT;
CREATE INDEX rcas_started ON rcas (started_at);
CREATE INDEX rcas_user ON rcas (user_id) WHERE user_id IS NOT NULL;

-- What it was of, in the order of seq: a device, or with no device and no name a whole room. What the device is is as it
-- was when it was written down. room_id is the room that it stood in, for who may see the report.
CREATE TABLE rca_things (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  rca_id INTEGER NOT NULL REFERENCES rcas (id) ON DELETE CASCADE,
  seq INTEGER NOT NULL,
  device_id INTEGER REFERENCES devices (id) ON DELETE SET NULL,
  room_id INTEGER REFERENCES rooms (id) ON DELETE SET NULL,
  name TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  place TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE INDEX rca_things_of ON rca_things (rca_id, seq);
CREATE INDEX rca_things_device ON rca_things (device_id) WHERE device_id IS NOT NULL;
CREATE INDEX rca_things_room ON rca_things (room_id) WHERE room_id IS NOT NULL;

-- The issues that it was written down from or that belong to it. issue_id is given to no other, so it stays when the issue
-- itself is pruned; what it said and its times are kept here for then.
CREATE TABLE rca_issues (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  rca_id INTEGER NOT NULL REFERENCES rcas (id) ON DELETE CASCADE,
  issue_id INTEGER NOT NULL,
  device_id INTEGER REFERENCES devices (id) ON DELETE SET NULL,
  device_name TEXT NOT NULL DEFAULT '',
  code TEXT NOT NULL DEFAULT '',
  issue TEXT NOT NULL CHECK (json_valid(issue)),
  opened_at INTEGER NOT NULL,
  acked_at INTEGER,
  closed_at INTEGER
) STRICT;
CREATE UNIQUE INDEX rca_issues_of ON rca_issues (rca_id, issue_id);
CREATE INDEX rca_issues_issue ON rca_issues (issue_id);
CREATE INDEX rca_issues_device ON rca_issues (device_id) WHERE device_id IS NOT NULL;

-- Why it happened, in the order of seq: seldom by one thing alone. role is trigger (what set it off), root (without which
-- it would not have been) or factor (what made it likelier, longer or worse). whys are the answers to one "why" after the
-- other, as a JSON array.
CREATE TABLE rca_causes (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  rca_id INTEGER NOT NULL REFERENCES rcas (id) ON DELETE CASCADE,
  seq INTEGER NOT NULL,
  role TEXT NOT NULL DEFAULT 'root' CHECK (role IN ('root', 'trigger', 'factor')),
  kind TEXT NOT NULL DEFAULT 'unknown' CHECK (kind IN ('hardware', 'firmware', 'software', 'config', 'network', 'power', 'cooling', 'work', 'capacity', 'design', 'external', 'unknown')),
  text TEXT NOT NULL DEFAULT '',
  whys TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(whys))
) STRICT;
CREATE INDEX rca_causes_of ON rca_causes (rca_id, seq);

-- What was done and is to be done, in the order of seq: fix (what ended it), prevent (so that it does not come again) or
-- detect (so that it is noticed sooner). One is done once done_on is set or the work order that it was made into is done.
CREATE TABLE rca_actions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  rca_id INTEGER NOT NULL REFERENCES rcas (id) ON DELETE CASCADE,
  seq INTEGER NOT NULL,
  kind TEXT NOT NULL DEFAULT 'prevent' CHECK (kind IN ('fix', 'prevent', 'detect')),
  text TEXT NOT NULL DEFAULT '',
  owner TEXT NOT NULL DEFAULT '',
  due_on TEXT CHECK (due_on IS NULL OR due_on GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
  done_on TEXT CHECK (done_on IS NULL OR done_on GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
  work_order_id INTEGER REFERENCES work_orders (id) ON DELETE SET NULL,
  rma_id INTEGER REFERENCES rmas (id) ON DELETE SET NULL
) STRICT;
CREATE INDEX rca_actions_of ON rca_actions (rca_id, seq);
CREATE INDEX rca_actions_work ON rca_actions (work_order_id) WHERE work_order_id IS NOT NULL;
CREATE INDEX rca_actions_rma ON rca_actions (rma_id) WHERE rma_id IS NOT NULL;

-- The timeline, copied from the histories as these are pruned in time. ref is what an entry was taken from, as issue:12:opened,
-- so that it is taken once, and null for what somebody wrote. said is what was recorded, as JSON. private is for the words
-- of a kernel, which only operators and admins get. pinned is one that matters, and hidden one that does not.
CREATE TABLE rca_entries (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  rca_id INTEGER NOT NULL REFERENCES rcas (id) ON DELETE CASCADE,
  at INTEGER NOT NULL,
  kind TEXT NOT NULL DEFAULT 'note' CHECK (kind IN ('issue_opened', 'issue_acked', 'issue_closed', 'log', 'change', 'power', 'work', 'window', 'note')),
  ref TEXT,
  device_id INTEGER REFERENCES devices (id) ON DELETE SET NULL,
  device_name TEXT NOT NULL DEFAULT '',
  level TEXT NOT NULL DEFAULT '' CHECK (level IN ('', 'info', 'warning', 'critical')),
  said TEXT CHECK (said IS NULL OR json_valid(said)),
  text TEXT NOT NULL DEFAULT '',
  actor TEXT NOT NULL DEFAULT '',
  private INTEGER NOT NULL DEFAULT 0 CHECK (private IN (0, 1)),
  pinned INTEGER NOT NULL DEFAULT 0 CHECK (pinned IN (0, 1)),
  hidden INTEGER NOT NULL DEFAULT 0 CHECK (hidden IN (0, 1))
) STRICT;
CREATE INDEX rca_entries_of ON rca_entries (rca_id, at);
CREATE UNIQUE INDEX rca_entries_ref ON rca_entries (rca_id, ref);
CREATE INDEX rca_entries_device ON rca_entries (device_id) WHERE device_id IS NOT NULL;
