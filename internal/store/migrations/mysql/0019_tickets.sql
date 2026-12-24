-- The schema of sqlite/0019_tickets.sql for MySQL and MariaDB. What the tables and columns are is said there,
-- and how these files are written in 0001_init.sql.

-- The check of the column kind, changed as that of alert_sends in 0011.
ALTER TABLE alert_channels MODIFY kind VARCHAR(32) NOT NULL;

SET @old_kind = (SELECT CONSTRAINT_NAME FROM information_schema.CHECK_CONSTRAINTS WHERE CONSTRAINT_SCHEMA = DATABASE() AND CHECK_CLAUSE LIKE '%webhook%' AND CHECK_CLAUSE LIKE '%slack%' AND CHECK_CLAUSE NOT LIKE '%servicenow%' LIMIT 1);
SET @drop_kind = IF(@old_kind IS NULL, 'DO 0', CONCAT('ALTER TABLE alert_channels DROP CONSTRAINT `', @old_kind, '`'));
PREPARE drop_kind FROM @drop_kind;
EXECUTE drop_kind;
DEALLOCATE PREPARE drop_kind;

SET @add_kind = IF(EXISTS (SELECT 1 FROM information_schema.CHECK_CONSTRAINTS WHERE CONSTRAINT_SCHEMA = DATABASE() AND CONSTRAINT_NAME = 'alert_channels__kind'), 'DO 0', 'ALTER TABLE alert_channels ADD CONSTRAINT alert_channels__kind CHECK (kind IN (''webhook'', ''slack'', ''teams'', ''email'', ''discord'', ''telegram'', ''pagerduty'', ''googlechat'', ''mattermost'', ''ntfy'', ''jira'', ''servicenow''))');
PREPARE add_kind FROM @add_kind;
EXECUTE add_kind;
DEALLOCATE PREPARE add_kind;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_channels ADD COLUMN server LONGTEXT NOT NULL DEFAULT ('''')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_channels' AND column_name = 'server');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_channels ADD COLUMN account LONGTEXT NOT NULL DEFAULT ('''')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_channels' AND column_name = 'account');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_channels ADD COLUMN target LONGTEXT NOT NULL DEFAULT ('''')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_channels' AND column_name = 'target');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_channels ADD COLUMN ticket LONGTEXT NOT NULL DEFAULT (''{}'')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_channels' AND column_name = 'ticket');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_channels ADD COLUMN read_at BIGINT',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_channels' AND column_name = 'read_at');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_channels ADD COLUMN read_error LONGTEXT NOT NULL DEFAULT ('''')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_channels' AND column_name = 'read_error');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_channels ADD COLUMN read_detail LONGTEXT NOT NULL DEFAULT ('''')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_channels' AND column_name = 'read_detail');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

CREATE TABLE IF NOT EXISTS tickets (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  channel_id BIGINT,
  kind VARCHAR(32) NOT NULL CHECK (kind IN ('jira', 'servicenow')),
  ref VARCHAR(64) NOT NULL,
  remote_id VARCHAR(64) NOT NULL DEFAULT '',
  ticket_key VARCHAR(255) NOT NULL DEFAULT '',
  url LONGTEXT NOT NULL DEFAULT (''),
  title LONGTEXT NOT NULL DEFAULT (''),
  state VARCHAR(255) NOT NULL DEFAULT '',
  state_id VARCHAR(64) NOT NULL DEFAULT '',
  phase VARCHAR(32) NOT NULL DEFAULT '' CHECK (phase IN ('', 'new', 'doing', 'done')),
  back_to VARCHAR(64) NOT NULL DEFAULT '',
  gone BIGINT NOT NULL DEFAULT 0 CHECK (gone IN (0, 1)),
  linked BIGINT NOT NULL DEFAULT 0,
  created_by LONGTEXT NOT NULL DEFAULT (''),
  created_at BIGINT NOT NULL,
  changed_at BIGINT,
  checked_at BIGINT,
  check_at BIGINT,
  CONSTRAINT tickets__ref UNIQUE (ref),
  FOREIGN KEY (channel_id) REFERENCES alert_channels (id) ON DELETE SET NULL,
  INDEX tickets_channel (channel_id, check_at)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS ticket_issues (
  ticket_id BIGINT NOT NULL,
  issue_id BIGINT NOT NULL,
  FOREIGN KEY (ticket_id) REFERENCES tickets (id) ON DELETE CASCADE,
  FOREIGN KEY (issue_id) REFERENCES issues (id) ON DELETE CASCADE,
  PRIMARY KEY (ticket_id, issue_id),
  INDEX ticket_issues_issue (issue_id)
) CHARACTER SET utf8mb4 COLLATE {text};

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_sends ADD COLUMN ticket_id BIGINT, ADD CONSTRAINT alert_sends__ticket_id FOREIGN KEY (ticket_id) REFERENCES tickets (id) ON DELETE SET NULL, ADD INDEX alert_sends_ticket (ticket_id)',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_sends' AND column_name = 'ticket_id');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_sends ADD COLUMN step BIGINT NOT NULL DEFAULT 0',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_sends' AND column_name = 'step');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE work_orders ADD COLUMN ticket_id BIGINT, ADD CONSTRAINT work_orders__ticket_id FOREIGN KEY (ticket_id) REFERENCES tickets (id) ON DELETE SET NULL, ADD INDEX work_orders_ticket (ticket_id)',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'work_orders' AND column_name = 'ticket_id');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;
