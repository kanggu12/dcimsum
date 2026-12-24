-- Alerts to more services, and tickets: a channel may open them in a Jira or a ServiceNow, one for each
-- issue, and a work order may have one.

-- Eight more kinds of channel. The text of the table is changed in place, as in 0015.
PRAGMA writable_schema = ON;
UPDATE sqlite_schema SET sql = replace(sql, '''teams'', ''email'')', '''teams'', ''email'', ''discord'', ''telegram'', ''pagerduty'', ''googlechat'', ''mattermost'', ''ntfy'', ''jira'', ''servicenow'')') WHERE type = 'table' AND name = 'alert_channels';
PRAGMA writable_schema = RESET;

-- What a channel of the new kinds has besides its secret. server is an address that is no secret: that of a Jira,
-- a ServiceNow or an ntfy, and the region of a PagerDuty. account is who the secret signs in as, target the chat
-- of a Telegram or the topic of an ntfy. ticket is what the tickets it opens are like (model.AlertTicket).
ALTER TABLE alert_channels ADD COLUMN server TEXT NOT NULL DEFAULT '';
ALTER TABLE alert_channels ADD COLUMN account TEXT NOT NULL DEFAULT '';
ALTER TABLE alert_channels ADD COLUMN target TEXT NOT NULL DEFAULT '';
ALTER TABLE alert_channels ADD COLUMN ticket TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(ticket));
-- When the states of its tickets were last read, and why that failed; read_error is empty when it did not.
ALTER TABLE alert_channels ADD COLUMN read_at INTEGER;
ALTER TABLE alert_channels ADD COLUMN read_error TEXT NOT NULL DEFAULT '';
ALTER TABLE alert_channels ADD COLUMN read_detail TEXT NOT NULL DEFAULT '';

-- The tickets, those that are to be opened among them, which have no ticket_key yet.
--   channel_id  the channel whose system it is in; null once that is deleted, and nothing is read of it then.
--   ref         a mark that is put on the ticket itself: a try whose answer never came is looked for by it, so
--               that the next one does not open a second ticket.
--   remote_id   the ticket's id over there, which stays when its key changes.
--   state       its state in the words of that system, state_id the same by its id, and phase what it comes to.
--   back_to     the state_id it had before dcimsum moved it, for when the issue is back.
--   check_at    when its state is read next; null when it is not read any more.
--   linked      how many issues it was ever about. One that was deleted since is in none of ticket_issues, and may be
--               what the title is about.
CREATE TABLE tickets (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  channel_id INTEGER REFERENCES alert_channels (id) ON DELETE SET NULL,
  kind       TEXT    NOT NULL CHECK (kind IN ('jira', 'servicenow')),
  ref        TEXT    NOT NULL UNIQUE,
  remote_id  TEXT    NOT NULL DEFAULT '',
  ticket_key TEXT    NOT NULL DEFAULT '',
  url        TEXT    NOT NULL DEFAULT '',
  title      TEXT    NOT NULL DEFAULT '',
  state      TEXT    NOT NULL DEFAULT '',
  state_id   TEXT    NOT NULL DEFAULT '',
  phase      TEXT    NOT NULL DEFAULT '' CHECK (phase IN ('', 'new', 'doing', 'done')),
  back_to    TEXT    NOT NULL DEFAULT '',
  gone       INTEGER NOT NULL DEFAULT 0 CHECK (gone IN (0, 1)),
  linked     INTEGER NOT NULL DEFAULT 0,
  created_by TEXT    NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  changed_at INTEGER,
  checked_at INTEGER,
  check_at   INTEGER
) STRICT;
CREATE INDEX tickets_channel ON tickets (channel_id, check_at);

-- The issues a ticket is about: several when they came together, or when one was back before long.
CREATE TABLE ticket_issues (
  ticket_id INTEGER NOT NULL REFERENCES tickets (id) ON DELETE CASCADE,
  issue_id  INTEGER NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
  PRIMARY KEY (ticket_id, issue_id)
) WITHOUT ROWID, STRICT;
CREATE INDEX ticket_issues_issue ON ticket_issues (issue_id);

-- A message to such a channel is about one ticket. step is how many of the requests that a message takes were
-- answered: the next try goes on from there.
ALTER TABLE alert_sends ADD COLUMN ticket_id INTEGER REFERENCES tickets (id) ON DELETE SET NULL;
ALTER TABLE alert_sends ADD COLUMN step INTEGER NOT NULL DEFAULT 0;
CREATE INDEX alert_sends_ticket ON alert_sends (ticket_id) WHERE ticket_id IS NOT NULL;

ALTER TABLE work_orders ADD COLUMN ticket_id INTEGER REFERENCES tickets (id) ON DELETE SET NULL;
CREATE INDEX work_orders_ticket ON work_orders (ticket_id) WHERE ticket_id IS NOT NULL;
