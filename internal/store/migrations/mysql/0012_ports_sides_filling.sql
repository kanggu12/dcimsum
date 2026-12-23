-- The schema of sqlite/0012_ports_sides_filling.sql for MySQL and MariaDB. What the columns are is said
-- there, and how a column is added in 0008_ops.sql.

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE devices ADD COLUMN bmc_ssh_port BIGINT CHECK (bmc_ssh_port BETWEEN 1 AND 65535)',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'devices' AND column_name = 'bmc_ssh_port');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE devices ADD COLUMN stand_side VARCHAR(32) NOT NULL DEFAULT ''auto'' CHECK (stand_side IN (''auto'', ''left'', ''right''))',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'devices' AND column_name = 'stand_side');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

UPDATE alert_channels SET match_except = JSON_SET(match_except, '$.codes', JSON_ARRAY_APPEND(coalesce(JSON_EXTRACT(match_except, '$.codes'), JSON_ARRAY()), '$', 'filesystem.filling'))
  WHERE codes = '[]' AND code_groups = '[]' AND match_except NOT LIKE '%filesystem.filling%';

SET @add_column = (SELECT if(count(*) = 0,
  'ALTER TABLE devices ADD COLUMN serial_log BIGINT NOT NULL DEFAULT 0 CHECK (serial_log IN (0, 1))',
  'DO 0') FROM information_schema.columns WHERE table_schema = database() AND table_name = 'devices' AND column_name = 'serial_log');
PREPARE add_column FROM @add_column;
EXECUTE add_column;
DEALLOCATE PREPARE add_column;

CREATE TABLE IF NOT EXISTS serial_log (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  device_id BIGINT NOT NULL,
  at BIGINT NOT NULL,
  data LONGBLOB NOT NULL,
  KEY serial_log_device (device_id, id),
  KEY serial_log_at (at),
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};
