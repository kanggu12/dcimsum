-- The schema of sqlite/0013_monitoring.sql for MySQL and MariaDB. What the tables and columns are is said there,
-- and how a column is added in 0008_ops.sql.

CREATE TABLE IF NOT EXISTS device_events (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  device_id BIGINT NOT NULL,
  source VARCHAR(32) NOT NULL CHECK (source IN ('bmc', 'os')),
  ref VARCHAR(64) NOT NULL,
  at BIGINT NOT NULL,
  seen_at BIGINT NOT NULL,
  kind VARCHAR(64) NOT NULL,
  level VARCHAR(32) NOT NULL CHECK (level IN ('info', 'warning', 'critical')),
  part VARCHAR(191) NOT NULL DEFAULT '',
  message LONGTEXT NOT NULL,
  fault BIGINT NOT NULL DEFAULT 0 CHECK (fault IN (0, 1)),
  private BIGINT NOT NULL DEFAULT 0 CHECK (private IN (0, 1)),
  twin BIGINT NOT NULL DEFAULT 0 CHECK (twin IN (0, 1)),
  UNIQUE KEY device_events__ref (device_id, source, ref),
  KEY device_events_device (device_id, at),
  KEY device_events_at (at, level, source, twin),
  KEY device_events_bad (level, at),
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE device_now ADD COLUMN power_from VARCHAR(32) NOT NULL DEFAULT '''' CHECK (power_from IN ('''', ''bmc'', ''ssh''))',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'device_now' AND column_name = 'power_from');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE device_now ADD COLUMN power_ok BIGINT NOT NULL DEFAULT 0 CHECK (power_ok IN (0, 1))',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'device_now' AND column_name = 'power_ok');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE device_now ADD COLUMN power_seen_at BIGINT',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'device_now' AND column_name = 'power_seen_at');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

UPDATE device_now SET power_from = 'bmc', power_ok = bmc_ok, power_seen_at = bmc_seen_at WHERE power_watts IS NOT NULL;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE device_now ADD COLUMN booted_at BIGINT',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'device_now' AND column_name = 'booted_at');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE device_now ADD COLUMN boot_id VARCHAR(64) NOT NULL DEFAULT ''''',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'device_now' AND column_name = 'boot_id');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE device_now ADD COLUMN stall_cpu DOUBLE',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'device_now' AND column_name = 'stall_cpu');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE device_now ADD COLUMN stall_memory DOUBLE',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'device_now' AND column_name = 'stall_memory');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE device_now ADD COLUMN stall_io DOUBLE',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'device_now' AND column_name = 'stall_io');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE device_now ADD COLUMN net_rx DOUBLE',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'device_now' AND column_name = 'net_rx');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE device_now ADD COLUMN net_tx DOUBLE',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'device_now' AND column_name = 'net_tx');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

CREATE TABLE IF NOT EXISTS bmc_now (
  device_id BIGINT NOT NULL PRIMARY KEY,
  psus BIGINT NOT NULL DEFAULT 0,
  psus_ok BIGINT NOT NULL DEFAULT 0,
  psu_watts DOUBLE,
  fans BIGINT NOT NULL DEFAULT 0,
  fans_ok BIGINT NOT NULL DEFAULT 0,
  margin_c DOUBLE,
  margin_sensor VARCHAR(255) NOT NULL DEFAULT '',
  margin_at DOUBLE,
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};
