-- The schema of sqlite/0005_power.sql for MySQL and MariaDB. What the tables and columns are is said
-- there, and how these files are written in 0001_init.sql.

CREATE TABLE IF NOT EXISTS power_sources (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  kind VARCHAR(32) NOT NULL DEFAULT 'ups' CHECK (kind IN ('ups', 'utility')),
  side VARCHAR(32) NOT NULL DEFAULT '',
  rated_w BIGINT CHECK (rated_w IS NULL OR rated_w > 0),
  device_id BIGINT,
  description LONGTEXT NOT NULL DEFAULT (''),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT power_sources__name UNIQUE (name),
  INDEX power_sources_device (device_id),
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE SET NULL
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS power_panels (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  room_id BIGINT NOT NULL,
  source_id BIGINT,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  volts BIGINT CHECK (volts IS NULL OR volts BETWEEN 1 AND 1000),
  amps BIGINT CHECK (amps IS NULL OR amps BETWEEN 1 AND 10000),
  phases BIGINT NOT NULL DEFAULT 3 CHECK (phases IN (1, 3)),
  description LONGTEXT NOT NULL DEFAULT (''),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT power_panels__room_id__name UNIQUE (room_id, name),
  INDEX power_panels_source (source_id),
  FOREIGN KEY (room_id) REFERENCES rooms (id) ON DELETE RESTRICT,
  FOREIGN KEY (source_id) REFERENCES power_sources (id) ON DELETE SET NULL
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS power_circuits (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  panel_id BIGINT NOT NULL,
  name VARCHAR(255) COLLATE {names} NOT NULL,
  breaker VARCHAR(255) NOT NULL DEFAULT '',
  volts BIGINT NOT NULL CHECK (volts BETWEEN 1 AND 1000),
  amps BIGINT NOT NULL CHECK (amps BETWEEN 1 AND 1000),
  phases BIGINT NOT NULL DEFAULT 1 CHECK (phases IN (1, 3)),
  description LONGTEXT NOT NULL DEFAULT (''),
  version BIGINT NOT NULL DEFAULT 1,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  CONSTRAINT power_circuits__panel_id__name UNIQUE (panel_id, name),
  FOREIGN KEY (panel_id) REFERENCES power_panels (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};

CREATE TABLE IF NOT EXISTS pdu_circuits (
  device_id BIGINT PRIMARY KEY,
  circuit_id BIGINT NOT NULL,
  INDEX pdu_circuits_circuit (circuit_id),
  FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE CASCADE,
  FOREIGN KEY (circuit_id) REFERENCES power_circuits (id) ON DELETE CASCADE
) CHARACTER SET utf8mb4 COLLATE {text};

-- The two kinds of device more. The check of the column kind has a name that the server made up:
-- MySQL calls it devices_chk_ and a number, and MariaDB keeps it with the column under the
-- column's name. MariaDB drops it when the column is given again without it; on MySQL that changes
-- nothing, and the old check is found by what it checks, the list of kinds without the new ones,
-- and dropped by its name. The new check then has a name of the form used here. Every statement
-- finds out what is there already, so that a migration cut off in between runs again.
ALTER TABLE devices MODIFY kind VARCHAR(32) NOT NULL;

SET @old_kind = (SELECT CONSTRAINT_NAME FROM information_schema.CHECK_CONSTRAINTS WHERE CONSTRAINT_SCHEMA = DATABASE() AND CHECK_CLAUSE LIKE '%patch_panel%' AND CHECK_CLAUSE NOT LIKE '%cooling%' LIMIT 1);

SET @drop_kind = IF(@old_kind IS NULL, 'DO 0', CONCAT('ALTER TABLE devices DROP CONSTRAINT `', @old_kind, '`'));

PREPARE drop_kind FROM @drop_kind;

EXECUTE drop_kind;

DEALLOCATE PREPARE drop_kind;

SET @add_kind = IF(EXISTS (SELECT 1 FROM information_schema.CHECK_CONSTRAINTS WHERE CONSTRAINT_SCHEMA = DATABASE() AND CONSTRAINT_NAME = 'devices__kind'), 'DO 0', 'ALTER TABLE devices ADD CONSTRAINT devices__kind CHECK (kind IN (''server'', ''switch'', ''storage'', ''pdu'', ''patch_panel'', ''ups'', ''cooling'', ''other''))');

PREPARE add_kind FROM @add_kind;

EXECUTE add_kind;

DEALLOCATE PREPARE add_kind;

-- One statement, which is passed over when the column is there.
ALTER TABLE room_objects ADD COLUMN device_id BIGINT, ADD CONSTRAINT room_objects__device_id FOREIGN KEY (device_id) REFERENCES devices (id) ON DELETE SET NULL;
