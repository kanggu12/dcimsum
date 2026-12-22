-- The schema of sqlite/0011_secrets_and_data.sql for MySQL and MariaDB. What the tables and columns are
-- is said there, and how a column is added in 0008_ops.sql.

CREATE TABLE IF NOT EXISTS secret_stores (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  url LONGTEXT NOT NULL,
  ca LONGTEXT NOT NULL DEFAULT (''),
  namespace LONGTEXT NOT NULL DEFAULT (''),
  auth VARCHAR(32) NOT NULL CHECK (auth IN ('token', 'approle')),
  auth_mount LONGTEXT NOT NULL DEFAULT (''),
  role_id LONGTEXT NOT NULL DEFAULT (''),
  description LONGTEXT NOT NULL DEFAULT (''),
  has_secret BIGINT NOT NULL DEFAULT 0 CHECK (has_secret IN (0, 1)),
  asked_at BIGINT,
  answered_at BIGINT,
  error LONGTEXT NOT NULL DEFAULT (''),
  detail LONGTEXT NOT NULL DEFAULT (''),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT secret_stores__name UNIQUE (name)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS store_secrets (
  store_id BIGINT NOT NULL PRIMARY KEY,
  sealed LONGBLOB NOT NULL,
  FOREIGN KEY (store_id) REFERENCES secret_stores (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE credentials ADD COLUMN store_id BIGINT, ADD CONSTRAINT credentials__store_id FOREIGN KEY (store_id) REFERENCES secret_stores (id) ON DELETE RESTRICT',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'credentials' AND column_name = 'store_id');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE credentials ADD COLUMN store_path LONGTEXT NOT NULL DEFAULT ('''')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'credentials' AND column_name = 'store_path');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE credentials ADD COLUMN store_field LONGTEXT NOT NULL DEFAULT ('''')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'credentials' AND column_name = 'store_field');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE credentials ADD COLUMN store_passphrase_field LONGTEXT NOT NULL DEFAULT ('''')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'credentials' AND column_name = 'store_passphrase_field');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE credentials ADD COLUMN secret_at BIGINT',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'credentials' AND column_name = 'secret_at');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

CREATE TABLE IF NOT EXISTS storage_days (
  day VARCHAR(10) NOT NULL,
  kind VARCHAR(32) NOT NULL,
  bytes BIGINT NOT NULL,
  row_count BIGINT NOT NULL,
  PRIMARY KEY (day, kind)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS place_hours (
  kind VARCHAR(32) NOT NULL CHECK (kind IN ('all', 'room', 'rack')),
  place_id BIGINT NOT NULL,
  hour BIGINT NOT NULL,
  watts DOUBLE,
  peak DOUBLE,
  devices BIGINT NOT NULL DEFAULT 0,
  metered BIGINT NOT NULL DEFAULT 0,
  inlet DOUBLE,
  PRIMARY KEY (kind, place_id, hour)
) CHARACTER SET utf8mb4 COLLATE {text};

SET @add_index = (SELECT if(count(*) = 0,
  'CREATE INDEX issues_opened ON issues (opened_at)',
  'DO 0') FROM information_schema.statistics WHERE table_schema = database() AND table_name = 'issues' AND index_name = 'issues_opened');
PREPARE add_index FROM @add_index;
EXECUTE add_index;
DEALLOCATE PREPARE add_index;

-- Issues of more than a device or a rack, and alerts by more conditions.

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE issues ADD COLUMN room_id BIGINT, ADD CONSTRAINT issues__room_id FOREIGN KEY (room_id) REFERENCES rooms (id) ON DELETE CASCADE, ADD INDEX issues_room (room_id, opened_at)',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'issues' AND column_name = 'room_id');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE issues ADD COLUMN limit_value DOUBLE',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'issues' AND column_name = 'limit_value');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_channels ADD COLUMN code_groups LONGTEXT NOT NULL DEFAULT (''[]'')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_channels' AND column_name = 'code_groups');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_channels ADD COLUMN match_only LONGTEXT NOT NULL DEFAULT (''{}'')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_channels' AND column_name = 'match_only');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_channels ADD COLUMN match_except LONGTEXT NOT NULL DEFAULT (''{}'')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_channels' AND column_name = 'match_except');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_channels ADD COLUMN hours LONGTEXT NOT NULL DEFAULT (''{}'')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_channels' AND column_name = 'hours');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_channels ADD COLUMN repeat_hours BIGINT NOT NULL DEFAULT 0',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_channels' AND column_name = 'repeat_hours');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_channels ADD COLUMN pass_to BIGINT',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_channels' AND column_name = 'pass_to');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_channels ADD COLUMN pass_after_minutes BIGINT NOT NULL DEFAULT 0',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_channels' AND column_name = 'pass_after_minutes');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_channels ADD COLUMN passed_only BIGINT NOT NULL DEFAULT 0 CHECK (passed_only IN (0, 1))',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_channels' AND column_name = 'passed_only');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_channels ADD COLUMN tell_acked BIGINT NOT NULL DEFAULT 0 CHECK (tell_acked IN (0, 1))',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_channels' AND column_name = 'tell_acked');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_channels ADD COLUMN alive_minutes BIGINT NOT NULL DEFAULT 0',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_channels' AND column_name = 'alive_minutes');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_channels ADD COLUMN title_template LONGTEXT NOT NULL DEFAULT ('''')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_channels' AND column_name = 'title_template');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_channels ADD COLUMN line_template LONGTEXT NOT NULL DEFAULT ('''')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_channels' AND column_name = 'line_template');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_channels ADD COLUMN failed_at BIGINT',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_channels' AND column_name = 'failed_at');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

UPDATE alert_channels SET match_except = '{"codes":["power.over","power.ups_load","rack.power_over","rack.weight_over","spare.low","cluster.unreachable","netbox.failed","backup.failed","secret_store.error","secret.old","server.lost","server.disk","alert.failed"]}' WHERE codes = '[]';

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_told ADD COLUMN first_at BIGINT',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_told' AND column_name = 'first_at');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_told ADD COLUMN told_at BIGINT',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_told' AND column_name = 'told_at');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_told ADD COLUMN lost BIGINT NOT NULL DEFAULT 0 CHECK (lost IN (0, 1))',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_told' AND column_name = 'lost');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_told ADD COLUMN send_id BIGINT, ADD INDEX alert_told_send (send_id)',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_told' AND column_name = 'send_id');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_told ADD COLUMN send_what VARCHAR(32) NOT NULL DEFAULT ''''',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_told' AND column_name = 'send_what');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_told ADD COLUMN end_send_id BIGINT',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_told' AND column_name = 'end_send_id');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_told ADD COLUMN thread VARCHAR(64) NOT NULL DEFAULT ''''',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_told' AND column_name = 'thread');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_told ADD COLUMN acked_told BIGINT',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_told' AND column_name = 'acked_told');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_told ADD COLUMN via BIGINT',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'alert_told' AND column_name = 'via');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

-- The check of the column kind, changed as that of the devices in 0005.
ALTER TABLE alert_sends MODIFY kind VARCHAR(32) NOT NULL;

SET @old_kind = (SELECT CONSTRAINT_NAME FROM information_schema.CHECK_CONSTRAINTS WHERE CONSTRAINT_SCHEMA = DATABASE() AND CHECK_CLAUSE LIKE '%issues%' AND CHECK_CLAUSE LIKE '%test%' AND CHECK_CLAUSE NOT LIKE '%alive%' LIMIT 1);

SET @drop_kind = IF(@old_kind IS NULL, 'DO 0', CONCAT('ALTER TABLE alert_sends DROP CONSTRAINT `', @old_kind, '`'));

PREPARE drop_kind FROM @drop_kind;

EXECUTE drop_kind;

DEALLOCATE PREPARE drop_kind;

SET @add_kind = IF(EXISTS (SELECT 1 FROM information_schema.CHECK_CONSTRAINTS WHERE CONSTRAINT_SCHEMA = DATABASE() AND CONSTRAINT_NAME = 'alert_sends__kind'), 'DO 0', 'ALTER TABLE alert_sends ADD CONSTRAINT alert_sends__kind CHECK (kind IN (''issues'', ''test'', ''alive''))');

PREPARE add_kind FROM @add_kind;

EXECUTE add_kind;

DEALLOCATE PREPARE add_kind;

SET @add_index = (SELECT if(count(*) = 0,
  'ALTER TABLE alert_sends ADD INDEX alert_sends_key (`key`(64))',
  'DO 0') FROM information_schema.statistics WHERE table_schema = database() AND table_name = 'alert_sends' AND index_name = 'alert_sends_key');
PREPARE add_index FROM @add_index;
EXECUTE add_index;
DEALLOCATE PREPARE add_index;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE quiet_times ADD COLUMN weekdays LONGTEXT NOT NULL DEFAULT (''[]'')',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'quiet_times' AND column_name = 'weekdays');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE quiet_times ADD COLUMN many BIGINT NOT NULL DEFAULT 0 CHECK (many IN (0, 1))',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'quiet_times' AND column_name = 'many');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE servers ADD COLUMN disk_used DOUBLE NOT NULL DEFAULT 0',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'servers' AND column_name = 'disk_used');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE servers ADD COLUMN disk_free DOUBLE NOT NULL DEFAULT 0',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'servers' AND column_name = 'disk_free');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE servers ADD COLUMN backup_size DOUBLE NOT NULL DEFAULT 0',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'servers' AND column_name = 'backup_size');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE quiet_times ADD COLUMN clock BIGINT NOT NULL DEFAULT 0',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'quiet_times' AND column_name = 'clock');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE quiet_times ADD COLUMN lasts BIGINT NOT NULL DEFAULT 0',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'quiet_times' AND column_name = 'lasts');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

CREATE TABLE IF NOT EXISTS quiet_targets (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  quiet_time_id BIGINT NOT NULL,
  room_id BIGINT,
  rack_id BIGINT,
  device_id BIGINT,
  FOREIGN KEY (quiet_time_id) REFERENCES quiet_times (id) ON DELETE CASCADE,
  FOREIGN KEY (room_id) REFERENCES rooms (id) ON DELETE CASCADE,
  FOREIGN KEY (rack_id) REFERENCES racks (id) ON DELETE CASCADE,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  INDEX quiet_targets_quiet (quiet_time_id),
  INDEX quiet_targets_room (room_id),
  INDEX quiet_targets_rack (rack_id),
  INDEX quiet_targets_device (device_id)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS place_limits (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  room_id BIGINT,
  device_id BIGINT,
  limits LONGTEXT NOT NULL,
  updated_by LONGTEXT NOT NULL DEFAULT (''),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  FOREIGN KEY (room_id) REFERENCES rooms (id) ON DELETE CASCADE,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  CONSTRAINT place_limits__room_id UNIQUE (room_id),
  CONSTRAINT place_limits__device_id UNIQUE (device_id)
) CHARACTER SET utf8mb4 COLLATE {text};
