-- The schema of sqlite/0024_firmware.sql for MySQL and MariaDB. What the tables and columns are is said there,
-- and how these files are written in 0001_init.sql.

CREATE TABLE IF NOT EXISTS device_firmware (
  device_id BIGINT NOT NULL,
  part VARCHAR(16) NOT NULL CHECK (part IN ('bios', 'bmc', 'system', 'nic', 'gpu', 'raid', 'disk')),
  slot VARCHAR(191) NOT NULL DEFAULT '',
  source VARCHAR(16) NOT NULL CHECK (source IN ('ssh', 'bmc', 'snmp')),
  manufacturer VARCHAR(191) NOT NULL DEFAULT '',
  model VARCHAR(191) NOT NULL DEFAULT '',
  version VARCHAR(191) NOT NULL,
  mixed BIGINT NOT NULL DEFAULT 0 CHECK (mixed IN (0, 1)),
  PRIMARY KEY (device_id, part, slot),
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  INDEX device_firmware_model (part, manufacturer, model, version, device_id),
  INDEX device_firmware_mixed (mixed, device_id)
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS firmware_wants (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  part VARCHAR(16) NOT NULL CHECK (part IN ('bios', 'bmc', 'system', 'nic', 'gpu', 'raid', 'disk')),
  manufacturer VARCHAR(255) COLLATE {names} NOT NULL DEFAULT '',
  model VARCHAR(255) COLLATE {names} NOT NULL,
  firmware VARCHAR(255) NOT NULL,
  rule VARCHAR(16) NOT NULL DEFAULT 'least' CHECK (rule IN ('exact', 'least')),
  note LONGTEXT NOT NULL DEFAULT (''),
  url LONGTEXT NOT NULL DEFAULT (''),
  tell BIGINT NOT NULL DEFAULT 0 CHECK (tell IN (0, 1)),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT firmware_wants__part__manufacturer__model UNIQUE (part, manufacturer, model)
) CHARACTER SET utf8mb4 COLLATE {text};
