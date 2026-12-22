-- Secrets of credentials that are kept elsewhere, and when a secret was last changed.

-- A HashiCorp Vault or an OpenBao that credentials name a place in. How the last reading went is with it.
CREATE TABLE secret_stores (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  name        TEXT    NOT NULL COLLATE NOCASE UNIQUE,
  url         TEXT    NOT NULL,
  ca          TEXT    NOT NULL DEFAULT '',
  namespace   TEXT    NOT NULL DEFAULT '',
  auth        TEXT    NOT NULL CHECK (auth IN ('token', 'approle')),
  auth_mount  TEXT    NOT NULL DEFAULT '',
  role_id     TEXT    NOT NULL DEFAULT '',
  description TEXT    NOT NULL DEFAULT '',
  has_secret  INTEGER NOT NULL DEFAULT 0 CHECK (has_secret IN (0, 1)),
  asked_at    INTEGER,
  answered_at INTEGER,
  error       TEXT    NOT NULL DEFAULT '',
  detail      TEXT    NOT NULL DEFAULT '',
  version     INTEGER NOT NULL DEFAULT 1,
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL
) STRICT;

-- The token or the secret id that signs in to it, sealed with its id bound in.
CREATE TABLE store_secrets (
  store_id INTEGER PRIMARY KEY REFERENCES secret_stores (id) ON DELETE CASCADE,
  sealed   BLOB    NOT NULL
) STRICT;

-- With store_id a credential's secret is at store_path in that store, and secret is empty. secret_at is
-- when the secret was last changed, here or as the store says; null for one that is older than this.
ALTER TABLE credentials ADD COLUMN store_id INTEGER REFERENCES secret_stores (id) ON DELETE RESTRICT;
ALTER TABLE credentials ADD COLUMN store_path TEXT NOT NULL DEFAULT '';
ALTER TABLE credentials ADD COLUMN store_field TEXT NOT NULL DEFAULT '';
ALTER TABLE credentials ADD COLUMN store_passphrase_field TEXT NOT NULL DEFAULT '';
ALTER TABLE credentials ADD COLUMN secret_at INTEGER;
CREATE INDEX credentials_store ON credentials (store_id);

-- What each kind of data took on each day it was looked at, for how fast it grows.
CREATE TABLE storage_days (
  day       TEXT    NOT NULL,
  kind      TEXT    NOT NULL,
  bytes     INTEGER NOT NULL,
  row_count INTEGER NOT NULL,
  PRIMARY KEY (day, kind)
) WITHOUT ROWID, STRICT;

-- What a rack, a room or everything drew in an hour and the warmest air that went into its devices, added
-- up from sample_hours once the hour is over: a graph of half a year of 20,000 devices would read every
-- one of their hours. kind says what place_id is of, which is 0 for everything. A place keeps what was
-- read in it when a device leaves it, and what is left of one that is gone goes with the old hours.
CREATE TABLE place_hours (
  kind     TEXT    NOT NULL CHECK (kind IN ('all', 'room', 'rack')),
  place_id INTEGER NOT NULL,
  hour     INTEGER NOT NULL,
  -- The average power, and the highest it was at once as read every few minutes; null where nothing
  -- was read, and the highest where only the hours were left to add up.
  watts    REAL,
  peak     REAL,
  -- How many devices said what they draw, and of how many racks it is what their PDUs measured.
  devices  INTEGER NOT NULL DEFAULT 0,
  metered  INTEGER NOT NULL DEFAULT 0,
  inlet    REAL,
  PRIMARY KEY (kind, place_id, hour)
) WITHOUT ROWID, STRICT;

-- Issues of more than a device or a rack, and alerts by more conditions.

-- An issue may also be of a room (a circuit over its rating, a spare part that runs low) or, with none of
-- the three, of the installation as a whole (a cluster that does not answer, a backup that failed).
-- limit_value is the limit that value went past. The table is made again for its CHECK; the rows and
-- their ids stay, as in 0007.
CREATE TABLE issues_new (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  device_id   INTEGER REFERENCES devices (id) ON DELETE CASCADE,
  rack_id     INTEGER REFERENCES racks (id) ON DELETE CASCADE,
  room_id     INTEGER REFERENCES rooms (id) ON DELETE CASCADE,
  code        TEXT    NOT NULL,
  subject     TEXT    NOT NULL DEFAULT '',
  level       TEXT    NOT NULL CHECK (level IN ('warning', 'critical')),
  value       REAL,
  limit_value REAL,
  unit        TEXT    NOT NULL DEFAULT '',
  detail      TEXT    NOT NULL DEFAULT '',
  opened_at   INTEGER NOT NULL,
  closed_at   INTEGER,
  acked_at    INTEGER,
  acked_by    TEXT    NOT NULL DEFAULT '',
  ack_note    TEXT    NOT NULL DEFAULT '',
  CHECK ((device_id IS NOT NULL) + (rack_id IS NOT NULL) + (room_id IS NOT NULL) <= 1)
) STRICT;
INSERT INTO issues_new (id, device_id, rack_id, code, subject, level, value, unit, detail, opened_at, closed_at, acked_at, acked_by, ack_note)
  SELECT id, device_id, rack_id, code, subject, level, value, unit, detail, opened_at, closed_at, acked_at, acked_by, ack_note FROM issues;
DELETE FROM sqlite_sequence WHERE name = 'issues_new';
INSERT INTO sqlite_sequence (name, seq) SELECT 'issues_new', seq FROM sqlite_sequence WHERE name = 'issues';
DROP TABLE issues;
ALTER TABLE issues_new RENAME TO issues;
CREATE UNIQUE INDEX issues_open ON issues (device_id, code, subject) WHERE closed_at IS NULL;
CREATE UNIQUE INDEX issues__rack_id__code__subject ON issues (rack_id, code, subject) WHERE closed_at IS NULL AND rack_id IS NOT NULL;
CREATE INDEX issues_level ON issues (level, device_id) WHERE closed_at IS NULL AND acked_at IS NULL;
CREATE INDEX issues_device ON issues (device_id, opened_at);
CREATE INDEX issues_rack ON issues (rack_id, opened_at) WHERE rack_id IS NOT NULL;
CREATE INDEX issues_room ON issues (room_id, opened_at) WHERE room_id IS NOT NULL;
CREATE INDEX issues_closed ON issues (closed_at) WHERE closed_at IS NOT NULL;
-- The faults that began in a time, for the count of them by the hour.
CREATE INDEX issues_opened ON issues (opened_at);

-- What a channel tells of. code_groups are kinds of issue by the group they are in (health.Groups), beside
-- those in codes. match_only and match_except are the places and devices it is limited to and those it leaves
-- out, with kinds that it leaves out: {"room_ids": [], "rack_ids": [], "role_ids": [], "tags": [], "kinds": [],
-- "names": [], "groups": [], "codes": []}. The rooms it is limited to stay in alert_channel_rooms.
-- hours is when it tells, {} for always.
ALTER TABLE alert_channels ADD COLUMN code_groups TEXT NOT NULL DEFAULT '[]';
ALTER TABLE alert_channels ADD COLUMN match_only TEXT NOT NULL DEFAULT '{}';
ALTER TABLE alert_channels ADD COLUMN match_except TEXT NOT NULL DEFAULT '{}';
ALTER TABLE alert_channels ADD COLUMN hours TEXT NOT NULL DEFAULT '{}';
-- How it tells. After repeat_hours an issue that is still there is told again. One that nobody has said they
-- know of within pass_after_minutes goes on to the channel pass_to; passed_only is a channel that gets
-- nothing but that. tell_acked is whether it says who said they know of an issue, and alive_minutes how
-- often it gets a sign that dcimsum works, 0 for never. The two templates are how a message's title and
-- lines read, empty for the usual way.
ALTER TABLE alert_channels ADD COLUMN repeat_hours INTEGER NOT NULL DEFAULT 0;
ALTER TABLE alert_channels ADD COLUMN pass_to INTEGER;
ALTER TABLE alert_channels ADD COLUMN pass_after_minutes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE alert_channels ADD COLUMN passed_only INTEGER NOT NULL DEFAULT 0 CHECK (passed_only IN (0, 1));
ALTER TABLE alert_channels ADD COLUMN tell_acked INTEGER NOT NULL DEFAULT 0 CHECK (tell_acked IN (0, 1));
ALTER TABLE alert_channels ADD COLUMN alive_minutes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE alert_channels ADD COLUMN title_template TEXT NOT NULL DEFAULT '';
ALTER TABLE alert_channels ADD COLUMN line_template TEXT NOT NULL DEFAULT '';
-- failed_at is since when its messages do not arrive: one was given up. Until one arrives again it is tried
-- once an hour, with what is wrong then.
ALTER TABLE alert_channels ADD COLUMN failed_at INTEGER;
-- A channel that told of every kind goes on telling of the kinds there were: the new ones are left out of it,
-- where its page shows them, until someone takes them in.
UPDATE alert_channels SET match_except = '{"codes":["power.over","power.ups_load","rack.power_over","rack.weight_over","spare.low","cluster.unreachable","netbox.failed","backup.failed","secret_store.error","secret.old","server.lost","server.disk","alert.failed"]}' WHERE codes = '[]';

-- What a channel was told of an issue, and by which message. first_at is when it was first told and told_at
-- when last. send_id is the message that told it last and send_what what that said: new, worse or again; a
-- message that is given up leaves the issue as lost, and it is told once the channel works again.
-- end_send_id is the message on its way that says it is over. thread names the first message, which a mail
-- answers. acked_told is when the acknowledgment it was told of was made, and via the channel that passed the
-- issue on.
ALTER TABLE alert_told ADD COLUMN first_at INTEGER;
ALTER TABLE alert_told ADD COLUMN told_at INTEGER;
ALTER TABLE alert_told ADD COLUMN lost INTEGER NOT NULL DEFAULT 0 CHECK (lost IN (0, 1));
ALTER TABLE alert_told ADD COLUMN send_id INTEGER;
ALTER TABLE alert_told ADD COLUMN send_what TEXT NOT NULL DEFAULT '';
ALTER TABLE alert_told ADD COLUMN end_send_id INTEGER;
ALTER TABLE alert_told ADD COLUMN thread TEXT NOT NULL DEFAULT '';
ALTER TABLE alert_told ADD COLUMN acked_told INTEGER;
ALTER TABLE alert_told ADD COLUMN via INTEGER;
CREATE INDEX alert_told_send ON alert_told (send_id) WHERE send_id IS NOT NULL;

-- alive is a sign that dcimsum works. The table is made again for its CHECK.
CREATE TABLE alert_sends_new (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  channel_id INTEGER NOT NULL REFERENCES alert_channels (id) ON DELETE CASCADE,
  kind       TEXT    NOT NULL CHECK (kind IN ('issues', 'test', 'alive')),
  key        TEXT    NOT NULL,
  title      TEXT    NOT NULL,
  opened     INTEGER NOT NULL DEFAULT 0,
  ended      INTEGER NOT NULL DEFAULT 0,
  content    TEXT    NOT NULL,
  state      TEXT    NOT NULL CHECK (state IN ('waiting', 'sent', 'failed')),
  attempts   INTEGER NOT NULL DEFAULT 0,
  next_at    INTEGER,
  tried_at   INTEGER,
  done_at    INTEGER,
  status     INTEGER,
  error      TEXT    NOT NULL DEFAULT '',
  detail     TEXT    NOT NULL DEFAULT '',
  resend_of  INTEGER REFERENCES alert_sends (id) ON DELETE SET NULL,
  created_by TEXT    NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
) STRICT;
INSERT INTO alert_sends_new (id, channel_id, kind, key, title, opened, ended, content, state, attempts, next_at, tried_at, done_at, status, error, detail, resend_of, created_by, created_at)
  SELECT id, channel_id, kind, key, title, opened, ended, content, state, attempts, next_at, tried_at, done_at, status, error, detail, resend_of, created_by, created_at FROM alert_sends;
DELETE FROM sqlite_sequence WHERE name = 'alert_sends_new';
INSERT INTO sqlite_sequence (name, seq) SELECT 'alert_sends_new', seq FROM sqlite_sequence WHERE name = 'alert_sends';
DROP TABLE alert_sends;
ALTER TABLE alert_sends_new RENAME TO alert_sends;
CREATE INDEX alert_sends_waiting ON alert_sends (channel_id, id) WHERE state = 'waiting';
CREATE INDEX alert_sends_channel ON alert_sends (channel_id, id);
CREATE INDEX alert_sends_done ON alert_sends (done_at) WHERE done_at IS NOT NULL;
CREATE INDEX alert_sends_resend ON alert_sends (resend_of) WHERE resend_of IS NOT NULL;
CREATE INDEX alert_sends_key ON alert_sends (key);

-- A maintenance window that comes again on some days of every week, 1 for Monday to 7 for Sunday: its times are
-- those of the one that is on or that comes next. With many, it covers what quiet_targets names and nothing
-- else, also when all of that has been deleted.
ALTER TABLE quiet_times ADD COLUMN weekdays TEXT NOT NULL DEFAULT '[]';
ALTER TABLE quiet_times ADD COLUMN many INTEGER NOT NULL DEFAULT 0 CHECK (many IN (0, 1));
-- What room each server has for its data, as it says once a minute.
ALTER TABLE servers ADD COLUMN disk_used REAL NOT NULL DEFAULT 0;
ALTER TABLE servers ADD COLUMN disk_free REAL NOT NULL DEFAULT 0;
ALTER TABLE servers ADD COLUMN backup_size REAL NOT NULL DEFAULT 0;
-- When one that comes every week begins, in seconds of the day by the clock, and how many milliseconds it is long.
ALTER TABLE quiet_times ADD COLUMN clock INTEGER NOT NULL DEFAULT 0;
ALTER TABLE quiet_times ADD COLUMN lasts INTEGER NOT NULL DEFAULT 0;
CREATE TABLE quiet_targets (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  quiet_time_id INTEGER NOT NULL REFERENCES quiet_times (id) ON DELETE CASCADE,
  room_id       INTEGER REFERENCES rooms (id) ON DELETE CASCADE,
  rack_id       INTEGER REFERENCES racks (id) ON DELETE CASCADE,
  device_id     INTEGER REFERENCES devices (id) ON DELETE CASCADE,
  CHECK ((room_id IS NOT NULL) + (rack_id IS NOT NULL) + (device_id IS NOT NULL) = 1)
) STRICT;
CREATE INDEX quiet_targets_quiet ON quiet_targets (quiet_time_id);
CREATE INDEX quiet_targets_room ON quiet_targets (room_id) WHERE room_id IS NOT NULL;
CREATE INDEX quiet_targets_rack ON quiet_targets (rack_id) WHERE rack_id IS NOT NULL;
CREATE INDEX quiet_targets_device ON quiet_targets (device_id) WHERE device_id IS NOT NULL;

-- Limits of a room or a device in place of those of the settings, by the settings' names without "health.":
-- {"memory_warning_percent": 99}. A device's go before its room's.
CREATE TABLE place_limits (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  room_id    INTEGER UNIQUE REFERENCES rooms (id) ON DELETE CASCADE,
  device_id  INTEGER UNIQUE REFERENCES devices (id) ON DELETE CASCADE,
  limits     TEXT    NOT NULL,
  updated_by TEXT    NOT NULL DEFAULT '',
  version    INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  CHECK ((room_id IS NULL) <> (device_id IS NULL))
) STRICT;
