-- How dependable the devices were. Of each device it is kept when it was watched and what was wrong with it, for longer
-- than the readings and the issues themselves are, and also once the device is gone: the numbers of a month that is over
-- stay what they were.

-- The devices that there is something of, as they are now or were at last. id is the device's own, which is given to no
-- other; gone_at is when it was found deleted.
CREATE TABLE reliability_devices (
  id         INTEGER PRIMARY KEY,
  name       TEXT    NOT NULL,
  kind       TEXT    NOT NULL,
  maker      TEXT    NOT NULL DEFAULT '',
  model      TEXT    NOT NULL DEFAULT '',
  rack_id    INTEGER,
  rack       TEXT    NOT NULL DEFAULT '',
  room_id    INTEGER,
  room       TEXT    NOT NULL DEFAULT '',
  site_id    INTEGER,
  site       TEXT    NOT NULL DEFAULT '',
  team_id    INTEGER,
  gone_at    INTEGER
) STRICT;

-- Times of a device: watched, when it was read at all, by the hour; planned, when a quiet time held for it; and off, when
-- its BMC said that it was turned off. Two of a kind that touch are one.
CREATE TABLE reliability_spans (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  device_id  INTEGER NOT NULL,
  kind       TEXT    NOT NULL CHECK (kind IN ('watched', 'planned', 'off')),
  from_at    INTEGER NOT NULL,
  to_at      INTEGER NOT NULL,
  UNIQUE (device_id, kind, from_at),
  CHECK (to_at > from_at)
) STRICT;
CREATE INDEX reliability_spans_to ON reliability_spans (to_at);

-- The issues of devices, by their own ids. acked_at is when somebody first said that they knew. It was critical from
-- critical_at on, until it was over or until eased_at, when it was a warning again. gone is 1 for one that ended as its
-- device was deleted.
CREATE TABLE reliability_issues (
  id         INTEGER PRIMARY KEY,
  device_id  INTEGER NOT NULL,
  code       TEXT    NOT NULL,
  opened_at  INTEGER NOT NULL,
  critical_at INTEGER,
  eased_at   INTEGER,
  acked_at   INTEGER,
  closed_at  INTEGER,
  gone       INTEGER NOT NULL DEFAULT 0 CHECK (gone IN (0, 1))
) STRICT;
CREATE INDEX reliability_issues_closed ON reliability_issues (closed_at);

-- For how much of the time the devices of a site, a room or a team are to be there, in percent, where that is another
-- share than the settings say for all of them.
CREATE TABLE reliability_targets (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  site_id    INTEGER UNIQUE REFERENCES sites (id) ON DELETE CASCADE,
  room_id    INTEGER UNIQUE REFERENCES rooms (id) ON DELETE CASCADE,
  team_id    INTEGER UNIQUE REFERENCES teams (id) ON DELETE CASCADE,
  target     REAL    NOT NULL CHECK (target > 0 AND target < 100),
  version    INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  CHECK ((site_id IS NOT NULL) + (room_id IS NOT NULL) + (team_id IS NOT NULL) = 1)
) STRICT;
